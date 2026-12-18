package main

import (
	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/sim"
)

// orderMove sends every selected local unit to the target tile via the original's
// expanding square spiral fan-out so a group spreads out instead of stacking.
func (g *game) orderMove(tx, ty int) int {
	if g.sim == nil {
		return 0
	}
	return int(g.issue(sim.Command{Op: sim.CmdMove, IDs: g.selectionIDs(), Args: []int32{int32(tx), int32(ty)}}))
}

// selectionIDs is the selection in order (the order handlers stop at the
// first unit they may not command).
func (g *game) selectionIDs() []uint16 {
	ids := make([]uint16, 0, len(g.selection))
	for _, e := range g.selection {
		ids = append(ids, e.ID)
	}
	return ids
}

// initSim sizes each unit's walk cycle from its MG animation and loads the
// .odb step costs (+0xC4). The sim, not the renderer clock, drives the frame.
// syncSim copies the sim's positions, facing and frame back into the save,
// sprite list and selection.
func (g *game) initSim() {
	if g.sim == nil {
		return
	}
	propAt := make(map[uint16]int, len(g.props))
	for i := range g.props {
		p := &g.props[i]
		if p.HasEntity {
			propAt[p.EntityID] = i
		}
	}
	for _, id := range g.sim.Units() {
		if e, ok := g.save.EntityByID(id); ok && g.odb != nil {
			if obj, ok := g.odb.At(e.Layer, e.Slot); ok && obj.StepCost[0] > 0 {
				g.sim.SetStepCost(id, obj.StepCost)
			}
		}
		i, ok := propAt[id]
		if !ok {
			continue
		}
		p := &g.props[i]
		g.sim.SetFrameCount(id, len(p.Frames))
		p.Speed = 0
	}
}

func (g *game) syncSim() {
	if g.sim == nil || g.save == nil {
		return
	}
	g.syncLayers()
	propAt := make(map[uint16]int, len(g.props))
	for i := range g.props {
		if p := &g.props[i]; p.HasEntity {
			propAt[p.EntityID] = i
		}
	}
	for _, id := range g.sim.Units() {
		u := g.sim.Unit(id)
		if u == nil {
			continue
		}
		e, ok := g.save.EntityByID(id)
		if !ok {
			continue
		}
		if i, ok := propAt[id]; ok {
			if e.Kind == 0 {
				g.syncIdleUnit(e, u)
			}
			g.syncMover(&g.props[i], e, u)
		}
		for i := range g.selection {
			if g.selection[i].ID == id {
				g.selection[i] = e
				break
			}
		}
	}
	g.syncWild(propAt)
	g.syncBuildings(propAt)
}

// syncIdleUnit is the unit branch of the original on the last drawn list.
// [deviation] Use the presentation RNG and directional idle art rather
// than the shared CRT stream and the original cached display pointers.
func (g *game) syncIdleUnit(e assets.Entity, u *sim.Unit) {
	if g.renderer == nil || !g.renderer.Drawn(e.ID) {
		if st := g.ambience.state[e.ID]; st != nil && st.timer >= 0 {
			st.interval, st.timer = g.ambience.interval(), -1
		}
		return
	}
	st := g.ambience.of(e.ID, e.AmbientMS)
	busy := u.Moving || g.sim.StepZ(u.ID) != 0
	if dx, dy := g.sim.StepOffset(u.ID); dx != 0 || dy != 0 {
		busy = true
	}
	if e.Anim.Playing && g.objectSprites != nil {
		if sprite, fps, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, int(e.Anim.Group), int(u.Dir), 0); ok {
			busy = busy || g.sim.Clock()-g.sim.AnimStart(e.ID) < unitAnimPass(len(sprite.Frames), fps, g.sim.SpeedMS())*float64(e.Anim.Repeats+1)
		}
	}
	if !g.ambience.idleDue(st, g.lastUpdate.Sub(g.start).Seconds(), busy) {
		return
	}
	// In a network game the idle turn 0x2A is the host's view event: only
	// the host's drawn units turn, for everyone.
	if g.net != nil && !g.net.isHost() {
		return
	}
	if g.ambience.rng.Intn(2) == 0 && g.objectSprites != nil {
		for _, facing := range [...]int{3, 5} {
			if _, _, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, sim.AnimIdle, facing, 0); ok {
				g.issue(sim.Command{Op: sim.CmdIdleTurn, IDs: []uint16{e.ID}, Args: []int32{int32(facing), 1}})
				return
			}
		}
	}
	g.issue(sim.Command{Op: sim.CmdIdleTurn, IDs: []uint16{e.ID}, Args: []int32{int32(g.ambience.rng.Intn(8)), 0}})
}

