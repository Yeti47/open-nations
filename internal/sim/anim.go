package sim

// Unit animation state: the display object's set +0xE0 / base +0x84
// (assets.Anim) and the one-shot work animation of display events 0x19 /
// 0x27.

// Animation sets of a dv.od kind-0 record.
const (
	AnimWalk    = 0 // MG
	AnimWorkAlt = 1 // used by 0x19 when the object has no set 2
	AnimWork    = 2 // WO
	AnimIdle    = 3 // ID
	AnimCarry   = 4 // CA
	// animRepeats is +0x11 of every 0x19 the gather posts: the set plays
	// 1 + 99 times unless 0x27 stops it first.
	animRepeats = 99
)

// wallMS is the Clock in whole milliseconds (the walk-frame check's
// GetTickCount).
func (w *World) wallMS() int64 {
	return int64(float64((float64(float64(w.tick)*TickSeconds)+w.periodAdj)*1000)+0.5) + int64(float64(w.acc*1000)+1e-9)
}

// Clock is the simulation time in seconds, the port's GetTickCount for
// animations (one tick is TickSeconds).
func (w *World) Clock() float64 {
	return float64(float64(w.tick)*TickSeconds) + w.periodAdj + w.acc // no FMA
}

// AnimStart is the Clock at which a unit's playing one-shot started
// (display +0xE8).
func (w *World) AnimStart(id uint16) float64 { return w.animStart[id] }

// setAnimState is display event 7, posted by the tasks only when the
// unit's state +0x40 changes: the set becomes s, and states 0 and 4 are
// also the base a one-shot returns to.
func (w *World) setAnimState(id uint16, s int32) {
	e := w.entity(id)
	if e == nil || e.Anim.Base == s {
		return
	}
	e.Anim.Group = s
	if s == AnimWalk || s == AnimCarry {
		e.Anim.Base = s
	}
}

// buildStages is the frame count +0x1E8 of a site's display layer (set 0,
// BU0): ten cumulative stages in every one of the 75 building records.
const buildStages = 10

// advanceStage is display event 6, posted by the work step the original
// with every HP step: the site's frame +0x1E4 advances by one, wrapping at
// the stage count.
func (w *World) advanceStage(id uint16) {
	if e := w.entity(id); e != nil {
		e.Frame = uint8((int(e.Frame) + 1) % buildStages)
	}
}

// Event 0x30's stage play: the site layer runs from frame 0 at rate 5 in
// mode 0x0A (once, hold, end callback).
const (
	stagePlayFPS  = 5
	stagePlayMode = 0x0A
)

// SetOnScreen installs the view's display +0xC8 query: true while the
// object is in the drawn list. Without it (headless replays) every
// object counts as off screen.
func (w *World) SetOnScreen(f func(id uint16) bool) { w.onScreen = f }

// showFinished is display event 0x30, posted by the founding on its Town
// hall. Off screen (+0xC8 == 0) the building turns to set 1 at once; on
// screen its site layer plays every stage once from frame 0 at rate 5,
// and the end callback sets +0xE0 = 1 (StageFrame).
func (w *World) showFinished(id uint16) {
	e := w.entity(id)
	if e == nil {
		return
	}
	if w.onScreen == nil || !w.onScreen(id) {
		e.Anim.Group = buildingFinishedSet
		return
	}
	if w.stagePlay == nil {
		w.stagePlay = map[uint16]float64{}
	}
	e.Frame = 0
	w.stagePlay[id] = w.Clock()
}

// StageFrame is the frame clock on a site layer playing event 0x30's stages:
// the stage to draw and whether the play still runs. Like the original's
// clock it is read by the draw: the read that passes the last frame fires
// the end callback (set 1), so a Town hall scrolled out of view finishes
// when it is next drawn.
func (w *World) StageFrame(id uint16) (int, bool) {
	start, ok := w.stagePlay[id]
	if !ok {
		return 0, false
	}
	ms := int((w.Clock() - start) * 1000)
	if ms*stagePlayFPS/1000 >= buildStages {
		delete(w.stagePlay, id)
		if e := w.entity(id); e != nil {
			e.Anim.Group, e.Frame = buildingFinishedSet, 0
		}
		return 0, false
	}
	f := LayerFrame(0, ms, buildStages, stagePlayFPS, stagePlayMode)
	if e := w.entity(id); e != nil {
		e.Frame = uint8(f)
	}
	return f, true
}

// playAnim is display event 0x19: play set from its first frame,
// animRepeats more times.
func (w *World) playAnim(id uint16, set int32) { w.playAnimN(id, set, animRepeats) }

// playAnimN is event 0x19 with +0x11 = repeats.
func (w *World) playAnimN(id uint16, set, repeats int32) {
	e := w.entity(id)
	if e == nil {
		return
	}
	e.Anim.Group, e.Anim.Playing, e.Anim.Repeats = set, true, repeats
	w.animStart[id] = w.Clock()
}

// stopAnim is display event 0x27: a playing one-shot ends and the base
// set returns.
func (w *World) stopAnim(id uint16) {
	e := w.entity(id)
	if e == nil || !e.Anim.Playing {
		return
	}
	if w.OnAnimStop != nil {
		w.OnAnimStop(*e, w.animStart[id])
	}
	e.Anim.Playing = false
	e.Anim.Group = e.Anim.Base
}

// carryState: 4 while the unit carries, else 0.
func carryState(load int32) int32 {
	if load != 0 {
		return AnimCarry
	}
	return AnimWalk
}

// workSet is the set gather stage 5 plays: 2 when the unit's object has a
// WO set, else 1 (the count of the dv.od table's set 2).
func (w *World) workSet(id uint16) int32 {
	e := w.entity(id)
	if e == nil || w.HasAnimSet == nil || w.HasAnimSet(e.Layer, e.Slot, AnimWork) {
		return AnimWork
	}
	return AnimWorkAlt
}
