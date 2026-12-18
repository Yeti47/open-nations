package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Wildlife and regrowth: the animal behaviour 0x24 with its idle turn
// 0x1F and graze 0x2A, the yield change the original, bush regrowth 0x1E,
// the respawn list 0x37 and the class-8 growth of 0x1D.

const (
	TaskRegrowth = 0x1E
	TaskTurn     = 0x1F
	TaskAnimal   = 0x24
	TaskGraze    = 0x2A
	TaskRespawn  = 0x37

	classPileHi = 12 // classAnimal/classTree/classBush: orders.go

	animalMask     = 0x3D // kind-2 +0x28: the move mask of an animal's 0x06
	animalWander   = 7    // home ± rand() % 15 − 7
	animalGrazeR   = 10   // The original
	animalFirst    = 40   // rand() % 40 + 1
	animalIdleWait = 50   // after the idle turn
	animalNoGraze  = 5    // no plant found
	animalBusyBase = 25   // rand() % 25 + 25 (no child made)
	turnFacing     = 3    // the 0x1F's and the graze's facing
	turnRepeats    = 10   // 0x1F +0x2C
	grazeRepeats   = 99   // the graze's event 0x19 +0x11
	grazeTime      = 100  // ticks of grazing
	animSetIdle    = 3    // display set of the 0x19 both post

	regrowPeriod = 299 // the original's return and first delay
	regrowBase   = 20  // rand() % 5 + 20 runs per unit

	respawnPeriod      = 299
	respawnAnimalR     = 10
	respawnAnimalCount = 20
	respawnTreeR       = 15
	respawnTreeCount   = 40
	respawnJitter      = 3    // tree cell ± rand() % 7 − 3
	respawnFree        = 0x3F // The original & 0x1003F

	growPeriod   = 599 // 0x1D
	treeStanding = 4   // display set of a grown tree (event 7)
	saplingSet   = 1
)

// animalTask is the 0x30-byte 0x24: +0x1C the animal, +0x24/+0x28
// its home, +0x2C the state, +0x14 the child.
type animalTask struct {
	w      *World
	task   *Task
	animal uint16
	home   Point
	state  int32
	sub    child
}

// newAnimalTask: the state is rand() % 3.
func (w *World) newAnimalTask(animal uint16, home Point) *animalTask {
	a := &animalTask{w: w, animal: animal, home: home, state: w.rng.next() % 3}
	a.bind(&Task{ID: w.nextTaskID(), Type: TaskAnimal})
	return a
}

func (a *animalTask) bind(t *Task) {
	a.task = t
	t.Run = a.run
	t.Free = a.free
	t.Save = a.save
	if a.w.animals == nil {
		a.w.animals = map[uint16]*animalTask{}
	}
	a.w.animals[a.animal] = a
}

// save is the 0x24's save slot: object, parent, home x, home y, state,
// then the child.
func (a *animalTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(a.animal))
	r.i32(noParent)
	r.i32(int32(a.home.X))
	r.i32(int32(a.home.Y))
	r.i32(a.state)
	rec.Payload = r
	rec.Child = a.w.childRecords(a.sub, a.animal)
}

// free is the 0x24's destructor: the child goes with it.
func (a *animalTask) free() {
	if g, ok := a.sub.(*grazeTask); ok {
		g.free()
	}
	a.sub = nil
	if a.w.animals[a.animal] == a {
		delete(a.w.animals, a.animal)
	}
}