// syncLayers sets every finished building's layer frames: the door
// from the sim's door clock, the work layers from its
// 0x2D/0x40/0x2E/0x2F clock, and the ambience, which runs for the
// buildings the renderer drew last frame.
func (g *game) syncLayers() {
	now := g.sim.Clock()
	if g.ambience == nil {
		g.ambience = newAmbience(1)
	}
	for i := range g.props {
		p := &g.props[i]
		if len(p.Layers) == 0 || !p.HasEntity {
			continue
		}
		id := p.EntityID
		var st *ambientState
		if g.renderer != nil && g.renderer.Drawn(id) {
			if e, ok := g.save.EntityByID(id); ok {
				st = g.ambience.of(id, e.AmbientMS)
				if g.ambience.step(st, now, e.BuildingState == assets.BuildingFinished, e.Anim.Playing, p.Layers) {
					if o, ok := g.odb.At(e.Layer, e.Slot); ok {
						g.entitySound(id, o.Variant) // The original
					}
				}
			}
		} else {
			st = g.ambience.state[id]
		}
		for k := range p.Layers {
			l := &p.Layers[k]
			n := len(l.Frames)
			switch l.Kind {
			case engine.LayerDoor:
				l.Frame = g.sim.DoorFrame(id, n, l.FPS)
			case engine.LayerWork:
				l.Frame = g.sim.WorkFrame(id, n, l.FPS, l.Mode)
			case engine.LayerAmbient:
				if st != nil {
					l.Frame = st.frame(k, *l, now)
				}
			}
		}
	}
}

// buildingLook is a building display's set +0xE0 and stage +0x1E4.
type buildingLook struct {
	set   int32
	frame uint8
}

func lookOf(e assets.Entity) buildingLook {
	set := int32(1)
	if e.BodyDecoded && e.Anim.Group == 0 {
		set = 0
	}
	return buildingLook{set, e.Frame}
}

// syncBuildings redraws a building whose display set or stage the sim
// changed (event 6 advances a site's BU0 stage, events 7/0x30 switch to
// the finished set 1 with its door "Building display sets"). Buildings
// keep their loaded sprite until then.
func (g *game) syncBuildings(propAt map[uint16]int) {
	if g.buildLook == nil {
		g.buildLook = map[uint16]buildingLook{}
	}
	for id, i := range propAt {
		p := &g.props[i]
		if p.EntityKind != 1 {
			continue
		}
		// Event 0x30's stage play advances (and ends) when drawn, as
		// the original is read by the draw.
		if g.renderer != nil && g.renderer.Drawn(id) {
			g.sim.StageFrame(id)
		}
		e, ok := g.save.EntityByID(id)
		if !ok {
			continue
		}
		look := lookOf(e)
		last, seen := g.buildLook[id]
		g.buildLook[id] = look
		if seen && last != look {
			g.applyBuildingSprite(p, e, look)
		}
	}
}

// applyBuildingSprite draws the building's set and stage.
func (g *game) applyBuildingSprite(p *engine.SpriteAt, e assets.Entity, look buildingLook) {
	s, ok := g.objectSprites.BuildingSprite(e.Layer, e.Slot, int(look.set), int(look.frame), true)
	if !ok {
		return
	}
	p.W, p.H, p.Pix, p.Name = s.W, s.H, s.Pix, s.Name
	p.Frames, p.Frame, p.Speed, p.Layers = s.Frames, 0, 0, s.Layers
	p.HotX, p.HotY, p.HasHot = s.HotX+e.OriginX, s.HotY+e.OriginY, s.HasHot
}

// syncMover moves a unit's or animal's prop to the sim's cell and hop
// offset with the sprite of its animation set and facing.
func (g *game) syncMover(p *engine.SpriteAt, e assets.Entity, u *sim.Unit) {
	p.TX, p.TY = u.X, u.Y
	p.FracX, p.FracY = g.sim.StepOffset(u.ID)
	p.FracZ = g.sim.StepZ(u.ID)
	p.Speed = 0
	s, frame, ok := g.unitSprite(e, u)
	if !ok {
		p.Frame = u.Frame
		if nameDirection(p.Name) != u.Dir {
			if s, ok := g.objectSprites.Sprite(e.Layer, e.Slot, int(u.Dir), 0); ok {
				p.W, p.H, p.Pix, p.Name = s.W, s.H, s.Pix, s.Name
				p.Frames = s.Frames
			}
		}
		return
	}
	setSprite(p, s, e)
	p.Frame = frame
}

