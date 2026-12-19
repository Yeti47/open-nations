package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Carry (0x05), approach (0x07) and enter (0x0B) on the port's
// movement.
//
// The move child (0x06) is run inline by its parent, as in the original
// (moveChild, world.go moveStep).

const (
	assignDelay = 5  // The original
	enterWait   = 10 //  while queued
	enterWalk   = 5  //  after starting the walk onto the entrance
	slotTrader  = 0x1C
	// A slot-0x14 unit joining any building but slot 0x33 is done at once.
	slotDirect0x14 = 0x14
	slotExempt0x33 = 0x33
	classTraining  = 5
	enterJoin      = 0
	enterWaiting   = 1
	enterRefused   = 2
	enterInside    = 3
	// insideParked is the +0x04 the original gives the top task of a unit
	// that goes in.
	insideParked = 10
	// .odb +0xB8 bits read by the original: & 4 registers a resident
	// (+0xA8) and starts a spawner; & 8 admits Transporters (dwellings,
	// entertainment, Temple).
	flagResident = 4
	flagHousing  = 8
	slotPrison   = 0x36
	classRanged  = 2 // unit .odb +0xC0: the ranged units, admitted into out-posts
	classOutpost = 6
)

// child is a composite task's inline child: run returns the delay (0 =
// finished) and ok its success byte +0x19.
type child interface {
	run() int
	ok() bool
}

// moveChild is the type-0x06 move child: each run is one the original
// call on the unit's move order.
type moveChild struct {
	w    *World
	unit uint16
}

func (m *moveChild) run() int {
	u := m.w.units[m.unit]
	if u == nil || !u.Moving {
		return 0
	}
	u.Driven = true
	d := m.w.moveStep(u)
	if d == 0 {
		u.Driven = false
		return 0
	}
	u.ReadyTick = m.w.tick + int64(d)
	return d
}

func (m *moveChild) ok() bool {
	u := m.w.units[m.unit]
	return u != nil && u.MoveOK
}

// reachableCell is the reachability test with the unit's path mask (+0x28): the
// first of the target and its neighbours (x,y-1), (x-1,y), (x,y+1),
// (x+1,y) the mask allows.
// [deviation] With none free the original searches further with the
// original; the port takes the nearest allowed cell by square ring.
func (w *World) reachableCell(t Point) Point {
	n := w.n()
	for _, d := range [5][2]int{{0, 0}, {0, -1}, {-1, 0}, {0, 1}, {1, 0}} {
		if p := (Point{wrap(t.X+d[0], n), wrap(t.Y+d[1], n)}); w.cellFlags(p.X, p.Y)&pathMask == 0 {
			return p
		}
	}
	for r := 2; r <= 8; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if abs(dx) != r && abs(dy) != r {
					continue
				}
				if p := (Point{wrap(t.X+dx, n), wrap(t.Y+dy, n)}); w.cellFlags(p.X, p.Y)&pathMask == 0 {
					return p
				}
			}
		}
	}
	return t
}

// approach is the type-0x07 task.
type approach struct {
	w       *World
	id      int32 // task +0x0C
	unit    uint16
	target  uint16
	stage   int // +0x28
	sub     child
	success bool
}

func (a *approach) ok() bool { return a.success }

// record writes the approach: unit, parent, stage +0x28, target, then
// its child.
func (a *approach) record(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(a.unit))
	r.i32(noParent)
	r.i32(int32(a.stage))
	r.i32(int32(a.target))
	rec.Payload = r
	rec.Child = a.w.childRecords(a.sub, a.unit)
}

// saveTop is a top-level approach's save slot; its +0x19 is the live one.
func (a *approach) saveTop(rec *assets.TaskRecord) {
	rec.Success = a.success
	a.record(rec)
}

// newApproach creates an approach of unit to target as a child task: it
// takes a new task id (children are numbered too).
func (w *World) newApproach(unit, target uint16) *approach {
	return &approach{w: w, id: w.nextTaskID(), unit: unit, target: target}
}

// newEnter is the approach's enter child 0x0B, joining the entry queue.
func (w *World) newEnter(unit, building uint16) *enter {
	return &enter{w: w, id: w.nextTaskID(), unit: unit, building: building, join: true}
}

