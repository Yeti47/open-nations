package engine

import (
	"os"
	"strconv"
	"strings"

	"github.com/Yeti47/open-nations/internal/assets"
)

// spriteBank loads and caches sprites from dv.gd, resolving the shared rules
// for the object suffixes:
//
//   - `…\BU0` frames are cumulative construction stages (a site's display
//     set 0); a finished building draws its set 1 `MS0` instead
//     (buildingSprite). Without
//     layers the last stage is the fallback;
//   - `…\MG` frames are one animation; units/animals select the saved frame
//     and facing;
//   - a standing tree uses its `CA0` variant when one exists, otherwise the
//     `MS0` art (stones, bushes, cacao, felled/debris objects).
//
// Every frame is cropped to its non-transparent bounds, because dv.gd frames
// are top-left aligned in a fixed 320x240-style canvas.
type spriteBank struct {
	gd    *assets.GD
	cache map[string]*bankSprite
	anims map[string]*bankAnim
}

type bankSprite struct {
	name   string
	frame  int
	w, h   int
	pix    []byte
	frames [][]byte
	// artX/artY place the cropped image in the object's canvas: the original
	// decodes the RLE into (p1, p2)..(p3, p4) in the object canvas, so
	// cropping to [minx..maxx, miny..maxy] places the top-left at (p1+minx,
	// p2+miny).
	artX, artY int
}

// artOrigin is the cropped image's top-left in the object canvas.
func artOrigin(e *assets.Entry, minx, miny int) (int, int) {
	return int(int32(e.Payload[1])) + minx, int(int32(e.Payload[2])) + miny
}

// bankAnim is one MG animation decoded once and cropped to a common bbox, so
// switching frames does not make the sprite jitter.
type bankAnim struct {
	w, h       int
	frames     [][]byte
	artX, artY int
}

func newSpriteBank(gd *assets.GD) *spriteBank {
	return &spriteBank{
		gd:    gd,
		cache: map[string]*bankSprite{},
		anims: map[string]*bankAnim{},
	}
}

// get returns the cropped sprite for a dv.gd name, or nil when the archive has
// no usable entry. A felled-tree `…\MS0` name is switched to its standing
// `…\CA0` sibling when one exists; stones/bushes have no such sibling and keep
// the `MS0` art.
func (b *spriteBank) get(name string) *bankSprite {
	if isMG(name) {
		if s, ok := b.cache[name]; ok {
			return s
		}
		e, ok := b.gd.Find(name)
		if !ok {
			b.cache[name] = nil
			return nil
		}
		frames, err := b.gd.Frames(e, false)
		if err != nil || len(frames) == 0 {
			b.cache[name] = nil
			return nil
		}
		minx, miny, w, h, pix := cropToContentAt(e.Width(), e.Height(), frames[0].Pix)
		s := &bankSprite{name: name, w: w, h: h, pix: pix}
		s.artX, s.artY = artOrigin(e, minx, miny)
		b.cache[name] = s
		return s
	}
	if strings.HasSuffix(name, `\MS0`) {
		if alt := name[:len(name)-3] + `CA0`; b.gdHas(alt) {
			name = alt
		}
	}
	if s, ok := b.cache[name]; ok {
		return s
	}
	e, ok := b.gd.Find(name)
	if !ok {
		b.cache[name] = nil
		return nil
	}
	frames, err := b.gd.Frames(e, false)
	if err != nil || len(frames) == 0 {
		b.cache[name] = nil
		return nil
	}
	w, h := e.Width(), e.Height()
	var pix []byte
	if strings.HasSuffix(name, `\BU0`) || strings.HasSuffix(name, `\DO0`) {
		// Frames are cumulative build stages (decodes N-1 first); the last
		// stage is only the fallback for a record without layers (buildings
		// draw buildingSprite).
		pix = frames[len(frames)-1].Pix
	} else {
		pix = frames[0].Pix
	}
	minx, miny, w, h, pix := cropToContentAt(w, h, pix)
	s := &bankSprite{name: name, w: w, h: h, pix: pix}
	s.artX, s.artY = artOrigin(e, minx, miny)
	b.cache[name] = s
	return s
}

