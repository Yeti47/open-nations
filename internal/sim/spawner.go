package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The spawner 0x22, the planting task 0x21 and the pile ripening 0x1D
// ("Pile creation and ripening").

// Task types.
const (
	TaskSpawner  = 0x22
	TaskPlanting = 0x21
	TaskRipening = 0x1D
)

const (
	spawnerResident = 100 // the & 4 resident's spawner
	spawnerHousing  = 299 // a Transporter in a & 8 building

	// Resident slots .odb +0xD8 the original branches on.
	slotDiplomat = 0x0D
	slotGrower   = 0x0E
	slotNews     = 0x14
	slotPolice   = 0x15

	// pileRadius and pileLimit: the original and the "< 10" of the
	// grower branch, which otherwise returns 99.
	pileRadius = 6
	pileLimit  = 10
	pileSlots  = 4 // .odb +0x11C + rand() % 4
	growerIdle = 99

	plantWork    = 50  // stage 1's return
	plantRepeats = 100 // event 0x19 +0x11 of stage 1
	plantMask    = 0x17F
	plantSteep   = 0x40 // the 3×3 height span exceeds 64
	plantRings   = 2    // The original

	ripenPeriod = 599 // the original's delay and the original's return

	pileLayer = 6 // The original
)

// spawnerTask is the type-0x22 task held in building +0x30.
type spawnerTask struct {
	w        *World
	task     *Task
	building uint16
}

// startSpawner stores a new spawner in b +0x30 (marking an old one dead)
// and queues it.
func (w *World) startSpawner(b uint16, delay int) {
	if old := w.spawners[b]; old != nil {
		old.task.Dead = true
	}
	s := &spawnerTask{w: w, building: b}
	t := &Task{ID: w.nextTaskID(), Type: TaskSpawner}
	s.bind(t)
	w.spawners[b] = s
	w.sched.Schedule(t, delay)
}

func (s *spawnerTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) { // building, parent
		var r recWriter
		r.i32(int32(s.building))
		r.i32(noParent)
		rec.Payload = r
	}
	s.task = t
	t.Run = s.run
	t.Free = func() {
		// b +0x30 gets the task's parent (none) back.
		if s.w.spawners[s.building] == s {
			delete(s.w.spawners, s.building)
		}
	}
}

// holdsTask reports whether building +0x30 holds a task as far as the port
// tracks it: a spawner, staffing, construction, training or production.
func (w *World) holdsTask(b uint16) bool {
	return w.spawners[b] != nil || w.staffings[b] != nil || w.sites[b] != nil ||
		w.trainings[b] != nil || w.productions[b] != nil || w.collapses[b] != nil ||
		w.towers[b] != nil
}

// run steps the spawner (0x22).
//
// With no dwellings, the news branch also leaves a first occupant that
// still holds a task as it is; the original re-queues that task (delay 1)
// and sends the unit out.
func (s *spawnerTask) run() int {
	w := s.w
	b := w.entity(s.building)
	if b == nil {
		return 0
	}
	obj, _ := w.object(b.Layer, b.Slot)
	if len(b.Occupants) == 0 {
		return 0
	}
	switch int32(w.role(int(obj.ResidentSlot))) {
	case slotDiplomat:
		var out []uint16
		for _, id := range b.Occupants {
			if u := w.entity(uint16(id)); u != nil && u.Layer != b.Layer {
				out = append(out, u.ID)
			}
		}
		for _, id := range out {
			w.sendOut(id, b.ID)
		}
		return 0
	case slotGrower:
		return s.plant(b)
	case slotNews:
		// The first occupant (no slot check) starts a round when the city
		// has dwellings.
		u := w.entity(uint16(b.Occupants[0]))
		if u == nil {
			return spawnerHousing
		}
		if _, c, ok := w.ownerCity(u); ok {
			if small, large := w.dwellings(c); len(small)+len(large) != 0 {
				w.startNews(u, b.ID)
				return 0
			}
		}
		return spawnerHousing
	case slotPolice:
		return s.police(b)
	}
	var tr *assets.Entity
	for _, id := range b.Occupants {
		if u := w.entity(uint16(id)); u != nil && w.roleOf(u) == SlotTransporter {
			tr = u
		}
	}
	if tr == nil {
		return 0
	}
	w.killTask(tr)
	w.sendOut(tr.ID, b.ID)
	if b = w.entity(s.building); b != nil && len(b.Occupants) != 0 {
		return spawnerHousing
	}
	return 0
}

