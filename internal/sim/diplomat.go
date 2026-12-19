package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The Diplomat's mission 0x38 and the relations it changes: the
// original creates it, the original builds it, destructor the
// original; event 0x5B sets a relation.

const (
	TaskDiplomat = 0x38
	slotEmbassy  = 0x2A
	// relationAlliance is the state kind 2 accepts without consent and
	// the original reads for Priests.
	relationAlliance = 3
)

// Mission stages (+0x2C).
const (
	diplomatOut     = 0
	diplomatArrived = 1
	diplomatHome    = 2
)

// diplomatTask is the 0x38 task: +0x1C unit, +0x24 kind, +0x28 target
// player, +0x2C stage, +0x30 Embassy, +0x14 child.
type diplomatTask struct {
	w       *World
	task    *Task
	unit    uint16
	kind    int32
	player  int32
	stage   int32
	embassy uint16
	sub     child
}

// SendDiplomat: the finished Embassy's resident leaves on a mission to
// player. It reports whether a mission was given.
func (w *World) SendDiplomat(embassy uint16, player, kind int32) bool {
	b := w.entity(embassy)
	if b == nil || b.BuildingState != assets.BuildingFinished || b.Resident == -1 {
		return false
	}
	unit := uint16(b.Resident)
	if w.entity(unit) == nil {
		return false
	}
	// a mission already running (top task or parked under a leave) is
	// turned home first; the task is killed below either way.
	old := w.diplomats[unit]
	if old != nil && old.sub != nil {
		old.sub = w.newApproach(unit, old.embassy)
	}
	d := w.newDiplomat(unit, embassy, player, kind)
	t := &Task{ID: w.nextTaskID(), Type: TaskDiplomat}
	d.bind(t)
	w.retire(unit) // +0x30 +0x18 = 1, +0x30 = 0
	w.diplomats[unit] = d
	w.queueAssignedDelay(unit, t, 1) // The original
	return true
}

// Mission is the running mission of the Embassy's resident, as event 0x25
// (+0x18/+0x19) reads it: target player +0x28 and kind +0x24 of a 0x38
// that is the resident's +0x30 or parked under it.
func (w *World) Mission(embassy uint16) (player, kind int32, ok bool) {
	b := w.entity(embassy)
	if b == nil || b.Resident == -1 {
		return 0, 0, false
	}
	d := w.diplomats[uint16(b.Resident)]
	if d == nil {
		return 0, 0, false
	}
	return d.player, d.kind, true
}

// RecallDiplomat is event 0x60 on the first selected building: the
// resident's mission is turned home, its +0x30 killed and replaced by an
// approach to the Embassy, queued with delay 1 without the original
// (+0x78 is kept). The killed mission still has a child when it is
// deleted, so its destructor clears the Embassy's resident and
// deactivates it. It reports whether a mission was recalled.
func (w *World) RecallDiplomat(embassy uint16) bool {
	b := w.entity(embassy)
	if b == nil || b.Resident == -1 {
		return false
	}
	unit := uint16(b.Resident)
	d := w.diplomats[unit]
	if d == nil {
		return false
	}
	if d.sub != nil {
		d.sub = w.newApproach(unit, d.embassy)
	}
	w.retire(unit)
	t := w.newApproachTask(unit, d.embassy)
	if ui, ok := w.entityIndex(unit); ok {
		u := &w.save.Entities[ui].Unit
		u.Task = t.ID
		switch {
		case w.leaving[unit] != nil:
			// [deviation] The original kills the leave (+0x30); the port
			// keeps it walking out and parks the approach under it.
			t.Override = assignDelay
			w.freeze(t)
			w.leaving[unit].parked = t
		case u.Target != -1: // +0x6C: +0x04 = 5, send-out with flag 0
			t.Override = assignDelay
			w.sendOut(unit, uint16(u.Target))
		}
	}
	w.sched.Schedule(t, 1)
	return true
}

// ToggleConsent is event 0x5A with +0x0D == 0: the player's +0x261 +
// faction (peace, kind 3) or +0x264 + faction (armistice, kind 2) flips.
func (w *World) ToggleConsent(player, faction int32, peace bool) {
	p, ok := w.save.PlayerByID(int(player))
	if !ok || faction < 0 || int(faction) >= len(p.Diplomacy) {
		return
	}
	k := 1
	if peace {
		k = 0
	}
	if p.Diplomacy[faction][k] == 0 {
		p.Diplomacy[faction][k] = 1
	} else {
		p.Diplomacy[faction][k] = 0
	}
}

// newDiplomat: the child approaches the target player's nearest
// finished Embassy (the first of each city's slot-0x2A list).
func (w *World) newDiplomat(unit, embassy uint16, player, kind int32) *diplomatTask {
	d := &diplomatTask{w: w, unit: unit, kind: kind, player: player, embassy: embassy}
	u := w.entity(unit)
	p, ok := w.save.PlayerByID(int(player))
	if u == nil || !ok {
		return d
	}
	at := w.cellOf(u)
	best, bestD := int32(-1), 0x7FFFFFF
	for i := range p.Cities {
		list := w.roleList(p.Cities[i], slotEmbassy)
		if len(list) == 0 {
			continue
		}
		e := w.entity(uint16(list[0]))
		if e == nil || e.BuildingState != assets.BuildingFinished {
			continue
		}
		if dist := mapDistance(w.n(), e.X, e.Y, at.X, at.Y); dist < bestD {
			best, bestD = int32(e.ID), dist
		}
	}
	if best != -1 {
		d.sub = w.newApproach(unit, uint16(best))
	}
	return d
}