// icon returns a dv.gd frame 0 uncropped (panel icons fill their canvas and
// are drawn at the widget's top-left), cached under "icon:" + name.
func (b *spriteBank) icon(name string) *bankSprite {
	key := "icon:" + name
	if s, ok := b.cache[key]; ok {
		return s
	}
	var s *bankSprite
	if e, ok := b.gd.Find(name); ok {
		if frames, err := b.gd.Frames(e, false); err == nil && len(frames) != 0 {
			// The original sizes the widget to (p3 - p1) x (p4 - p2),
			// top-left aligned in the RLE canvas.
			cw, ch := e.ContentWidth(), e.ContentHeight()
			if cw <= 0 || cw > e.Width() {
				cw = e.Width()
			}
			if ch <= 0 || ch > e.Height() {
				ch = e.Height()
			}
			pix := make([]byte, cw*ch*4)
			for y := 0; y < ch; y++ {
				copy(pix[y*cw*4:(y+1)*cw*4], frames[0].Pix[y*e.Width()*4:])
			}
			s = &bankSprite{name: name, w: cw, h: ch, pix: pix}
		}
	}
	b.cache[key] = s
	return s
}

// getFrame returns an MG animation frame. All frames are cropped to their
// common content bbox and cached per animation, then the selected frame is
// cached per (name, frame) for the static/BU path as well.
func (b *spriteBank) getFrame(name string, frame int) *bankSprite {
	if !isMG(name) {
		return b.get(name)
	}
	return b.animFrame(name, frame)
}

// animFrame is getFrame for any animation set's name (MG, WO, CA, ...).
func (b *spriteBank) animFrame(name string, frame int) *bankSprite {
	if frame < 0 {
		frame = 0
	}
	key := name + "#" + strconv.Itoa(frame)
	if s, ok := b.cache[key]; ok {
		return s
	}
	anim, ok := b.anims[name]
	if !ok {
		e, ok := b.gd.Find(name)
		if !ok {
			b.cache[key] = nil
			return nil
		}
		frames, err := b.gd.Frames(e, false)
		if err != nil || len(frames) == 0 {
			b.cache[key] = nil
			return nil
		}
		minx, miny, w, h, cropped := cropFramesAt(frames, e.Width(), e.Height())
		anim = &bankAnim{w: w, h: h, frames: cropped}
		anim.artX, anim.artY = artOrigin(e, minx, miny)
		b.anims[name] = anim
	}
	f := frame % len(anim.frames)
	s := &bankSprite{name: name, frame: f, w: anim.w, h: anim.h, pix: anim.frames[f], frames: anim.frames,
		artX: anim.artX, artY: anim.artY}
	b.cache[key] = s
	return s
}

// buildingSprite is a building display's layer 0: set 0 is the site's BU0
// at cumulative stage frame (wrapping at the stage count), set 1 the
// finished MS0. ok is false when the record has no layer in the set.
func (b *spriteBank) buildingSprite(od *assets.DVOD, layer, slot, set, frame int) (*bankSprite, bool) {
	ls := od.Layers(layer, slot, set)
	if len(ls) == 0 {
		return nil, false
	}
	s := b.stage(ls[0].Name, frame)
	return s, s != nil
}

// buildingSet is the display set a building draws: 0 for a site, else 1.
func buildingSet(site bool) int {
	if site {
		return 0
	}
	return 1
}

// stage returns cumulative frame f (modulo the frame count) of a dv.gd
// entry, cropped to its content, cached under name@f. The original decodes
// frame N on top of N-1, so gd.Frames already yields cumulative stages.
func (b *spriteBank) stage(name string, f int) *bankSprite {
	asked := name + "@" + strconv.Itoa(f)
	if s, ok := b.cache[asked]; ok {
		return s
	}
	var s *bankSprite
	if e, ok := b.gd.Find(name); ok {
		if frames, err := b.gd.Frames(e, false); err == nil && len(frames) != 0 {
			if f %= len(frames); f < 0 {
				f += len(frames)
			}
			key := name + "@" + strconv.Itoa(f)
			if s = b.cache[key]; s == nil {
				minx, miny, w, h, pix := cropToContentAt(e.Width(), e.Height(), frames[f].Pix)
				s = &bankSprite{name: key, w: w, h: h, pix: pix}
				s.artX, s.artY = artOrigin(e, minx, miny)
				b.cache[key] = s
			}
		}
	}
	b.cache[asked] = s
	return s
}

// isMG reports whether a dv.gd name is a unit/animal animation.
func isMG(name string) bool {
	return strings.LastIndex(name, `\MG`) >= 0
}

