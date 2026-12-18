package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The Hunter's hunting ground: the type-0x2B task.

// TaskHunting is the hunting-ground task type.
const TaskHunting = 0x2B

const (
	huntingStep  = 5  // a new child
	huntingPoll  = 20 // no animal in sight, or back on the ground
	huntingLeash = 4  // The original distance the Hunter may stray
	animCarcass  = 4  // display state +0x40 of a dead animal

	TextWatches  = 267 // "Watches out for animals" (+0x42C)
	TextHunts    = 268 // "Hunts %s" (+0x430)
	TextToGround = 279 // "On the way to hunting ground" (+0x45C)
)

// huntingTask is the 0x30-byte task: +0x1C unit, +0x14 child (a gather
// 0x16 or a move 0x06), +0x24/+0x28/+0x2C the ground cell.
type huntingTask struct {
	w      *World
	task   *Task
	unit   uint16
	ground Point
	z      int32
	sub    child
}

func (h *huntingTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(int32(h.unit))
		r.i32(noParent)
		r.i32(int32(h.ground.X))
		r.i32(int32(h.ground.Y))
		r.i32(h.z)
		rec.Payload = r
		rec.Child = h.w.childRecords(h.sub, h.unit)
	}
	h.task = t
	t.Run = h.run
	t.Free = h.free
}

// free is the destructor: the child goes with the task, a gather child
// releasing its reservation.
func (h *huntingTask) free() {
	w := h.w
	h.dropSub()
	if w.hunters[h.unit] != h {
		return
	}
	delete(w.hunters, h.unit)
	if u := w.entity(h.unit); u != nil && u.Unit.Task == h.task.ID {
		u.Unit.Task = -1
	}
}

// dropSub deletes the child.
func (h *huntingTask) dropSub() {
	if g, ok := h.sub.(*gatherTask); ok {
		g.dropSub()
		g.free()
	}
	h.sub = nil
}

// newHunting: the ground is the object's cell and the child a gather
// on it without retarget.
func (w *World) newHunting(unit uint16, o *assets.Entity) *huntingTask {
	h := &huntingTask{w: w, unit: unit, ground: Point{o.X, o.Y}, z: int32(o.Z)}
	h.task = &Task{ID: w.nextTaskID(), Type: TaskHunting}
	h.sub = w.huntGather(h, o)
	h.bind(h.task)
	return h
}

// huntGather: a gather child sharing the hunting task (its carry child is
// the unit's +0x30 chain).
func (w *World) huntGather(h *huntingTask, o *assets.Entity) *gatherTask {
	g := &gatherTask{w: w, id: w.nextTaskID(), task: h.task, unit: h.unit, object: int32(o.ID), resource: o.Cargo}
	if u := w.entity(h.unit); u != nil && u.Load != 0 {
		g.stage = gatherTake
	}
	return g
}

func (h *huntingTask) run() int {
	w := h.w
	u := w.entity(h.unit)
	if u == nil {
		return 0
	}
	if h.sub == nil {
		if mapDistance(w.n(), h.ground.X, h.ground.Y, u.X, u.Y) > huntingLeash {
			return h.toGround()
		}
		if a := w.nearestAnimal(u, h.ground); a != nil {
			h.sub = w.huntGather(h, a)
			return huntingStep
		}
		return huntingPoll
	}
	if d := h.sub.run(); d != 0 {
		return d
	}
	_, gathered := h.sub.(*gatherTask)
	h.dropSub()
	if !gathered {
		h.ground, h.z = Point{u.X, u.Y}, int32(u.Z)
		return huntingPoll
	}
	return h.toGround()
}

// toGround is the spiral (jump tables, the gather's shape): the first
// free cell from the ground becomes the ground (z 0) and a move child
// (flag 1) walks there.
// [deviation] The original spiral is unbounded; without a free cell
// (spiralFree's bound) the port polls again.
func (h *huntingTask) toGround() int {
	at, ok := h.w.spiralFree(h.ground)
	if !ok {
		return huntingPoll
	}
	h.ground, h.z = at, 0
	h.sub = &groundMove{moveChild: moveChild{h.w, h.unit}, goal: at, id: h.w.nextTaskID()}
	return huntingStep
}

