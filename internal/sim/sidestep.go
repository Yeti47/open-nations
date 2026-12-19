package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Step aside (0x0F, "Pushing an idle unit"). A mover blocked by an idle
// unit gets a 0x0F child whose only candidate is the blocked cell; it gives
// the idle unit its own 0x0F (on the ring, delay 1) that moves it to a free
// neighbour off the mover's way, waits for it, then steps onto the cell.

const (
	TaskSidestep  = 0x0F
	sidestepWait  = 5 //  while the pushed unit moves
	sidestepPush  = 4 // +0x50: more pushes fail
	sidestepRoute = 3 // The original avoids the first three route cells
)

// stepAround is the neighbour order the original builds (on x and y,
// pushed back by the original's helpers).
var stepAround = [8][2]int{{-1, 0}, {-1, -1}, {0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}}

// sidestep is the 0x60-byte type-0x0F task.
type sidestep struct {
	id int32 // task +0x0C
	// pushedAt is +0x38/+0x40, the cell of the unit it pushed (set with
	// the push; zero before); mask +0x4C the mover's path mask; z +0x5C
	// the start cell's z.
	pushedAt  Point
	hasPushed bool
	mask      uint32
	z         int32
	w         *World
	task      *Task // the ring task of a pushed unit; nil for a mover's child
	unit      uint16
	pusher    uint16 // +0x24: the unit that pushed this one (0 for a mover)
	avoid     []Point
	waiting   uint16 // +0x28: the unit this one pushed
	at        Point  // +0x54/+0x58: the unit's cell when created
	pushes    int    // +0x50
	success   bool   // +0x19
}

// moverSidestep is the original's idle-blocker branch for u blocked on
// next: the child avoids u's other neighbours and its next route cells,
// and the route loses its head.
func (w *World) moverSidestep(u *Unit, next Point) *sidestep {
	n := w.n()
	s := &sidestep{w: w, id: w.nextTaskID(), unit: u.ID, at: Point{u.X, u.Y}, mask: u.pathMask(), z: int32(u.Z)}
	for _, d := range stepAround {
		if p := (Point{wrap(u.X+d[0], n), wrap(u.Y+d[1], n)}); p != next {
			s.avoid = append(s.avoid, p)
		}
	}
	for i, p := range u.Path {
		if i >= sidestepRoute {
			break
		}
		if p = (Point{wrap(p.X, n), wrap(p.Y, n)}); p != next {
			s.avoid = append(s.avoid, p)
		}
	}
	s.avoid = append(s.avoid, s.at)
	if len(u.Path) > 0 {
		u.Path = u.Path[1:]
	}
	return s
}

func (s *sidestep) avoided(p Point) bool {
	for _, a := range s.avoid {
		if a == p {
			return true
		}
	}
	return false
}

// run steps the sidestep (0x0F).
func (s *sidestep) run() int {
	w := s.w
	s.success = false
	u := w.units[s.unit]
	if u == nil || (s.pusher != 0 && w.units[s.pusher] == nil) {
		return 0
	}
	if u.X != s.at.X || u.Y != s.at.Y {
		s.success = true
		return 0
	}
	if s.waiting != 0 {
		if b := w.sidesteps[s.waiting]; b != nil && b.pusher == s.unit {
			return sidestepWait
		}
		s.waiting = 0
	}
	if s.pushes > sidestepPush {
		return 0
	}
	n := w.n()
	var idle []uint16
	for _, d := range stepAround {
		p := Point{wrap(u.X+d[0], n), wrap(u.Y+d[1], n)}
		if w.cellFlags(p.X, p.Y)&pathMask != 0 || s.avoided(p) {
			continue
		}
		from := w.save.Cells[wrap(u.Y, n)*n+wrap(u.X, n)]
		to := w.save.Cells[p.Y*n+p.X]
		band := abs((int(from.Height) - int(to.Height)) >> 4)
		if band > 2 {
			band = 3 // The original
		}
		cost := u.StepCost[band]
		if cost == 0 {
			continue
		}
		id := to.Entity
		if id == assets.EmptyEntity {
			want, _ := DirForStep(d[0], d[1])
			if t := turnToward(&u.Dir, want, u.StepCost[0]); t > 0 {
				w.syncEntity(u)
				return w.wait(u, t)
			}
			if d[0] != 0 && d[1] != 0 && cost < len(diagonalDelay) {
				cost = diagonalDelay[cost]
			}
			w.hop(u, p, d[0], d[1])
			u.ReadyTick = w.tick + int64(cost)
			return cost
		}
		if w.units[id] != nil && w.idleUnit(id) {
			idle = append(idle, id)
		}
	}
	if len(idle) == 0 {
		return 0
	}
	b := w.units[idle[0]]
	p := &sidestep{w: w, unit: b.ID, pusher: s.unit, at: Point{b.X, b.Y},
		avoid: append(append([]Point(nil), s.avoid...), Point{u.X, u.Y}),
		mask:  b.pathMask(), z: int32(b.Z)}
	p.task = &Task{ID: w.nextTaskID(), Type: TaskSidestep}
	p.id = p.task.ID
	p.task.Run = p.run
	p.task.Save = func(rec *assets.TaskRecord) { rec.Payload = p.payload() }
	p.task.Free = func() {
		if w.sidesteps[p.unit] == p {
			delete(w.sidesteps, p.unit)
		}
	}
	w.sidesteps[b.ID] = p
	w.sched.Schedule(p.task, 1)
	s.waiting = b.ID
	s.pushedAt, s.hasPushed = p.at, true
	s.pushes++
	return sidestepWait
}

