package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The Scout's errand 0x28: an endless random walk the AI controller gives
// its idle Scouts.

const (
	TaskScout   = 0x28
	scoutPeriod = 5 // rand() % 5 + 1 after a new goal
)

// scoutTask is the 0x24-byte 0x28: +0x1C unit, +0x14 the move child.
type scoutTask struct {
	w    *World
	task *Task
	unit uint16
	move *moveChild
}

// startScout: stored straight in unit +0x30 (no: +0x78 is kept) and
// queued with rand() % 5 + 1.
func (w *World) startScout(unit uint16) {
	s := &scoutTask{w: w, unit: unit}
	t := &Task{ID: w.nextTaskID(), Type: TaskScout}
	s.bind(t)
	w.scouts[unit] = s
	if e := w.entity(unit); e != nil {
		e.Unit.Task = t.ID
	}
	w.sched.Schedule(t, int(w.rng.next()%aiScoutFirst)+1)
}

func (s *scoutTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) { // unit, parent; the move
		var r recWriter
		r.i32(int32(s.unit))
		r.i32(noParent)
		rec.Payload = r
		rec.Child = nil
		if s.move != nil {
			rec.Child = s.w.moveRecord(s.unit)
		}
	}
	s.task = t
	t.Run = s.run
	t.Free = s.free
}

func (s *scoutTask) free() {
	s.dropMove()
	if s.w.scouts[s.unit] == s {
		delete(s.w.scouts, s.unit)
		if u := s.w.entity(s.unit); u != nil && u.Unit.Task == s.task.ID {
			u.Unit.Task = -1
		}
	}
}

func (s *scoutTask) dropMove() {
	if s.move != nil {
		if u := s.w.units[s.unit]; u != nil && u.Driven {
			s.w.stop(u)
			u.Driven = false
		}
		s.move = nil
	}
}

// run: the move child runs inline; once it ends a random map cell (x
// first) is the next goal, moved to the first spiral cell the unit's path
// mask +0x28 allows.
// [deviation] The original spiral is unbounded; the port stops after the
// map's half width and then keeps the unit in place for this run.
func (s *scoutTask) run() int {
	w := s.w
	u := w.entity(s.unit)
	if u == nil || !u.Active {
		s.dropMove()
		return 0
	}
	if s.move != nil {
		if r := s.move.run(); r != 0 {
			return r
		}
	}
	s.dropMove()
	n := w.n()
	x := int(w.rng.next()) % n
	y := int(w.rng.next()) % n
	mask := uint32(pathMask)
	if m := w.units[s.unit]; m != nil {
		mask = m.pathMask()
	}
	var goal Point
	found := false
	spiral(Point{x, y}, n/2+1, func(p Point, _ int) bool {
		p = Point{wrap(p.X, n), wrap(p.Y, n)}
		if w.cellFlags(p.X, p.Y)&mask == 0 {
			goal, found = p, true
		}
		return found
	})
	if found && w.units[s.unit] != nil {
		w.startMove(s.unit, goal)
		s.move = &moveChild{w, s.unit}
	}
	return int(w.rng.next()%scoutPeriod) + 1
}

// restoreScout rebuilds a saved 0x28 (unit, parked task) with its move
// child.
func (w *World) restoreScout(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 8 || st.Dead {
		return t
	}
	unit := uint16(i32(r, 0))
	if w.entity(unit) == nil {
		return t
	}
	s := &scoutTask{w: w, unit: unit}
	if r.Child != nil && r.Child.Type == 0x06 {
		w.restoreMove(r.Child, unit)
		s.move = &moveChild{w, unit}
	}
	s.bind(t)
	w.scouts[unit] = s
	return t
}
