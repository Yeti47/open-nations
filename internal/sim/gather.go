package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Gathering: the type-0x16 task.
//
// [deviation] Presentation is not ported: the work/fell sounds and display
// events, the unit animation +0x40 = 4, the felled look and the original's
// display stage.

// TaskGather is the gather task type.
const TaskGather = 0x16

const (
	gatherWork  = 100 // stage 5 → 2 for one unit; also "no storage"
	gatherFell  = 25  // stage 5 on a standing object
	slotHunter  = 0x11
	hunterTake  = 4
	searchRings = 10 // The original searches rings 0..9

	// Stages (+0x28).
	gatherStart    = 0
	gatherApproach = 1
	gatherTake     = 2
	gatherCarry    = 3
	gatherWorking  = 5
	gatherFace     = 6
	gatherHunt     = 7
)

// gatherTask is the 0x3C-byte gather task.
type gatherTask struct {
	id       int32 // task +0x0C (a child's own; a top-level gather's is its task's)
	w        *World
	task     *Task
	unit     uint16 // +0x1C
	object   int32  // +0x24, entity id, -1 = none
	stage    int    // +0x28
	resource int32  // +0x2C
	reserved int32  // +0x30, units claimed at the object
	trips    int32  // +0x34, failed deliveries since the last trip
	retarget bool   // +0x38
	sub      child  // +0x14
	failed   bool   // +0x19 cleared
}

// ok is the success byte +0x19 a parent reads (the hunting task does not).
func (g *gatherTask) ok() bool { return !g.failed }

// StartGather is the dispatcher's list-3 assignment: a gather task on
// object for unit, stage 0 (2 when the unit already carries something),
// resource the object's +0x38.
func (w *World) StartGather(unit, object uint16) bool {
	u, o := w.entity(unit), w.entity(object)
	if u == nil || o == nil {
		return false
	}
	g := &gatherTask{w: w, unit: unit, object: int32(object), resource: o.Cargo}
	if u.Load != 0 {
		g.stage = gatherTake
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskGather}
	g.bind(t)
	w.retire(unit)
	w.gathers[unit] = g
	w.queueAssigned(unit, t)
	return true
}

func (g *gatherTask) bind(t *Task) {
	g.task = t
	t.Run = g.run
	t.Free = g.free
	t.Save = func(rec *assets.TaskRecord) {
		rec.Payload = g.payload()
		rec.Child = g.w.childRecords(g.sub, g.unit)
	}
}

// payload is the gather's save slot: unit, parent, object +0x24,
// stage +0x28, resource +0x2C, +0x30, +0x34, u8 +0x38.
func (g *gatherTask) payload() []byte {
	var r recWriter
	r.i32(int32(g.unit))
	r.i32(noParent)
	for _, v := range []int32{g.object, int32(g.stage), g.resource, g.reserved, g.trips} {
		r.i32(v)
	}
	return append(r, boolU8(g.retarget))
}

// free is the destructor the original: the reservation goes back to the
// object (whichever it is now) and the unit's links to the task are cleared.
func (g *gatherTask) free() {
	w := g.w
	if o := g.obj(); o != nil && g.reserved != 0 {
		o.Resource.Reserved -= g.reserved
		g.reserved = 0
	}
	if w.gathers[g.unit] != g {
		return
	}
	delete(w.gathers, g.unit)
	if c := w.carries[g.unit]; c != nil && c.child && c.task == g.task {
		delete(w.carries, g.unit)
	}
	if u := w.entity(g.unit); u != nil && u.Unit.Task == g.task.ID {
		u.Unit.Task = -1
	}
}

func (g *gatherTask) obj() *assets.Entity {
	if g.object < 0 || g.object > 0xFFFF {
		return nil
	}
	return g.w.entity(uint16(g.object))
}

// dropSub deletes the child (and the port's link to a carry child).
func (g *gatherTask) dropSub() {
	if c, ok := g.sub.(*carryTask); ok && g.w.carries[g.unit] == c {
		delete(g.w.carries, g.unit)
	}
	g.sub = nil
}

