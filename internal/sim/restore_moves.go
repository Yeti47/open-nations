package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Top-level unit tasks that used to be dropped on load (gap review
// 2026-12-02): a unit's own move 0x06 (AI moves, the player's 0x14), a
// pushed unit's step aside 0x0F and an approach 0x07 (0x15 orders, the
// type-3 idle dispatch). All three are the unit's +0x30 in every save
// that holds them.

// topMove is a unit's own move task 0x06 (unit +0x30). The port runs the
// move on the unit loop (not driven by a parent); the task only gives
// +0x30 its id while the unit walks, as the original does.
type topMove struct {
	task *Task
	// seq is the move's queueing sequence (Task.seq): the original
	// re-queues the 0x06 after every run, the port sets it when the unit
	// takes its next delay.
	seq int64
}

// setTopMove gives a unit walking on its own (not driven by a task) a
// move task in +0x30, as the original does for the player's 0x14.
func (w *World) setTopMove(unit uint16, t *Task) {
	w.topMoves[unit] = &topMove{task: t, seq: w.sched.nextSeq()}
	if e := w.entity(unit); e != nil {
		e.Unit.Task = t.ID
	}
}

// endTopMove is the move task's end: the base destructor the original
// gives +0x30 back its parent (none).
func (w *World) endTopMove(unit uint16) {
	m := w.topMoves[unit]
	if m == nil {
		return
	}
	delete(w.topMoves, unit)
	if e := w.entity(unit); e != nil && e.Unit.Task == m.task.ID {
		e.Unit.Task = -1
	}
}

// restoreTopMove rebuilds a saved top-level 0x06 (save routine: unit,
// parent, goal x, y, z, repath count, mask, the node list, state, u8
// search running) on the port's movement. The unit's first hop waits for
// the task's bucket.
func (w *World) restoreTopMove(st assets.SchedTask) {
	r := st.Record
	if r == nil || st.Dead || len(r.Payload) < 16 {
		return
	}
	unit := uint16(i32(r, 0))
	u, e := w.units[unit], w.entity(unit)
	if u == nil || e == nil || e.Unit.Task != st.ID {
		return
	}
	w.restoreMove(r, unit)
	u.Driven = false
	n := w.n()
	w.reserve[wrap(u.Goal.Y, n)*n+wrap(u.Goal.X, n)] = unit
	u.ReadyTick = w.tick + int64(w.sched.delayTo(st.Bucket))
	t := &Task{ID: st.ID, Type: 0x06, Order: r.Order}
	w.setTopMove(unit, t)
}

// restoreSidestep rebuilds a saved top-level 0x0F: unit +0x1C, parent
// +0x20, pusher +0x24, waiting +0x28, the avoided cells +0x30 (count
// +0x34, x and y as wrapped (value, N) pairs), 8 bytes +0x38, 8 bytes
// +0x40, u8 +0x48, u32 +0x4C, pushes +0x50 and the cell +0x54 (x, y, z).
func (w *World) restoreSidestep(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || st.Dead || len(r.Payload) < 20 {
		return t
	}
	unit := uint16(i32(r, 0))
	if w.units[unit] == nil {
		return t
	}
	r.ID = st.ID
	s := w.sidestepFromRecord(r, unit)
	s.task = t
	t.Run = s.run
	t.Save = func(rec *assets.TaskRecord) { rec.Payload = s.payload() }
	t.Free = func() {
		if w.sidesteps[unit] == s {
			delete(w.sidesteps, unit)
			if e := w.entity(unit); e != nil && e.Unit.Task == t.ID {
				e.Unit.Task = -1
			}
		}
	}
	w.sidesteps[unit] = s
	return t
}

// restoreApproachOrder rebuilds a saved top-level 0x07 (save routine:
// unit, parent, stage +0x28, target +0x24) with its child.
func (w *World) restoreApproachOrder(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || st.Dead || len(r.Payload) < 16 {
		return t
	}
	unit := uint16(i32(r, 0))
	if w.units[unit] == nil {
		return t
	}
	target := uint16(i32(r, 3))
	a := &approach{w: w, id: st.ID, unit: unit, target: target, stage: int(i32(r, 2)), success: r.Success}
	a.sub = w.restoreChild(r.Child, unit)
	ao := &approachOrder{task: t, a: a, target: target}
	t.Run = a.run
	t.Save = a.saveTop
	t.Free = func() {
		if w.approaches[unit] == ao {
			delete(w.approaches, unit)
			if e := w.entity(unit); e != nil && e.Unit.Task == t.ID {
				e.Unit.Task = -1
			}
		}
	}
	w.approaches[unit] = ao
	return t
}

// topTurn is a unit's own turn-and-play 0x1F (unit +0x30), made by the
// event execute the original for a unit without a task: turn to the
// event's facing, then play the idle set once unless the unit carries
// (+0x3C > 0 clears the play flag). Its run is the animals' turn child
// (wildlife.go turnTask).
type topTurn struct {
	task *Task
	turn *turnTask
}

// QueueIdleTurn executes display event 0x2A.
func (w *World) QueueIdleTurn(unit uint16, facing int, play bool) bool {
	e := w.entity(unit)
	if e == nil || e.Kind != 0 || !e.Active || e.Unit.Task != -1 || w.units[unit] == nil {
		return false
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskTurn}
	w.bindTopTurn(t, unit, facing, 0, play && e.Load <= 0)
	e.Unit.Task = t.ID
	w.sched.Schedule(t, 1)
	return true
}

// restoreTopTurn rebuilds a saved top-level 0x1F (save routine: unit,
// parent, facing +0x24, repeats +0x2C, u8 play +0x28; 038, 039 and 099
// hold one each in the bucket being run).
func (w *World) restoreTopTurn(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || st.Dead || len(r.Payload) < 17 {
		return t
	}
	unit := uint16(i32(r, 0))
	if e := w.entity(unit); e == nil || e.Kind != 0 || e.Unit.Task != st.ID {
		return t
	}
	w.bindTopTurn(t, unit, int(i32(r, 2)), i32(r, 3), r.Payload[16] != 0)
	return t
}

func (w *World) bindTopTurn(t *Task, unit uint16, facing int, repeats int32, play bool) {
	tt := &topTurn{task: t, turn: &turnTask{w: w, id: t.ID, unit: unit, facing: facing, repeats: repeats, play: play}}
	t.Run = tt.turn.run
	t.Save = func(rec *assets.TaskRecord) { rec.Payload = w.childRecords(tt.turn, unit).Payload }
	t.Free = func() {
		if w.turns[unit] == tt {
			delete(w.turns, unit)
			if e := w.entity(unit); e != nil && e.Unit.Task == t.ID {
				e.Unit.Task = -1
			}
		}
	}
	w.turns[unit] = tt
}