// run steps an animal (0x24).
//
// [deviation] The pathfinder finishes at once, so fewer than 20 searches
// always run and the rand() % 25 + 25 branch is only taken for an unknown
// state.
func (a *animalTask) run() int {
	w := a.w
	e := w.entity(a.animal)
	if e == nil || !e.Active {
		return 0
	}
	if a.sub != nil {
		if d := a.sub.run(); d != 0 {
			return d
		}
		if g, ok := a.sub.(*grazeTask); ok {
			g.free()
		}
		a.sub = nil
		delay := 1
		if a.state == 1 {
			delay = animalIdleWait
		}
		switch a.state {
		case 0:
			a.state = 2
			if w.rng.next()%2 != 0 {
				a.state = 1
			}
		case 1:
			a.state = 2
			if w.rng.next()%2 != 0 {
				a.state = 0
			}
		case 2:
			a.state = 0
		}
		return delay
	}
	n := w.n()
	switch a.state {
	case 0:
		x := wrap(a.home.X+int(w.rng.next()%15)-animalWander, n)
		y := wrap(a.home.Y+int(w.rng.next()%15)-animalWander, n)
		goal := w.spiralMask(Point{x, y}, hopMask)
		w.moverReady(a.animal)
		w.startMove(a.animal, goal)
		a.sub = &moveChild{w, a.animal}
		return 1
	case 1:
		a.sub = &turnTask{w: w, id: w.nextTaskID(), unit: a.animal, facing: turnFacing, play: true, repeats: turnRepeats}
		return 1
	case 2:
		if g := w.findGraze(a.animal, a.home); g != nil {
			a.sub = g
			return 1
		}
		a.state = w.rng.next() % 2
		return animalNoGraze
	}
	return int(w.rng.next()%animalBusyBase) + animalBusyBase
}

// spiralMask is the free-cell walk: from c in sim.spiral order to the
// first cell whose the original flags miss mask (unbounded in the
// original; the whole map here).
func (w *World) spiralMask(c Point, mask uint32) Point {
	n := w.n()
	hit := Point{wrap(c.X, n), wrap(c.Y, n)}
	spiral(c, n/2+1, func(p Point, _ int) bool {
		q := Point{wrap(p.X, n), wrap(p.Y, n)}
		if w.cellFlags(q.X, q.Y)&mask == 0 {
			hit = q
			return true
		}
		return false
	})
	return hit
}

// findGraze is state 2's search: the original and the first bush or
// pile, not exhausted, with a clear cell north of it and rand() % 3 ==
// 0.
// [deviation] the original's list is ordered by object address; the port
// walks the disc's rows (dy outer, dx inner), as findPatient does.
func (w *World) findGraze(animal uint16, home Point) *grazeTask {
	n := w.n()
	r := animalGrazeR
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy > r*r {
				continue
			}
			x, y := wrap(home.X+dx, n), wrap(home.Y+dy, n)
			if w.cellFlags(x, y)&cellResource == 0 {
				continue
			}
			p := w.entity(w.save.Cells[y*n+x].Entity)
			if p == nil || p.Kind != 2 || !p.Active || p.X != x || p.Y != y {
				continue
			}
			c := w.objClass(p)
			if c < classBush || c > classPileHi || p.Load == p.Resource.Reserved {
				continue
			}
			if w.cellFlags(x, wrap(y-1, n))&hopMask != 0 {
				continue
			}
			if w.rng.next()%3 != 0 {
				continue
			}
			return &grazeTask{w: w, id: w.nextTaskID(), animal: animal, plant: p.ID}
		}
	}
	return nil
}

// moverReady makes the animal a mover of the port's movement with its
// .odb step costs and the animal path mask.
func (w *World) moverReady(id uint16) *Unit {
	u := w.units[id]
	e := w.entity(id)
	if e == nil {
		return u
	}
	if u == nil {
		u = &Unit{ID: id, X: e.X, Y: e.Y, Z: e.Z, Dir: e.Direction, Frame: int(e.Frame),
			FrameCount: 1, StepCost: defaultStepCost, Mask: animalMask}
		if w.SetFrames != nil {
			if n := w.SetFrames(e.Layer, e.Slot, AnimWalk); n > 0 {
				u.FrameCount = n
			}
		}
		w.units[id] = u
		w.order = append(w.order, id)
	}
	if !u.costSet {
		if o, ok := w.object(e.Layer, e.Slot); ok && o.StepCost[0] > 0 {
			u.StepCost, u.costSet = o.StepCost, true
		}
	}
	return u
}

// dropMover takes a dead animal out of the movers.
func (w *World) dropMover(id uint16) {
	u := w.units[id]
	if u == nil {
		return
	}
	w.stop(u)
	delete(w.units, id)
	for i, o := range w.order {
		if o == id {
			w.order = append(w.order[:i:i], w.order[i+1:]...)
			break
		}
	}
}