func (a *approach) run() int {
	w := a.w
	ti, ok := w.entityIndex(a.target)
	if !ok || !w.save.Entities[ti].Active {
		a.success = false
		return 0
	}
	t := &w.save.Entities[ti]
	if a.sub != nil {
		if d := a.sub.run(); d != 0 {
			return d
		}
		done := a.sub
		a.sub = nil
		switch a.stage {
		case 1:
			a.success = done.ok()
			return 0
		case 2:
			a.stage = 3
			return 1
		}
		return 0
	}
	switch a.stage {
	case 0:
		cell := Point{t.X, t.Y}
		if t.Kind == 1 {
			cell = w.exitCell(t)
		}
		w.startMove(a.unit, w.reachableCell(cell))
		a.sub = &moveChild{w, a.unit}
		a.stage = 2
		return 1
	case 3:
		// [deviation] the facing turn is not applied here; the port
		// turns on its next step.
		if t.Kind == 1 {
			a.sub = w.newEnter(a.unit, a.target)
			a.stage = 1
			return 1
		}
		a.success = true
		return 0
	}
	return 0
}

// exitCell is building +0x70: its cell plus .odb +0x94/+0x98.
func (w *World) exitCell(b *assets.Entity) Point {
	obj, _ := w.object(b.Layer, b.Slot)
	n := w.n()
	return Point{wrap(b.X+int(obj.DoorDX), n), wrap(b.Y+int(obj.DoorDY), n)}
}

// enter is the type-0x0B task.
type enter struct {
	w        *World
	id       int32 // task +0x0C
	unit     uint16
	building uint16
	join     bool // +0x28
	walking  bool // +0x29
	sub      child
	success  bool
}

func (e *enter) ok() bool { return e.success }

func (e *enter) run() int {
	d := e.step()
	if d == 0 {
		e.w.dequeue(e.unit, e.building)
	}
	return d
}

// dequeue is the enter task's destructor the original: the unit leaves the
// building's entry queue +0x64.
// [deviation] The door is not closed for a unit deleted while walking in.
func (w *World) dequeue(unit, building uint16) {
	b := w.entity(building)
	if b == nil {
		return
	}
	for i, id := range b.EntryQueue {
		if id == uint32(unit) {
			b.EntryQueue = append(b.EntryQueue[:i:i], b.EntryQueue[i+1:]...)
			return
		}
	}
}

// endChild is the destructor chain of a child dropped before it finished:
// a composite task deletes its child, and an enter on the way leaves the
// building's entry queue (the original's destructors delete the child at
// +0x24/+0x28/+0x2C in turn, down to the enter's).
func (w *World) endChild(c child) {
	switch t := c.(type) {
	case *approach:
		w.endChild(t.sub)
	case *enter:
		w.dequeue(t.unit, t.building)
		w.endChild(t.sub)
	case *carryTask:
		w.endChild(t.sub)
	}
}

// leaveEntryQueues takes the unit out of every entry queue. retire calls
// it: the unit's top task and its parked tasks die with every child, so
// any enter of the unit's is destroyed and the unit leaves its queue. A
// unit stays queued only while its enter lives, so the queues are the
// complete set; a unit left at a queue's head blocked the building for
// everyone behind it (a construction site no carrier could deliver to).
func (w *World) leaveEntryQueues(unit uint16) {
	for i := range w.save.Entities {
		if b := &w.save.Entities[i]; b.Kind == 1 && len(b.EntryQueue) != 0 {
			w.dequeue(unit, b.ID)
		}
	}
}

func (e *enter) step() int {
	w := e.w
	bi, ok := w.entityIndex(e.building)
	if !ok || !w.save.Entities[bi].Active {
		return 0
	}
	if e.sub != nil {
		if d := e.sub.run(); d != 0 {
			return d
		}
		e.sub = nil
	}
	if e.walking {
		w.goInside(e.unit, e.building)
		e.walking, e.success = false, true
		return 0
	}
	switch w.queue(e.unit, e.building, e.join) {
	case enterJoin:
		b := &w.save.Entities[bi]
		at, ok := w.nearestFree(w.exitCell(b), e.unit)
		if !ok {
			return enterWait
		}
		w.startMove(e.unit, at)
		e.sub = &moveChild{w, e.unit}
		e.join, e.walking = false, true
		return enterWalk
	case enterWaiting:
		e.join = false
		return enterWait
	case enterInside:
		e.success = true
		return 0
	}
	return 0
}

