package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Player orders ("How a player order replaces a task"): 0x14 move and
// 0x15 on a resource object. Both retire the unit's task (+0x18) and
// queue the new one with delay 1, marked as a player order (+0x08).

// approachOrder is a top-level approach (0x07) created by a 0x15 order.
type approachOrder struct {
	task   *Task
	a      *approach
	target uint16
}

// orderable is the selection loop's test: the local player's unit, not a
// Criminal, not inside a building. The loop stops at the first unit that
// fails it.
func (w *World) orderable(u *assets.Entity, owner int32) bool {
	return u != nil && u.Owner == owner && u.Kind == 0 && w.roleOf(u) != SlotCriminal && u.Unit.Target == -1
}

// dropTask marks the unit's task dead and clears +0x30.
func (w *World) dropTask(unit uint16) {
	w.retire(unit)
	if u := w.entity(unit); u != nil {
		u.Unit.Task = -1
	}
}

// install stores a player-order task in unit +0x30 and queues it with
// delay 1 (+0x08 = 1).
func (w *World) install(unit uint16, t *Task) {
	t.Order = true
	if u := w.entity(unit); u != nil {
		u.Unit.Task = t.ID
	}
	w.sched.Schedule(t, 1)
}

// PlayerMove is the 0x14 order for the selection: stops at the
// first non-orderable unit, skips any unit already standing at its target cell,
// fans out along the expanding square spiral testing unit+0x24 (hopMask 0x3E)
// and not yet claimed in this batch, skips units already running a
// player-ordered 0x06 move to that chosen tile, and retires each moved unit's
// task before queueing 0x06 (+0x08 = 1).
// [deviation] The move itself runs on the port's unit loop rather than a ring
// task; the save writer puts it back on the ring (savesync.go topMoveRecord).
func (w *World) PlayerMove(ids []uint16, owner int32, to func(id uint16) Point) int {
	if w.save == nil || w.n() <= 0 {
		return 0
	}
	mapN := w.n()
	assigned := make(map[Point]bool, len(ids))
	n := 0
	for _, id := range ids {
		e := w.entity(id)
		if !w.orderable(e, owner) {
			return n
		}
		target := to(id)
		target = Point{wrap(target.X, mapN), wrap(target.Y, mapN)}
		if e.X == target.X && e.Y == target.Y {
			continue
		}
		goal, ok := w.spiralFanOut(target, hopMask, assigned)
		if !ok {
			continue
		}
		if m := w.topMoves[id]; m != nil && m.task.Order {
			if u := w.units[id]; u != nil && u.Moving && u.Goal == goal {
				continue
			}
		}
		assigned[goal] = true
		w.dropTask(id)
		if w.startTopMove(id, goal) {
			n++
			if u := w.units[id]; u != nil && u.Moving {
				w.setTopMove(id, &Task{ID: w.nextTaskID(), Type: 0x06, Order: true})
			}
		}
	}
	return n
}

// spiralFanOut implements the original's expanding square spiral from target,
// returning the first wrapped cell clearing mask (& mask == 0) that has not
// already been claimed in assigned.
func (w *World) spiralFanOut(target Point, mask uint32, assigned map[Point]bool) (Point, bool) {
	n := w.n()
	if n <= 0 {
		return Point{}, false
	}
	var out Point
	found := false
	spiral(target, n/2+1, func(q Point, _ int) bool {
		p := Point{wrap(q.X, n), wrap(q.Y, n)}
		if assigned[p] || w.cellFlags(p.X, p.Y)&mask != 0 {
			return false
		}
		out, found = p, true
		return true
	})
	return out, found
}

// OrderMoveHome is the MOVEHOME button's event 0x20: sends the unit
// outside a building to the first passable cell (& unit +0x28 == 0) in a
// spiral around the owner player's active city (+0x258) cell, with a
// top-level move 0x06 queued with delay 1 (z = 0, +0x08 = 0).
func (w *World) OrderMoveHome(unit uint16, owner int32) bool {
	e := w.entity(unit)
	if !w.orderable(e, owner) {
		return false
	}
	p, ok := w.save.PlayerByID(int(owner))
	if !ok {
		return false
	}
	c, ok := p.ActiveCity()
	if !ok {
		return false
	}
	w.dropTask(unit)
	if u := w.units[unit]; u != nil && u.Moving && !u.Driven {
		w.stop(u)
	}
	mask := uint32(pathMask)
	if u := w.units[unit]; u != nil {
		mask = u.pathMask()
	}
	goal, ok := w.spiralPassable(Point{int(c.X), int(c.Y)}, mask)
	if !ok {
		return false
	}
	w.walkTop(unit, goal, 1)
	return true
}

// spiralPassable finds the first cell in the original's spiral from from
// whose passability flags clear mask (& mask == 0).
func (w *World) spiralPassable(from Point, mask uint32) (Point, bool) {
	n := w.n()
	var at Point
	ok := false
	spiral(from, n/2+1, func(p Point, _ int) bool {
		p = Point{wrap(p.X, n), wrap(p.Y, n)}
		if w.cellFlags(p.X, p.Y)&mask != 0 {
			return false
		}
		at, ok = p, true
		return true
	})
	return at, ok
}