// directedName replaces the base MG0 direction digit with dir (0..7).
func directedName(name string, dir uint8) string {
	i := strings.LastIndex(name, `\MG`)
	if i < 0 || i+3 >= len(name) {
		return name
	}
	return name[:i+3] + string(byte('0'+dir%8))
}

// anchorIn returns the pixel of the cropped sprite that the original places on
// the object's ground anchor: the dv.od hotspot plus the display object's
// +0xB8/+0xBC, minus the art's top-left in the object canvas.
func anchorIn(od *assets.DVOD, s *bankSprite, layer, slot, originX, originY int) (int, int, bool) {
	g, ok := od.Geometry(layer, slot)
	if !ok {
		return 0, 0, false
	}
	return g.HotX + originX - s.artX, g.HotY + originY - s.artY, true
}

// resourceSpriteAt resolves a kind-2 save entity's display set (+0xE0
// Anim.Group) and yield/growth stage frame, without forcing felled MS0
// trees back to CA0.
func (b *spriteBank) resourceSpriteAt(od *assets.DVOD, e assets.LiveEntity) (*bankSprite, bool) {
	set := int(e.Anim.Group)
	name, _, ok := od.Anim(e.Layer, e.Slot, set, int(e.Direction))
	if !ok && set != 0 {
		name, _, ok = od.Anim(e.Layer, e.Slot, 0, int(e.Direction))
	}
	if !ok {
		name, ok = od.Name(uint32(e.Layer), uint32(e.Slot))
		if ok && e.Standing && strings.HasSuffix(name, `\MS0`) {
			if alt := name[:len(name)-3] + `CA0`; b.gdHas(alt) {
				name = alt
			}
		}
	}
	if !ok {
		return nil, false
	}
	s := b.animFrame(name, int(e.Frame))
	return s, s != nil
}

// objectSpriteAt resolves a save entity's direction and saved frame. Direction
// only applies to MG names; a missing MG<d> variant falls back to the base.
func (b *spriteBank) objectSpriteAt(od *assets.DVOD, layer, slot, dir, frame int) (*bankSprite, bool) {
	name, ok := od.Name(uint32(layer), uint32(slot))
	if !ok {
		return nil, false
	}
	if isMG(name) {
		if alt := directedName(name, uint8(dir)); b.gdHas(alt) {
			name = alt
		}
	}
	s := b.getFrame(name, frame)
	return s, s != nil
}

func (b *spriteBank) gdHas(name string) bool {
	_, ok := b.gd.Find(name)
	return ok
}

// ObjectSprites is a reusable dv.od/dv.gd lookup for UI portraits and build
// entries. Unlike LoadSavePropsFog it keeps the archive and decoded sprites
// alive across selections, so opening a panel does not reload dv.gd.
type ObjectSprites struct {
	od    *assets.DVOD
	bank  *spriteBank
	roles *assets.ODB // content packs: a pack object draws with its role's art
	pack  *packArt    // content packs' own art, before dv.od (packart.go)
}

// SetRoles gives the lookup the object table whose content-pack objects
// draw with their role's art, unless pack art covers them.
func (l *ObjectSprites) SetRoles(odb *assets.ODB) {
	if l != nil {
		l.roles = odb
	}
}

// art is the dv.od slot an object stored under slot draws with.
func (l *ObjectSprites) art(slot int) int { return l.roles.Role(slot) }

func NewObjectSprites(dataDir string) (*ObjectSprites, error) {
	od, err := assets.LoadDVOD(firstExisting(dataDir+"/dv.OD", dataDir+"/dv.od"))
	if err != nil {
		return nil, err
	}
	gd, err := assets.LoadGD(dataDir + "/dv.gd")
	if err != nil {
		return nil, err
	}
	return &ObjectSprites{od: od, bank: newSpriteBank(gd)}, nil
}