func (g *gatherTask) run() int {
	w := g.w
	u := w.entity(g.unit)
	if u == nil {
		return 0
	}
	if o := g.obj(); o != nil && !o.Active {
		next := int32(-1)
		if g.retarget {
			next = w.findObject(Point{o.X, o.Y}, w.objClass(o))
		}
		g.object = next
		if next != -1 && u.Load == 0 {
			g.dropSub()
			g.stage = gatherStart
		}
	}
	if g.sub != nil {
		if g.object == -1 && g.stage != gatherCarry {
			g.dropSub()
			return 0
		}
		if d := g.sub.run(); d != 0 {
			return d
		}
		g.dropSub()
		switch g.stage {
		case gatherApproach:
			return g.arrived()
		case gatherCarry:
			if u.Load == 0 {
				if g.object == -1 {
					return 0
				}
				return g.nextTrip()
			}
			g.trips++
			if d, ok := g.toStorage(); ok {
				return d
			}
			return gatherWork
		case gatherHunt:
			return g.nextTrip()
		}
		return 0
	}
	o := g.obj()
	if o == nil {
		return 0
	}
	switch g.stage {
	case gatherStart:
		if u.Load == 0 {
			return g.nextTrip()
		}
		g.failed = true
		return 0
	case gatherTake:
		w.stopAnim(g.unit) // event 0x27
		o.Resource.Reserved -= g.reserved
		o.Load = floor0(o.Load - g.reserved)
		u.Cargo, u.Load = o.Cargo, u.Load+g.reserved
		w.setAnimState(g.unit, AnimCarry)
		g.reserved = 0
		w.depleted(o)
		if d, ok := g.toStorage(); ok {
			return d
		}
		return gatherWork
	case gatherWorking:
		return g.work(u, o)
	case gatherFace:
		return g.face(o)
	}
	return 0
}

func floor0(v int32) int32 {
	if v < 1 {
		return 0
	}
	return v
}

// work is stage 5: fell a standing object first, then a Hunter takes up to
// four units at once and any other unit claims one and works 100 ticks.
func (g *gatherTask) work(u, o *assets.Entity) int {
	if o.Resource.Standing {
		o.Resource.Standing = false
		// switch base art to felled MS0 (set 0) and play falling WO0 (set
		// 2) once.
		g.w.setAnimState(o.ID, 0)
		g.w.playAnimN(o.ID, AnimWork, 0)
		g.w.stopAnim(g.unit) // event 0x27 after the felling
		return gatherFell
	}
	g.stage = gatherTake
	if w := g.w; w.roleOf(u) != slotHunter {
		g.reserved = 1
		o.Resource.Reserved++
		g.w.playAnim(g.unit, g.w.workSet(g.unit)) // event 0x19
		return gatherWork
	}
	n := int32(hunterTake)
	if left := o.Load - o.Resource.Reserved; left < hunterTake {
		n = left
	}
	if n != 0 {
		o.Load = floor0(o.Load - n)
		u.Cargo, u.Load = o.Cargo, u.Load+n
		g.w.setAnimState(g.unit, AnimCarry)
	}
	d, _ := g.toStorage()
	g.reserved = 0
	g.w.depleted(o)
	return d
}

// face is stage 6: turn toward the object one step at a time (with .odb
// +0xC4), then work.
func (g *gatherTask) face(o *assets.Entity) int {
	w := g.w
	if mu := w.units[g.unit]; mu != nil {
		n := w.n()
		if want, ok := DirForStep(wrapDelta(o.X-mu.X, n), wrapDelta(o.Y-mu.Y, n)); ok {
			d := turnToward(&mu.Dir, want, mu.StepCost[0])
			if e := w.entity(g.unit); e != nil {
				e.Direction = mu.Dir // The original
			}
			if d != 0 {
				return d
			}
		}
	}
	g.stage = gatherWorking
	if o.Resource.Standing {
		w.playAnim(g.unit, AnimWork) // event 0x19, set 2 (the felling)
		return gatherWork
	}
	return 1
}

// nextTrip: approach the object again (stage 1), or hunt a guarded one
// (a live animal) with an attack child 0x08 (stage 7).
func (g *gatherTask) nextTrip() int {
	g.trips = 0
	o := g.obj()
	if o == nil {
		return 0
	}
	if o.Resource.Guarded {
		a := g.w.newAttack(g.unit, o.ID)
		a.retarget = true
		g.sub = a
		g.stage = gatherHunt
		return 1
	}
	g.sub = g.w.newApproach(g.unit, uint16(g.object))
	g.stage = gatherApproach
	return 1
}

