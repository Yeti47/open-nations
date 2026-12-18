package engine

import (
	"image"
	"image/draw"
	_ "image/png" // pack art
	"log"
	"os"
	"strconv"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/pack"
)

// Pack art is a second sprite source, consulted before dv.od/dv.gd. An
// object's own art wins; a part it does not give (or gives as inherit)
// comes from the object it extends, up the chain to the original record,
// which draws from dv.gd. Pack sprite names are
// "<pack>/<object>/<part>...", never a dv.gd name, so the GPU and icon
// caches (keyed by name and frame) cannot mix them up.

// defaultPackFPS is the rate of a pack layer or set given without fps.
const defaultPackFPS = 10

type packArt struct {
	arts   map[[2]int]*pack.ObjectArt
	images map[string]*image.NRGBA
	cache  map[string]*bankSprite
	anims  map[string]*bankAnim
}

// SetPackArt gives the lookup the content packs' art by (layer, slot).
func (l *ObjectSprites) SetPackArt(arts map[[2]int]*pack.ObjectArt) {
	if l == nil {
		return
	}
	if len(arts) == 0 {
		l.pack = nil
		return
	}
	l.pack = &packArt{arts: arts, images: map[string]*image.NRGBA{},
		cache: map[string]*bankSprite{}, anims: map[string]*bankAnim{}}
}

// packFind walks the object's extends chain for the first art that has
// the part (has reports it). ok is false when the chain ends at an
// original without such pack art: the caller then draws dv.od's.
func (l *ObjectSprites) packFind(layer, slot int, has func(*pack.ObjectArt) bool) (*pack.ObjectArt, bool) {
	if l == nil || l.pack == nil {
		return nil, false
	}
	for range 64 {
		if a := l.pack.arts[[2]int{layer, slot}]; a != nil && has(a) {
			return a, true
		}
		o, ok := l.roles.At(layer, slot)
		if !ok || !o.Custom {
			return nil, false
		}
		slot = o.Extends
	}
	return nil, false
}

// image decodes a pack PNG once to straight-alpha RGBA. A file that went
// away since the pack was checked draws nothing (logged once).
func (p *packArt) image(path string) *image.NRGBA {
	if img, ok := p.images[path]; ok {
		return img
	}
	var out *image.NRGBA
	if f, err := os.Open(path); err == nil {
		img, _, err := image.Decode(f)
		_ = f.Close()
		if err == nil {
			out = image.NewNRGBA(img.Bounds().Sub(img.Bounds().Min))
			draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
		} else {
			log.Printf("pack art %s: %v", path, err)
		}
	} else {
		log.Printf("pack art: %v", err)
	}
	p.images[path] = out
	return out
}

// cell copies frame (col, row) of a w x h grid out of a sheet.
func (p *packArt) cell(path string, w, h, col, row int) []byte {
	img := p.image(path)
	pix := make([]byte, w*h*4)
	if img == nil {
		return pix
	}
	for y := 0; y < h; y++ {
		sy := row*h + y
		if sy >= img.Rect.Dy() || col*w+w > img.Rect.Dx() {
			break
		}
		copy(pix[y*w*4:(y+1)*w*4], img.Pix[sy*img.Stride+col*w*4:])
	}
	return pix
}

// strip is one row of a sheet as an animation cropped to its common box;
// artX/artY are the crop's origin in frame pixels.
func (p *packArt) strip(name string, s *pack.Sheet, row int) *bankAnim {
	if a, ok := p.anims[name]; ok {
		return a
	}
	frames := make([]assets.Frame, s.Frames)
	for f := range frames {
		frames[f].Pix = p.cell(s.Path, s.FrameW, s.FrameH, f, row)
	}
	minx, miny, w, h, cropped := cropFramesAt(frames, s.FrameW, s.FrameH)
	a := &bankAnim{w: w, h: h, frames: cropped, artX: minx, artY: miny}
	p.anims[name] = a
	return a
}

// still is one picture cropped to its content.
func (p *packArt) still(name string, w, h int, pix []byte) *bankSprite {
	if s, ok := p.cache[name]; ok {
		return s
	}
	minx, miny, cw, ch, cropped := cropToContentAt(w, h, pix)
	s := &bankSprite{name: name, w: cw, h: ch, pix: cropped, artX: minx, artY: miny}
	p.cache[name] = s
	return s
}

func fpsOr(fps int) int {
	if fps <= 0 {
		return defaultPackFPS
	}
	return fps
}