// turnTask is the 0x1F: +0x24 the facing, u8 +0x28 play, +0x2C
// repeats.
type turnTask struct {
	w       *World
	id      int32 // task +0x0C
	unit    uint16
	facing  int
	play    bool
	repeats int32
}

func (t *turnTask) run() int {
	w := t.w
	e := w.entity(t.unit)
	if e == nil || !e.Active {
		return 0
	}
	u := w.moverReady(t.unit)
	f := wrap(int(e.Direction), 8)
	d := wrap(t.facing, 8) - f
	alt := d + 8
	if d >= 0 {
		alt = d - 8
	}
	if abs(d) < abs(alt) {
		alt = d
	}
	delay := 0
	if alt != 0 {
		step := -1
		if alt > 0 {
			step = 1
		}
		f = wrap(f+step, 8)
		delay = 1
		if c := u.StepCost[0]; c&^3 >= 5 {
			delay = c >> 2
		}
	}
	if abs(alt) < 2 {
		delay = 0
	}
	if uint8(f) != e.Direction {
		u.Dir = uint8(f)
		w.syncEntity(u)
	}
	if delay == 0 && t.play {
		w.playAnimN(t.unit, animSetIdle, t.repeats)
	}
	return delay
}

func (t *turnTask) ok() bool { return true }

// grazeTask is the 0x2A: +0x24 the plant, +0x28 the stage, +0x14 the
// move child.
type grazeTask struct {
	w       *World
	id      int32 // task +0x0C
	animal  uint16
	plant   uint16
	stage   int32
	sub     child
	success bool
}

func (g *grazeTask) ok() bool { return g.success }

// free: a graze in stage 2 gives its claim back.
func (g *grazeTask) free() {
	if g.stage == 2 {
		if p := g.w.entity(g.plant); p != nil {
			p.Resource.Reserved--
		}
		g.stage = 4
	}
}

// run steps grazing (0x2A).
//
// Starting to eat a pile of class 10..12 posts message 0x51 to
// player class - 10 at the pile.
// [deviation] Other classes except 9 index the player array out of range
// in the original (indexed by class - 10); the port posts nothing.
func (g *grazeTask) run() int {
	w := g.w
	p := w.entity(g.plant)
	if p == nil {
		return 0
	}
	n := w.n()
	cell := Point{p.X, wrap(p.Y-1, n)}
	if g.sub != nil {
		if d := g.sub.run(); d != 0 {
			return d
		}
		g.sub = nil
		if a := w.entity(g.animal); a != nil && a.X == cell.X && a.Y == cell.Y {
			g.stage = 3
			return 1
		}
		return 0
	}
	switch g.stage {
	case 0:
		if w.cellFlags(cell.X, cell.Y)&hopMask != 0 {
			g.success = false
			return 0
		}
		w.moverReady(g.animal)
		w.startMove(g.animal, cell)
		w.setMoveZ(g.animal, int32(p.Z)) // z = plant +0x18
		g.sub = &moveChild{w, g.animal}
		g.stage = 1
		return 1
	case 2:
		g.success = true
		p.Resource.Reserved--
		if p.Load--; p.Load < 1 {
			p.Load = 0
		}
		g.stage = 4
		w.yieldChanged(p)
		return 0
	case 3:
		a := w.entity(g.animal)
		if a == nil {
			return 0
		}
		u := w.moverReady(g.animal)
		want, _ := DirForStep(wrapDelta(p.X-a.X, n), wrapDelta(p.Y-a.Y, n))
		d := turnToward(&u.Dir, want, u.StepCost[0])
		w.syncEntity(u)
		if d != 0 {
			return d
		}
		if p.Load != p.Resource.Reserved && u.Dir == turnFacing {
			p.Resource.Reserved++
			w.playAnimN(g.animal, animSetIdle, grazeRepeats)
			g.stage = 2
			if o, ok := w.object(p.Layer, p.Slot); ok && o.Class >= 10 && o.Class <= 12 {
				if owner, ok := w.save.PlayerByID(o.Class - 10); ok {
					w.message(owner, MsgAnimalsEat, msgThrottle, p.X, p.Y)
				}
			}
			return grazeTime
		}
	}
	return 0
}