// queue is building slot 4 the original: a joining unit must be admitted
// and is appended to the entry queue; its head walks in (0), or is done at
// once (3) when its task is a build task.
func (w *World) queue(unit, building uint16, join bool) int {
	bi, _ := w.entityIndex(building)
	b := &w.save.Entities[bi]
	ui, ok := w.entityIndex(unit)
	if !ok {
		return enterRefused
	}
	if join {
		if w.roleOf(&w.save.Entities[ui]) == slotDirect0x14 && w.roleOf(b) != slotExempt0x33 {
			return enterInside
		}
		if !w.admits(b, &w.save.Entities[ui]) {
			return enterRefused
		}
		b.EntryQueue = append(b.EntryQueue, uint32(unit))
	}
	for len(b.EntryQueue) != 0 {
		head := uint16(b.EntryQueue[0])
		if head == unit {
			if w.builds[unit] != nil {
				return enterInside
			}
			if b.BuildingState != assets.BuildingConstructing {
				w.doorIn(b) // The original
			}
			return enterJoin
		}
		if hi, ok := w.entityIndex(head); ok && w.save.Entities[hi].Active {
			break
		}
		b.EntryQueue = b.EntryQueue[1:]
	}
	return enterWaiting
}

// admits is the building's admission the original. Same layer: at a
// construction site a Master builder or a unit whose top task is a carry;
// at any other building a training building (.odb +0xC0 == 5), a builder
// (top task 0x0C), any unit with a carry in its chain, the resident slot
// (.odb +0xD8; at a finished building only the registered resident +0xA8),
// a Transporter at a .odb +0xB8 & 8 building, a Criminal at slot 0x36, or a
// class-2 unit at a class-6 building below .odb +0xDC occupants. A unit of
// another layer is admitted only with a top task 0x38 (the Diplomat's
// mission) or 0x20 (a Trader, trade.go). A carrier with cargo but no room
// for it is still admitted and posts message 0x11 (storage full) to the
// building's owner.
func (w *World) admits(b, u *assets.Entity) bool {
	top := w.topType(u.ID)
	if u.Layer != b.Layer {
		return top == TaskDiplomat || top == TaskTrade
	}
	if b.BuildingState == assets.BuildingConstructing {
		return w.roleOf(u) == slotBuilder || top == 0x05
	}
	obj, _ := w.object(b.Layer, b.Slot)
	if obj.Class == classTraining || top == TaskBuild {
		return true
	}
	if w.carries[u.ID] != nil {
		if u.Load != 0 && !w.cargoRoom(b, obj, int(u.Cargo)) {
			w.messageAt(b, MsgStorageFull, msgThrottle)
		}
		return true
	}
	if w.isResident(u.Slot, obj) && (b.BuildingState != assets.BuildingFinished || int32(u.ID) == b.Resident) {
		return true
	}
	if r := w.roleOf(u); r == SlotTransporter && obj.Flags&flagHousing != 0 || r == SlotCriminal && w.roleOf(b) == slotPrison {
		return true
	}
	uo, _ := w.object(u.Layer, u.Slot)
	return uo.Class == classRanged && obj.Class == classOutpost && int32(len(b.Occupants)) < obj.MaxOccupants
}

// topType is the type of the unit's top task (+0x30) as the port tracks
// it, -1 for none.
func (w *World) topType(unit uint16) int32 {
	switch {
	case w.gathers[unit] != nil:
		return TaskGather
	case w.hunters[unit] != nil: // before its gather's carry child
		return TaskHunting
	case w.traders[unit] != nil: // before its carry child
		return TaskTrade
	case w.carries[unit] != nil:
		return 0x05
	case w.builds[unit] != nil:
		return TaskBuild
	case w.gotos[unit] != nil:
		return TaskGoto
	case w.plantings[unit] != nil:
		return TaskPlanting
	case w.news[unit] != nil:
		return TaskNews
	case w.jails[unit] != nil:
		return TaskJail
	case w.attacks[unit] != nil:
		return TaskAttack
	case w.criminals[unit] != nil:
		return TaskCriminal
	case w.hunts[unit] != nil:
		return TaskHunt
	case w.diplomats[unit] != nil:
		return TaskDiplomat
	case w.founds[unit] != nil:
		return TaskFound
	case w.heals[unit] != nil:
		return TaskHeal
	case w.flees[unit] != nil:
		return TaskFlee
	case w.topMoves[unit] != nil:
		return 0x06
	case w.turns[unit] != nil:
		return 0x1F
	case w.towerShots[unit] != nil:
		return TaskTowerShot
	case w.patrols[unit] != nil:
		return TaskPatrol
	case w.approaches[unit] != nil:
		return 0x07
	case w.sidesteps[unit] != nil:
		return TaskSidestep
	}
	return -1
}

