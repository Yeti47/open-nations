package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Staffing, population growth and leaving buildings.

const (
	staffingPeriod = 0x257 //  returns 599 while short of workers
	leaveFirstWait = 10    // the original's delay and the first run's return
	leaveRetry     = 5     // The original while the exit cell is taken
	leaveAttempts  = 5     // runs before it searches for another cell
)

// msvcRand is the CRT rand() (state).
// [deviation] The original seeds it with time(NULL) and does not save it;
// the port starts from the CRT default seed 1 unless Seed is called.
type msvcRand struct {
	state uint32
	// tap, when set, sees every draw in order (the RNG tape replay).
	tap func(int32)
	// feed, when set, supplies the values instead of the LCG (a sim-only
	// tape replay: the original's presentation draws are removed first).
	feed func() int32
}

func (r *msvcRand) next() int32 {
	var v int32
	if r.feed != nil {
		v = r.feed()
	} else {
		r.state = r.state*0x343FD + 0x269EC3
		v = int32((r.state >> 16) & 0x7FFF)
	}
	if r.tap != nil {
		r.tap(v)
	}
	return v
}

// Seed sets the rand() state (srand).
func (w *World) Seed(seed uint32) { w.rng.state = seed }

// staffingTask is the type-0x0A task: task +0x1C is the building.
type staffingTask struct {
	building uint16
	task     *Task
}

// leaveTask is the type-0x0D task: unit +0x1C, building +0x2C, run count +0x24.
type leaveTask struct {
	unit, building uint16
	runs           int
	// parked is leave +0x20, the unit's task parked (+0x04 = 5) while it
	// leaves; parkedID is its saved id until the restore resolves it.
	parked   *Task
	parkedID int32
	// player is leave +0x28, the slot-8 flag the original receives: set
	// only when the player sends the unit out.
	player bool
}

// save is the leave's save slot: unit, the parked task +0x20, runs
// +0x24, u8 +0x28, building +0x2C.
func (lt *leaveTask) save(rec *assets.TaskRecord) {
	parked := lt.parkedID
	if lt.parked != nil {
		parked = lt.parked.ID
	}
	var r recWriter
	r.i32(int32(lt.unit))
	r.i32(parked)
	r.i32(int32(lt.runs))
	r = append(r, boolU8(lt.player))
	r.i32(int32(lt.building))
	rec.Payload = r
}

// entityIndex returns the save index of an entity id.
func (w *World) entityIndex(id uint16) (int, bool) {
	if i, ok := w.entIdx[id]; ok && i < len(w.save.Entities) && w.save.Entities[i].ID == id {
		return i, true
	}
	for i := range w.save.Entities {
		if w.save.Entities[i].ID == id {
			w.entIdx[id] = i
			return i, true
		}
	}
	return 0, false
}

// ownerCity resolves an owned entity's player and city (+0x4C/+0x50).
func (w *World) ownerCity(e *assets.Entity) (*assets.PlayerState, *assets.CityState, bool) {
	p, ok := w.save.PlayerByID(int(e.Owner))
	if !ok {
		return nil, nil, false
	}
	c, ok := p.CityByID(e.CityID)
	return p, c, ok
}

// runStaffing runs a building's staffing task.
func (w *World) runStaffing(t *staffingTask) int {
	bi, ok := w.entityIndex(t.building)
	if !ok || w.objects == nil {
		return 0
	}
	b := &w.save.Entities[bi]
	obj, ok := w.object(b.Layer, b.Slot)
	if !ok {
		return 0
	}
	p, c, ok := w.ownerCity(b)
	if !ok {
		return 0
	}
	w.hire(b, obj, c)
	if b.Workers >= obj.MaxWorkers {
		return 0
	}
	if !w.growthRoll(c) {
		return staffingPeriod
	}
	w.createResident(p, c, t.building, SlotTransporter)
	return staffingPeriod
}

