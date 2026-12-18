package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Go-to a building: the type-0x3C task.

// TaskGoto is the go-to task type.
const TaskGoto = 0x3C

// gotoTask is the 0x24-byte go-to task: only an approach child.
type gotoTask struct {
	w        *World
	task     *Task
	unit     uint16
	building uint16
	sub      child
	// done is the child's +0x04 = 1: the approach finished and is kept.
	done    bool
	success bool // +0x19
}

// StartGoto starts a go-to as the dispatcher does: the task goes
// straight into unit +0x30 and is queued with delay 1.
func (w *World) StartGoto(unit, building uint16) bool {
	u := w.entity(unit)
	if u == nil || w.entity(building) == nil {
		return false
	}
	g := &gotoTask{w: w, unit: unit, building: building}
	g.sub = w.newApproach(unit, building)
	t := &Task{ID: w.nextTaskID(), Type: TaskGoto}
	g.bind(t)
	w.gotos[unit] = g
	u.Unit.Task = t.ID
	w.sched.Schedule(t, 1)
	return true
}

// assignGoto creates a go-to and assigns it, the dispatcher's trainee path: the unit's
// running task is retired and the go-to is queued with delay 5 (parked
// while the unit leaves a building).
func (w *World) assignGoto(unit, building uint16) bool {
	if w.entity(unit) == nil || w.entity(building) == nil {
		return false
	}
	w.retire(unit)
	g := &gotoTask{w: w, unit: unit, building: building}
	g.sub = w.newApproach(unit, building)
	t := &Task{ID: w.nextTaskID(), Type: TaskGoto}
	g.bind(t)
	w.gotos[unit] = g
	w.queueAssigned(unit, t)
	return true
}

func (g *gotoTask) bind(t *Task) {
	g.task = t
	t.Run = g.run
	t.Free = g.free
	t.Save = g.save
}

// save is the go-to's save slot: unit, parent, then the approach child,
// written with +0x04 = 1 once it has finished (the go-to keeps it).
func (g *gotoTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(g.unit))
	r.i32(noParent)
	rec.Payload = r
	rec.Success = g.success
	rec.Child = g.w.childRecords(g.sub, g.unit)
	if g.done && rec.Child != nil {
		rec.Child.Override = 1
	}
}

// run: run the approach while its +0x04 < 1; when it ends, copy its
// success and keep it with +0x04 = 1.
func (g *gotoTask) run() int {
	if g.done || g.sub == nil {
		return 0
	}
	d := g.sub.run()
	if d == 0 {
		g.success = g.sub.ok()
		g.done = true
	}
	return d
}

// free is the destructor the original: a failed go-to re-posts its request
// (the building's city, the unit's slot, the building).
func (g *gotoTask) free() {
	w := g.w
	if w.gotos[g.unit] == g {
		delete(w.gotos, g.unit)
		if u := w.entity(g.unit); u != nil && u.Unit.Task == g.task.ID {
			u.Unit.Task = -1
		}
	}
	if g.success {
		return
	}
	if b, u := w.entity(g.building), w.entity(g.unit); b != nil && u != nil {
		w.postRequest(b, int32(u.Slot))
	}
}

// restoreGoto rebuilds a saved go-to (unit, parent; the approach child).
// A child saved with +0x04 >= 1 has finished; its success byte is the
// go-to's +0x19 (saved in the go-to's own header).
func (w *World) restoreGoto(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 8 {
		return nil
	}
	unit := uint16(i32(r, 0))
	if _, ok := w.entityIndex(unit); !ok {
		return nil
	}
	g := &gotoTask{w: w, unit: unit, success: r.Success}
	if c := r.Child; c != nil && c.Type == 0x07 {
		g.building = uint16(i32(c, 3))
		g.done = c.Override >= 1
		if !g.done {
			g.sub = w.restoreChild(c, unit)
		} else {
			// The finished approach is kept (stage 1, no child in every save).
			g.sub = &approach{w: w, id: c.ID, unit: unit, target: g.building,
				stage: int(i32(c, 2)), success: c.Success}
		}
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	g.bind(t)
	// A dead go-to left in the ring after the unit moved on to another
	// task is not the unit's +0x30.
	if u := w.entity(unit); u != nil && (u.Unit.Task == st.ID || !st.Dead) {
		w.gotos[unit] = g
	}
	return t
}