// goInside moves unit into building b.
//
// The unit's top task is parked (+0x04 = 10, not for Criminals) and the
// unit is in b (+0x6C). At a finished or inactive building a non-carrier
// takes the resident/occupant path: a resident completes a building left in
// state 0 and units are listed in the occupants (+0x58); then the unit is
// hidden and the door closes. The entry-queue head is dropped, and a
// carrier that did not become an occupant hands over its cargo and is sent
// out (send-out). The & 4 resident and a Transporter at a & 8 building start
// the spawner 0x22 (spawner.go). A resident starting its building posts
// message 0x0A. A ranged unit entering an out-post starts its tower fire
// 0x1C (tower.go).
// [deviation] Not ported: the city change of a unit sent in by a 0x15 order, and
// the display events.
func (w *World) goInside(unit, building uint16) {
	bi, _ := w.entityIndex(building)
	b := &w.save.Entities[bi]
	ui, ok := w.entityIndex(unit)
	if !ok {
		return
	}
	u := &w.save.Entities[ui]
	if t := w.currentTask(unit); t != nil && w.roleOf(u) != SlotCriminal {
		t.Override = insideParked
	}
	carry := w.carries[unit]
	occupant := false
	if b.BuildingState != assets.BuildingConstructing {
		if carry == nil {
			occupant = w.resident(b, u)
			// A Town hall's start gives births, which can grow the
			// entity slice: re-resolve both entities.
			b, u = w.entity(building), w.entity(unit)
		}
		w.hide(unit)
		u.Unit.Target = int32(building)
		w.closeDoor(building) // event 5
		b.Door--
	}
	if len(b.EntryQueue) != 0 {
		b.EntryQueue = b.EntryQueue[1:]
	}
	if occupant || carry == nil {
		return
	}
	w.Transfer(carry.job, building)
	if b.BuildingState == assets.BuildingConstructing {
		// The original's place-out with the unit's own cell: the original's
		// construction branch clears +0x6C and only unparks the task.
		if carry.task != nil {
			carry.task.Override = 0
		}
		w.setAnimState(unit, carryState(u.Load))
		return
	}
	w.sendOut(unit, building)
}

// resident is step 3 of the original for a non-carrier; it reports whether
// the unit took the occupant step.
func (w *World) resident(b, u *assets.Entity) bool {
	obj, _ := w.object(b.Layer, b.Slot)
	uo, _ := w.object(u.Layer, u.Slot)
	role := w.roleOf(u)
	switch {
	case w.isResident(u.Slot, obj):
		if u.Layer == b.Layer {
			if b.BuildingState != assets.BuildingFinished {
				w.messageAt(b, MsgStartedOps, 0)
				w.finishBuilding(b, obj)
				// Its births can grow the entity slice.
				b, u = w.entity(b.ID), w.entity(u.ID)
			}
			if obj.Flags&flagResident != 0 {
				// The unit's task ends (+0x18, its +0x04 stays 10) and it
				// becomes the registered resident +0xA8; b +0x30 is
				// replaced by a spawner (delay 100).
				if t := w.currentTask(u.ID); t != nil {
					t.Dead = true
				}
				delete(w.gathers, u.ID)
				delete(w.gotos, u.ID)
				delete(w.plantings, u.ID)
				delete(w.news, u.ID)
				u.Unit.Task = -1
				b.Resident = int32(u.ID)
				w.startSpawner(b.ID, spawnerResident)
			}
		} else if !w.holdsTask(b.ID) {
			// Another layer's resident-slot unit (a foreign Diplomat)
			// only starts the spawner, which sends it out again.
			w.startSpawner(b.ID, spawnerResident)
		}
	case obj.Class != classTraining && obj.MaxWorkers == 0 &&
		!(obj.Flags&flagHousing != 0 && role == SlotTransporter) &&
		!(w.roleOf(b) == slotPrison && role == SlotCriminal):
		if uo.Class != classRanged || obj.Class != classOutpost {
			return false
		}
		w.startTowerFire(b.ID) // only when +0x30 is empty
	}
	b.Occupants = append(b.Occupants, uint32(u.ID))
	if role == SlotTransporter && obj.Flags&flagHousing != 0 && !w.holdsTask(b.ID) {
		w.startSpawner(b.ID, spawnerHousing)
	}
	return true
}