// Sprite resolves one object without placing it on the map. Direction/frame
// are used for MG unit art; buildings use their finished cumulative BU0 stage.
func (l *ObjectSprites) Sprite(layer, slot, direction, frame int) (SpriteAt, bool) {
	if l == nil {
		return SpriteAt{}, false
	}
	if o, ok := l.roles.At(layer, slot); ok && o.Kind == 1 {
		if sp, ok := l.packBuilding(layer, slot, 1, 0, false); ok {
			return sp, true
		}
	} else if sp, _, ok := l.packAnim(layer, slot, 0, direction, frame); ok {
		return sp, true
	}
	slot = l.art(slot)
	s, ok := l.bank.objectSpriteAt(l.od, layer, slot, direction, frame)
	if !ok {
		return SpriteAt{}, false
	}
	sp := SpriteAt{W: s.w, H: s.h, Pix: s.pix, Name: s.name, Frame: s.frame, Frames: s.frames}
	sp.HotX, sp.HotY, sp.HasHot = anchorIn(l.od, s, layer, slot, 0, 0)
	return sp, true
}

// BuildingSprite resolves a building's display: set 0 is the site's BU0
// stage frame, set 1 the finished MS0, with its further layers (door,
// work, ambience; "Animation layers") in Layers when layers is set, all on
// frame 0. ok is false for a record without layers.
func (l *ObjectSprites) BuildingSprite(layer, slot, set, frame int, layers bool) (SpriteAt, bool) {
	if l == nil {
		return SpriteAt{}, false
	}
	if sp, ok := l.packBuilding(layer, slot, set, frame, layers && set == 1); ok {
		return sp, true
	}
	slot = l.art(slot)
	s, ok := l.bank.buildingSprite(l.od, layer, slot, set, frame)
	if !ok {
		return SpriteAt{}, false
	}
	sp := SpriteAt{W: s.w, H: s.h, Pix: s.pix, Name: s.name, Frame: s.frame, Frames: s.frames}
	if layers && set == 1 {
		sp.Layers = l.bank.buildingLayers(l.od, layer, slot, s)
	}
	sp.HotX, sp.HotY, sp.HasHot = anchorIn(l.od, s, layer, slot, 0, 0)
	return sp, true
}

// AnimSprite resolves a unit's frame of animation set (display +0xE0) and
// facing through the dv.od record's table, and returns the set's fps (-1
// = default). ok is false when the object has no such set.
func (l *ObjectSprites) AnimSprite(layer, slot, set, facing, frame int) (SpriteAt, int, bool) {
	if l == nil {
		return SpriteAt{}, 0, false
	}
	if sp, fps, ok := l.packAnim(layer, slot, set, facing, frame); ok {
		return sp, fps, true
	}
	slot = l.art(slot)
	name, fps, ok := l.od.Anim(layer, slot, set, facing)
	if !ok {
		return SpriteAt{}, 0, false
	}
	s := l.bank.animFrame(name, frame)
	if s == nil {
		return SpriteAt{}, 0, false
	}
	sp := SpriteAt{W: s.w, H: s.h, Pix: s.pix, Name: s.name, Frame: s.frame, Frames: s.frames}
	sp.HotX, sp.HotY, sp.HasHot = anchorIn(l.od, s, layer, slot, 0, 0)
	return sp, fps, true
}

// HasAnim reports whether the object's dv.od record has the animation set.
func (l *ObjectSprites) HasAnim(layer, slot, set int) bool {
	if l == nil {
		return false
	}
	// Pack art has exactly the base's sets (checked by the pack loader:
	// the simulation reads this), so dv.od's answer stands.
	slot = l.art(slot)
	_, _, ok := l.od.Anim(layer, slot, set, 0)
	return ok
}

// IconLayerBase is: the panel icon names of faction f are dv.od layer f
// + 3 (BIAZ / BIPI / BISA\MI\...\MS0).
const IconLayerBase = 3

// Icon is a panel icon (the dv.od name table at layer faction + 3, entry slot):
// the dv.gd frame (mostly 45x45, some up to 50x50) at its content size, which
// the build, training, townspeople, needs, unit-info and diplomacy panels draw.
// ok is false for slots without an icon.
func (l *ObjectSprites) Icon(faction, slot int) (SpriteAt, bool) {
	if l == nil {
		return SpriteAt{}, false
	}
	if sp, ok := l.packIcon(faction, slot); ok {
		return sp, true
	}
	slot = l.art(slot)
	name, ok := l.od.Name(uint32(faction+IconLayerBase), uint32(slot))
	if !ok {
		return SpriteAt{}, false
	}
	s := l.bank.icon(name)
	if s == nil {
		return SpriteAt{}, false
	}
	return SpriteAt{W: s.w, H: s.h, Pix: s.pix, Name: s.name}, true
}