func setSprite(p *engine.SpriteAt, s engine.SpriteAt, e assets.Entity) {
	if p.Name != s.Name {
		p.W, p.H, p.Pix, p.Name = s.W, s.H, s.Pix, s.Name
		p.Frames = s.Frames
		p.HotX, p.HotY, p.HasHot = s.HotX+e.OriginX, s.HotY+e.OriginY, s.HasHot
	}
}

type wildState struct {
	anim  assets.Anim
	frame uint8
}

// syncWild redraws a resource object whose display set, playing one-shot
// (felling WO0), or yield/growth frame (0x26) changed.
func (g *game) syncWild(propAt map[uint16]int) {
	if g.wildLook == nil {
		g.wildLook = map[uint16]wildState{}
	}
	for id, i := range propAt {
		p := &g.props[i]
		if p.EntityKind != 2 || g.sim.Unit(id) != nil {
			continue
		}
		e, ok := g.save.EntityByID(id)
		if !ok {
			continue
		}
		cur := wildState{anim: e.Anim, frame: e.Frame}
		last, seen := g.wildLook[id]
		g.wildLook[id] = cur
		if !seen || (last == cur && !e.Anim.Playing && e.Anim.Group != saplingSet && e.Anim.Base != saplingSet) {
			continue
		}
		g.applyWildSprite(p, e)
	}
}

// saplingSet is the display set of a growing tree.
const saplingSet = 1

func (g *game) applyWildSprite(p *engine.SpriteAt, e assets.Entity) {
	if g.objectSprites == nil {
		return
	}
	set := int(e.Anim.Group)
	frame := int(e.Frame)
	if e.Anim.Playing {
		if s, fps, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(e.Direction), 0); ok && len(s.Frames) > 0 {
			if fps <= 0 {
				fps = 7
			}
			pass := float64(len(s.Frames)) * 0.95 / float64(fps)
			start := g.sim.AnimStart(e.ID)
			t := g.sim.Clock() - start
			if k := int(t / pass); k <= int(e.Anim.Repeats) {
				f := int(float64(len(s.Frames)-1) * (t - float64(k)*pass) / pass)
				g.animSound(e, len(s.Frames), k, f, start)
				if s, _, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(e.Direction), f); ok {
					setSprite(p, s, e)
					p.Frame, p.Speed = s.Frame, 0
					return
				}
			} else {
				g.animSound(e, len(s.Frames), int(e.Anim.Repeats), len(s.Frames)-1, start)
				if g.baseLoop(p, e, start+pass*float64(e.Anim.Repeats+1)) {
					return
				}
			}
		}
		set = int(e.Anim.Base)
	}
	if set == saplingSet && frame == 0 && e.Resource.U58 > 0 {
		frame = int(e.Resource.U58)
	}
	if s, _, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(e.Direction), frame); ok {
		setSprite(p, s, e)
		p.Frame, p.Speed = s.Frame, 0
	}
}

// baseLoop is the end of the original's one-shot: the display returns to
// its base set +0x84 and, when that set's layer record has a rate (+0x18
// != -1; only the maggot piles FLEISCH1..4\MS0), its layer 0 loops from
// frame 0 at that rate (mode 0) from the moment the one-shot ended.
func (g *game) baseLoop(p *engine.SpriteAt, e assets.Entity, ended float64) bool {
	set := int(e.Anim.Base)
	s, fps, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(e.Direction), 0)
	if !ok || fps <= 0 || len(s.Frames) < 2 {
		return false
	}
	ms := int((g.sim.Clock() - ended) * 1000)
	f := sim.LayerFrame(0, ms, len(s.Frames), fps, 0)
	if s, _, ok = g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(e.Direction), f); !ok {
		return false
	}
	setSprite(p, s, e)
	p.Frame, p.Speed = s.Frame, 0
	return true
}

