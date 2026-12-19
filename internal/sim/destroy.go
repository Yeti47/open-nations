package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Building destruction: the building's zero-HP handler, which the
// original runs twice. The first call makes the collapse task 0x25, which sends the
// occupants out and counts down the collapse; its end calls the handler again,
// which removes the building and leaves Debris piles worth its stone.

const (
	TaskCollapse = 0x25

	// collapseWait is the run's return while occupants are still leaving,
	// collapseStep its return per collapse stage.
	collapseWait = 10
	collapseStep = 1
	// collapseSound is the sound table entry the original plays when a
	// collapse begins: = + 53*4.
	collapseSound = 53
	// finishedStages is the original's stage count for a finished or
	// deactivated building.
	finishedStages = 9

	debrisLayer   = 6
	debrisSlot    = 0x26 // "Debris": class 0, resource 2 (stone)
	debrisMinCap  = 3
	resourceStone = 2
)

// collapseTask is the 0x25 task in building +0x30: +0x24 stages, +0x28
// rubble, +0x30 the occupants it sent out.
type collapseTask struct {
	w        *World
	task     *Task
	building uint16
	parent   int32
	stages   int32
	rubble   int32
	leaving  []uint16
}

// destroyBuilding is the building's zero-HP handler.
func (w *World) destroyBuilding(id uint16) {
	b := w.entity(id)
	if b == nil {
		return
	}
	if c := w.collapses[id]; c != nil {
		w.removeBuilding(c)
		return
	}
	if !b.Active {
		return // already collapsing or gone
	}
	obj, _ := w.object(b.Layer, b.Slot)
	b.Active = false
	rubble := int32(obj.Costs[resourceStone])
	stages := int32(0)
	if b.BuildingState == assets.BuildingConstructing {
		if q := w.sites[id]; q != nil && w.roleOf(b) != slotTownHall && len(q.orders) > 0 {
			o := q.orders[0]
			for _, in := range o.inputs {
				if in[0] == resourceStone {
					rubble -= in[1]
					break
				}
			}
			rubble += b.Stock[resourceStone]
			if o.total != 0 {
				stages = (o.total - o.remaining) * 10 / o.total
			}
		}
		// [open] A site without a construction queue reads an
		// uninitialised stack slot; the port takes 0.
	} else {
		w.deactivate(b)
		stages = finishedStages
	}
	if t := w.buildingTask(id); t != nil {
		t.Dead = true // +0x18 only: a parked producer keeps +0x04 = 10
		w.dropBuildingTask(id)
	}
	c := &collapseTask{w: w, building: id, parent: noParent, stages: stages, rubble: rubble}
	// Display event 0x49: switch to BU0 set 0 at stages and play sound
	// table entry 53 at the building.
	b.Anim.Group = 0
	b.Frame = uint8(stages % buildStages)
	if w.OnSound != nil {
		w.OnSound(id, collapseSound)
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskCollapse}
	// every occupant is filed and sent out (send-out, flag 0).
	for {
		b = w.entity(id)
		if b == nil || len(b.Occupants) == 0 {
			break
		}
		u := uint16(b.Occupants[0])
		c.leaving = append(c.leaving, u)
		w.sendOut(u, id)
	}
	c.bind(t)
	w.sched.Schedule(t, 0) // the random delay's test is never taken
}

func (c *collapseTask) bind(t *Task) {
	c.task = t
	t.Run = c.run
	t.Save = c.save
	t.Free = func() {
		if c.w.collapses[c.building] == c {
			delete(c.w.collapses, c.building)
		}
	}
	if c.w.collapses == nil {
		c.w.collapses = map[uint16]*collapseTask{}
	}
	c.w.collapses[c.building] = c
}

// save is the 0x25's save slot: building, parent, stages, rubble,
// leaving occupant count and ids.
func (c *collapseTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(c.building))
	r.i32(c.parent)
	r.i32(c.stages)
	r.i32(c.rubble)
	r.i32(int32(len(c.leaving)))
	for _, u := range c.leaving {
		r.i32(int32(u))
	}
	rec.Payload = r
}

// restoreCollapse rebuilds a saved 0x25 task.
func (w *World) restoreCollapse(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 20 || st.Dead {
		return t
	}
	bid := i32(r, 0)
	if bid < 0 || bid > 0xFFFF {
		return nil
	}
	cnt := int(r.U32(16))
	if len(r.Payload) < 20+cnt*4 {
		return nil
	}
	c := &collapseTask{
		w:        w,
		building: uint16(bid),
		parent:   i32(r, 1),
		stages:   i32(r, 2),
		rubble:   i32(r, 3),
	}
	for i := 0; i < cnt; i++ {
		if uid := i32(r, 5+i); uid >= 0 && uid <= 0xFFFF {
			c.leaving = append(c.leaving, uint16(uid))
		}
	}
	c.bind(t)
	return t
}

// run steps a building's collapse (0x25).
func (c *collapseTask) run() int {
	w := c.w
	kept := c.leaving[:0]
	for _, u := range c.leaving {
		if w.leaving[u] != nil {
			kept = append(kept, u)
		}
	}
	c.leaving = kept
	if len(c.leaving) != 0 {
		return collapseWait
	}
	if c.stages == 0 {
		w.destroyBuilding(c.building)
		return 0
	}
	c.stages-- // view event 0x4A: step collapse stage down
	if b := w.entity(c.building); b != nil {
		b.Frame = uint8((int(b.Frame) + buildStages - 1) % buildStages)
	}
	return collapseStep
}