// SpriteNamed resolves a direct dv.gd path for the few info-panel cases where
// the original substitutes a fixed resource sprite instead of the object's own
// dv.od entry.
func (l *ObjectSprites) SpriteNamed(name string) (SpriteAt, bool) {
	if l == nil {
		return SpriteAt{}, false
	}
	s := l.bank.get(name)
	if s == nil {
		return SpriteAt{}, false
	}
	return SpriteAt{W: s.w, H: s.h, Pix: s.pix, Name: s.name, Frame: s.frame, Frames: s.frames}, true
}

// LoadProps builds the sprites for a mission map. Each .dvm placement is
// resolved through dv.od to a sprite name, then loaded from dv.gd. Both object
// placements (units/buildings) and type-2 decorations (trees, bushes, stones,
// animals) are included, so the map is populated the way the mission lays it out.
//
// This is the fallback for a save without usable entity records; prefer
// LoadSavePropsFog, which draws the save's current world instead.
func LoadProps(dataDir, dvmPath string) ([]SpriteAt, error) {
	if dvmPath == "" {
		return nil, nil
	}
	od, err := assets.LoadDVOD(firstExisting(dataDir+"/dv.OD", dataDir+"/dv.od"))
	if err != nil {
		return nil, err
	}
	gd, err := assets.LoadGD(dataDir + "/dv.gd")
	if err != nil {
		return nil, err
	}
	dvm, err := assets.LoadDVM(dvmPath)
	if err != nil {
		return nil, err
	}
	bank := newSpriteBank(gd)

	props := make([]SpriteAt, 0, len(dvm.Records))
	for _, p := range dvm.Records {
		name, ok := p.Sprite(od)
		if !ok {
			continue
		}
		s := bank.get(name)
		if strings.HasSuffix(name, `\BU0`) {
			// Mission setup finishes its buildings (→ event 7): set 1's
			// MS0.
			if f, ok := bank.buildingSprite(od, int(p.Subtype), int(p.ID), 1, 0); ok {
				s = f
			}
		}
		if s == nil {
			continue
		}
		sp := SpriteAt{TX: int(p.X), TY: int(p.Y), W: s.w, H: s.h, Pix: s.pix, Name: s.name}
		sp.HotX, sp.HotY, sp.HasHot = anchorIn(od, s, int(p.Subtype), int(p.ID), 0, 0)
		props = append(props, sp)
	}
	return props, nil
}

// LoadSavePropsFog builds the sprites for a save's OWN live entities, rather
// than the mission's initial placements. Every entity record stores a (layer,
// slot) pair into the same dv.od grid the .dvm uses, so the sprite lookup is
// shared. When fog is true, objects on never-seen cells are omitted and objects
// on explored but currently unseen cells are half-lit.
//
// The anchor is the record's stored cell: the cell itself for a 1x1 object and
// the footprint's bottom-right cell for a building, which is where the art's
// base rests.
func LoadSavePropsFog(dataDir string, save *assets.Savegame, fog bool) ([]SpriteAt, error) {
	if save == nil || len(save.LiveEntities()) == 0 {
		return nil, nil
	}
	l, err := NewObjectSprites(dataDir)
	if err != nil {
		return nil, err
	}
	l.SetRoles(save.RoleTable)
	return l.SaveProps(save, fog), nil
}

// SaveProps is LoadSavePropsFog on this lookup (its roles and pack art).
func (l *ObjectSprites) SaveProps(save *assets.Savegame, fog bool) []SpriteAt {
	if l == nil || save == nil {
		return nil
	}
	live := save.LiveEntities()
	props := make([]SpriteAt, 0, len(live))
	for _, e := range live {
		var sp SpriteAt
		ok := false
		switch e.Kind {
		case 1:
			sp, ok = l.BuildingSprite(e.Layer, e.Slot, buildingSet(e.Constructing), int(e.Frame), !e.Constructing)
		case 2:
			// Resource objects have no pack art (it would join the digest).
			r := e
			r.Slot = l.art(e.Slot)
			if s, found := l.bank.resourceSpriteAt(l.od, r); found {
				sp = SpriteAt{W: s.w, H: s.h, Pix: s.pix, Name: s.name, Frame: s.frame, Frames: s.frames}
				sp.HotX, sp.HotY, sp.HasHot = anchorIn(l.od, s, r.Layer, r.Slot, 0, 0)
				ok = true
			}
		}
		if !ok {
			// The original advances walk frames only as the display moves. A
			// save snapshot holds its saved frame until the sim drives a hop.
			sp, ok = l.Sprite(e.Layer, e.Slot, int(e.Direction), int(e.Frame))
		}
		if !ok {
			continue
		}
		sp.TX, sp.TY = e.X, e.Y
		sp.EntityID, sp.EntityKind, sp.HasEntity = e.ID, e.Kind, true
		if sp.HasHot {
			sp.HotX += e.OriginX
			sp.HotY += e.OriginY
		}
		props = append(props, sp)
	}
	return FogProps(save, props, fog)
}