// DropCargo is the WEGWERFEN button's event 0x53: kills the unit's
// running task (+0x30), clears its carried amount (+0x3C = 0) and
// returns its display state to walking.
func (w *World) DropCargo(unit uint16, owner int32) bool {
	e := w.entity(unit)
	if e == nil || e.Kind != 0 || e.Owner != owner || e.Load <= 0 {
		return false
	}
	w.dropTask(unit)
	if u := w.units[unit]; u != nil && u.Moving && !u.Driven {
		w.stop(u)
	}
	e.Load = 0
	w.setAnimState(unit, AnimWalk)
	return true
}

// OrderTarget is the 0x15 order on an object (own is the event's +0x0F
// flag: the target belongs to the local player). It returns the units given a task.
func (w *World) OrderTarget(ids []uint16, owner int32, target uint16, own bool) int {
	o := w.entity(target)
	if o == nil {
		return 0
	}
	n := 0
	for _, id := range ids {
		if id == target {
			continue
		}
		u := w.entity(id)
		if !w.orderable(u, owner) {
			return n
		}
		if w.orderOn(u, o, own) {
			n++
		}
	}
	return n
}

// orderOn is one unit's turn of the original's loop; it reports whether
// the unit got a new task.
func (w *World) orderOn(u, o *assets.Entity, own bool) bool {
	id, target := u.ID, o.ID
	if o.Kind == 2 {
		return w.orderResource(u, o)
	}
	role := w.roleOf(u)
	if !own && w.weaponOf(u) != nil && role != slotPriest {
		if a := w.attacks[id]; a != nil && a.task.Order && a.target == target {
			return false
		}
		w.dropTask(id)
		if !w.mayAct(u, o, true) {
			w.startApproachOrder(id, target)
			return true
		}
		a := w.newAttack(id, target)
		a.retarget = true
		t := &Task{ID: a.id, Type: TaskAttack}
		a.bind(t)
		w.attacks[id] = a
		w.install(id, t)
		return true
	}
	uo, _ := w.object(u.Layer, u.Slot)
	to, _ := w.object(o.Layer, o.Slot)
	switch {
	case o.Kind == 1 && role == slotBuilder &&
		(o.BuildingState == assets.BuildingConstructing || o.HP < to.MaxHP):
		w.dropRequest(u, slotBuilder, target)
		w.dropTask(id)
		w.StartBuild(id, target)
		w.builds[id].task.Order = true
		return true
	case o.Kind == 1 && w.accepts(o, u):
		w.dropTask(id)
		j := &carryJob{unit: id, dest: int32(target), source: -1, ref: int32(target),
			cargo: u.Cargo, collect: noResource}
		t := &Task{ID: w.nextTaskID(), Type: 0x05} // then its approach
		c := &carryTask{w: w, id: t.ID, job: j, stage: 1, sub: w.newApproach(id, target)}
		t.Run = func() int { return c.run() }
		t.Save = c.save
		t.Free = c.free
		c.task = t
		w.carries[id] = c
		w.install(id, t)
		return true
	case o.Kind == 1 && role == slotFounder && w.roleOf(o) == slotTownHall &&
		o.BuildingState == assets.BuildingConstructing:
		w.dropTask(id)
		f := w.newFound(id, o)
		w.founds[id] = f
		w.install(id, f.task)
		return true
	case o.Kind == 0 && role == slotPolice && w.roleOf(o) == SlotCriminal:
		w.dropTask(id)
		w.install(id, w.newHunt(id, -1))
		return true
	case o.Kind == 0 && role == slotPriest && to.Kind == kindUnit &&
		o.HP < to.MaxHP && to.Layer == uo.Layer:
		if h := w.heals[id]; h != nil && h.task.Order && h.patient == int32(target) {
			return false
		}
		w.dropTask(id)
		h := &healTask{w: w, unit: id, patient: int32(target), search: true}
		t := &Task{ID: w.nextTaskID(), Type: TaskHeal}
		h.task, t.Run, t.Free = t, h.run, h.free
		w.heals[id] = h
		w.install(id, t)
		return true
	}
	if ao := w.approaches[id]; ao != nil && ao.task.Order && ao.target == target {
		return false
	}
	w.dropTask(id)
	w.startApproachOrder(id, target)
	return true
}

// orderResource is the 0x15 order on a resource object (kind 2): a unit
// that works the object gets a retargeting gather, any other an
// approach.
func (w *World) orderResource(u, o *assets.Entity) bool {
	id, target := u.ID, o.ID
	if !w.works(o, u) {
		if ao := w.approaches[id]; ao != nil && ao.task.Order && ao.target == target {
			return false
		}
		w.dropTask(id)
		w.startApproachOrder(id, target)
		return true
	}
	if w.roleOf(u) == slotHunter {
		return w.orderHunt(u, o)
	}
	if g := w.gathers[id]; g != nil && g.task.Order && g.object == int32(target) {
		return false
	}
	w.dropTask(id)
	g := &gatherTask{w: w, unit: id, object: int32(target), resource: o.Cargo, retarget: true}
	if u.Load != 0 {
		g.stage = gatherTake
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskGather}
	g.bind(t)
	w.gathers[id] = g
	w.install(id, t)
	return true
}