// removeBuilding is the original's second call; a Town hall destroys its
// city (step 4, citydestroy.go). The destroyed event 0x55 is executed
// for its territory effect only (shrinkTerritory); a founded city's
// owner gets message 0x50.
// [deviation] The players' +0x23C lists are not kept.
func (w *World) removeBuilding(c *collapseTask) {
	id := c.building
	b := w.entity(id)
	if b == nil {
		return
	}
	w.scriptEntityEvent(ScriptBuildingDestroyed, b) // [enhancement] sim_scripts: as it was
	delete(w.collapses, id)
	p, city, ok := w.ownerCity(b)
	if ok && city.Founded {
		w.message(p, MsgPulledDown, 0, b.X, b.Y)
	}
	for _, wid := range b.WorkerList {
		u := w.entity(uint16(wid))
		if u == nil || !u.Active {
			continue
		}
		u.Unit.Workplace = -1 // The original
		if ok {
			city.ResidentList = append(city.ResidentList, wid)
		}
	}
	b.WorkerList = nil
	if ok {
		city.SetSlot(b.Slot, removeID(city.Slot(b.Slot), uint32(id)))
		if w.roleOf(b) == slotTownHall {
			w.destroyCity(p, city)
			if b = w.entity(id); b == nil {
				return
			}
		}
		if b.BuildingState == assets.BuildingConstructing {
			city.Constructing--
		} else {
			city.Finished--
		}
	}
	// The original and the destructor: off the map, id freed.
	b.Active = false
	x0, y0, x1, y1 := w.footprint(b)
	n := w.n()
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			idx := wrap(y, n)*n + wrap(x, n)
			if w.save.Cells[idx].Entity == id {
				w.save.Cells[idx].Entity = assets.EmptyEntity
				delete(w.occ, idx)
			}
		}
	}
	b.HasArt = false
	if b.CityID >= 0 {
		w.shrinkTerritory(uint32(b.CityID), b.X, b.Y) // event 0x55, +0x1F = 0
	}
	delete(w.doors, id)
	w.releaseID(id)
	if w.OnEntityHidden != nil {
		w.OnEntityHidden(id)
	}
	founded := ok && city.Founded
	w.spreadDebris(b, c.rubble, func(d uint16) {
		if founded {
			w.postJobIn(p, city, d, 3, 1)
		}
	})
}

// spreadDebris: x offsets 0..-(cols-1) outer, y offsets 0..-(rows-1)
// inner, chunk = max(rubble/(rows*cols), 3) (rubble itself when it is 2 or
// less).
func (w *World) spreadDebris(b *assets.Entity, rubble int32, posted func(uint16)) {
	if rubble == 0 {
		return
	}
	obj, _ := w.object(b.Layer, b.Slot)
	rows, cols := int32(max(obj.Rows, 1)), int32(max(obj.Cols, 1))
	chunk := rubble / (rows * cols)
	if chunk < 3 {
		chunk = rubble
		if rubble > 2 {
			chunk = 3
		}
	}
	n := w.n()
	var last *assets.Entity
	for dx := int32(0); dx > -cols; dx-- {
		for dy := int32(0); dy > -rows; dy-- {
			if rubble <= 0 {
				continue
			}
			chunk = min(chunk, rubble)
			at := Point{wrap(b.X+int(dx), n), wrap(b.Y+int(dy), n)}
			id, ok := w.placeDebris(at, chunk)
			if !ok {
				return
			}
			rubble -= chunk
			posted(id)
			last = w.entity(id)
		}
	}
	if rubble != 0 && last != nil {
		last.Resource.Capacity = rubble
	}
}

// placeDebris creates a Debris object (class 0: no task; removable, so
// the take of its last unit removes it) with yield chunk and capacity
// max(chunk, 3).
// [deviation] Its display stage is not set.
func (w *World) placeDebris(at Point, chunk int32) (uint16, bool) {
	obj, ok := w.object(debrisLayer, debrisSlot)
	if !ok {
		return 0, false
	}
	id, ok := w.allocID()
	if !ok {
		return 0, false
	}
	capacity := chunk
	if chunk < 4 {
		capacity = debrisMinCap
	}
	n := w.n()
	idx := at.Y*n + at.X
	e := assets.Entity{ID: id, Kind: 2, Sub: subStatic, X: at.X, Y: at.Y, Z: int(w.save.Cells[idx].Height), W: 1, H: 1,
		Layer: debrisLayer, Slot: debrisSlot, Owner: -1, CityID: -1, BuildingState: -1,
		Active: true, HasArt: true, BodyDecoded: true, HP: obj.MaxHP,
		Cargo: obj.ProductionID, Load: chunk,
		Resource: assets.ResourceState{Task: -1, Removable: true, Capacity: capacity},
		Unit:     assets.UnitState{Task: -1, Job: -1, Target: -1, Workplace: -1}}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	w.save.Cells[idx].Entity = id
	w.occ[idx] = id
	w.setYieldStage(w.entity(id))
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
	return id, true
}