// unitSprite picks the unit's animation set (display +0xE0, assets.Anim) and
// frame. A playing one-shot (event 0x19) advances by time: one pass of n frames
// lasts n··10/fps ms (95 at 100 %, fps -1 = 7), frame (n-1)·t/T, repeated Repeats
// more times, then the base set returns. Other sets use the sim's walk frame.
func (g *game) unitSprite(e assets.Entity, u *sim.Unit) (engine.SpriteAt, int, bool) {
	if g.objectSprites == nil {
		return engine.SpriteAt{}, 0, false
	}
	set := int(e.Anim.Group)
	if e.Anim.Playing {
		s, fps, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(u.Dir), 0)
		if ok && len(s.Frames) > 0 {
			n := len(s.Frames)
			pass := unitAnimPass(n, fps, g.sim.SpeedMS())
			start := g.sim.AnimStart(e.ID)
			t := g.sim.Clock() - start
			if k := int(t / pass); k <= int(e.Anim.Repeats) {
				f := int(float64(n) * (t - float64(k)*pass) / pass)
				if f >= n {
					f = n - 1
				}
				g.animSound(e, n, k, f, start)
				s, _, ok = g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(u.Dir), f)
				return s, f, ok
			}
			g.animSound(e, n, int(e.Anim.Repeats), n-1, start)
		}
		set = int(e.Anim.Base)
	}
	s, _, ok := g.objectSprites.AnimSprite(e.Layer, e.Slot, set, int(u.Dir), u.Frame)
	if !ok && set != sim.AnimWalk {
		s, _, ok = g.objectSprites.AnimSprite(e.Layer, e.Slot, sim.AnimWalk, int(u.Dir), u.Frame)
	}
	return s, s.Frame, ok
}

// unitAnimPass is a pass's length in seconds: frames·periodMS·10/fps ms,
// where periodMS is the scheduler period (95 at 100 %).
func unitAnimPass(frames, fps, periodMS int) float64 {
	if fps <= 0 {
		fps = 7
	}
	return float64(frames*periodMS*10/fps) / 1000
}

// nameDirection returns the trailing MG direction digit, or 255 for a
// non-directional sprite.
func nameDirection(name string) uint8 {
	if len(name) < 3 || name[len(name)-3] != 'M' || name[len(name)-2] != 'G' {
		return 255
	}
	c := name[len(name)-1]
	if c < '0' || c > '7' {
		return 255
	}
	return c - '0'
}

// entityPlaced adds the prop of a unit created during play once it leaves
// its building, or of a respawned animal or sapling (sim.World.OnEntityPlaced): the same sprite LoadSavePropsFog
// would pick for its record, then the usual sim sync.
func (g *game) entityPlaced(id uint16) {
	e, ok := g.save.EntityByID(id)
	if !ok || g.objectSprites == nil {
		return
	}
	s, ok := g.objectSprites.Sprite(e.Layer, e.Slot, int(e.Direction), int(e.Frame))
	if !ok {
		return
	}
	s.TX, s.TY = e.X, e.Y
	s.EntityID, s.EntityKind, s.HasEntity = e.ID, e.Kind, true
	if e.Kind == 1 {
		// A new site (set 0, stage 0) or debris pile.
		look := lookOf(e)
		g.applyBuildingSprite(&s, e, look)
		if g.buildLook != nil {
			g.buildLook[e.ID] = look
		}
	}
	if e.Kind == 2 {
		// A respawned animal or sapling shows its set.
		g.applyWildSprite(&s, e)
		if g.wildLook != nil {
			g.wildLook[e.ID] = wildState{anim: e.Anim, frame: e.Frame}
		}
	}
	g.props = append(g.props, s)
	if g.odb != nil {
		if obj, ok := g.odb.At(e.Layer, e.Slot); ok && obj.StepCost[0] > 0 {
			g.sim.SetStepCost(id, obj.StepCost)
		}
	}
	g.sim.SetFrameCount(id, len(s.Frames))
}

// entityHidden drops the prop of a unit that went inside a building
// (sim.World.OnEntityHidden).
func (g *game) entityHidden(id uint16) {
	delete(g.soundPlayed, id)
	if g.ambience != nil {
		delete(g.ambience.state, id)
	}
	g.removeFromGroups(id)
	for i := range g.props {
		if g.props[i].HasEntity && g.props[i].EntityID == id {
			g.props = append(g.props[:i:i], g.props[i+1:]...)
			return
		}
	}
}

// projectileLayer is dv.od layer 7 (BULLET\VE\...\MS0).
const projectileLayer = 7

type projectileImpact struct {
	cell     sim.Point
	height   int
	sprite   engine.SpriteAt
	start    float64
	duration float64
	finished bool
}