// hide removes a unit from the map (it is inside a building).
func (w *World) hide(id uint16) {
	ui, ok := w.entityIndex(id)
	if !ok {
		return
	}
	e := &w.save.Entities[ui]
	wasShown := e.HasArt
	n := w.n()
	idx := wrap(e.Y, n)*n + wrap(e.X, n)
	if wasShown {
		w.unitHide(e)
		w.save.Cells[idx].Fog &^= fogAnchor
	}
	if w.save.Cells[idx].Entity == id {
		w.save.Cells[idx].Entity = assets.EmptyEntity
	}
	delete(w.occ, idx)
	if u := w.units[id]; u != nil {
		w.stop(u)
	}
	delete(w.units, id)
	for i, o := range w.order {
		if o == id {
			w.order = append(w.order[:i:i], w.order[i+1:]...)
			break
		}
	}
	e.HasArt = false
	if w.OnEntityHidden != nil {
		w.OnEntityHidden(id)
	}
}

// carryTask is the type-0x05 task.
type carryTask struct {
	w  *World
	id int32 // task +0x0C (the top-level task's id, or the child's own)
	// task is the top-level task: the carry's own, or for a carry child of
	// a gather task (stages 2/3) the gather's, so that parking and
	// unparking (leave, construction site) act on the unit's +0x30.
	task  *Task
	job   *carryJob
	stage int // +0x38
	sub   child
	// child is set for a carry run inline by a parent task.
	child bool
}

// StartCarry: the unit carries from source (-1 = none) to dest, popping
// ref's wanted and pickup lists.
func (w *World) StartCarry(unit uint16, source, dest, ref int32) bool {
	ri, ok := w.entityIndex(uint16(ref))
	if !ok {
		return false
	}
	r := &w.save.Entities[ri]
	j := &carryJob{unit: unit, dest: dest, source: source, ref: ref, cargo: noResource, collect: noResource}
	t := &Task{ID: w.nextTaskID(), Type: 0x05} // then its approach
	c := &carryTask{w: w, id: t.ID, job: j}
	popCargo := true
	if source == -1 {
		c.stage = 1
		c.sub = w.newApproach(unit, uint16(dest))
	} else {
		c.sub = w.newApproach(unit, uint16(source))
		if si, ok := w.entityIndex(uint16(source)); ok {
			s := &w.save.Entities[si]
			if o, ok := w.object(s.Layer, s.Slot); ok && o.Flags&1 == 0 {
				popCargo = false
			}
		}
	}
	if popCargo && len(r.Wanted) != 0 {
		j.cargo, r.Wanted = int32(r.Wanted[0]), r.Wanted[1:]
	}
	if len(r.Pickup) != 0 {
		j.collect, r.Pickup = int32(r.Pickup[0]), r.Pickup[1:]
	}
	t.Run = func() int { return c.run() }
	t.Save = c.save
	t.Free = c.free
	c.task = t
	w.assign(unit, c)
	return true
}

// assign makes task the unit's top task, due in 5 ticks.
//
// A running task is marked dead (+0x18) and replaced; a unit leaving a
// building (task 0x0D) gets the new task parked under the leave (+0x04 =
// 5, leave +0x20); a unit inside a building gets it parked and is sent out
// (the carrier's send-out). The unit's +0x78 is reset to 0 (only the type-3 idle
// dispatch sets it to -1).
// [deviation] A retired parked task also gets +0x04 = 0 so the port's run
// loop deletes it; the original leaves it to the leave task.
func (w *World) assign(unit uint16, c *carryTask) {
	w.retire(unit)
	w.carries[unit] = c
	w.queueAssigned(unit, c.task)
}

