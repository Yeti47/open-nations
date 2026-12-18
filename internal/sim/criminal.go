package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The Criminal's task 0x17:, , made by the original for a unit of slot
// 12 and due after 50 ticks.

const (
	TaskCriminal   = 0x17
	criminalPeriod = 0x32 // the run's default return, and the first delay
	// criminalDamage: the attack ends once the victim lost 10 HP.
	criminalDamage = 10
)

// criminalTask is the 0x17 task: +0x1C unit, +0x14 the attack child, +0x24
// the victim's HP when the attack began.
type criminalTask struct {
	w     *World
	task  *Task
	unit  uint16
	child *attackTask
	base  int32
}

// startCriminal gives a new Criminal its 0x17 (unit +0x30), queued with
// delay 50.
func (w *World) startCriminal(unit uint16) {
	u := w.entity(unit)
	if u == nil {
		return
	}
	c := &criminalTask{w: w, unit: unit}
	t := &Task{ID: w.nextTaskID(), Type: TaskCriminal}
	c.bind(t)
	w.criminals[unit] = c
	u.Unit.Task = t.ID
	w.sched.Schedule(t, criminalPeriod)
}

func (c *criminalTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) { // unit, parent, +0x24; the attack
		var r recWriter
		r.i32(int32(c.unit))
		r.i32(noParent)
		r.i32(c.base)
		rec.Payload = r
		rec.Child = nil
		if c.child != nil {
			rec.Child = c.w.childRecords(c.child, c.unit)
		}
	}
	c.task = t
	t.Run = c.run
	t.Free = func() {
		if c.child != nil {
			c.child.killChild()
		}
		if c.w.criminals[c.unit] == c {
			delete(c.w.criminals, c.unit)
			if u := c.w.entity(c.unit); u != nil && u.Unit.Task == t.ID {
				u.Unit.Task = -1
			}
		}
	}
}

// run: with no child, pick a random Transporter of the unit's city (the
// slot-9 list +0x124) and attack it; the attack ends when it does, or
// the victim has lost 10 HP, and the next one comes 50 ticks later.
func (c *criminalTask) run() int {
	w := c.w
	delay := criminalPeriod
	if c.child == nil {
		u := w.entity(c.unit)
		if u == nil {
			return 0
		}
		_, city, ok := w.ownerCity(u)
		if !ok {
			return delay
		}
		list := w.roleList(city, SlotTransporter)
		if len(list) == 0 {
			return delay
		}
		victim := uint16(list[int(w.rng.next())%len(list)])
		c.child = w.newAttack(c.unit, victim)
		if v := w.entity(victim); v != nil {
			c.base = v.HP
		}
		delay = 1
	}
	if c.child != nil {
		d := c.child.run()
		v := w.entity(c.child.target)
		if d == 0 || v != nil && c.base-v.HP > criminalDamage-1 {
			c.child.killChild()
			c.child = nil
			return criminalPeriod
		}
		return d
	}
	return delay
}

// restoreCriminal rebuilds a saved 0x17 (save routine: unit, parent, HP
// baseline +0x24) with its attack child.
func (w *World) restoreCriminal(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 12 {
		return t
	}
	unit := uint16(i32(r, 0))
	if st.Dead || w.entity(unit) == nil {
		return t
	}
	c := &criminalTask{w: w, unit: unit, base: i32(r, 2)}
	if r.Child != nil && r.Child.Type == TaskAttack && len(r.Child.Payload) >= 28 {
		c.child = w.attackFromRecord(r.Child, unit)
	}
	c.bind(t)
	w.criminals[unit] = c
	return t
}