// groundMove is the move child the original constructs: the goal is set
// when it is made, the route is requested on its first run. The port issues
// the move there, since a Hunter that has just delivered is still inside
// the storage (its task parked by the leave) when the child is made.
type groundMove struct {
	moveChild
	goal    Point
	started bool
	id      int32 // task +0x0C,
}

func (m *groundMove) run() int {
	if !m.started {
		m.started = true
		m.w.startMove(m.unit, m.goal)
		if u := m.w.units[m.unit]; u != nil {
			u.MoveID = m.id // the ground's z is 0 (toGround)
		}
	}
	return m.moveChild.run()
}

// nearestAnimal: in the square of the unit's radius (rows outer, columns
// inner) the first resource entity (flag 0x10) of class 7 strictly
// nearest the ground by the original. Alive or dead, with or without
// yield.
func (w *World) nearestAnimal(u *assets.Entity, ground Point) *assets.Entity {
	uo, _ := w.object(u.Layer, u.Slot)
	return w.nearestOfClass(Point{u.X, u.Y}, ground, classAnimal, int(uo.Radius))
}

// nearestOfClass: in the square of radius r around centre (rows outer,
// columns inner) the first resource entity (cell flag 0x10) of the class
// strictly nearest ref by the original, whatever its yield.
func (w *World) nearestOfClass(centre, ref Point, class int32, r int) *assets.Entity {
	n := w.n()
	var best *assets.Entity
	bestD := 0x7FFF
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			x, y := wrap(centre.X+dx, n), wrap(centre.Y+dy, n)
			if w.cellFlags(x, y)&cellResource == 0 {
				continue
			}
			e := w.entity(w.save.Cells[y*n+x].Entity)
			if e == nil || w.objClass(e) != class {
				continue
			}
			if d := mapDistance(n, ref.X, ref.Y, x, y); d < bestD {
				best, bestD = e, d
			}
		}
	}
	return best
}

// describe is the unit info panel's action line for the hunt.
func (h *huntingTask) describe() Action {
	g, ok := h.sub.(*gatherTask)
	if ok {
		if a, ok := g.sub.(*attackTask); ok {
			if arg, ok := h.w.objectArg(int32(a.target)); ok {
				return Action{Text: TextHunts, Args: []ActionArg{arg}}
			}
		}
		return g.describe()
	}
	if h.sub != nil {
		return Action{Text: TextToGround}
	}
	return Action{Text: TextWatches}
}

// orderHunt: unless its current task is an ordered gather on the object,
// a hunting task the original replaces it (delay 1, +0x08 = 1).
func (w *World) orderHunt(u, o *assets.Entity) bool {
	if h := w.hunters[u.ID]; h != nil && h.task.Order {
		if g, ok := h.sub.(*gatherTask); ok && g.object == int32(o.ID) {
			return false
		}
	}
	w.dropTask(u.ID)
	h := w.newHunting(u.ID, o)
	w.hunters[u.ID] = h
	w.install(u.ID, h.task)
	return true
}

// restoreHunting rebuilds a saved 0x2B (unit, parent, ground x, y, z)
// with its gather or move child.
func (w *World) restoreHunting(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if st.Dead || r == nil || len(r.Payload) < 20 {
		return t
	}
	unit := uint16(i32(r, 0))
	if w.entity(unit) == nil {
		return t
	}
	h := &huntingTask{w: w, unit: unit, ground: Point{int(i32(r, 2)), int(i32(r, 3))}, z: i32(r, 4)}
	h.bind(t)
	if c := r.Child; c != nil {
		switch c.Type {
		case TaskGather:
			if len(c.Payload) >= 29 {
				h.sub = w.gatherFromRecord(c, unit, t)
			}
		case 0x06:
			w.restoreMove(c, unit)
			h.sub = &groundMove{moveChild: moveChild{w, unit}, started: true}
		}
	}
	w.hunters[unit] = h
	return t
}