// FogProps applies a save's fog to a sprite list: props on never-seen cells are
// dropped and props on explored-but-unseen cells are marked Dim. The anchor
// cell (TX, TY) decides; a building uses its bottom-right footprint cell.
func FogProps(save *assets.Savegame, props []SpriteAt, fog bool) []SpriteAt {
	if !fog || save == nil {
		return props
	}
	out := make([]SpriteAt, 0, len(props))
	for _, p := range props {
		c := save.At(p.TX, p.TY)
		visible := c.FogVisible()
		if !visible && !c.FogExplored() {
			continue
		}
		p.Dim = !visible
		out = append(out, p)
	}
	return out
}

// contentBounds returns the inclusive bounding box of non-transparent pixels,
// or maxx < 0 when the frame is empty.
func contentBounds(w, h int, pix []byte) (minx, miny, maxx, maxy int) {
	minx, miny, maxx, maxy = w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if pix[(y*w+x)*4+3] == 0 {
				continue
			}
			if x < minx {
				minx = x
			}
			if x > maxx {
				maxx = x
			}
			if y < miny {
				miny = y
			}
			if y > maxy {
				maxy = y
			}
		}
	}
	return
}

// cropRect copies an inclusive rectangle out of a frame.
func cropRect(w, h int, pix []byte, minx, miny, maxx, maxy int) []byte {
	cw, ch := maxx-minx+1, maxy-miny+1
	out := make([]byte, cw*ch*4)
	for y := 0; y < ch; y++ {
		src := ((y+miny)*w + minx) * 4
		copy(out[y*cw*4:(y+1)*cw*4], pix[src:src+cw*4])
	}
	return out
}

// cropToContent returns the tight bounding box of non-transparent pixels and the
// cropped RGBA pixels. A fully transparent sprite is returned unchanged.
func cropToContent(w, h int, pix []byte) (int, int, []byte) {
	_, _, cw, ch, out := cropToContentAt(w, h, pix)
	return cw, ch, out
}

func cropToContentAt(w, h int, pix []byte) (int, int, int, int, []byte) {
	minx, miny, maxx, maxy := contentBounds(w, h, pix)
	if maxx < 0 {
		return 0, 0, w, h, pix
	}
	return minx, miny, maxx - minx + 1, maxy - miny + 1, cropRect(w, h, pix, minx, miny, maxx, maxy)
}

// cropFramesAt crops every frame of an animation to the union of their content
// boxes, returning the crop origin alongside the cropped frames so switching
// frames does not jitter the sprite anchor.
func cropFramesAt(frames []assets.Frame, w, h int) (int, int, int, int, [][]byte) {
	minx, miny, maxx, maxy := w, h, -1, -1
	for _, fr := range frames {
		x0, y0, x1, y1 := contentBounds(w, h, fr.Pix)
		if x1 < 0 {
			continue
		}
		if x0 < minx {
			minx = x0
		}
		if y0 < miny {
			miny = y0
		}
		if x1 > maxx {
			maxx = x1
		}
		if y1 > maxy {
			maxy = y1
		}
	}
	out := make([][]byte, len(frames))
	if maxx < 0 {
		for i, fr := range frames {
			out[i] = fr.Pix
		}
		return 0, 0, w, h, out
	}
	for i, fr := range frames {
		out[i] = cropRect(w, h, fr.Pix, minx, miny, maxx, maxy)
	}
	return minx, miny, maxx - minx + 1, maxy - miny + 1, out
}

// firstExisting returns the first path that exists, for case-insensitive
// extension resolution, falling back to the first candidate.
func firstExisting(paths ...string) string {
	for _, p := range paths {
		if _, err := os.Stat(assets.ResolvePath(p)); err == nil {
			return p
		}
	}
	if len(paths) > 0 {
		return paths[0]
	}
	return ""
}
