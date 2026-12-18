package sim

import "github.com/Yeti47/open-nations/internal/assets"

// City job dispatcher, type 0x00 ("Job dispatcher"): created on demand by
// the original, stored in city +0x04.

const (
	dispatchPeriod = 20 //  returns 0x14 while work remains
	dispatchFirst  = 1  // The original queues a new dispatcher with delay 1
	// Rotation limits of city +0x5C4..+0x5CC: list 0 is served first eight
	// times, list 1 four times, list 2 twice, then list 3 once.
	rotation0, rotation1, rotation2 = 8, 4, 2
)

// dispatcher is the type-0x00 task: city +0x1C, worker requests +0x24
// (slot, building id) and the four job lists +0x2C + kind*0x0C.
type dispatcher struct {
	owner    *assets.PlayerState
	city     *assets.CityState
	task     *Task
	requests [][2]int32
	jobs     [4][]uint32
	// noBusy: no idle Transporter, and no busy one holds a task other
	// than a gather.
	noBusy bool
}

// newDispatcher builds the task for a city and links city +0x04.
func (w *World) newDispatcher(p *assets.PlayerState, c *assets.CityState, t *Task) *dispatcher {
	d := &dispatcher{owner: p, city: c, task: t}
	t.Run = func() int { return w.runDispatcher(d) }
	t.Save = d.save
	c.TaskRefs[0] = t.ID
	w.dispatchers[cityKey{p.ID, c.ID}] = d
	return d
}

// cityDispatcher returns city +0x04, creating and queueing the dispatcher
// (delay 1) on demand.
func (w *World) cityDispatcher(p *assets.PlayerState, c *assets.CityState) *dispatcher {
	d := w.dispatchers[cityKey{p.ID, c.ID}]
	if d == nil {
		t := &Task{ID: w.nextTaskID(), Type: assets.TaskDispatcher}
		d = w.newDispatcher(p, c, t)
		w.sched.Schedule(t, dispatchFirst)
	}
	return d
}

// postJob: append b n times to job list kind.
func (w *World) postJob(b *assets.Entity, kind, n int) {
	if p, c, ok := w.ownerCity(b); ok {
		w.postJobIn(p, c, b.ID, kind, n)
	}
}

// postJobIn posts a job in city c for object id.
func (w *World) postJobIn(p *assets.PlayerState, c *assets.CityState, id uint16, kind, n int) {
	if kind < 0 || kind > 3 {
		return
	}
	d := w.cityDispatcher(p, c)
	for i := 0; i < n; i++ {
		d.jobs[kind] = append(d.jobs[kind], uint32(id))
	}
}

// postRequest: a worker request appended to the dispatcher's +0x24
// list (no duplicate check).
func (w *World) postRequest(b *assets.Entity, slot int32) {
	p, c, ok := w.ownerCity(b)
	if !ok {
		return
	}
	d := w.cityDispatcher(p, c)
	d.requests = append(d.requests, [2]int32{slot, int32(b.ID)})
}