// retire marks the unit's current top-level task dead and drops the
// port's unit → task links to it.
func (w *World) retire(unit uint16) {
	if old := w.currentTask(unit); old != nil {
		old.Dead, old.Override = true, 0
	}
	// The dead task's move child ends with it: the unit stays on its cell.
	if u := w.units[unit]; u != nil && u.Driven {
		w.stop(u)
		u.Driven = false
	}
	delete(w.carries, unit)
	delete(w.gathers, unit)
	delete(w.gotos, unit)
	delete(w.builds, unit)
	delete(w.approaches, unit)
	delete(w.sidesteps, unit)
	delete(w.plantings, unit)
	delete(w.news, unit)
	delete(w.jails, unit)
	delete(w.attacks, unit)
	delete(w.criminals, unit)
	delete(w.hunts, unit)
	delete(w.diplomats, unit)
	delete(w.traders, unit)
	delete(w.founds, unit)
	delete(w.heals, unit)
	delete(w.hunters, unit)
	delete(w.flees, unit)
	delete(w.scouts, unit)
	delete(w.turns, unit)
	delete(w.towerShots, unit)
	delete(w.patrols, unit)
	if m := w.topMoves[unit]; m != nil {
		if u := w.units[unit]; u != nil && u.Moving && !u.Driven {
			m.task.Dead = true
			w.deadMoves[unit] = m
		}
	}
	delete(w.topMoves, unit)
	w.dropParks(unit)
	w.leaveEntryQueues(unit)
}

// currentTask is the task in unit +0x30 as far as the port tracks it: a
// carry, a gather (whose carry child shares its task), a go-to, a build
// task or an ordered approach.
func (w *World) currentTask(unit uint16) *Task {
	if g := w.gathers[unit]; g != nil {
		return g.task
	}
	if tr := w.traders[unit]; tr != nil {
		return tr.task
	}
	if c := w.carries[unit]; c != nil && c.task != nil {
		return c.task
	}
	if g := w.gotos[unit]; g != nil {
		return g.task
	}
	if b := w.builds[unit]; b != nil {
		return b.task
	}
	if a := w.approaches[unit]; a != nil {
		return a.task
	}
	if s := w.sidesteps[unit]; s != nil {
		return s.task
	}
	if p := w.plantings[unit]; p != nil {
		return p.task
	}
	if n := w.news[unit]; n != nil {
		return n.task
	}
	if j := w.jails[unit]; j != nil {
		return j.task
	}
	if a := w.attacks[unit]; a != nil {
		return a.task
	}
	if c := w.criminals[unit]; c != nil {
		return c.task
	}
	if h := w.hunts[unit]; h != nil {
		return h.task
	}
	if d := w.diplomats[unit]; d != nil {
		return d.task
	}
	if f := w.founds[unit]; f != nil {
		return f.task
	}
	if h := w.heals[unit]; h != nil {
		return h.task
	}
	if h := w.hunters[unit]; h != nil {
		return h.task
	}
	if f := w.flees[unit]; f != nil {
		return f.task
	}
	if s := w.scouts[unit]; s != nil {
		return s.task
	}
	if m := w.topMoves[unit]; m != nil {
		return m.task
	}
	if tt := w.turns[unit]; tt != nil {
		return tt.task
	}
	if ts := w.towerShots[unit]; ts != nil {
		return ts.task
	}
	if p := w.patrols[unit]; p != nil {
		return p.task
	}
	return nil
}

// queueAssigned is the rest: store the task in unit +0x30, reset +0x78,
// park it while the unit leaves or is inside a building, and queue it with
// delay 5.
func (w *World) queueAssigned(unit uint16, t *Task) { w.queueAssignedDelay(unit, t, assignDelay) }

// queueAssignedDelay makes task the unit's top task, due after delay.
func (w *World) queueAssignedDelay(unit uint16, t *Task, delay int) {
	if ui, ok := w.entityIndex(unit); ok {
		u := &w.save.Entities[ui].Unit
		u.Task, u.Job = t.ID, 0
		switch {
		case w.leaving[unit] != nil:
			t.Override = assignDelay
			w.freeze(t)
			w.leaving[unit].parked = t
		case u.Target != -1:
			t.Override = assignDelay
			w.sendOut(unit, uint16(u.Target))
		}
	}
	w.sched.Schedule(t, delay)
}

// ok is the child's success byte +0x19; the gather parent does not read it.
func (c *carryTask) ok() bool { return true }

