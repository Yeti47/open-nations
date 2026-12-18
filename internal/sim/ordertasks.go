package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The two tasks only the 0x15 order creates for the player: the City
// founder's founding 0x0E and the Priest's healing 0x29.

const (
	TaskFound = 0x0E
	TaskHeal  = 0x29
	// foundWait is the original's return after the Town hall is completed.
	foundWait = 0x14
	// healRetry is the original's return when a patient is done or found.
	healRetry = 3
)

// foundTask is the 0x0E task: +0x1C unit, +0x30 done, +0x14 child (first
// a move 0x06 to the site's exit cell +0x70, later an approach 0x07 to the
// city's Town hall).
type foundTask struct {
	w    *World
	task *Task
	unit uint16
	done bool
	sub  child
}

// newFound: the task (its id first), then its move child to the
// site's exit cell.
func (w *World) newFound(unit uint16, site *assets.Entity) *foundTask {
	f := &foundTask{w: w, unit: unit}
	t := &Task{ID: w.nextTaskID(), Type: TaskFound}
	f.task, t.Run, t.Free, t.Save = t, f.run, f.free, f.save
	w.startMove(unit, w.exitCell(site))
	w.setMoveZ(unit, int32(site.Z)) // [inferred] the exit cell carries the site's z, as the build's
	f.sub = &moveChild{w, unit}
	return f
}

// save is the 0x0E's save slot: unit, parent, u32 +0x30 (done); the
// child.
func (f *foundTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(f.unit))
	r.i32(noParent)
	done := int32(0)
	if f.done {
		done = 1
	}
	r.i32(done)
	rec.Payload = r
	rec.Child = f.w.childRecords(f.sub, f.unit)
}

// run steps the founding order (0x0E).
//
// With no child it approaches the first Town hall of the unit's city
// (+0x298); a child that ends with success is deleted and, the first time,
// completes that Town hall, starts the unit's work animation (event 0x19,
// set 2) and waits 20 ticks. The Town hall then gets display event 0x30
// (showFinished) and the founder's owner message 0x13 at the founder's
// cell.
func (f *foundTask) run() int {
	w := f.w
	townHall := func() *assets.Entity {
		u := w.entity(f.unit)
		if u == nil {
			return nil
		}
		_, c, ok := w.ownerCity(u)
		th, has := w.roleHead(c, slotTownHall)
		if !ok || !has {
			return nil
		}
		return w.entity(th)
	}
	if f.sub == nil {
		if th := townHall(); th != nil {
			f.sub = w.newApproach(f.unit, th.ID)
		}
		return 1
	}
	r := f.sub.run()
	if r != 0 || !f.sub.ok() {
		return r
	}
	f.sub = nil
	if th := townHall(); !f.done && th != nil {
		obj, _ := w.object(th.Layer, th.Slot)
		id := th.ID
		w.finishConstruction(th, obj)
		w.playAnimN(f.unit, AnimWork, 0)
		w.showFinished(id)
		w.messageAt(w.entity(f.unit), MsgNewCity, 0)
		f.done = true
		return foundWait
	}
	return 0
}

// restoreFound rebuilds a saved 0x0E (unit, parent, u32 +0x30; the child,
// a move 0x06 or an approach 0x07). Finished ones are the original's dead
// leftovers (the founder parked in its Town hall) and stay inert.
func (w *World) restoreFound(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if st.Dead || r == nil || len(r.Payload) < 12 || w.entity(uint16(i32(r, 0))) == nil {
		return t
	}
	unit := uint16(i32(r, 0))
	f := &foundTask{w: w, unit: unit, done: i32(r, 2) != 0}
	f.sub = w.restoreChild(r.Child, unit)
	f.task, t.Run, t.Free, t.Save = t, f.run, f.free, f.save
	w.founds[unit] = f
	return t
}

func (f *foundTask) free() {
	if f.w.founds[f.unit] == f {
		delete(f.w.founds, f.unit)
		if u := f.w.entity(f.unit); u != nil && u.Unit.Task == f.task.ID {
			u.Unit.Task = -1
		}
	}
}

// healTask is the 0x29 task: +0x1C the Priest, +0x24 the patient (-1
// none), +0x28 search for the next patient, +0x14 the attack child 0x08
// that heals with the Priest's weapon.
type healTask struct {
	w       *World
	task    *Task
	unit    uint16
	patient int32
	search  bool
	sub     *attackTask
}

// run steps the healing order (0x29).
func (h *healTask) run() int {
	w := h.w
	if h.patient == -1 {
		if !h.search {
			return 0
		}
		h.findPatient()
		if h.patient != -1 {
			return healRetry
		}
		return 0
	}
	p := w.entity(uint16(h.patient))
	po := assets.ODBObject{}
	if p != nil {
		po, _ = w.object(p.Layer, p.Slot)
	}
	if p == nil || !p.Active || p.HP >= po.MaxHP {
		h.drop()
		return healRetry
	}
	if h.sub == nil {
		h.sub = w.newAttack(h.unit, uint16(h.patient))
	}
	if r := h.sub.run(); r != 0 {
		return r
	}
	h.drop()
	return healRetry
}

// drop deletes the child and forgets the patient.
func (h *healTask) drop() {
	if h.sub != nil {
		h.sub.killChild()
		h.sub = nil
	}
	h.patient = -1
}

// findPatient: the units the original lists in the disc of radius .odb
// +0xB0 around the Priest that the original accepts (a hurt unit of its
// faction) and that are below full condition; the nearest (strictly
// nearer) becomes the patient.
// [deviation] The original's list is a set ordered by object address, so
// equally near patients are taken in an order the port cannot reproduce;
// the port scans rows dy outer, dx inner (walk).
func (h *healTask) findPatient() {
	w := h.w
	h.patient = -1
	u := w.entity(h.unit)
	if u == nil {
		return
	}
	uo, _ := w.object(u.Layer, u.Slot)
	r := int(uo.Radius)
	n := w.n()
	best := 0x7FFF
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy >= r*r {
				continue
			}
			id := w.save.Cells[wrap(u.Y+dy, n)*n+wrap(u.X+dx, n)].Entity
			if id == assets.EmptyEntity {
				continue
			}
			e := w.entity(id)
			if e == nil || e.Kind != 0 || !w.mayAct(u, e, false) {
				continue
			}
			eo, _ := w.object(e.Layer, e.Slot)
			if d := mapDistance(n, e.X, e.Y, u.X, u.Y); e.HP < eo.MaxHP && d < best {
				best, h.patient = d, int32(e.ID)
			}
		}
	}
}

// free ends the task (it only drops the patient reference).
func (h *healTask) free() {
	if h.sub != nil {
		h.sub.killChild()
	}
	if h.w.heals[h.unit] == h {
		delete(h.w.heals, h.unit)
		if u := h.w.entity(h.unit); u != nil && u.Unit.Task == h.task.ID {
			u.Unit.Task = -1
		}
	}
}