// packAnim is AnimSprite's pack source: unit set `set`, row `facing`.
func (l *ObjectSprites) packAnim(layer, slot, set, facing, frame int) (SpriteAt, int, bool) {
	if set < 0 || set >= len(pack.UnitSets) {
		return SpriteAt{}, 0, false
	}
	a, ok := l.packFind(layer, slot, func(a *pack.ObjectArt) bool { return a.Sets[set] != nil })
	if !ok {
		return SpriteAt{}, 0, false
	}
	s := a.Sets[set]
	facing = ((facing % pack.Facings) + pack.Facings) % pack.Facings
	name := a.Name + "/" + pack.UnitSets[set] + "/" + strconv.Itoa(facing)
	an := l.pack.strip(name, s, facing)
	f := max(frame, 0) % len(an.frames)
	sp := SpriteAt{W: an.w, H: an.h, Pix: an.frames[f], Name: name, Frame: f, Frames: an.frames,
		HotX: a.HotX - an.artX, HotY: a.HotY - an.artY, HasHot: true}
	return sp, fpsOr(s.FPS), true
}

// packBuilding is BuildingSprite's pack source.
func (l *ObjectSprites) packBuilding(layer, slot, set, frame int, layers bool) (SpriteAt, bool) {
	if set == 0 {
		a, ok := l.packFind(layer, slot, func(a *pack.ObjectArt) bool { return a.Site != nil })
		if !ok {
			return SpriteAt{}, false
		}
		s := a.Site
		f := ((frame % s.Frames) + s.Frames) % s.Frames
		name := a.Name + "/site@" + strconv.Itoa(f)
		b := l.pack.still(name, s.FrameW, s.FrameH, l.pack.cell(s.Path, s.FrameW, s.FrameH, f, 0))
		return SpriteAt{W: b.w, H: b.h, Pix: b.pix, Name: name,
			HotX: a.HotX - b.artX, HotY: a.HotY - b.artY, HasHot: true}, true
	}
	a, ok := l.packFind(layer, slot, func(a *pack.ObjectArt) bool { return a.Finished != "" })
	if !ok {
		return SpriteAt{}, false
	}
	name := a.Name + "/finished"
	b, ok := l.pack.cache[name]
	if !ok {
		var pix []byte
		w, h := 0, 0
		if img := l.pack.image(a.Finished); img != nil {
			w, h, pix = img.Rect.Dx(), img.Rect.Dy(), img.Pix
		}
		b = l.pack.still(name, w, h, pix)
	}
	sp := SpriteAt{W: b.w, H: b.h, Pix: b.pix, Name: name,
		HotX: a.HotX - b.artX, HotY: a.HotY - b.artY, HasHot: true}
	if layers {
		sp.Layers = l.packLayers(a, b)
	}
	return sp, true
}

// packLayers are the finished picture's door, work and ambience layers
// (flags 0x10/0x20/0x40), placed by their offset from its top-left.
func (l *ObjectSprites) packLayers(a *pack.ObjectArt, base *bankSprite) []SpriteLayer {
	var out []SpriteLayer
	add := func(kind LayerKind, part string, s pack.Sheet) {
		name := a.Name + "/" + part
		an := l.pack.strip(name, &s, 0)
		out = append(out, SpriteLayer{Kind: kind, Name: name, W: an.w, H: an.h,
			DX: s.OffX + an.artX - base.artX, DY: s.OffY + an.artY - base.artY,
			Frames: an.frames, FPS: fpsOr(s.FPS), Mode: s.Mode})
	}
	if a.Door != nil {
		add(LayerDoor, "door", *a.Door)
	}
	for i, s := range a.Work {
		add(LayerWork, "work"+strconv.Itoa(i), s)
	}
	for i, s := range a.Ambience {
		add(LayerAmbient, "ambience"+strconv.Itoa(i), s)
	}
	return out
}

// packIcon is Icon's pack source: the picture uncropped, like the
// original's BI… frames.
func (l *ObjectSprites) packIcon(layer, slot int) (SpriteAt, bool) {
	a, ok := l.packFind(layer, slot, func(a *pack.ObjectArt) bool { return a.Icon != "" })
	if !ok {
		return SpriteAt{}, false
	}
	img := l.pack.image(a.Icon)
	if img == nil {
		return SpriteAt{}, false
	}
	return SpriteAt{W: img.Rect.Dx(), H: img.Rect.Dy(), Pix: img.Pix, Name: a.Name + "/icon"}, true
}