func (d *diplomatTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(int32(d.unit))
		r.i32(noParent)
		r.i32(d.kind)
		r.i32(d.player)
		r.i32(d.stage)
		r.i32(int32(d.embassy))
		rec.Payload = r
		rec.Child = d.w.childRecords(d.sub, d.unit)
	}
	d.task = t
	t.Run = d.run
	t.Free = d.free
}

// run steps the Diplomat's mission (0x38).
func (d *diplomatTask) run() int {
	w := d.w
	if d.stage == diplomatArrived {
		d.conclude()
		d.stage = diplomatHome
	}
	if d.sub == nil {
		return 0
	}
	if r := d.sub.run(); r != 0 {
		return r
	}
	if d.stage == diplomatOut {
		d.stage = diplomatHome
		if d.sub.ok() {
			d.stage = diplomatArrived
		}
		d.sub = w.newApproach(d.unit, d.embassy)
		return 1
	}
	d.sub = nil
	return 0
}

// conclude is stage 1: kind 1 is always accepted, kind 2 with the target's
// +0x264 consent or an alliance, kind 3 with its +0x261 consent; an
// accepted kind posts event 0x5B. Both players get a message at the
// Diplomat's cell, the sender base + target id, the target base' + sender
// id (diplomatMessages); a rejection's base' (0x52, 0x55) lies past
// Mentor.tdb and shows an empty line.
func (d *diplomatTask) conclude() {
	w := d.w
	u := w.entity(d.unit)
	if u == nil {
		return
	}
	target, ok := w.save.PlayerByID(int(d.player))
	if !ok {
		return
	}
	me := u.Owner // the original's this: the Diplomat's player, +0x10 its index
	uo, _ := w.object(u.Layer, u.Slot)
	faction := int32(uo.Layer) // .odb +0xA0
	accepted := false
	switch d.kind {
	case 1:
		accepted = true
	case 2:
		accepted = consent(target, me, 1) || w.save.Relations.Relation(faction, d.player) == relationAlliance
	case 3:
		accepted = consent(target, me, 0)
	}
	if sender, ok := w.save.PlayerByID(int(me)); ok {
		if a, b, ok := diplomatMessages(d.kind, accepted); ok {
			w.message(sender, a+int(target.ID), 0, u.X, u.Y)
			w.message(target, b+int(sender.ID), 0, u.X, u.Y)
		}
	}
	if accepted {
		w.setRelation(faction, d.player, d.kind)
	}
}

// diplomatMessages are the original's message bases for the sender and
// the target: war 0x38/0x41; armistice 0x35/0x3E, rejected 0x32/0x52;
// peace 0x2F/0x3B, rejected 0x2C/0x55.
func diplomatMessages(kind int32, accepted bool) (sender, target int, ok bool) {
	switch {
	case kind == 1:
		return 0x38, 0x41, true
	case kind == 2 && accepted:
		return 0x35, 0x3E, true
	case kind == 2:
		return 0x32, 0x52, true
	case kind == 3 && accepted:
		return 0x2F, 0x3B, true
	case kind == 3:
		return 0x2C, 0x55, true
	}
	return 0, 0, false
}

// consent reads player +0x261 + p (k = 0) or +0x264 + p (k = 1).
func consent(p *assets.PlayerState, other int32, k int) bool {
	if other < 0 || int(other) >= len(p.Diplomacy) {
		return false
	}
	return p.Diplomacy[other][k] != 0
}

// setRelation is event 0x5B: every node of the pair (a, b) takes the
// new state; no node is added.
// [deviation] the original's display events 0x5C to the players'
// Embassies are not posted.
func (w *World) setRelation(a, b, state int32) {
	old := w.save.Relations.Relation(a, b)
	for i := range w.save.Relations.Pairs {
		p := &w.save.Relations.Pairs[i]
		if p.A == a && p.B == b || p.A == b && p.B == a {
			p.State = state
		}
	}
	w.updateRelationFog(a, b, old, w.save.Relations.Relation(a, b))
}

// free: a dead Diplomat or a mission deleted with a child running leaves
// the Embassy without its resident and deactivated.
func (d *diplomatTask) free() {
	w := d.w
	u := w.entity(d.unit)
	if u == nil || !u.Active || d.sub != nil {
		if b := w.entity(d.embassy); b != nil {
			w.clearResident(b)
			w.deactivate(b)
		}
	}
	if w.diplomats[d.unit] == d {
		delete(w.diplomats, d.unit)
		if u != nil && u.Unit.Task == d.task.ID {
			u.Unit.Task = -1
		}
	}
}

// restoreDiplomat rebuilds a saved 0x38 (unit, parent, kind +0x24,
// player +0x28, stage +0x2C, Embassy +0x30; the child). Finished ones
// are the original's dead leftovers and stay inert in the ring.
func (w *World) restoreDiplomat(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if st.Dead || r == nil || len(r.Payload) < 24 || w.entity(uint16(i32(r, 0))) == nil {
		return t
	}
	unit := uint16(i32(r, 0))
	d := &diplomatTask{w: w, unit: unit, kind: i32(r, 2), player: i32(r, 3),
		stage: i32(r, 4), embassy: uint16(i32(r, 5))}
	d.sub = w.restoreChild(r.Child, unit)
	d.bind(t)
	w.diplomats[unit] = d
	return t
}