// hire: fill the building's workers from the unemployed queue +0x4E0
// (saved as ResidentList), dropping inactive entries.
func (w *World) hire(b *assets.Entity, obj assets.ODBObject, c *assets.CityState) {
	for len(c.ResidentList) != 0 && b.Workers < obj.MaxWorkers {
		var hire int = -1
		for len(c.ResidentList) != 0 && hire < 0 {
			id := c.ResidentList[0]
			c.ResidentList = c.ResidentList[1:]
			if id > 0xFFFF {
				continue
			}
			if ui, ok := w.entityIndex(uint16(id)); ok && w.save.Entities[ui].Active {
				hire = ui
			}
		}
		if hire < 0 {
			break
		}
		w.save.Entities[hire].Unit.Workplace = int32(b.ID)
		b.WorkerList = append(b.WorkerList, uint32(w.save.Entities[hire].ID))
		b.Workers++
	}
}

// growthRoll is the birth gate: always births at motivation 80 or more, else
// only when rand() % (10 - m/10) == 0.
func (w *World) growthRoll(c *assets.CityState) bool {
	m := c.Motivation[4]
	return m >= 80 || w.rng.next()%(10-m/10) == 0
}

// createResident creates a unit born inside building id, then recomputes
// the city's wishes.
//
// [deviation] The Criminal's type-0x17 task, city +0x38 and owner +0x14 are
// not updated.
func (w *World) createResident(p *assets.PlayerState, c *assets.CityState, building uint16, slot int) {
	bi, ok := w.entityIndex(building)
	if !ok {
		return
	}
	b := &w.save.Entities[bi]
	obj, ok := w.object(b.Layer, b.Slot)
	if !ok || obj.MaxWorkers == b.Workers {
		return
	}
	b.Workers++
	if c.Residents != 0 {
		n := int32(36)
		if !p.AI {
			n = 9
			if c.Motivation[4] >= 90 {
				n = 18
			}
		}
		if c.Residents%n == 0 {
			slot = SlotCriminal
		}
	}
	id, ok := w.allocID()
	if !ok {
		return
	}
	uobj, _ := w.object(int(p.ID), slot)
	n := w.n()
	x, y := wrap(b.X+int(obj.DoorDX), n), wrap(b.Y+int(obj.DoorDY), n)
	workplace := int32(-1)
	if obj.MaxWorkers != 0 {
		workplace = int32(b.ID)
	}
	e := assets.Entity{ID: id, Kind: 0, Sub: subUnit, X: x, Y: y, Z: b.Z, W: 1, H: 1,
		Layer: int(p.ID), Slot: slot, Owner: p.ID, CityID: c.ID, BuildingState: -1,
		Active: true, HP: uobj.MaxHP, BodyDecoded: true,
		Unit: assets.UnitState{Active: true, Task: -1, Job: 0, Target: int32(b.ID), Workplace: workplace}}
	b.Occupants = append(b.Occupants, uint32(id))
	if workplace != -1 {
		b.WorkerList = append(b.WorkerList, uint32(id))
	}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	c.AddToSlot(slot, uint32(id))
	c.Residents++
	c.Population++
	w.recomputeWishes(p, c)
	if w.role(slot) == SlotCriminal {
		w.startCriminal(id) // a Criminal gets its 0x17
	}
	w.scriptEntityEvent(ScriptUnitCreated, w.entity(id)) // [enhancement] sim_scripts
	if !w.isResident(slot, obj) && obj.Class != 6 {
		w.sendOut(id, building)
	}
}

// sendOut is the building's send-out method with flag 0, as every
// game-side caller passes it: drop the unit from the occupant list and
// queue its type-0x0D task.
func (w *World) sendOut(unit, building uint16) { w.sendOutFlag(unit, building, false) }

// sendOutFlag sends unit out of building b; flag becomes leave +0x28.
func (w *World) sendOutFlag(unit, building uint16, player bool) {
	if bi, ok := w.entityIndex(building); ok {
		b := &w.save.Entities[bi]
		for i, o := range b.Occupants {
			if o == uint32(unit) {
				b.Occupants = append(b.Occupants[:i:i], b.Occupants[i+1:]...)
				break
			}
		}
	}
	// The unit's running task is parked under the leave task (+0x04 = 5,
	// leave +0x20).
	lt := &leaveTask{unit: unit, building: building, player: player, parkedID: -1}
	if t := w.currentTask(unit); t != nil {
		t.Override = assignDelay
		w.freeze(t)
		lt.parked = t
	}
	w.leaving[unit] = lt
	t := &Task{ID: w.nextTaskID(), Type: 0x0D, Save: lt.save}
	t.Run = func() int { return w.runLeave(lt) }
	w.sched.Schedule(t, leaveFirstWait)
}