// projectileOverlays draws flights and handles their removal independently
// of damage.
func (g *game) projectileOverlays() []engine.SpriteAt {
	if g.sim == nil || g.save == nil || g.objectSprites == nil {
		return nil
	}
	ps, arrivals := g.sim.Projectiles()
	now := g.sim.Clock()
	for _, p := range arrivals {
		delete(g.flights, p.ID)
		g.startImpact(p, now)
	}
	n := g.save.N
	var out []engine.SpriteAt
	for _, p := range ps {
		if g.fog && g.viewFog(p.From.X, p.From.Y)>>8 == 0 && g.viewFog(p.To.X, p.To.Y)>>8 == 0 {
			continue
		}
		dur := p.End - p.Start
		if dur <= 0 {
			continue
		}
		frac := (now - p.Start) / dur
		if frac < 0 {
			frac = 0
		} else if frac > 1 {
			frac = 1
		}
		s, _, ok := g.objectSprites.AnimSprite(projectileLayer, int(p.Slot), 0, int(p.Dir), 0)
		if !ok {
			continue
		}
		frame := 0
		if nf := len(s.Frames); nf > 1 {
			frame = int(frac*float64(nf)) % nf
		}
		dx := ((p.To.X-p.From.X)%n + n) % n
		if dx > n/2 {
			dx -= n
		}
		dy := ((p.To.Y-p.From.Y)%n + n) % n
		if dy > n/2 {
			dy -= n
		}
		s.TX, s.TY = p.From.X, p.From.Y
		s.FracX = float64(dx) * frac
		s.FracY = float64(dy) * frac
		s.FracZ = float64(p.ToZ-p.FromZ) * frac
		s.Frame = frame
		s.Speed = 0
		if g.audio != nil && !g.flights[p.ID] {
			if g.flights == nil {
				g.flights = make(map[uint64]bool)
			}
			if o, ok := g.odb.At(projectileLayer, int(p.Slot)); ok && o.SoundSet == 1 {
				if g.mapSound(o.Variant, float64(s.TX)+s.FracX, float64(s.TY)+s.FracY, float64(p.FromZ)+s.FracZ) {
					g.flights[p.ID] = true
				}
			}
		}
		out = append(out, s)
	}
	kept := g.impacts[:0]
	for _, effect := range g.impacts {
		if effect.finished {
			continue
		}
		progress := min((now-effect.start)/effect.duration, 1)
		s := effect.sprite
		s.TX, s.TY = effect.cell.X, effect.cell.Y
		cell := g.save.At(s.TX, s.TY)
		s.FracZ = float64(effect.height - int(cell.Height))
		s.Frame = int(float64(len(s.Frames)-1) * progress)
		if !g.fog || g.viewFog(s.TX, s.TY)>>8 != 0 {
			out = append(out, s)
		}
		effect.finished = progress >= 1 || len(s.Frames) == 1
		kept = append(kept, effect)
	}
	g.impacts = kept
	return out
}

// startImpact consumes the layer-7 .odb +0x148 effect reference. Duration
// and the final frame follow the original one-shot.
func (g *game) startImpact(p sim.Projectile, now float64) {
	// [deviation] Use the landing cell's fog as the visibility gate rather
	// than the original's last-drawn flag on the in-flight sprite.
	if g.fog && g.viewFog(p.To.X, p.To.Y)>>8 == 0 {
		return
	}
	o, ok := g.odb.At(projectileLayer, int(p.Slot))
	if !ok || o.ImpactSlot < 0 {
		return
	}
	g.startEffect(int(o.ImpactSlot), p.To, now)
}

// deathEffect is event 0x1E's death effect: only for a unit drawn last
// frame (+0xC8), at its cell, with the effect's .odb +0x08 sound.
func (g *game) deathEffect(id uint16, slot int) {
	if g.save == nil || g.objectSprites == nil || g.renderer == nil || !g.renderer.Drawn(id) {
		return
	}
	if e, ok := g.save.EntityByID(id); ok {
		g.startEffect(slot, sim.Point{X: e.X, Y: e.Y}, g.sim.Clock())
	}
}

// startEffect makes a layer-7 effect display (mode 2: play once, then
// remove) at cell and plays its .odb +0x08 sound. Its duration is frames
// x speed x 10 / fps (-1 = 7), as the original sets +0xE4.
func (g *game) startEffect(slot int, at sim.Point, now float64) {
	cell := g.save.At(at.X, at.Y)
	s, fps, ok := g.objectSprites.AnimSprite(projectileLayer, slot, 0, 0, 0)
	if !ok || len(s.Frames) == 0 {
		return
	}
	if effect, ok := g.odb.At(projectileLayer, slot); ok {
		g.mapSound(effect.Variant, float64(at.X), float64(at.Y), float64(cell.Height))
	}
	if fps <= 0 {
		fps = 7
	}
	ms := max(len(s.Frames)*g.sim.SpeedMS()*10/fps, 1)
	g.impacts = append(g.impacts, projectileImpact{
		cell: at, height: int(cell.Height), sprite: s, start: now, duration: float64(ms) / 1000,
	})
}