// idleUnit reports unit +0x30 == 0: no task the port tracks.
func (w *World) idleUnit(id uint16) bool {
	if w.currentTask(id) != nil || w.leaving[id] != nil || w.sidesteps[id] != nil {
		return false
	}
	u := w.units[id]
	return u != nil && !u.Moving
}

// payload is the 0x0F's save slot: unit, parent, pusher +0x24, waiting
// +0x28, the avoided cells (count, x and y as (value, N) pairs), +0x38/+0x40
// (x, N) and (y, N) of the pushed cell, u8 +0x48, mask +0x4C, pushes
// +0x50, the start cell +0x54 (x, y, z).
func (s *sidestep) payload() []byte {
	n := int32(s.w.n())
	ref := func(id uint16) int32 {
		if id == 0 {
			return -1
		}
		return int32(id)
	}
	var r recWriter
	r.i32(int32(s.unit))
	r.i32(noParent)
	r.i32(ref(s.pusher))
	r.i32(ref(s.waiting))
	r.i32(int32(len(s.avoid)))
	for _, a := range s.avoid {
		r.i32(int32(a.X))
		r.i32(n)
		r.i32(int32(a.Y))
		r.i32(n)
	}
	if s.hasPushed {
		r.i32(int32(s.pushedAt.X))
		r.i32(n)
		r.i32(int32(s.pushedAt.Y))
		r.i32(n)
	} else {
		r = append(r, make([]byte, 16)...)
	}
	r = append(r, 0)
	r.u32(s.mask)
	r.i32(int32(s.pushes))
	r.i32(int32(s.at.X))
	r.i32(int32(s.at.Y))
	r.i32(s.z)
	return r
}

// sidestepFromRecord rebuilds a saved 0x0F record (top-level or a move's
// child).
func (w *World) sidestepFromRecord(r *assets.TaskRecord, unit uint16) *sidestep {
	ref := func(v int32) uint16 {
		if v == -1 {
			return 0 // the original's null
		}
		return uint16(v)
	}
	s := &sidestep{w: w, id: r.ID, unit: unit, pusher: ref(i32(r, 2)), waiting: ref(i32(r, 3)), success: r.Success}
	cnt := int(i32(r, 4))
	off := 20
	for k := 0; k < cnt && off+16 <= len(r.Payload); k++ {
		s.avoid = append(s.avoid, Point{int(int32(r.U32(off))), int(int32(r.U32(off + 8)))})
		off += 16
	}
	if off+37 <= len(r.Payload) {
		if r.U32(off+4) != 0 {
			s.pushedAt, s.hasPushed = Point{int(int32(r.U32(off))), int(int32(r.U32(off + 8)))}, true
		}
		s.mask = r.U32(off + 17)
		s.pushes = int(int32(r.U32(off + 21)))
		s.at = Point{int(int32(r.U32(off + 25))), int(int32(r.U32(off + 29)))}
		s.z = int32(r.U32(off + 33))
	}
	return s
}
