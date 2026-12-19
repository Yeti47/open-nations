package main

import (
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
)

type effectCue struct {
	start float64
	set   int32
	pass  int
}

// animSound follows the original's sound-frame trigger, including repeated
// work sets. A skipped frame is caught on the next draw update.
func (g *game) animSound(e assets.Entity, frames, pass, frame int, start float64) {
	if g.audio == nil {
		return
	}
	o, ok := g.odb.At(e.Layer, e.Slot)
	if !ok || o.Variant == 0 || o.SoundSet != e.Anim.Group {
		return
	}
	trigger := o.SoundFrame
	if trigger < 0 || trigger >= frames {
		trigger = frames - 1
	}
	if frame < trigger {
		if pass == 0 {
			return
		}
		pass-- // the previous pass ended between updates
	}
	cue := effectCue{start: start, set: e.Anim.Group, pass: pass}
	if last, seen := g.soundPlayed[e.ID]; seen && last.start == start && last.set == cue.set && last.pass >= pass {
		return
	}
	if g.soundPlayed == nil {
		g.soundPlayed = make(map[uint16]effectCue)
	}
	g.soundPlayed[e.ID] = cue
	g.entitySound(e.ID, o.Variant)
}

// stopAnimSound is the last chance the original gives an interrupted
// one-shot to play its cue. A hop/stop has not yet reset the display set.
func (g *game) stopAnimSound(e assets.Entity, start float64) {
	if g.audio == nil || g.objectSprites == nil {
		return
	}
	s, fps, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, int(e.Anim.Group), int(e.Direction), 0)
	if !ok || len(s.Frames) == 0 {
		return
	}
	if fps <= 0 {
		fps = 7
	}
	pass := float64(len(s.Frames)) * 0.95 / float64(fps)
	k := min(int((g.sim.Clock()-start)/pass), int(e.Anim.Repeats))
	g.animSound(e, len(s.Frames), k, len(s.Frames)-1, start)
}

func (g *game) entitySound(id uint16, sound int) {
	if g.audio != nil && g.renderer != nil && g.renderer.Drawn(id) {
		if e, ok := g.save.EntityByID(id); ok {
			g.mapSound(sound, float64(e.X), float64(e.Y), float64(e.Z))
		}
	}
}

func (g *game) mapSound(sound int, x, y, height float64) bool {
	if g.audio == nil || sound <= 0 || g.save == nil || g.save.N <= 0 || g.zoom <= 0 {
		return false
	}
	cx, cy := gfx.WorldToTile(g.camX, g.camY)
	n := float64(g.save.N)
	dx, dy := math.Remainder(x-cx, n), math.Remainder(y-cy, n)
	screenX := (dy - dx) * gfx.TileStepX * g.zoom
	screenY := ((dx+dy+1)*gfx.TileStepY - (height - gfx.FlatHeight)) * g.zoom
	u := math.Abs(screenX) / (float64(g.layout.MapWidth()) / 2)
	v := math.Abs(screenY) / (float64(g.layout.Height()) / 2)
	distance := math.Hypot(u, v)
	if u > 1.1 || v > 1.1 {
		return false
	}
	// [deviation] Approximate the original's DirectSound 3D mix with
	// viewport-distance attenuation on the portable stereo backend.
	g.audio.effectAt(sound, 1/(1+distance))
	return true
}

// buildingShot plays an armed building's shot (content packs, building
// weapons): the sound of a unit that carries the same weapon, at the
// building.
//
// [enhancement] content_packs: building weapons.
func (g *game) buildingShot(building uint16, weapon int32) {
	if g.audio == nil {
		return
	}
	e, ok := g.save.EntityByID(building)
	if !ok {
		return
	}
	if s := g.weaponSound(e.Layer, weapon); s > 0 {
		g.entitySound(building, s)
	}
}

// weaponSound is the sound of the first unit object whose weapon is
// weapon (the faction's own first), else of one whose weapon has the same
// role; 0 for none.
func (g *game) weaponSound(layer int, weapon int32) int {
	if g.odb == nil {
		return 0
	}
	if g.weaponSounds == nil {
		g.weaponSounds = map[[2]int32]int{}
	}
	key := [2]int32{int32(layer), weapon}
	if s, ok := g.weaponSounds[key]; ok {
		return s
	}
	role := weapon
	if g.weapons != nil {
		if w := g.weapons.Weapon(weapon); w != nil {
			role = w.BehavesAs()
		}
	}
	objs := g.odb.Objects()
	pick := func(match func(int32) bool) int {
		for _, own := range []bool{true, false} {
			for _, o := range objs {
				if o.Kind == 0 && o.Variant > 0 && (o.Layer == layer) == own && match(o.Weapon) {
					return o.Variant
				}
			}
		}
		return 0
	}
	s := pick(func(w int32) bool { return w == weapon })
	if s == 0 {
		s = pick(func(w int32) bool { return w == role })
	}
	g.weaponSounds[key] = s
	return s
}
