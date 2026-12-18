package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The Newsstand's news round 0x1A and the Police's jail task 0x19.

// Task types.
const (
	TaskNews = 0x1A
	TaskHunt = 0x18
	TaskJail = 0x19
)

const (
	// slotDwelling and slotLargeDwelling are the city lists +0x274 and
	// +0x280 the round walks, in that order.
	slotDwelling      = 37
	slotLargeDwelling = 38

	newsWait   = 20  // the original's return after a visit
	jailTerm   = 599 // the sentence once the Criminal is in
	newsRepeat = 0   // event 0x19 +0x11: one pass of the work set

	// TextNews is the original's DV.tdb[270] "Announces news".
	TextNews = 270
)

// newsTask is the type-0x1A task in the newsman's +0x30.
type newsTask struct {
	w        *World
	task     *Task
	unit     uint16
	next     int32  // +0x24: index of the next dwelling
	building uint16 // +0x28: the Newsstand
	sub      child
}

// startNews is the spawner's slot-0x14 branch for its first occupant u:
// kill its task, give it a round, queue it with delay 1 and send it out.
func (w *World) startNews(u *assets.Entity, b uint16) {
	w.killTask(u)
	n := &newsTask{w: w, unit: u.ID, building: b}
	t := &Task{ID: w.nextTaskID(), Type: TaskNews}
	n.bind(t)
	w.news[u.ID] = n
	u.Unit.Task = t.ID
	w.sched.Schedule(t, 1)
	w.sendOut(u.ID, b)
}

func (n *newsTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) { // unit, parent, +0x24, +0x28
		var r recWriter
		r.i32(int32(n.unit))
		r.i32(noParent)
		r.i32(n.next)
		r.i32(int32(n.building))
		rec.Payload = r
		rec.Child = n.w.childRecords(n.sub, n.unit)
	}
	n.task = t
	t.Run = n.run
	t.Free = func() {
		if n.w.news[n.unit] == n {
			delete(n.w.news, n.unit)
			if u := n.w.entity(n.unit); u != nil && u.Unit.Task == t.ID {
				u.Unit.Task = -1
			}
		}
	}
}

// dwellings is the city's route: list 37 then list 38 (role unions).
func (w *World) dwellings(c *assets.CityState) (a, b []uint32) {
	return w.roleList(c, slotDwelling), w.roleList(c, slotLargeDwelling)
}

// run steps the news round (0x1A).
func (n *newsTask) run() int {
	w := n.w
	u := w.entity(n.unit)
	if u == nil {
		return 0
	}
	_, c, ok := w.ownerCity(u)
	if !ok {
		return 0
	}
	small, large := w.dwellings(c)
	total := int32(len(small) + len(large))
	home := w.entity(n.building)
	if n.sub != nil {
		if d := n.sub.run(); d != 0 {
			return d
		}
		success := n.sub.ok()
		n.sub = nil
		if !success {
			return newsWait
		}
		// Event 0x19 to every player: set 2, one pass.
		w.playAnimN(n.unit, AnimWork, newsRepeat)
		if n.next >= total && home != nil && home.Active {
			n.sub = w.newApproach(n.unit, n.building)
		}
		return newsWait
	}
	if n.next < total {
		i := n.next
		n.next++
		var id uint32
		if int(i) < len(small) {
			id = small[i]
		} else {
			id = large[int(i)-len(small)]
		}
		if d := w.entity(uint16(id)); d != nil && d.BuildingState == assets.BuildingConstructing {
			return 1
		}
		n.sub = w.newApproach(n.unit, uint16(id))
		return 1
	}
	if home == nil || !home.Active {
		return 0
	}
	n.sub = w.newApproach(n.unit, n.building)
	return 1
}

func (n *newsTask) describe() Action { return Action{Text: TextNews} }

// restoreNews rebuilds a saved 0x1A (the child record, then unit, parent,
// +0x24, Newsstand). A finished round is the original's dead leftover
// (+0x04 = 10) and stays inert in the ring.
func (w *World) restoreNews(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 16 {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	unit := uint16(i32(r, 0))
	if st.Dead || w.entity(unit) == nil {
		return t
	}
	n := &newsTask{w: w, unit: unit, next: i32(r, 2), building: uint16(i32(r, 3))}
	n.sub = w.restoreChild(r.Child, unit)
	n.bind(t)
	w.news[unit] = n
	return t
}

// jailTask is the type-0x19 task in a caught Criminal's +0x30.
type jailTask struct {
	w    *World
	task *Task
	unit uint16
	sub  child
}

func (j *jailTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) { // unit, parent; the approach
		var r recWriter
		r.i32(int32(j.unit))
		r.i32(noParent)
		rec.Payload = r
		rec.Child = j.w.childRecords(j.sub, j.unit)
	}
	j.task = t
	t.Run = j.run
	t.Free = func() {
		if j.w.jails[j.unit] == j {
			delete(j.w.jails, j.unit)
			if u := j.w.entity(j.unit); u != nil && u.Unit.Task == t.ID {
				u.Unit.Task = -1
			}
		}
	}
}

// run: walk to the Police, sit out the sentence, and leave it as a
// Transporter.
func (j *jailTask) run() int {
	w := j.w
	if j.sub != nil {
		if d := j.sub.run(); d != 0 {
			return d
		}
		j.sub = nil
		return jailTerm
	}
	u := w.entity(j.unit)
	if u == nil || u.Unit.Target == -1 {
		return 0
	}
	b := uint16(u.Unit.Target)
	w.convert(j.unit, SlotTransporter)
	w.sendOut(j.unit, b)
	return 0
}

// restoreJail rebuilds a saved 0x19 (save: unit, parent; the approach
// child).
func (w *World) restoreJail(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 8 {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	unit := uint16(i32(r, 0))
	if st.Dead || w.entity(unit) == nil {
		return t
	}
	j := &jailTask{w: w, unit: unit}
	j.sub = w.restoreChild(r.Child, unit)
	j.bind(t)
	w.jails[unit] = j
	return t
}