// setYieldStage: maps the remaining Load against Capacity onto the object's
// display set frame count (minus 1 when not removable).
func (w *World) setYieldStage(o *assets.Entity) {
	if o == nil || w.SetFrames == nil || o.Resource.Capacity <= 0 {
		return
	}
	frames := w.SetFrames(o.Layer, o.Slot, int(o.Anim.Base))
	if frames <= 0 {
		return
	}
	n := frames
	if !o.Resource.Removable && n > 1 {
		n--
	}
	stage := ((o.Resource.Capacity - o.Load) * int32(n)) / o.Resource.Capacity
	if stage < 0 {
		stage = 0
	}
	o.Frame = uint8(int(stage) % frames)
}

// yieldChanged runs after a yield change: updates the display stage
// (event 0x26), gives an exhausted non-removable food bush a regrowth 0x1E,
// and queues exhausted removable objects (animals, trees) for respawn before
// removing them via slot 1.
func (w *World) yieldChanged(o *assets.Entity) {
	w.setYieldStage(o)
	if o.Load != 0 {
		return
	}
	if !o.Resource.Removable {
		if o.Resource.Task == -1 && o.Cargo == resourceFood {
			w.startRegrowth(o)
		}
		return
	}
	switch w.objClass(o) {
	case classAnimal:
		w.queueRespawn(o, respawnAnimalR, respawnAnimalCount)
	case classTree:
		w.queueRespawn(o, respawnTreeR, respawnTreeCount)
	}
	w.killAnimal(o)
}

// regrowthTask is the 0x1E: +0x24 the countdown, +0x28 its reset.
type regrowthTask struct {
	w      *World
	object uint16
	count  int32
	reset  int32
}

func (w *World) startRegrowth(o *assets.Entity) {
	n := w.rng.next()%5 + regrowBase
	r := &regrowthTask{w: w, object: o.ID, count: n, reset: n}
	t := &Task{ID: w.nextTaskID(), Type: TaskRegrowth}
	r.bind(t)
	o.Resource.Task = t.ID
	w.sched.Schedule(t, regrowPeriod)
}

func (r *regrowthTask) bind(t *Task) {
	t.Run = r.run
	t.Save = func(rec *assets.TaskRecord) { // The original
		var b recWriter
		b.i32(int32(r.object))
		b.i32(noParent)
		b.i32(r.count)
		rec.Payload = b
	}
	t.Free = func() {
		if o := r.w.entity(r.object); o != nil && o.Resource.Task == t.ID {
			o.Resource.Task = -1
		}
	}
}

func (r *regrowthTask) run() int {
	if r.count--; r.count == 0 {
		o := r.w.entity(r.object)
		if o == nil {
			return 0
		}
		o.Load++
		r.w.yieldChanged(o)
		if o.Load == o.Resource.Capacity {
			return 0
		}
		r.count = r.reset
	}
	return regrowPeriod
}

// restoreRegrowth rebuilds a saved 0x1E (object, parent, +0x24). The
// load leaves +0x28 unset; the port takes 0, so a loaded regrowth adds
// one unit and stalls.
func (w *World) restoreRegrowth(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 12 {
		return nil
	}
	rt := &regrowthTask{w: w, object: uint16(i32(r, 0)), count: i32(r, 2)}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	rt.bind(t)
	return t
}

// respawnEntry is one 0x18-byte entry of the 0x37's list.
type respawnEntry struct {
	slot, class, x, y, radius, count int32
}

// respawnTask is the global 0x37.
type respawnTask struct {
	w       *World
	task    *Task
	entries []respawnEntry
}