// arrived is stage 1 after the approach or move child: next to a gatherable
// object turn to it; elsewhere walk to the first free cell of the spiral
// around it; an exhausted object is replaced (+0x38) or the task fails.
func (g *gatherTask) arrived() int {
	w := g.w
	o := g.obj()
	if o != nil && w.gatherable(o, w.objClass(o)) {
		mu := w.units[g.unit]
		if mu == nil {
			return 0
		}
		n := w.n()
		if abs(wrapDelta(o.X-mu.X, n)) < 2 && abs(wrapDelta(o.Y-mu.Y, n)) < 2 {
			g.stage = gatherFace
			return 1
		}
		if at, ok := w.spiralFree(Point{o.X, o.Y}); ok {
			w.startMove(g.unit, at)
		}
		g.sub = &moveChild{w, g.unit}
		return 1
	}
	if o != nil && g.retarget {
		if next := w.findObject(Point{o.X, o.Y}, w.objClass(o)); next != -1 {
			g.object = next
			g.stage = gatherStart
			return 1
		}
	}
	g.failed = true
	return 0
}

// toStorage is the delivery leg: a carry child (unit, 0, storage,
// 0, +0x2C, -1) to the nearest storage (from the
// unit's cell), stage 3, delay min(5 × +0x34, 25) + 2. Without a storage
// the stage becomes 2 and ok is false.
func (g *gatherTask) toStorage() (int, bool) {
	w := g.w
	u := w.entity(g.unit)
	st := int32(-1)
	if u != nil {
		st = w.nearestStorage(u)
	}
	if st == -1 {
		g.stage = gatherTake
		return 0, false
	}
	j := &carryJob{unit: g.unit, dest: st, source: -1, ref: -1, cargo: g.resource, collect: noResource}
	c := &carryTask{w: w, id: w.nextTaskID(), task: g.task, job: j, stage: 1, child: true}
	c.sub = w.newApproach(g.unit, uint16(st))
	g.sub = c
	w.carries[g.unit] = c
	g.stage = gatherCarry
	d := 5 * g.trips
	if d > 24 {
		d = 25
	}
	return int(d) + 2, true
}

// depleted updates the display stage after a take (wildlife.go yieldChanged).
func (w *World) depleted(o *assets.Entity) { w.yieldChanged(o) }

// removeObject takes an exhausted resource object off the map.
func (w *World) removeObject(o *assets.Entity) {
	o.Active = false
	n := w.n()
	if n > 0 {
		idx := wrap(o.Y, n)*n + wrap(o.X, n)
		if w.save.Cells[idx].Entity == o.ID {
			w.save.Cells[idx].Entity = assets.EmptyEntity
			delete(w.occ, idx)
		}
	}
	o.HasArt = false
	w.releaseID(o.ID)
	if w.OnEntityHidden != nil {
		w.OnEntityHidden(o.ID)
	}
}

// allocID is the id the original gives a new object: the head of the id
// table's free list. After a load the list holds every unused id
// ascending, so the first id is the save's lowest unused one
// (assets.Savegame.NextEntityID).
func (w *World) allocID() (uint16, bool) {
	w.buildFreeIDs()
	if len(w.freeIDs) == 0 {
		w.objectLimit()
		return 0, false
	}
	id := w.freeIDs[0]
	w.freeIDs = w.freeIDs[1:]
	return id, true
}

// releaseID: a freed id goes to the list's tail.
// [deviation] The object's entry stays in the save model (inactive) but is
// not written by World.Marshal (w.gone); ids come back only after all
// never-used ones, so a reuse is not modelled.
func (w *World) releaseID(id uint16) {
	w.buildFreeIDs()
	w.freeIDs = append(w.freeIDs, id)
	if i, ok := w.entIdx[id]; ok {
		if w.gone == nil {
			w.gone = map[int]bool{}
		}
		w.gone[i] = true
	}
}

func (w *World) buildFreeIDs() {
	if w.freeIDs != nil {
		return
	}
	used := make([]bool, 0xFFFF)
	for i := range w.save.Entities {
		if id := w.save.Entities[i].ID; id < 0xFFFF {
			used[id] = true
		}
	}
	w.freeIDs = make([]uint16, 0, 0xFFFF)
	for id := range used {
		if !used[id] {
			w.freeIDs = append(w.freeIDs, uint16(id))
		}
	}
}