// restoreDispatcher rebuilds a saved dispatcher (payload: city reference,
// requests, four job lists).
func (w *World) restoreDispatcher(st assets.SchedTask) *Task {
	p, ok := w.save.PlayerByID(int(st.Player))
	if !ok {
		// The payload's city reference carries the owner; find it.
		for i := range w.save.Players {
			if _, ok := w.save.Players[i].CityByID(st.Dispatcher.City); ok {
				p, ok = &w.save.Players[i], true
				break
			}
		}
		if p == nil {
			return nil
		}
	}
	c, ok := p.CityByID(st.Dispatcher.City)
	if !ok {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	d := w.newDispatcher(p, c, t)
	d.requests = append([][2]int32(nil), st.Dispatcher.Requests...)
	for k := range d.jobs {
		d.jobs[k] = append([]uint32(nil), st.Dispatcher.Jobs[k]...)
	}
	return t
}

// save is the dispatcher's save slot: the city reference, the requests
// (count, two words each) and the four job lists.
func (d *dispatcher) save(rec *assets.TaskRecord) {
	var r recWriter
	r.cityRef(d.city)
	r.i32(int32(len(d.requests)))
	for _, q := range d.requests {
		r.i32(q[0])
		r.i32(q[1])
	}
	for _, l := range d.jobs {
		r.i32(int32(len(l)))
		for _, v := range l {
			r.u32(v)
		}
	}
	rec.Payload = r
}

// runDispatcher runs a city's job dispatcher (task type 0x00).
func (w *World) runDispatcher(d *dispatcher) int {
	w.runRequests(d)
	total := 0
	for _, l := range d.jobs {
		total += len(l)
	}
	if total != 0 {
		idle := w.idleTransporters(d.owner, d.city)
		d.noBusy = len(idle) == 0 && w.hasSink(d.owner) &&
			w.onlyGatherersBusy(d.city, SlotTransporter, unitMode(d.owner))
		first := nextJobList(d.city)
		remaining := 0
		for k := first; ; {
			d.jobs[k] = w.serveJobs(d, d.jobs[k], &idle)
			remaining += len(d.jobs[k])
			if k = (k + 1) & 3; k == first {
				break
			}
		}
		w.avail[cityKey{d.owner.ID, d.city.ID}] = idle // city +0x4D4
		if remaining != 0 {
			return dispatchPeriod
		}
	}
	if len(d.requests) != 0 {
		return dispatchPeriod
	}
	// Finished: the run loop deletes the task, which clears city +0x04.
	delete(w.dispatchers, cityKey{d.owner.ID, d.city.ID})
	d.city.TaskRefs[0] = -1
	return 0
}

// runRequests is the first loop. A request whose building is inactive is
// dropped; otherwise the original looks for a worker of the slot. Found,
// the request is dropped: a Master builder gets a build task (0x0C) for a
// construction site with a live queue or a damaged building. A Transporter
// gets a go-to (delay 5) only while the building's training queue (0x12)
// wants a trainee; any other slot gets a go-to stored straight in unit
// +0x30 (delay 1, goto.go). Not found, a Transporter request posts message
// 0x0E when the city has no Transporter (+0x128) or the original's flag
// says only gatherers are busy; a Master-builder request posts 0x09 when
// the slot-11 list (+0x140) is empty. Both at the city cell, throttle 2m;
// the request stays.
func (w *World) runRequests(d *dispatcher) {
	kept := d.requests[:0]
	for _, r := range d.requests {
		b := w.entity(uint16(r[1]))
		if b == nil || !b.Active {
			continue
		}
		slot := r[0]
		unit, ok := w.findWorker(d.city, Point{b.X, b.Y}, int(slot), 0)
		if !ok {
			kept = append(kept, r)
			switch {
			case !w.hasSink(d.owner):
			case w.role(int(slot)) == SlotTransporter:
				if w.roleCount(d.city, SlotTransporter) == 0 ||
					w.onlyGatherersBusy(d.city, SlotTransporter, 0) {
					w.messageCity(d.owner, d.city, MsgNoTransporter, msgThrottle)
				}
			case w.role(int(slot)) == slotBuilder:
				if w.roleCount(d.city, slotBuilder) == 0 {
					w.messageCity(d.owner, d.city, MsgNoMasterBuilder, msgThrottle)
				}
			}
			continue
		}
		if w.role(int(slot)) == slotBuilder {
			obj, _ := w.object(b.Layer, b.Slot)
			if b.BuildingState == assets.BuildingConstructing {
				if w.sites[b.ID].live() {
					w.StartBuild(unit, b.ID)
				}
			} else if b.HP != obj.MaxHP {
				w.StartBuild(unit, b.ID)
			}
		} else if w.role(int(slot)) == SlotTransporter {
			if w.trainingWantsTrainee(b) {
				w.assignGoto(unit, b.ID)
			}
		} else {
			w.StartGoto(unit, b.ID)
		}
	}
	d.requests = kept
}

// onlyGatherersBusy is the worker search's out flag and the idle filter's
// result: every unit of
// the slot list that fails the idle filter has no task (+0x30) or a
// gather 0x16 as its task.
func (w *World) onlyGatherersBusy(c *assets.CityState, slot int, mode int32) bool {
	for _, id := range w.roleList(c, slot) {
		e := w.entity(uint16(id))
		if id > 0xFFFF || e == nil || !e.BodyDecoded || e.Kind != 0 {
			continue
		}
		if transporterIdle(e.Unit, mode, w.taskOverride) || e.Unit.Task == -1 {
			continue
		}
		if t := w.sched.byID(e.Unit.Task); t == nil || t.Type != TaskGather {
			return false
		}
	}
	return true
}

// unitMode is the +0x48 a city's dispatcher looks for: 0 for a human
// owner, 0x32 for an AI (argument).
func unitMode(p *assets.PlayerState) int32 {
	if p.AI {
		return aiUnitMode
	}
	return 0
}

// findWorker: the idle unit of the slot strictly nearest to pos (no early
// stop).
func (w *World) findWorker(c *assets.CityState, pos Point, slot int, mode int32) (uint16, bool) {
	if slot < 0 {
		return 0, false
	}
	n := w.n()
	best, bestD := uint16(0), int(^uint(0)>>1)
	found := false
	for _, id := range w.roleList(c, slot) {
		if id > 0xFFFF {
			continue
		}
		e := w.entity(uint16(id))
		if e == nil || !e.BodyDecoded || e.Kind != 0 || !transporterIdle(e.Unit, mode, w.taskOverride) {
			continue
		}
		if d := mapDistance(n, e.X, e.Y, pos.X, pos.Y); d < bestD {
			best, bestD, found = uint16(id), d, true
		}
	}
	return best, found
}

// nextJobList picks the first list from city +0x5C4..+0x5CC (list 0 while
// +0x5C4 < 8, else 1 while +0x5C8 < 4, else 2 while +0x5CC < 2, else 3 and
// the three reset) and counts it in +0x5C4 + 4k.
func nextJobList(c *assets.CityState) int {
	r := &c.JobRotation
	k := 3
	switch {
	case r[0] < rotation0:
		k = 0
	case r[1] < rotation1:
		k = 1
	case r[2] < rotation2:
		k = 2
	default:
		r[0], r[1], r[2] = 0, 0, 0
	}
	r[k]++
	return k
}

// serveJobs walks one job list (the inner loop of) and returns what
// stays.
func (w *World) serveJobs(d *dispatcher, list []uint32, idle *[]uint16) []uint32 {
	kept := list[:0]
	for i, id := range list {
		if len(*idle) == 0 {
			// City +0x4DC == 0: message 0x0E when the city has no
			// Transporter or only gatherers are busy.
			if w.roleCount(d.city, SlotTransporter) == 0 || d.noBusy {
				w.messageCity(d.owner, d.city, MsgNoTransporter, msgThrottle)
			}
			return append(kept, list[i:]...)
		}
		e := w.entity(uint16(id))
		if e == nil || !e.Active {
			continue // inactive: dropped
		}
		switch e.Kind {
		case 1:
			if w.serveBuilding(d, e, idle) {
				continue
			}
		case 2:
			if w.serveObject(d, e, idle) {
				continue
			}
		}
		kept = append(kept, id)
	}
	return kept
}

// serveBuilding is the kind-1 branch. It returns true when the entry is
// used up (dropped or a carry was assigned).
func (w *World) serveBuilding(d *dispatcher, b *assets.Entity, idle *[]uint16) bool {
	if b.BuildingState != assets.BuildingConstructing && b.BuildingState != assets.BuildingFinished {
		return false
	}
	if len(b.Wanted)+len(b.Pickup) == 0 {
		return true
	}
	ref := int32(b.ID)
	source, dest := int32(-1), int32(b.ID)
	if len(b.Wanted) != 0 {
		// The first wanted resource the building's city has in stock moves
		// to the front and comes from the nearest storage.
		_, c, _ := w.ownerCity(b)
		for i, r := range b.Wanted {
			if c == nil || int(r) >= len(c.Resources) || c.Resources[r] == 0 {
				continue
			}
			if i != 0 {
				copy(b.Wanted[1:i+1], b.Wanted[:i])
				b.Wanted[0] = r
			}
			source = w.nearestStorage(b)
			break
		}
	}
	if source == -1 {
		if len(b.Pickup) == 0 {
			// A human city posts "you need X": the layer-6 .odb +0x130 of
			// the first wanted resource, + faction for resource 0 (the
			// faction's food: cocoa, mushrooms, maggots). Resource 4's is 0,
			// Mentor.tdb's empty first line. The entry stays.
			if len(b.Wanted) != 0 && w.hasSink(d.owner) {
				r := int(b.Wanted[0])
				if obj, ok := w.object(6, r); ok {
					id := int(obj.Message)
					if r == 0 {
						id += int(d.owner.ID)
					}
					w.messageCity(d.owner, d.city, id, msgThrottle)
				}
			}
			return false
		}
		// Goods to collect go from the building to the nearest storage.
		source, dest = int32(b.ID), w.nearestStorage(b)
		if dest == -1 {
			// [deviation] The original would use a null storage here.
			return false
		}
	}
	s := w.entity(uint16(source))
	if s == nil {
		return false
	}
	unit, ok := w.nearestIdle(idle, Point{s.X, s.Y})
	if !ok {
		return false
	}
	// A carrier already holding the destination's first wanted resource
	// delivers it directly (no source).
	if u := w.entity(unit); u != nil && u.Load != 0 {
		if t := w.entity(uint16(dest)); t != nil && len(t.Wanted) != 0 && u.Cargo == int32(t.Wanted[0]) {
			source = -1
		}
	}
	w.StartCarry(unit, source, dest, ref)
	return true
}

// serveObject is the kind-2 branch: an exhausted object (+0x3C == +0x54)
// or one whose resource the city has no room for (city +0x54 - stock <
// 1) stays; otherwise the idle Transporter nearest to it gets a gather
// task (0x16) and the entry is dropped.
// [deviation] The original does not null-check the Transporter; the port
// keeps the entry when none is found.
func (w *World) serveObject(d *dispatcher, o *assets.Entity, idle *[]uint16) bool {
	if o.Load == o.Resource.Reserved {
		return false
	}
	c := d.city
	if r := int(o.Cargo); r < 0 || r >= len(c.Resources) || c.StorageCap-c.Resources[r] < 1 {
		return false
	}
	unit, ok := w.nearestIdle(idle, Point{o.X, o.Y})
	if !ok {
		return false
	}
	return w.StartGather(unit, o.ID)
}

// transporterIdle: active, +0x48 equal to mode, and either no target
// (+0x6C) and no task (+0x30), or no job (+0x78 == -1) and not both a
// target and a task whose +0x04 is below 1.
func transporterIdle(u assets.UnitState, mode int32, override func(int32) int32) bool {
	if !u.Active || u.Mode != mode {
		return false
	}
	hasTarget, hasTask := u.Target != -1, u.Task != -1
	busy := (hasTarget || hasTask) &&
		(u.Job != -1 || (hasTarget && hasTask && override(u.Task) < 1))
	return !busy
}

// idleTransporters: the city's Transporter list (+0x124) filtered by
// transporterIdle, in list order (city +0x4D4).
// [deviation] The original's rebuild every 50 ticks (while city +0x04
// is null) is not kept: the dispatcher and the panel evaluate it on use.
func (w *World) idleTransporters(p *assets.PlayerState, c *assets.CityState) []uint16 {
	mode := int32(0)
	if p.AI {
		mode = aiUnitMode
	}
	var out []uint16
	for _, id := range w.roleList(c, SlotTransporter) {
		if id > 0xFFFF {
			continue
		}
		e := w.entity(uint16(id))
		if e == nil || !e.BodyDecoded || e.Kind != 0 {
			continue
		}
		if transporterIdle(e.Unit, mode, w.taskOverride) {
			out = append(out, uint16(id))
		}
	}
	return out
}

// taskOverride returns task +0x04 of a live port task, else the saved value.
func (w *World) taskOverride(id int32) int32 {
	for _, c := range w.carries {
		if c.task != nil && c.task.ID == id {
			return c.task.Override
		}
	}
	for _, b := range w.builds {
		if b.task.ID == id {
			return b.task.Override
		}
	}
	for _, g := range w.gathers {
		if g.task.ID == id {
			return g.task.Override
		}
	}
	for _, g := range w.gotos {
		if g.task.ID == id {
			return g.task.Override
		}
	}
	return w.save.Scheduler.Overrides[id]
}

// nearestIdle: the listed Transporter nearest to at (the scan stops at a
// distance below 3), removed from the list. Inactive entries and
// non-Transporters met on the way are dropped.
func (w *World) nearestIdle(idle *[]uint16, at Point) (uint16, bool) {
	l := *idle
	n := w.n()
	best, bestD := -1, int(^uint(0)>>1)
	kept := l[:0]
	for i, id := range l {
		e := w.entity(id)
		if e == nil || !e.Unit.Active || w.roleOf(e) != SlotTransporter {
			continue
		}
		kept = append(kept, id)
		if d := mapDistance(n, e.X, e.Y, at.X, at.Y); d < bestD {
			best, bestD = len(kept)-1, d
			if d < 3 {
				kept = append(kept, l[i+1:]...)
				break
			}
		}
	}
	if best < 0 {
		*idle = kept
		return 0, false
	}
	id := kept[best]
	*idle = append(kept[:best], kept[best+1:]...)
	return id, true
}