// killTask is the spawner's "+0x30 +0x18 = 1, +0x30 = 0" on a unit.
// [deviation] As for every retired task (World.retire), +0x04 is cleared so
// the port's run loop deletes the dead task; the original keeps a parked
// one in the ring for good.
func (w *World) killTask(u *assets.Entity) {
	w.retire(u.ID)
	u.Unit.Task = -1
}

// plant is the grower branch: count the piles of the first occupant's kind
// within the disc of radius 6, and below 10 send it out planting.
func (s *spawnerTask) plant(b *assets.Entity) int {
	w := s.w
	u := w.entity(uint16(b.Occupants[0]))
	if u == nil {
		return growerIdle
	}
	uo, _ := w.object(u.Layer, u.Slot)
	first := uo.ProductionID
	if w.countPiles(Point{b.X, b.Y}, first) >= pileLimit {
		return growerIdle
	}
	w.killTask(u)
	p := &plantingTask{w: w, unit: u.ID, building: b.ID,
		slot: first + w.rng.next()%pileSlots, at: [3]int{-1, -1, -1}}
	t := &Task{ID: w.nextTaskID(), Type: TaskPlanting}
	p.bind(t)
	w.plantings[u.ID] = p
	u.Unit.Task = t.ID
	w.sched.Schedule(t, 1)
	w.sendOut(u.ID, b.ID)
	return 0
}

// countPiles counts the kind-2 objects of city c by .odb +0xA8 in
// [first, first+4).
func (w *World) countPiles(c Point, first int32) int {
	n := w.n()
	count := 0
	for dy := -pileRadius; dy <= pileRadius; dy++ {
		for dx := -pileRadius; dx <= pileRadius; dx++ {
			if dx*dx+dy*dy >= pileRadius*pileRadius {
				continue
			}
			id := w.save.Cells[wrap(c.Y+dy, n)*n+wrap(c.X+dx, n)].Entity
			if id == assets.EmptyEntity {
				continue
			}
			e := w.entity(id)
			if e != nil && e.Kind == 2 && int32(e.Slot) >= first && int32(e.Slot) < first+pileSlots {
				count++
			}
		}
	}
	return count
}

// plantingTask is the type-0x21 task in the grower's +0x30.
type plantingTask struct {
	w        *World
	task     *Task
	unit     uint16
	building uint16 // +0x30
	stage    int    // +0x24
	placed   bool   // +0x28
	slot     int32  // +0x2C
	at       [3]int // +0x34..+0x3C, -1 until stage 1
	sub      child
}

func (p *plantingTask) bind(t *Task) {
	p.task = t
	t.Run = p.run
	t.Save = p.save
	t.Free = func() {
		p.free()
		if p.w.plantings[p.unit] == p {
			delete(p.w.plantings, p.unit)
			if u := p.w.entity(p.unit); u != nil && u.Unit.Task == t.ID {
				u.Unit.Task = -1
			}
		}
	}
}

// save is the 0x21's save slot: unit, parent, stage +0x24, u8 +0x28,
// pile slot +0x2C, cell +0x34..+0x3C, building +0x30, then the child.
func (p *plantingTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(p.unit))
	r.i32(noParent)
	r.i32(int32(p.stage))
	r = append(r, boolU8(p.placed))
	r.i32(p.slot)
	for _, v := range p.at {
		r.i32(int32(v))
	}
	r.i32(int32(p.building))
	rec.Payload = r
	rec.Child = p.w.childRecords(p.sub, p.unit)
}

// free: a planting killed in its work stage (2) stops the work loop (event
// 0x27); one that did not finish (stage != 4), whose child still runs or
// whose grower died leaves the grower's building without its resident and
// deactivated, and a dead grower is re-requested. Finished plantings are
// the original's stage-4 leftovers and change nothing.
func (p *plantingTask) free() {
	w := p.w
	if p.stage == 2 {
		w.stopAnim(p.unit)
	}
	u, b := w.entity(p.unit), w.entity(p.building)
	dead := u == nil || !u.Active
	if b == nil || !(dead || p.sub != nil || p.stage != 4) {
		return
	}
	w.clearResident(b)
	w.deactivate(b)
	if dead {
		w.requestReplacement(u, p.building)
	}
}