// payload is the carry's save slot: unit, parent, destination +0x24,
// source +0x28, ref +0x2C, collect +0x34, cargo +0x30, stage +0x38.
func (c *carryTask) payload() []byte {
	j := c.job
	var r recWriter
	r.i32(int32(j.unit))
	r.i32(noParent)
	for _, v := range []int32{j.dest, j.source, j.ref, j.collect, j.cargo, int32(c.stage)} {
		r.i32(v)
	}
	return r
}

// save is a top-level carry's save slot.
func (c *carryTask) save(rec *assets.TaskRecord) {
	rec.Payload = c.payload()
	rec.Child = c.w.childRecords(c.sub, c.job.unit)
}

func (c *carryTask) end() int {
	if c.w.carries[c.job.unit] == c {
		delete(c.w.carries, c.job.unit)
	}
	if c.child {
		return 0
	}
	if ui, ok := c.w.entityIndex(c.job.unit); ok {
		c.w.save.Entities[ui].Unit.Task = -1
	}
	return 0
}

// free is the carry's destructor. A job that still holds its cargo (not
// delivered: the store was empty at the source, the unit died, or the task
// was replaced) puts it back at the front of ref's wanted list, and an
// uncollected resource back at the front of its pickup list, each with a
// kind-1 job, while ref is active and trades through its own stock (a
// site, or a building without .odb +0xB8 & 1). The success byte joins the
// test only alongside the two fields, so it decides nothing.
// Child carries (gather, trade) have no ref.
func (c *carryTask) free() {
	j := c.job
	if j.ref == -1 || (j.cargo == noResource && j.collect == noResource) {
		return
	}
	w := c.w
	r := w.entity(uint16(j.ref))
	if r == nil || !r.Active || r.Kind != 1 {
		return
	}
	obj, _ := w.object(r.Layer, r.Slot)
	if usesCityStock(r, obj) {
		return
	}
	if j.cargo != noResource {
		r.Wanted = append([]uint32{uint32(j.cargo)}, r.Wanted...)
		w.postJob(r, 1, 1)
	}
	if j.collect != noResource {
		r.Pickup = append([]uint32{uint32(j.collect)}, r.Pickup...)
		w.postJob(r, 1, 1)
	}
}

func (c *carryTask) active(id int32) bool {
	if id == -1 {
		return true
	}
	i, ok := c.w.entityIndex(uint16(id))
	return ok && c.w.save.Entities[i].Active
}

func (c *carryTask) run() int {
	w, j := c.w, c.job
	if !c.active(j.dest) || !c.active(j.source) || c.sub == nil {
		w.endChild(c.sub) // a source gone while the unit queues at the destination
		c.sub = nil
		return c.end()
	}
	if d := c.sub.run(); d != 0 {
		return d
	}
	ok := c.sub.ok()
	c.sub = nil
	if !ok {
		return c.end()
	}
	if c.stage == 0 {
		ui, _ := w.entityIndex(j.unit)
		u := &w.save.Entities[ui]
		if u.Load == 0 && w.roleOf(u) != slotTrader {
			return c.end()
		}
		c.stage = 1
	} else if j.cargo == noResource {
		return c.end()
	}
	c.sub = w.newApproach(j.unit, uint16(j.dest))
	return 1
}

// i32 reads payload word k of a saved task record.
func i32(r *assets.TaskRecord, k int) int32 { return int32(r.U32(4 * k)) }

// restoreChild rebuilds a saved approach (0x07), enter (0x0B) or move
// (0x06) child for unit. Saved layouts after the generic header:
// unit, parent, then approach: stage +0x28, target +0x24; enter:
// building +0x24, u8 join +0x28, u8 walking +0x29; move: target cell
// x, y, z...
func (w *World) restoreChild(r *assets.TaskRecord, unit uint16) child {
	if r == nil {
		return nil
	}
	switch r.Type {
	case 0x06:
		w.restoreMove(r, unit)
		return &moveChild{w, unit}
	case 0x07:
		a := &approach{w: w, id: r.ID, unit: unit, target: uint16(i32(r, 3)), stage: int(i32(r, 2)), success: r.Success}
		a.sub = w.restoreChild(r.Child, unit)
		return a
	case 0x0B:
		e := &enter{w: w, id: r.ID, unit: unit, building: uint16(i32(r, 2)), success: r.Success}
		if len(r.Payload) >= 14 {
			e.join, e.walking = r.Payload[12] != 0, r.Payload[13] != 0
		}
		e.sub = w.restoreChild(r.Child, unit)
		return e
	}
	return nil
}