// runLeave runs a leave task for a building.
// [deviation] Occupants of the exit cell are not asked to step aside
// (type 0x0F); the port waits and then uses nearestFree.
func (w *World) runLeave(t *leaveTask) int {
	t.runs++
	bi, ok := w.entityIndex(t.building)
	if !ok {
		delete(w.leaving, t.unit)
		return 0
	}
	b := &w.save.Entities[bi]
	if t.runs == 1 && b.Kind == 1 {
		w.doorIn(b) // event 0x2B
		return leaveFirstWait
	}
	obj, _ := w.object(b.Layer, b.Slot)
	n := w.n()
	exit := Point{wrap(b.X+int(obj.DoorDX), n), wrap(b.Y+int(obj.DoorDY), n)}
	if w.save.Cells[exit.Y*n+exit.X].Entity != assets.EmptyEntity {
		if t.runs < leaveAttempts {
			return leaveRetry
		}
		p, ok := w.nearestFree(exit, t.unit)
		if !ok {
			return leaveRetry
		}
		exit = p
	}
	delete(w.leaving, t.unit)
	w.depart(b, t.unit, exit, t.player)
	// [inferred] the parked task resumes once the unit stands outside; a
	// parked task that already finished (+0x18) is then deleted.
	if t.parked != nil {
		t.parked.Override = 0
		t.parked.frozenRec = nil
	} else if e := w.entity(t.unit); e != nil && w.currentTask(t.unit) == nil {
		// The base destructor the original gives +0x30 the parked task:
		// an arrived go-to left dead inside the building (never in the
		// port's maps) is deleted with it, so the unit has no task.
		e.Unit.Task = -1
	}
	return 0
}

// place is the building's place-out method as far as decoded: the unit
// stands on the cell and becomes a drawn, movable unit.
func (w *World) place(id uint16, at Point, z int) {
	ui, ok := w.entityIndex(id)
	if !ok {
		return
	}
	e := &w.save.Entities[ui]
	e.X, e.Y, e.Z = at.X, at.Y, z
	e.Unit.Target = -1
	idx := at.Y*w.n() + at.X
	w.save.Cells[idx].Entity = id
	w.save.Cells[idx].Fog |= fogAnchor
	w.occ[idx] = id
	e.HasArt = true
	w.unitReveal(e)
	w.applyRoadWear(e, at.X, at.Y)
	w.setAnimState(id, carryState(e.Load)) // The original
	cost := defaultStepCost
	if w.objects != nil {
		if o, ok := w.object(e.Layer, e.Slot); ok && o.StepCost[0] > 0 {
			cost = o.StepCost
		}
	}
	w.units[id] = &Unit{ID: id, X: at.X, Y: at.Y, Z: z, Dir: e.Direction,
		FrameCount: 1, StepCost: cost, ReadyTick: w.tick}
	w.order = append(w.order, id)
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
}

// restoreStaffing rebuilds a saved type-0x0A task.
func (w *World) restoreStaffing(st assets.SchedTask) *Task {
	if st.Entity < 0 || st.Entity > 0xFFFF {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	w.bindStaffing(&staffingTask{building: uint16(st.Entity)}, t)
	return t
}

// bindStaffing links a staffing task to its building's +0x30.
func (w *World) bindStaffing(s *staffingTask, t *Task) {
	s.task = t
	t.Run = func() int { return w.runStaffing(s) }
	t.Save = func(rec *assets.TaskRecord) { // building, parent
		var r recWriter
		r.i32(int32(s.building))
		r.i32(noParent)
		rec.Payload = r
	}
	t.Free = func() {
		if w.staffings[s.building] == s {
			delete(w.staffings, s.building)
		}
	}
	w.staffings[s.building] = s
}