// run steps the planting (0x21).
func (p *plantingTask) run() int {
	w := p.w
	if p.stage == 4 {
		return 0
	}
	b, u := w.entity(p.building), w.entity(p.unit)
	if b == nil || !b.Active || u == nil || !u.Active {
		return 0
	}
	busy := 0
	if p.sub != nil {
		if busy = p.sub.run(); busy == 0 {
			p.sub = nil
		}
	}
	if p.stage == 3 && !p.placed {
		if u = w.entity(p.unit); u != nil && (u.X != p.at[0] || u.Y != p.at[1]) {
			p.placed = true
			if w.cellFlags(p.at[0], p.at[1])&hopMask == 0 {
				w.createPile(p.at, p.slot, p.building)
			}
		}
	}
	if busy != 0 {
		return busy
	}
	switch p.stage {
	case 0:
		return p.pickCell(b)
	case 1:
		if u = w.entity(p.unit); u != nil {
			p.at = [3]int{u.X, u.Y, u.Z}
		}
		w.playAnimN(p.unit, AnimWork, plantRepeats) // event 0x19
		p.stage = 2
		return plantWork
	case 2:
		p.sub = w.newApproach(p.unit, p.building)
		p.stage = 3
		return 1
	case 3:
		p.stage = 4
		return 0
	}
	return 0
}

// pickCell is stage 0: a random cell beside the building, then the first
// cell of the 2-ring spiral the original accepts.
func (p *plantingTask) pickCell(b *assets.Entity) int {
	w := p.w
	n := w.n()
	off := func() int {
		if w.rng.next()&1 == 0 {
			return int(w.rng.next() % 3)
		}
		return -int(w.rng.next()%3) - 2
	}
	c := Point{wrap(b.X+off(), n), 0}
	c.Y = wrap(b.Y+off(), n)
	var at Point
	found := false
	spiral(c, plantRings, func(q Point, _ int) bool {
		q = Point{wrap(q.X, n), wrap(q.Y, n)}
		if w.placeFlags(q)&plantMask != 0 {
			return false
		}
		at, found = q, true
		return true
	})
	if !found {
		p.stage, p.placed = 2, true
		return 1
	}
	w.startMove(p.unit, at)
	p.sub = &moveChild{w, p.unit}
	p.stage = 1
	return 1
}

// placeFlags is the placement test for a 1×1 object: the cell's flags plus 0x40
// when its eight neighbours span more than 64 height units.
func (w *World) placeFlags(c Point) uint32 {
	n := w.n()
	f := w.cellFlags(c.X, c.Y)
	lo, hi := 0xFFFF, 0
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx == 0 && dy == 0 {
				continue
			}
			h := int(w.save.Cells[wrap(c.Y+dy, n)*n+wrap(c.X+dx, n)].Height)
			lo, hi = min(lo, h), max(hi, h)
		}
	}
	if hi-lo > 0x40 {
		f |= plantSteep
	}
	return f
}

// createPile creates a pile (classes 10..12) and posts it as a gather job
// in b's city.
// [deviation] Other classes are never planted and not modelled; the pile's
// UI creation event 0x15 is the OnEntityPlaced callback.
func (w *World) createPile(at [3]int, slot int32, building uint16) {
	obj, ok := w.object(pileLayer, int(slot))
	if !ok {
		return
	}
	id, ok := w.allocID()
	if !ok {
		return
	}
	r := &ripeningTask{w: w, object: id, count: 1, ripen: true}
	t := &Task{ID: w.nextTaskID(), Type: TaskRipening}
	r.bind(t)
	e := assets.Entity{ID: id, Kind: 2, Sub: subStatic, X: at[0], Y: at[1], Z: at[2], W: 1, H: 1,
		Layer: pileLayer, Slot: int(slot), Owner: -1, CityID: -1, BuildingState: -1,
		Active: true, HasArt: true, BodyDecoded: true, HP: obj.MaxHP,
		Cargo: obj.ProductionID, Load: 0,
		Anim:     assets.Anim{Group: 1},
		Resource: assets.ResourceState{Task: t.ID, Removable: true, Capacity: obj.Production},
		Unit:     assets.UnitState{Task: -1, Job: -1, Target: -1, Workplace: -1}}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	idx := at[1]*w.n() + at[0]
	w.save.Cells[idx].Entity = id
	w.occ[idx] = id
	w.sched.Schedule(t, ripenPeriod)
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
	if b := w.entity(building); b != nil {
		if p, c, ok := w.ownerCity(b); ok {
			w.postJobIn(p, c, id, 3, 1)
		}
	}
}

