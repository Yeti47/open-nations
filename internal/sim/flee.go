package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The flee task 0x26: an attacked civilian, Priest or Criminal runs R0 + 3
// cells away from its attacker (R0 = the attacker's .odb +0xB0), waits 50
// ticks and walks back to where it stood.

const (
	TaskFlee = 0x26

	// fleeDelay is the original's queue delay, fleeWait the run's return
	// before the walk back.
	fleeDelay = 3
	fleeWait  = 50
)

// fleeTask is the 0x26 task: +0x1C unit, +0x30 attacker, +0x24..+0x2C the
// unit's cell when it was made, +0x34 returning, +0x14 the move child.
type fleeTask struct {
	w              *World
	task           *Task
	unit, attacker uint16
	home           Point
	returning      bool
	// homePending: the walk back is made (+0x34 = 1) but its child has not
	// run yet; the port starts the move on that first run (child only
	// requests its route when run).
	homePending bool
	move        *moveChild
	// homeZ is +0x2C (the home cell's z), homeMove the walk back's task
	// id from when it is made until it first runs.
	homeZ    int32
	homeMove int32
}

// startFlee: the victim's running task is parked under a new 0x26,
// queued with delay 3.
func (w *World) startFlee(victim, attacker uint16) {
	v := w.entity(victim)
	if v == nil {
		return
	}
	f := &fleeTask{w: w, unit: victim, attacker: attacker, home: Point{v.X, v.Y}, homeZ: int32(v.Z)}
	t := &Task{ID: w.nextTaskID(), Type: TaskFlee}
	f.bind(t)
	w.interrupt(victim, t, func() { w.flees[victim] = f })
	w.sched.Schedule(t, fleeDelay)
}

func (f *fleeTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(int32(f.unit))
		r.i32(f.w.parkedID(f.unit, t))
		r.i32(int32(f.attacker))
		r.i32(int32(f.home.X))
		r.i32(int32(f.home.Y))
		r.i32(f.homeZ)
		rec.Payload = append(r, boolU8(f.returning))
		switch {
		case f.homePending:
			rec.Child = f.w.pendingMove(f.homeMove, f.unit, f.home, f.homeZ)
		case f.move != nil:
			rec.Child = f.w.moveRecord(f.unit)
		default:
			rec.Child = nil
		}
	}
	f.task = t
	t.Run = f.run
	t.Free = f.free
}

// free deletes the move child with the task and unlinks it.
func (f *fleeTask) free() {
	f.dropMove()
	if f.w.flees[f.unit] == f {
		delete(f.w.flees, f.unit)
		if u := f.w.entity(f.unit); u != nil && u.Unit.Task == f.task.ID {
			u.Unit.Task = -1
		}
	}
}

func (f *fleeTask) dropMove() {
	if f.move != nil {
		if u := f.w.units[f.unit]; u != nil && u.Driven {
			f.w.stop(u)
			u.Driven = false
		}
		f.move = nil
	}
}

// run steps the flight (0x26).
func (f *fleeTask) run() int {
	w := f.w
	u, a := w.entity(f.unit), w.entity(f.attacker)
	if u == nil || a == nil || !u.Active || !a.Active {
		f.dropMove()
		return 0
	}
	if f.homePending {
		f.homePending = false
		w.startMove(f.unit, f.home)
		if u := w.units[f.unit]; u != nil {
			u.MoveID, u.GoalZ = f.homeMove, f.homeZ
		}
		f.move = &moveChild{w, f.unit}
	}
	if f.move == nil {
		to, ok := w.fleeTarget(u, a)
		if !ok {
			return 0 // +0x19 = 1: far enough
		}
		w.startMove(f.unit, to)
		w.setMoveMask(f.unit, hopMask) // The original line 139: move +0x40 = unit +0x24 (0x3E)
		f.move = &moveChild{w, f.unit}
		return 1
	}
	if r := f.move.run(); r != 0 {
		return r
	}
	f.dropMove()
	if !f.returning {
		f.returning, f.homePending = true, true
		f.homeMove = w.nextTaskID()
		return fleeWait
	}
	return 0
}

// fleeTarget: with the unit nearer than R0 + 2 to the attacker (d = max +
// min/2 of the torus-shortest deltas), the cell R0 + 3 away from the
// attacker in the unit's direction. The division is x87 with the MSVC
// runtime's 53-bit precision control, so float64 reproduces it [inferred:
// the default _controlfp state]; the x quotient is stored as a 32-bit
// float first (fstp DWORD at).
func (w *World) fleeTarget(u, a *assets.Entity) (Point, bool) {
	n := w.n()
	dx, dy := wrapDelta(u.X-a.X, n), wrapDelta(u.Y-a.Y, n)
	hi, lo := abs(dx), abs(dy)
	if hi < lo {
		hi, lo = lo, hi
	}
	d := hi + lo>>1
	ao, _ := w.object(a.Layer, a.Slot)
	r0 := int(ao.Radius)
	if d >= r0+2 {
		return Point{}, false
	}
	ox, oy := 0, 0
	// d == 0: 0/0 makes __ftol return 0x80000000, a multiple of the map
	// size, so the offset wraps to 0.
	if d > 0 {
		r := float64(r0 + 3)
		fx := float32(float64(dx) / float64(d))
		fy := float64(dy) / float64(d)
		ox, oy = int(r*float64(fx)), int(r*fy)
	}
	return Point{wrap(a.X+ox, n), wrap(a.Y+oy, n)}, true
}

// restoreFlee rebuilds a saved 0x26 (unit, parked task, attacker,
// the cell triple, u8 +0x34) with its move child.
func (w *World) restoreFlee(st assets.SchedTask) (*Task, *fleeTask, int32) {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 25 || st.Dead {
		return t, nil, -1
	}
	unit := uint16(i32(r, 0))
	if w.entity(unit) == nil {
		return t, nil, -1
	}
	f := &fleeTask{w: w, unit: unit, attacker: uint16(i32(r, 2)),
		home: Point{int(i32(r, 3)), int(i32(r, 4))}, homeZ: i32(r, 5), returning: r.Payload[24] != 0}
	// A walk back saved during the 50-tick wait is already the child; its
	// first run requests the route, as the restored move does.
	if r.Child != nil && r.Child.Type == 0x06 {
		w.restoreMove(r.Child, unit)
		f.move = &moveChild{w, unit}
	}
	f.bind(t)
	w.flees[unit] = f
	return t, f, i32(r, 1)
}
