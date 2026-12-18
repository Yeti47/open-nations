package pack

import (
	"fmt"
	"image"
	_ "image/png" // pack art is PNG
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Pack art. An object's `art` field names a YAML art file; its images are
// straight-alpha PNGs. Art is presentation only: it never enters the
// digest, but the unit sets present must equal the base's, because the
// simulation asks which sets exist (World.HasAnimSet).

// UnitSets are the art file's unit set keys in display-set order
// (sim.AnimWalk .. sim.AnimCarry).
var UnitSets = [5]string{"walk", "work_alt", "work", "idle", "carry"}

// Facings is the row count of a unit sheet: MG0..MG7, clockwise from north.
const Facings = 8

// SiteStages is the frame count a site sheet must have (sim buildStages).
const SiteStages = 10

// Layer modes (the low dv.od layer flag bits, sim.LayerFrame).
const (
	ModeLoop     = 0
	ModePingPong = 1
	ModeOnce     = 2
	ModeBackward = 4
)

var artModes = map[string]int{"loop": ModeLoop, "pingpong": ModePingPong, "once": ModeOnce, "backward": ModeBackward}

// Sheet is one animation strip or grid: Frames columns of FrameW x FrameH,
// Rows rows (8 facings for a unit set, else 1). FPS 0 is the default rate.
type Sheet struct {
	Path           string // absolute
	FrameW, FrameH int
	Frames, Rows   int
	FPS            int
	Mode           int
	OffX, OffY     int // layers: relative to the finished image's top-left
}

// ObjectArt is one object's pack art. Name prefixes its sprite names
// ("<pack>/<object>"), which can never equal a dv.gd name. A nil set or
// image with its Inherit flag takes the base's.
type ObjectArt struct {
	Name       string
	Kind       int
	HotX, HotY int
	Icon       string // absolute path, "" = the base's

	Sets    [5]*Sheet // units
	Inherit [5]bool

	Site     *Sheet // buildings; nil = the base's
	Finished string // absolute path, "" = the base's
	Door     *Sheet
	Work     []Sheet
	Ambience []Sheet
}

// HasSet reports whether the art defines (or inherits) unit set i.
func (a *ObjectArt) HasSet(i int) bool { return a.Sets[i] != nil || a.Inherit[i] }

// inside resolves rel against dir and refuses a path leaving root.
func inside(root, dir, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, `\`) {
		return "", fmt.Errorf("%q is not a relative path inside the pack (use /)", rel)
	}
	p := filepath.Join(dir, filepath.FromSlash(rel))
	r, err := filepath.Rel(root, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q leaves the pack", rel)
	}
	return p, nil
}

// pngSize reads a PNG's size.
func pngSize(path string) (int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, err
	}
	if format != "png" {
		return 0, 0, fmt.Errorf("not a PNG (%s)", format)
	}
	return cfg.Width, cfg.Height, nil
}

// baseSets reports which unit sets the original record at the root of
// (layer, slot)'s extends chain has; ok is false without the dv.od table.
func (l *loader) baseSets(layer, slot int) (has [5]bool, ok bool) {
	if l.base.DVOD == nil {
		return has, false
	}
	for i := 0; i < 1024; i++ {
		c, custom := l.customs[[2]int{layer, slot}]
		if !custom {
			break
		}
		slot = c.extends[1]
	}
	for s := range has {
		_, _, has[s] = l.base.DVOD.Anim(layer, slot, s, 0)
	}
	return has, true
}

// objectArt decodes an object's `art` file.
func (l *loader) objectArt(d doc, obj artTarget, v *yaml.Node) {
	at := d.at(v)
	rel, ok := d.str(v, l.errs)
	if !ok {
		return
	}
	path, err := inside(l.dir, l.dir, rel)
	if err != nil {
		l.errs.add(at, "art: %v", err)
		return
	}
	ad, err := parseFile(path, l.pack+"/"+rel)
	if err != nil {
		*l.errs = append(*l.errs, err)
		return
	}
	if ad.root == nil {
		l.errs.add(at, "art file %s is empty", rel)
		return
	}
	dir := filepath.Dir(path)
	a := &ObjectArt{Name: l.pack + "/" + obj.name, Kind: obj.kind}
	file := func(n *yaml.Node) (string, bool) {
		r, ok := ad.str(n, l.errs)
		if !ok {
			return "", false
		}
		p, err := inside(l.dir, dir, r)
		if err != nil {
			l.errs.add(ad.at(n), "%v", err)
			return "", false
		}
		return p, true
	}
	picture := func(n *yaml.Node, maxW, maxH int) (string, bool) {
		p, ok := file(n)
		if !ok {
			return "", false
		}
		w, h, err := pngSize(p)
		if err != nil {
			l.errs.add(ad.at(n), "%v", err)
			return "", false
		}
		if w < 1 || h < 1 || w > maxW || h > maxH {
			l.errs.add(ad.at(n), "%dx%d is outside 1x1..%dx%d", w, h, maxW, maxH)
			return "", false
		}
		return p, true
	}
	sheet := func(n *yaml.Node, rows int, layer bool) *Sheet {
		known := map[string]bool{"sheet": true, "frame": true, "frames": true, "fps": true}
		if layer {
			known["offset"], known["mode"] = true, true
		}
		s := &Sheet{Rows: rows}
		ok := true
		var sheetNode *yaml.Node
		ad.fields(n, l.errs, known, func(key string, k, v *yaml.Node) {
			switch key {
			case "sheet":
				sheetNode = v
				if s.Path, ok = file(v); !ok {
					return
				}
			case "frame":
				if xs, good := ad.ints(v, 2, l.errs); good && xs[0] >= 1 && xs[1] >= 1 && xs[0] <= 512 && xs[1] <= 512 {
					s.FrameW, s.FrameH = int(xs[0]), int(xs[1])
				} else {
					l.errs.add(ad.at(v), "frame is [width, height], each 1..512")
					ok = false
				}
			case "frames":
				if x, good := ad.integer(v, l.errs); good && x >= 1 && x <= 64 {
					s.Frames = int(x)
				} else {
					l.errs.add(ad.at(v), "frames is 1..64")
					ok = false
				}
			case "fps":
				if x, good := ad.integer(v, l.errs); good && x >= 0 && x <= 60 {
					s.FPS = int(x)
				} else {
					l.errs.add(ad.at(v), "fps is 0..60 (0: the default)")
					ok = false
				}
			case "offset":
				if xs, good := ad.ints(v, 2, l.errs); good && xs[0] >= -1024 && xs[0] <= 1024 && xs[1] >= -1024 && xs[1] <= 1024 {
					s.OffX, s.OffY = int(xs[0]), int(xs[1])
				} else {
					l.errs.add(ad.at(v), "offset is [x, y], each -1024..1024")
					ok = false
				}
			case "mode":
				m, good := ad.str(v, l.errs)
				if s.Mode, good = artModes[m]; !good {
					l.errs.add(ad.at(v), "mode is loop, pingpong, once or backward")
					ok = false
				}
			}
		})
		if !ok {
			return nil
		}
		if s.Path == "" || s.FrameW == 0 || s.Frames == 0 {
			l.errs.add(ad.at(n), "a sheet needs sheet, frame and frames")
			return nil
		}
		w, h, err := pngSize(s.Path)
		if err != nil {
			l.errs.add(ad.at(sheetNode), "%v", err)
			return nil
		}
		if w != s.FrameW*s.Frames || h != s.FrameH*s.Rows {
			l.errs.add(ad.at(sheetNode), "sheet is %dx%d; %d frames of %dx%d in %d rows need %dx%d",
				w, h, s.Frames, s.FrameW, s.FrameH, s.Rows, s.FrameW*s.Frames, s.FrameH*s.Rows)
			return nil
		}
		return s
	}
	inherit := func(n *yaml.Node) bool {
		n = deref(n)
		return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" && n.Value == "inherit"
	}

	keys := map[string]bool{"hotspot": true, "icon": true}
	if obj.kind == kindUnit {
		keys["sets"] = true
	} else {
		for _, k := range []string{"site", "finished", "door", "work", "ambience"} {
			keys[k] = true
		}
	}
	hot := false
	ad.fields(ad.root, l.errs, keys, func(key string, k, v *yaml.Node) {
		switch key {
		case "hotspot":
			if xs, good := ad.ints(v, 2, l.errs); good && xs[0] >= -1024 && xs[0] <= 1024 && xs[1] >= -1024 && xs[1] <= 1024 {
				a.HotX, a.HotY, hot = int(xs[0]), int(xs[1]), true
			} else {
				l.errs.add(ad.at(v), "hotspot is [x, y], each -1024..1024")
			}
		case "icon":
			a.Icon, _ = picture(v, 50, 50)
		case "sets":
			setKeys := map[string]bool{}
			for _, s := range UnitSets {
				setKeys[s] = true
			}
			ad.fields(v, l.errs, setKeys, func(set string, _, sv *yaml.Node) {
				i := setIndex(set)
				if inherit(sv) {
					a.Inherit[i] = true
				} else {
					a.Sets[i] = sheet(sv, Facings, false)
				}
			})
		case "site":
			if !inherit(v) {
				if a.Site = sheet(v, 1, false); a.Site != nil && a.Site.Frames != SiteStages {
					l.errs.add(ad.at(v), "a site has exactly %d frames (the build stages)", SiteStages)
					a.Site = nil
				}
			}
		case "finished":
			if !inherit(v) {
				ad.fields(v, l.errs, map[string]bool{"image": true}, func(_ string, _, iv *yaml.Node) {
					a.Finished, _ = picture(iv, 1024, 1024)
				})
			}
		case "door":
			a.Door = sheet(v, 1, true)
		case "work", "ambience":
			seq := deref(v)
			if seq.Kind != yaml.SequenceNode || len(seq.Content) > 8 {
				l.errs.add(ad.at(v), "%s is a list of up to 8 layers", key)
				return
			}
			for _, c := range seq.Content {
				if s := sheet(c, 1, true); s != nil {
					if key == "work" {
						a.Work = append(a.Work, *s)
					} else {
						a.Ambience = append(a.Ambience, *s)
					}
				}
			}
		}
	})
	if !hot {
		l.errs.add(ad.at(ad.root), "art: hotspot is required")
	}
	if obj.kind == kindUnit {
		if has, ok := l.baseSets(obj.layer, obj.slot); ok {
			for i, set := range UnitSets {
				switch {
				case has[i] && !a.HasSet(i):
					l.errs.add(ad.at(ad.root), "art: set %s is missing (the base has one; give it or write inherit)", set)
				case !has[i] && a.HasSet(i):
					l.errs.add(ad.at(ad.root), "art: the base has no %s set; the simulation reads which sets exist", set)
				}
			}
		}
	}
	l.art[[2]int{obj.layer, obj.slot}] = a
}

func setIndex(name string) int {
	for i, s := range UnitSets {
		if s == name {
			return i
		}
	}
	return -1
}

// artTarget is what objectArt needs to know of the object.
type artTarget struct {
	layer, slot, kind int
	name              string
}