// ripeningTask is the type-0x1D task in a pile's +0x30.
type ripeningTask struct {
	w      *World
	object uint16
	count  int32 // +0x24
	ripen  bool  // +0x28
}

func (r *ripeningTask) bind(t *Task) {
	t.Run = r.run
	t.Save = func(rec *assets.TaskRecord) {
		var b recWriter
		b.i32(int32(r.object))
		b.i32(noParent)
		b.i32(r.count)
		rec.Payload = append(b, boolU8(r.ripen))
	}
	t.Free = func() {
		// the object's +0x30 gets the parent (none) back.
		if o := r.w.entity(r.object); o != nil && o.Resource.Task == t.ID {
			o.Resource.Task = -1
		}
	}
}

// run: after the count, the original ripens a pile (+0x28 set) or the
// original grows a sapling one stage (wildlife.go).
func (r *ripeningTask) run() int {
	if r.count--; r.count != 0 {
		return ripenPeriod
	}
	if !r.ripen {
		r.count = 1
		if o := r.w.entity(r.object); o != nil && r.w.grow(o) {
			return 0
		}
		return ripenPeriod
	}
	if o := r.w.entity(r.object); o != nil {
		r.w.ripen(o)
	}
	return 0
}

// ripen: the object becomes gatherable (yield 1), its display state
// +0x40 returns to 0 (event 7) and event 0x19 plays set 1 once.
func (w *World) ripen(o *assets.Entity) {
	o.Resource.Removable, o.Resource.Standing = true, false
	o.Load = 1
	o.Anim.Group, o.Anim.Base = 0, 0
	w.playAnimN(o.ID, AnimWorkAlt, 0)
}

// restoreSpawner rebuilds a saved 0x22 (building id, parent).
func (w *World) restoreSpawner(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 4 {
		return nil
	}
	b := uint16(i32(r, 0))
	if w.entity(b) == nil {
		return nil
	}
	s := &spawnerTask{w: w, building: b}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	s.bind(t)
	w.spawners[b] = s
	return t
}

// restorePlanting rebuilds a saved 0x21 (unit, parent, stage, u8 placed,
// slot, cell x/y/z, building; the child). A finished one (stage 4) is the
// original's dead leftover and stays inert in the ring.
func (w *World) restorePlanting(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 33 {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	unit := uint16(i32(r, 0))
	stage := int(i32(r, 2))
	if stage == 4 || st.Dead || w.entity(unit) == nil {
		return t
	}
	pl := r.Payload
	p := &plantingTask{w: w, unit: unit, stage: stage, placed: pl[12] != 0,
		slot:     int32(u32le(pl[13:17])),
		at:       [3]int{int(int32(u32le(pl[17:21]))), int(int32(u32le(pl[21:25]))), int(int32(u32le(pl[25:29])))},
		building: uint16(u32le(pl[29:33]))}
	p.sub = w.restoreChild(r.Child, unit)
	p.bind(t)
	w.plantings[unit] = p
	return t
}

// restoreRipening rebuilds a saved 0x1D (object, parent, +0x24, u8
// +0x28: ripening a pile, else growing a sapling).
func (w *World) restoreRipening(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 13 {
		return nil
	}
	rt := &ripeningTask{w: w, object: uint16(i32(r, 0)), count: i32(r, 2), ripen: r.Payload[12] != 0}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	rt.bind(t)
	return t
}

// police is the Police branch (slot 0x15): for every active Criminal of the
// building's city that is outside, the last Police occupant gets a hunt
// (the earlier ones are killed); the Policeman is sent out and the spawner
// returns 0. With nobody sent it returns 50.
func (s *spawnerTask) police(b *assets.Entity) int {
	w := s.w
	_, c, ok := w.ownerCity(b)
	if !ok {
		return policeIdle
	}
	var cop uint16
	have := false
	for _, id := range w.roleList(c, SlotCriminal) {
		cr := w.entity(uint16(id))
		if cr == nil || !cr.Active || cr.Unit.Target != -1 {
			continue
		}
		for _, o := range b.Occupants {
			if u := w.entity(uint16(o)); u != nil && w.roleOf(u) == slotPolice {
				cop, have = u.ID, true
			}
		}
		if have {
			w.startHunt(cop, b.ID)
		}
	}
	if have && w.hunts[cop] != nil {
		w.sendOut(cop, b.ID)
		return 0
	}
	return policeIdle
}