// restoreRespawn rebuilds the saved 0x37 (count, then six words per
// entry).
func (w *World) restoreRespawn(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 4 {
		return nil
	}
	rs := &respawnTask{w: w}
	n := int(i32(r, 0))
	for k := 0; k < n && 4+(k+1)*24 <= len(r.Payload); k++ {
		b := 1 + k*6
		rs.entries = append(rs.entries, respawnEntry{i32(r, b), i32(r, b+1), i32(r, b+2),
			i32(r, b+3), i32(r, b+4), i32(r, b+5)})
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	rs.task, t.Run, t.Save = t, rs.run, rs.save
	w.respawn = rs
	return t
}

// save is the 0x37's save slot: the count, then six words per entry
// (slot, class, x, y, radius, countdown).
func (rs *respawnTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(len(rs.entries)))
	for _, e := range rs.entries {
		for _, v := range []int32{e.slot, e.class, e.x, e.y, e.radius, e.count} {
			r.i32(v)
		}
	}
	rec.Payload = r
}

// queueRespawn: the entry goes before the first one whose countdown is
// not below count.
// [deviation] A world without a saved 0x37 makes one (the original's
// mission start always has it).
func (w *World) queueRespawn(o *assets.Entity, radius, count int32) {
	if w.respawn == nil {
		rs := &respawnTask{w: w}
		t := &Task{ID: w.nextTaskID(), Type: TaskRespawn}
		rs.task, t.Run, t.Save = t, rs.run, rs.save
		w.respawn = rs
		w.sched.Schedule(t, respawnPeriod)
	}
	e := respawnEntry{int32(o.Slot), w.objClass(o), int32(o.X), int32(o.Y), radius, count}
	l := w.respawn.entries
	i := 0
	for i < len(l) && l[i].count < count {
		i++
	}
	l = append(l, respawnEntry{})
	copy(l[i+1:], l[i:])
	l[i] = e
	w.respawn.entries = l
}

// run steps the respawn list (0x37).
func (rs *respawnTask) run() int {
	w := rs.w
	n := w.n()
	for len(rs.entries) > 0 && rs.entries[0].count == 0 {
		e := rs.entries[0]
		at := Point{wrap(int(e.x), n), wrap(int(e.y), n)}
		if tree := w.nearestOfClass(at, at, classTree, int(e.radius)); tree != nil {
			x := wrap(tree.X+int(w.rng.next()%7)-respawnJitter, n)
			y := wrap(tree.Y+int(w.rng.next()%7)-respawnJitter, n)
			w.createObject(w.spiralMask(Point{x, y}, respawnFree), int(e.slot))
		}
		rs.entries = rs.entries[1:]
	}
	for i := range rs.entries {
		rs.entries[i].count--
	}
	return respawnPeriod
}

// createObject creates an object of a respawned class: an animal
// (alive, with its 0x24 at rand() % 40 + 1) or a sapling (display 1, yield
// 0, a class-8 0x1D at 599).
func (w *World) createObject(at Point, slot int) (uint16, bool) {
	return w.createResource(at, slot, true)
}

// createResource creates a resource object (kind 2): animals
// (class 7), trees (class 8, standing when !sapling else a growing sapling),
// bushes (class 9) and stone piles (class 13).
func (w *World) createResource(at Point, slot int, sapling bool) (uint16, bool) {
	obj, ok := w.object(pileLayer, slot)
	if !ok {
		return 0, false
	}
	id, ok := w.allocID()
	if !ok {
		return 0, false
	}
	n := w.n()
	idx := at.Y*n + at.X
	e := assets.Entity{ID: id, Kind: 2, Sub: subStatic, X: at.X, Y: at.Y, Z: int(w.save.Cells[idx].Height), W: 1, H: 1,
		Layer: pileLayer, Slot: slot, Owner: -1, CityID: -1, BuildingState: -1,
		Active: true, HasArt: true, BodyDecoded: true, HP: obj.MaxHP,
		Cargo: obj.ProductionID, Load: obj.Production,
		Resource: assets.ResourceState{Task: -1, Removable: true, Capacity: obj.Production},
		Unit:     assets.UnitState{Task: -1, Job: -1, Target: -1, Workplace: -1}}
	var t *Task
	delay := 0
	switch obj.Class {
	case classAnimal:
		e.Sub = subAnimal
		e.Resource.Guarded = true
		e.Resource.Removable = true
		e.Resource.Standing = false
		t = w.newAnimalTask(id, at).task
		delay = int(w.rng.next()%animalFirst) + 1
	case classTree:
		e.Anim = assets.Anim{Group: treeStanding, Base: treeStanding}
		e.Resource.Standing = true
		e.Resource.Removable = true
		if sapling {
			e.Load = 0
			e.Resource.Standing = false
			e.Anim = assets.Anim{Group: saplingSet, Base: saplingSet}
			rt := &ripeningTask{w: w, object: id, count: 1}
			t = &Task{ID: w.nextTaskID(), Type: TaskRipening}
			rt.bind(t)
			delay = growPeriod
		}
	case classBush:
		e.Resource.Standing = false
		e.Resource.Removable = false
	case classStone:
		e.Resource.Standing = false
		e.Resource.Removable = true
	case classCocoa, classCocoa + 1, classPileHi:
		e.Load = 0
		e.Resource.Standing = false
		e.Resource.Removable = true
		e.Anim = assets.Anim{Group: 1}
		rt := &ripeningTask{w: w, object: id, count: 1, ripen: true}
		t = &Task{ID: w.nextTaskID(), Type: TaskRipening}
		rt.bind(t)
		delay = ripenPeriod
	}
	if t != nil {
		e.Resource.Task = t.ID
	}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	w.save.Cells[idx].Entity = id
	w.save.Cells[idx].Fog |= fogAnchor
	w.occ[idx] = id
	if obj.Class == classAnimal {
		w.moverReady(id)
	}
	if t != nil {
		w.sched.Schedule(t, delay)
	}
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
	return id, true
}