// restoreCarry rebuilds a saved carry task (save routine: unit,
// parent, +0x24 destination, +0x28 source, +0x2C ref, +0x34 collect,
// +0x30 cargo, +0x38 stage) with its child chain.
func (w *World) restoreCarry(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 32 {
		return nil
	}
	unit := uint16(i32(r, 0))
	if _, ok := w.entityIndex(unit); !ok {
		return nil
	}
	c := w.carryFromRecord(r, unit)
	c.id = st.ID
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: c.save}
	t.Run = func() int { return c.run() }
	t.Free = c.free
	c.task = t
	w.carries[unit] = c
	return t
}

// carryFromRecord rebuilds a saved carry record (top-level or child).
func (w *World) carryFromRecord(r *assets.TaskRecord, unit uint16) *carryTask {
	j := &carryJob{unit: unit, dest: i32(r, 2), source: i32(r, 3), ref: i32(r, 4),
		collect: i32(r, 5), cargo: i32(r, 6)}
	c := &carryTask{w: w, id: r.ID, job: j, stage: int(i32(r, 7))}
	c.sub = w.restoreChild(r.Child, unit)
	return c
}

// restoreLeave rebuilds a saved leave task (unit, parent task id, runs
// +0x24, u8 +0x28, building +0x2C).
func (w *World) restoreLeave(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 17 {
		return nil
	}
	lt := &leaveTask{unit: uint16(i32(r, 0)), runs: int(i32(r, 2)),
		building: uint16(u32le(r.Payload[13:17])), parkedID: i32(r, 1),
		player: r.Payload[12] != 0}
	w.leaving[lt.unit] = lt
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: lt.save}
	t.Run = func() int { return w.runLeave(lt) }
	return t
}

func u32le(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// object is the .odb lookup; without a table (headless worlds built with
// NewWorld only) every object is unknown. Locked mission slots override
// ResearchID per-world without mutating the shared *assets.ODB.
// Object is the record the World runs with for (layer, slot), mission
// locks applied: the content packs' merged table when packs are enabled.
func (w *World) Object(layer, slot int) (assets.ODBObject, bool) { return w.object(layer, slot) }

// Weapons is the weapon table the World runs with.
func (w *World) Weapons() *assets.WDB { return w.weapons }

func (w *World) object(layer, slot int) (assets.ODBObject, bool) {
	if w.objects == nil {
		return assets.ODBObject{}, false
	}
	o, ok := w.objects.At(layer, slot)
	if ok && w.lockedSlots != nil {
		if id, locked := w.lockedSlots[[2]int{layer, slot}]; locked {
			o.ResearchID = id
		}
	}
	return o, ok
}

// restoreMove rebuilds a saved move child (save routine: unit, parent,
// target x/y/z +0x45, requests +0x3C, mask +0x40, the route list (count,
// x/y/z per cell), result +0x30, busy byte +0x34). A search that was
// running is not saved (slots 2/3 of the pathfinder only end it), so a
// busy move requests again.
func (w *World) restoreMove(r *assets.TaskRecord, unit uint16) {
	u := w.units[unit]
	if u == nil {
		return
	}
	p := &payload{b: r.Payload}
	p.i32()
	p.i32()
	goal := Point{int(p.i32()), int(p.i32())}
	z := p.i32()
	w.beginMove(u, goal)
	u.Driven = true
	u.GoalZ = z
	u.MoveID = r.ID
	u.RepathCount = int(p.i32())
	u.MoveMask = uint32(p.i32()) // +0x40 (saved; the route uses the mover's)
	for k := p.i32(); k > 0 && p.ok(); k-- {
		u.Path = append(u.Path, Point{int(p.i32()), int(p.i32())})
		p.i32()
	}
	u.PathState = int(p.i32())
	if p.u8() != 0 || !p.ok() {
		u.Path, u.PathState = u.Path[:0], pathNone
	}
	if r.Child != nil && r.Child.Type == TaskSidestep {
		u.side = w.sidestepFromRecord(r.Child, unit)
	}
}