// mayAct: may u attack (or, for slot 0x16, heal) t. Factions are .odb
// +0xA0 (the object layer).
func (w *World) mayAct(u, t *assets.Entity, heal bool) bool {
	if t == nil || !t.Active || w.weaponOf(u) == nil {
		return false
	}
	to, _ := w.object(t.Layer, t.Slot)
	uo, _ := w.object(u.Layer, u.Slot)
	hurt := to.Kind == kindUnit && t.HP < to.MaxHP
	role := w.roleOf(u)
	switch {
	case to.Layer < 0 || to.Layer > 2:
		return role == slotHunter && to.Class == classAnimal
	case to.Layer != uo.Layer:
		switch role {
		case slotPriest:
			return heal && hurt && w.save.Relations.Relation(int32(uo.Layer), int32(to.Layer)) == relationAlliance
		case slotSaboteur:
			return to.Kind == 1
		}
		return role != SlotCriminal
	}
	switch role {
	case SlotCriminal:
		return w.roleOf(t) == SlotTransporter
	case slotPolice:
		return w.roleOf(t) == SlotCriminal
	case slotPriest:
		return hurt
	}
	return false
}

// accepts: u carries something b takes. A building trading through the
// city stock takes anything; any other must want u's resource, and the
// first such entry of its +0xC8 list is consumed.
func (w *World) accepts(b, u *assets.Entity) bool {
	if u.Load == 0 {
		return false
	}
	obj, _ := w.object(b.Layer, b.Slot)
	if usesCityStock(b, obj) {
		return true
	}
	for i, r := range b.Wanted {
		if int32(r) == u.Cargo {
			b.Wanted = append(b.Wanted[:i:i], b.Wanted[i+1:]...)
			return true
		}
	}
	return false
}

// dropRequest removes the first worker request (slot, b) from u's city
// dispatcher (+0x50 → +0x04 → +0x24), as the original does before giving a
// Master builder its own build order.
func (w *World) dropRequest(u *assets.Entity, slot int32, b uint16) {
	p, c, ok := w.ownerCity(u)
	if !ok {
		return
	}
	d := w.dispatchers[cityKey{p.ID, c.ID}]
	if d == nil {
		return
	}
	for i, r := range d.requests {
		if r[0] == slot && r[1] == int32(b) {
			d.requests = append(d.requests[:i:i], d.requests[i+1:]...)
			return
		}
	}
}

// works: which resource objects a unit slot gathers.
func (w *World) works(o, u *assets.Entity) bool {
	class := w.objClass(o)
	switch w.roleOf(u) {
	case SlotTransporter:
		return class == classBush || class == int32(u.Layer)+classCocoa || o.Slot == slotWorkable26
	case slotHunter:
		return class == classAnimal
	case slotWoodcutter:
		return class == classTree
	case slotMiner:
		return class == classStone || o.Slot == slotWorkable26
	}
	return false
}

// Resource-object classes (.odb +0xC0) and gatherer slots.
const (
	classAnimal    = 7
	classTree      = 8
	classBush      = 9
	classCocoa     = 10 // + the unit's layer
	classStone     = 13
	slotWoodcutter = 0x13
	slotMiner      = 0x1B
	slotWorkable26 = 0x26
	// slotPriest (0x16, Priest/Priestess/Temple disciples) is never sent
	// to attack by 0x15 and acts on hurt units of its faction;
	// slotSaboteur (0x1A) may only attack buildings of other factions.
	slotPriest   = 0x16
	slotSaboteur = 0x1A
	// slotFounder is the City founder / Foundress (0x0A).
	slotFounder = 0x0A
)

// startApproachOrder queues a top-level approach (0x07) to target.
func (w *World) startApproachOrder(unit, target uint16) {
	w.install(unit, w.newApproachTask(unit, target))
}

// newApproachTask creates an approach of unit to target as a top-level
// task: the unit's
// approach, registered but not stored or queued.
func (w *World) newApproachTask(unit, target uint16) *Task {
	t := &Task{ID: w.nextTaskID(), Type: 0x07}
	ao := &approachOrder{target: target, a: &approach{w: w, id: t.ID, unit: unit, target: target}}
	t.Run = ao.a.run
	t.Save = ao.a.saveTop
	t.Free = func() {
		if w.approaches[unit] == ao {
			delete(w.approaches, unit)
			if u := w.entity(unit); u != nil && u.Unit.Task == t.ID {
				u.Unit.Task = -1
			}
		}
	}
	ao.task = t
	w.approaches[unit] = ao
	return t
}
