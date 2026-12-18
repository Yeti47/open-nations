package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The Police hunt 0x18: creates it, , destructor the original.

const (
	TextHunt = 271 // DV.tdb "Hunts criminal"
	// jailPercent: a Criminal at 80 % of its full condition or less is
	// caught (.odb +0xAC * 0x50 / 100).
	jailPercent = 80
	// policeIdle is the Police spawner's return when nobody is sent.
	policeIdle = 0x32
)

// huntTask is the 0x18 task: +0x1C the Police unit, +0x24 the Criminal,
// +0x28 the Police building, +0x2C going home, +0x14 the child (an attack
// 0x08 or an approach 0x07 to the building).
type huntTask struct {
	w      *World
	task   *Task
	unit   uint16
	target int32 // Criminal entity id, -1 = none
	police int32 // Police building, -1 = none
	home   bool
	sub    child
}

// startHunt creates a hunt stored into the unit's +0x30 (the old task is
// killed first) and queued with delay 1.
func (w *World) startHunt(unit, police uint16) {
	if w.entity(unit) == nil {
		return
	}
	w.retire(unit)
	t := w.newHunt(unit, int32(police))
	w.entity(unit).Unit.Task = t.ID
	w.sched.Schedule(t, 1)
}

// newHunt creates a hunt of unit for police; police -1 is the 0x15 order's hunt without
// a building (it never goes home).
func (w *World) newHunt(unit uint16, police int32) *Task {
	h := &huntTask{w: w, unit: unit, target: -1, police: police}
	t := &Task{ID: w.nextTaskID(), Type: TaskHunt}
	h.bind(t)
	w.hunts[unit] = h
	return t
}

func (h *huntTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(int32(h.unit))
		r.i32(noParent)
		r.i32(h.target)
		r.i32(h.police)
		home := int32(0)
		if h.home {
			home = 1
		}
		r.i32(home)
		rec.Payload = r
		rec.Child = h.w.childRecords(h.sub, h.unit)
	}
	h.task = t
	t.Run = h.run
	t.Free = h.free
}

// free: with a Police building (+0x28), a Policeman (the hunt's unit, slot 0x15) that died (+0x34 clear) or a
// hunt cut short with a child running (+0x14) leaves the building without its resident and deactivated; a
// dead Policeman whose city is founded also gets a replacement request (the Policeman's city, its slot, the
// building), which the dispatcher serves with a go-to that reactivates the building on arrival.
func (h *huntTask) free() {
	w := h.w
	if h.police != -1 {
		u, b := w.entity(h.unit), w.entity(uint16(h.police))
		dead := u == nil || !u.Active
		if b != nil && (dead || h.sub != nil) {
			w.clearResident(b)
			w.deactivate(b)
			if dead {
				w.requestReplacement(u, uint16(h.police))
			}
		}
	}
	if a, ok := h.sub.(*attackTask); ok {
		a.killChild()
	}
	if h.w.hunts[h.unit] == h {
		delete(h.w.hunts, h.unit)
		if u := h.w.entity(h.unit); u != nil && u.Unit.Task == h.task.ID {
			u.Unit.Task = -1
		}
	}
}

func (h *huntTask) describe() Action { return Action{Text: TextHunt} }

// run steps the Police hunt (0x18).
func (h *huntTask) run() int {
	w := h.w
	if h.police != -1 {
		if p := w.entity(uint16(h.police)); p == nil || !p.Active {
			h.police = -1
		}
	}
	u := w.entity(h.unit)
	if u == nil {
		return 0
	}
	if h.sub == nil {
		return h.pick(u)
	}
	r := h.sub.run()
	if r == 0 {
		if a, ok := h.sub.(*attackTask); ok {
			a.killChild()
		}
		h.sub = nil
		if h.target != -1 {
			if t := w.entity(uint16(h.target)); t == nil || !t.Active {
				h.target = -1
			}
		}
		if !h.home {
			return 1
		}
		return 0
	}
	if _, isApproach := h.sub.(*approach); h.police != -1 && !isApproach && h.target != -1 {
		t := w.entity(uint16(h.target))
		if t != nil {
			o, _ := w.object(t.Layer, t.Slot)
			if t.HP <= o.MaxHP*jailPercent/100 {
				w.startJail(t.ID, uint16(h.police))
				h.target = -1
				if a, ok := h.sub.(*attackTask); ok {
					a.killChild()
				}
				h.sub = nil
			}
		}
	}
	return r
}

// pick is the no-child branch: the first Criminal of the unit's city that
// is active and not already jailed becomes the target (and, with more
// than one in the list, goes to the tail so hunts rotate); none left sends
// the Police home.
func (h *huntTask) pick(u *assets.Entity) int {
	w := h.w
	if _, c, ok := w.ownerCity(u); ok {
		list := w.roleList(c, SlotCriminal)
		for _, id := range list {
			e := w.entity(uint16(id))
			if e == nil || !e.Active || w.topType(e.ID) == TaskJail {
				continue
			}
			h.target = int32(id)
			if len(list) > 1 {
				w.roleRotate(c, SlotCriminal, id)
			}
			break
		}
	}
	if h.target == -1 {
		if h.police == -1 {
			return 0
		}
		h.home = true
		h.sub = w.newApproach(h.unit, uint16(h.police))
		return 1
	}
	h.sub = w.newAttack(h.unit, uint16(h.target))
	return 1
}

// startJail creates the jail sentence stored into the Criminal's +0x30 (its task
// killed first) and queued with delay 1.
func (w *World) startJail(criminal, police uint16) {
	u := w.entity(criminal)
	if u == nil {
		return
	}
	w.retire(criminal)
	t := &Task{ID: w.nextTaskID(), Type: TaskJail} // then its approach
	j := &jailTask{w: w, unit: criminal}
	j.sub = w.newApproach(criminal, police)
	j.bind(t)
	w.jails[criminal] = j
	u.Unit.Task = t.ID
	w.sched.Schedule(t, 1)
}

// restoreHunt rebuilds a saved 0x18 (unit, parent, Criminal +0x24,
// Police +0x28, u32 +0x2C) with its attack or approach child.
func (w *World) restoreHunt(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if st.Dead || r == nil || len(r.Payload) < 20 || w.entity(uint16(i32(r, 0))) == nil {
		return t
	}
	unit := uint16(i32(r, 0))
	h := &huntTask{w: w, unit: unit, target: i32(r, 2), police: i32(r, 3), home: i32(r, 4) != 0}
	if r.Child != nil {
		switch r.Child.Type {
		case TaskAttack:
			if len(r.Child.Payload) >= 28 {
				h.sub = w.attackFromRecord(r.Child, unit)
			}
		case 0x07:
			h.sub = w.restoreChild(r.Child, unit)
		}
	}
	h.bind(t)
	w.hunts[unit] = h
	return t
}