// grow is the growth step (0x1D with +0x28 == 0): the sapling's stage +0x58 rises
// (posted via event 0x26 to Frame); at its display set's frame count the tree
// stands (full yield, display 4). It reports whether the tree is grown.
// [deviation] Without a frame-count source (SetFrames) a sapling never
// grows up.
func (w *World) grow(o *assets.Entity) bool {
	o.Resource.U58++
	frames := 0
	if w.SetFrames != nil {
		frames = w.SetFrames(o.Layer, o.Slot, int(o.Anim.Base))
	}
	if frames <= 0 || int(o.Resource.U58) != frames {
		if frames > 0 {
			o.Frame = uint8(int(o.Resource.U58) % frames)
		}
		return false
	}
	o.Load = o.Resource.Capacity
	o.Resource.U58 = 0
	o.Frame = 0
	o.Resource.Standing = true
	if o.Anim.Base != treeStanding {
		o.Anim.Group, o.Anim.Base = treeStanding, treeStanding
	}
	return true
}

// restoreAnimal rebuilds a saved 0x24 (object, parent, home x, home y,
// state; the child: a move 0x06, a turn 0x1F or a graze 0x2A).
func (w *World) restoreAnimal(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 20 {
		return nil
	}
	animal := uint16(i32(r, 0))
	if w.entity(animal) == nil {
		return nil
	}
	a := &animalTask{w: w, animal: animal, home: Point{int(i32(r, 2)), int(i32(r, 3))}, state: i32(r, 4)}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	a.bind(t)
	w.moverReady(animal)
	a.sub = w.restoreWildChild(r.Child, animal)
	return t
}

// restoreWildChild rebuilds the 0x24's child: a move (restoreMove), a
// 0x1F (object, parent, +0x24, +0x2C, u8 +0x28) or a 0x2A (object,
// parent, stage, plant; its move child).
func (w *World) restoreWildChild(r *assets.TaskRecord, animal uint16) child {
	if r == nil {
		return nil
	}
	switch r.Type {
	case 0x06:
		w.restoreMove(r, animal)
		return &moveChild{w, animal}
	case TaskTurn:
		if len(r.Payload) < 17 {
			return nil
		}
		return &turnTask{w: w, id: r.ID, unit: animal, facing: int(i32(r, 2)), repeats: i32(r, 3), play: r.Payload[16] != 0}
	case TaskGraze:
		if len(r.Payload) < 16 {
			return nil
		}
		g := &grazeTask{w: w, id: r.ID, animal: animal, stage: i32(r, 2), plant: uint16(i32(r, 3)), success: r.Success}
		if r.Child != nil && r.Child.Type == 0x06 {
			w.restoreMove(r.Child, animal)
			g.sub = &moveChild{w, animal}
		}
		return g
	}
	return nil
}