// objClass is .odb +0xC0 of the entity's object.
func (w *World) objClass(e *assets.Entity) int32 {
	obj, _ := w.object(e.Layer, e.Slot)
	return int32(obj.Class)
}

// gatherable: a kind-2 object of the class with yield not all reserved
// (+0x3C != +0x54).
func (w *World) gatherable(e *assets.Entity, class int32) bool {
	return e.Kind == 2 && w.objClass(e) == class && e.Load != e.Resource.Reserved
}

// spiral visits the cells around c in the order of the jump tables: the
// centre, then ring r from (r,-r) along +y, -x, -y and +x (the start
// corner twice), until visit returns true or the rings run out. ring is
// the Chebyshev ring of the cell.
func spiral(c Point, rings int, visit func(p Point, ring int) bool) {
	if visit(c, 0) {
		return
	}
	for r := 1; r < rings; r++ {
		x, y := c.X+r, c.Y-r
		if visit(Point{x, y}, r) {
			return
		}
		for _, d := range [4][2]int{{0, 1}, {-1, 0}, {0, -1}, {1, 0}} {
			for k := 0; k < 2*r; k++ {
				x, y = x+d[0], y+d[1]
				if visit(Point{x, y}, r) {
					return
				}
			}
		}
	}
}

// findObject: the first cell entity in rings 0..9 that is gatherable,
// else -1.
func (w *World) findObject(from Point, class int32) int32 {
	n := w.n()
	found := int32(-1)
	spiral(from, searchRings, func(p Point, _ int) bool {
		id := w.save.Cells[wrap(p.Y, n)*n+wrap(p.X, n)].Entity
		if id == assets.EmptyEntity {
			return false
		}
		if e := w.entity(id); e != nil && w.gatherable(e, class) {
			found = int32(id)
			return true
		}
		return false
	})
	return found
}

// spiralFree is the stage-1 search: the first cell with the original &
// 0x3E == 0, i.e. no entity of any kind (the gatherer's own cell included)
// and walkable terrain.
// [inferred] Flag 0x20 is the port's water test. [deviation] The original
// search is unbounded; the port stops after the map's half width.
func (w *World) spiralFree(from Point) (Point, bool) {
	n := w.n()
	var at Point
	ok := false
	spiral(from, n/2+1, func(p Point, _ int) bool {
		p = Point{wrap(p.X, n), wrap(p.Y, n)}
		c := w.save.Cells[p.Y*n+p.X]
		if c.Entity != assets.EmptyEntity {
			return false
		}
		if w.tiles != nil && isWater(w.tiles.TerrainType(c.TileIndex())) {
			return false
		}
		at, ok = p, true
		return true
	})
	return at, ok
}

// restoreGather rebuilds a saved top-level gather task.
func (w *World) restoreGather(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 29 {
		return nil
	}
	unit := uint16(i32(r, 0))
	if _, ok := w.entityIndex(unit); !ok {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	g := w.gatherFromRecord(r, unit, t)
	g.bind(t)
	w.gathers[unit] = g
	return t
}

// gatherFromRecord rebuilds a saved gather record (unit, parent, object,
// stage, resource, +0x30, +0x34, u8 +0x38) with its child chain; t is the
// unit's task the gather and its carry child belong to (the gather's own,
// or the hunting task it is the child of).
func (w *World) gatherFromRecord(r *assets.TaskRecord, unit uint16, t *Task) *gatherTask {
	g := &gatherTask{w: w, id: r.ID, task: t, unit: unit, object: i32(r, 2), stage: int(i32(r, 3)),
		resource: i32(r, 4), reserved: i32(r, 5), trips: i32(r, 6), retarget: r.Payload[28] != 0}
	if c := r.Child; c != nil {
		switch c.Type {
		case 0x05:
			cc := w.carryFromRecord(c, unit)
			cc.task, cc.child = t, true
			g.sub = cc
			w.carries[unit] = cc
		case TaskAttack:
			if len(c.Payload) >= 28 {
				g.sub = w.attackFromRecord(c, unit)
			}
		default:
			g.sub = w.restoreChild(c, unit)
		}
	}
	return g
}
