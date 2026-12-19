package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Construction queue (0x11) and build task (0x0C).

const (
	TaskBuild        = 0x0C
	TaskConstruction = 0x11
	slotBuilder      = 0x0B
	slotTownHall     = 40
	slotSajikiA      = 0x34 // the original's AI request buildings
	slotSajikiB      = 0x35
	slotSajikiUnit   = 0x1D
	// buildingFinishedSet is display set 1: the original sets +0x40 = 1
	// (every saved finished or resident-waiting building draws set 1).
	buildingFinishedSet = 1
	constructionRun     = 10
	workPeriod          = 15  // The original
	repairPeriod        = 20  //  stage 1 without a queue
	repairHP            = 20  // ... HP per repair run
	noQueueWait         = 10  // ... stage 0 without a queue
	staffingFirst       = 599 // The original queues the staffing task
	buildStageWork      = 0
	buildStageStep      = 1
	buildStageWait      = 2
	buildStageMove      = 3
	buildStageLeave     = 4
)

// constructionOrder is one 0x1C-byte order.
type constructionOrder struct {
	object    int32      // +0x00 object slot
	total     int32      // +0x04 units
	remaining int32      // +0x08 units still to consume
	count     int32      // +0x0C
	inputs    [][2]int32 // +0x14 (resource, amount)
}

// constructionQueue is the type-0x11 task held in building +0x30.
type constructionQueue struct {
	task     *Task
	building uint16               // +0x1C
	orders   []*constructionOrder // +0x2C, count +0x30
	hpStep   int32                // +0x34
	span     int32                // +0x38
	per      int32                // +0x3C
	decile   int32                // +0x40
	init     bool                 // +0x44
	builders []uint16             // +0x4C, count +0x50
	count    int32                // +0x54
	rem      int32                // +0x58
}

// live reports whether q is still building +0x30 with +0x04 < 1.
func (q *constructionQueue) live() bool {
	return q != nil && !q.task.Dead && q.task.Override < 1
}

// restoreConstruction rebuilds a saved 0x11 task.
func (w *World) restoreConstruction(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil {
		return nil
	}
	p := &payload{b: r.Payload}
	q := &constructionQueue{building: uint16(p.i32())}
	p.i32() // +0x20 task reference
	for n := p.i32(); n > 0 && p.ok(); n-- {
		o := &constructionOrder{object: p.i32(), total: p.i32(), remaining: p.i32(), count: p.i32()}
		for k := p.i32(); k > 0 && p.ok(); k-- {
			o.inputs = append(o.inputs, [2]int32{p.i32(), p.i32()})
		}
		q.orders = append(q.orders, o)
	}
	q.hpStep, q.span, q.per = p.i32(), p.i32(), p.i32()
	q.init = p.u8() != 0
	for n := p.i32(); n > 0 && p.ok(); n-- {
		q.builders = append(q.builders, uint16(p.i32()))
	}
	q.rem, q.count, q.decile = p.i32(), p.i32(), p.i32()
	if !p.ok() {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: q.save}
	t.Run = func() int { return constructionRun }
	q.task = t
	w.sites[q.building] = q
	return t
}

// payload reads a saved task payload sequentially.
type payload struct {
	b   []byte
	off int
	bad bool
}

func (p *payload) ok() bool { return !p.bad }

func (p *payload) i32() int32 {
	if p.off+4 > len(p.b) {
		p.bad = true
		return -1
	}
	v := int32(u32le(p.b[p.off:]))
	p.off += 4
	return v
}

func (p *payload) u8() byte {
	if p.off >= len(p.b) {
		p.bad = true
		return 0
	}
	v := p.b[p.off]
	p.off++
	return v
}

// step: one unit of work.
func (w *World) step(q *constructionQueue, b *buildTask) int {
	site := w.entity(q.building)
	if site == nil || !site.Active || len(q.orders) == 0 {
		return workPeriod
	}
	obj, _ := w.object(site.Layer, site.Slot)
	o := q.orders[0]
	if q.init {
		q.init = false
		span := o.total
		if span < 11 {
			span = 10
		}
		q.per = 1
		if o.total != 0 {
			q.per = span / o.total
		}
		q.span, q.rem = span, span%q.per
		q.count = q.per - q.rem + span
		q.hpStep = (obj.MaxHP - site.HP) / 9
	}
	switch {
	case (b.stage == buildStageWork || b.stage == buildStageWait) && len(o.inputs) != 0:
		if q.count%q.per != 0 {
			break
		}
		r := int(o.inputs[0][0])
		stock := w.stockOf(site, obj, r)
		if stock == nil || *stock == 0 {
			b.stage = buildStageWait
			break
		}
		b.stage = buildStageStep
		if *stock--; *stock < 0 {
			*stock = 0 // the city path floors at 0; the own stock is non-zero here
		}
		o.remaining--
		if o.inputs[0][1]--; o.inputs[0][1] == 0 {
			o.inputs = o.inputs[1:]
		}
	case b.stage == buildStageStep || len(o.inputs) == 0:
		q.count--
		if q.count%q.per == 0 && len(o.inputs) != 0 {
			b.stage = buildStageMove
		}
		if o.total > 10 {
			d := (o.total - o.remaining) * 10 / o.total
			if d > 8 {
				d = 9
			}
			if d == q.decile {
				break
			}
			q.decile = d
		}
		addHP(site, obj, q.hpStep)
		w.advanceStage(site.ID)
	}
	if q.count != q.per-q.rem {
		return workPeriod
	}
	w.completeOrder(q, site, obj)
	return 0
}

// addHP is the capped +0x44 update every HP change repeats.
// Builders only add, so HP < 1 (the zero-HP handler) is not reached here;
// hits destroy through World.atZeroHP → destroyBuilding (destroy.go).
func addHP(b *assets.Entity, obj assets.ODBObject, n int32) {
	if b.HP += n; b.HP > obj.MaxHP {
		b.HP = obj.MaxHP
	}
	if b.HP < 0 {
		b.HP = 0
	}
}

// completeOrder is the queue's completion step plus the pop: the queue marks
// itself dead and leaves building +0x30, adds one more step of HP, finishes
// the building and posts message 0x01 to its owner at its cell.
func (w *World) completeOrder(q *constructionQueue, site *assets.Entity, obj assets.ODBObject) {
	q.task.Dead = true
	delete(w.sites, q.building)
	addHP(site, obj, q.hpStep)
	id := site.ID
	w.finishConstruction(site, obj)
	w.messageAt(w.entity(id), MsgBuildingFinished, 0) // births may move site
	q.orders = q.orders[1:]
}

// finishConstruction: state 0, then the Town hall only gains HP; any
// other building shows its finished set (+0x40 = 1, display event 7),
// hires the unemployed, may have a Transporter born while short of
// workers (behind the birth roll) and finishes unless it waits for its
// resident (.odb +0xD8 with no occupant +0x5C), which it requests. An AI
// owner's Sajiki slot 0x34/0x35 building first requests .odb +0xDC units
// of slot 0x1D. The city counts one site less (+0x50) and one finished
// building more (+0x4C).
// [deviation] Events 0x3B (to every view) and 0x55 (class-6 buildings,
// the minimap's out-post marker) are not posted; the Town hall's HP never
// drops below 1 here, so its destruction branch is not reachable.
func (w *World) finishConstruction(b *assets.Entity, obj assets.ODBObject) {
	b.BuildingState = assets.BuildingInactive
	p, c, ok := w.ownerCity(b)
	role := obj.BehavesAs()
	if role == slotTownHall {
		addHP(b, obj, obj.MaxHP)
	} else {
		w.setAnimState(b.ID, buildingFinishedSet)
		if obj.MaxWorkers != 0 && ok {
			w.hire(b, obj, c)
			if b.Workers < obj.MaxWorkers && w.growthRoll(c) {
				w.createResident(p, c, b.ID, SlotTransporter)
				// A birth can grow the entity slice.
				b = w.entity(b.ID)
			}
		}
		if obj.ResidentSlot == -1 || len(b.Occupants) != 0 {
			if ok && p.AI && (role == slotSajikiA || role == slotSajikiB) {
				for i := int32(0); i < obj.MaxOccupants; i++ {
					w.postRequest(b, slotSajikiUnit)
				}
			}
			w.finishBuilding(b, obj)
		} else {
			w.postRequest(b, obj.ResidentSlot)
		}
	}
	if ok {
		c.Constructing--
		c.Finished++
	}
}

// finishBuilding completes a building (state != 2 only): state 2 and the
// standing charge. Without production: storage room, the Town-hall start
// (three births: a Master builder and two Transporters; ten of resources
// 1, 2 and 4 for a city after the first), an AI Laboratory's research
// start, a staffing task (0x0A, delay 599) for a building with workers,
// and the wish bookkeeping for .odb +0x128. With production: the
// production queue (startProduction). A finished Embassy may start
// contact with the other players
// (embassyContact). Events 0x2D (a resumed producer) and 0x2E drive the display's work layers
// (worklayers.go). A finished Embassy posts message 0x44 + owner to every other player at its
// cell.
func (w *World) finishBuilding(b *assets.Entity, obj assets.ODBObject) {
	if b.BuildingState == assets.BuildingFinished {
		return
	}
	b.BuildingState = assets.BuildingFinished
	defer w.arm(b.ID) // [enhancement] content_packs: a building weapon
	// Event 0x2E closes the activation (after a producer's 0x2D).
	defer w.activateDisplay(b.ID)
	defer w.scriptEntityEvent(ScriptBuildingFinished, b) // [enhancement] sim_scripts, after the completion
	p, c, ok := w.ownerCity(b)
	if ok {
		c.StandingCharges += obj.Upkeep
	}
	if obj.ProductionID != -1 {
		w.startProduction(b, obj)
		return
	}
	if !ok {
		return
	}
	if obj.Flags&1 != 0 {
		c.StorageCap += obj.Production
	}
	id := b.ID
	switch {
	case obj.BehavesAs() == slotTownHall:
		w.startCityAI(p, c)
		w.createResident(p, c, id, slotBuilder)
		w.createResident(p, c, id, SlotTransporter)
		w.createResident(p, c, id, SlotTransporter)
		if len(p.Cities) < 2 {
			if w.mission != nil && p.ID >= 0 && int(p.ID) < len(w.mission.Factions) {
				copy(c.Resources[:9], w.mission.Factions[p.ID].StartStock[0][:])
			}
		} else {
			c.Resources[1], c.Resources[2], c.Resources[4] = 10, 10, 10
		}
	case obj.BehavesAs() == assets.SlotLaboratory && p.AI:
		// [.odb +0xA0]: the faction's table (layer = player).
		cur := w.cursor(p.ID)
		*cur = 0
		if info := w.table(p); info != nil {
			w.StartResearch(p, c, nextResearch(info, p, cur))
		}
	}
	if obj.MaxWorkers != 0 {
		t := &Task{ID: w.nextTaskID(), Type: assets.TaskStaffing}
		w.bindStaffing(&staffingTask{building: id}, t)
		w.sched.Schedule(t, staffingFirst)
	}
	if obj.WishResidents != 0 {
		fulfilWish(c, obj)
	}
	if obj.BehavesAs() == slotEmbassy {
		if b := w.entity(id); b != nil {
			for i := range w.save.Players {
				if o := &w.save.Players[i]; o.ID != p.ID {
					w.message(o, MsgEmbassy+int(p.ID), 0, b.X, b.Y)
				}
			}
		}
		w.embassyContact(p)
	}
}

// buildTask is the type-0x0C task.
type buildTask struct {
	w        *World
	task     *Task
	unit     uint16 // +0x1C
	building uint16 // +0x48
	work     Point  // +0x30, +0x34; -1 until the first corner
	workZ    int32  // +0x38: the site's z (starts from b +0x10..+0x18)
	stage    int    // +0x3C
	corner   int    // +0x40
	working  bool   // +0x44
	sub      child  // +0x14
	ended    bool   // the destructor ran
}

// StartBuild starts a build task as the dispatcher does: the task goes
// straight into unit +0x30 and is queued with delay 1.
func (w *World) StartBuild(unit, building uint16) bool {
	if w.entity(unit) == nil || w.entity(building) == nil {
		return false
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskBuild} // then its approach
	b := &buildTask{w: w, unit: unit, building: building, stage: buildStageWait,
		work: Point{-1, -1}, workZ: -1}
	b.sub = w.newApproach(unit, building)
	if q := w.sites[building]; q != nil {
		q.builders = append(q.builders, unit)
	}
	t.Run = func() int { return b.run() }
	t.Free = func() { b.end() }
	t.Save = b.save
	b.task = t
	w.builds[unit] = b
	w.entity(unit).Unit.Task = t.ID
	w.sched.Schedule(t, 1)
	return true
}

// restoreBuild rebuilds a saved build task (unit, parent, building,
// +0x24..+0x2C, +0x30..+0x38, +0x3C, u8 +0x44, +0x40).
func (w *World) restoreBuild(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 45 {
		return nil
	}
	unit := uint16(i32(r, 0))
	if _, ok := w.entityIndex(unit); !ok {
		return nil
	}
	b := &buildTask{w: w, unit: unit, building: uint16(i32(r, 2)),
		work: Point{int(i32(r, 6)), int(i32(r, 7))}, workZ: i32(r, 8),
		stage: int(i32(r, 9)), working: r.Payload[40] != 0,
		corner: int(int32(u32le(r.Payload[41:45])))}
	b.sub = w.restoreChild(r.Child, unit)
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: b.save}
	t.Run = func() int { return b.run() }
	t.Free = func() { b.end() }
	b.task = t
	w.builds[unit] = b
	return t
}

func (b *buildTask) run() int {
	w := b.w
	site := w.entity(b.building)
	if site == nil {
		return b.end()
	}
	if b.sub != nil {
		if d := b.sub.run(); d != 0 {
			return d
		}
		ok := b.sub.ok()
		b.sub = nil
		if ok && b.stage != buildStageLeave {
			if b.stage == buildStageMove {
				b.stage = buildStageWork
			} else {
				b.stage = buildStageMove
			}
			return 1
		}
		return b.leave(site)
	}
	var q *constructionQueue
	if site.BuildingState == assets.BuildingConstructing {
		if q = w.sites[b.building]; q == nil {
			return b.leave(site)
		}
	} else if b.stage == buildStageWait {
		return b.leave(site)
	}
	obj, _ := w.object(site.Layer, site.Slot)
	switch b.stage {
	case buildStageWork:
		d := b.turn()
		if d == 0 {
			if q == nil {
				d, b.stage = noQueueWait, buildStageStep
			} else {
				d = w.step(q, b)
			}
		}
		if b.stage == buildStageStep {
			b.startWorking()
		}
		if d != 0 {
			return d
		}
	case buildStageStep:
		b.startWorking()
		if q != nil {
			if d := w.step(q, b); d != 0 {
				return d
			}
			break
		}
		// Repair: one gold for 20 HP.
		p, _, _ := w.ownerCity(site)
		if !site.Active || p == nil || p.Gold == 0 {
			break
		}
		w.addGold(p, -1) // The original
		addHP(site, obj, repairHP)
		if site.HP != obj.MaxHP {
			b.stage = buildStageMove
			return repairPeriod
		}
	case buildStageWait:
		if d := w.step(q, b); d != 0 {
			return d
		}
	case buildStageMove:
		b.stopWorking()
		b.nextCorner(site, obj)
		w.startMove(b.unit, b.work)
		w.setMoveZ(b.unit, b.workZ)
		b.sub = &moveChild{w, b.unit}
		return 1
	}
	return b.leave(site)
}

// buildWorkRepeats is +0x11 of the build task's 0x19: the hammer loops
// until the 0x27 of stage 3 or the destructor.
const buildWorkRepeats = 0x4000

// startWorking is the original's +0x44 0 -> 1 edge (stage 0 after a
// step that moved to stage 1, and stage 1): event 0x19 with set 2 and
// the unit's sound frame .odb +0x04.
func (b *buildTask) startWorking() {
	if !b.working {
		b.working = true
		b.w.playAnimN(b.unit, AnimWork, buildWorkRepeats)
	}
}

// stopWorking is the +0x44 1 -> 0 edge of stage 3 and of the destructor
// the original: event 0x27.
func (b *buildTask) stopWorking() {
	if b.working {
		b.working = false
		b.w.stopAnim(b.unit)
	}
}

// leave is the tail: walk to the exit cell, then end.
func (b *buildTask) leave(site *assets.Entity) int {
	if b.stage == buildStageLeave {
		return b.end()
	}
	b.stage = buildStageLeave
	b.w.startMove(b.unit, b.w.exitCell(site))
	b.w.setMoveZ(b.unit, int32(site.Z)) // the exit cell b +0x70 carries the site's z
	b.sub = &moveChild{b.w, b.unit}
	return 1
}

// end is the task's deletion: the destructor the original takes the unit
// off a live queue's builders and asks for a new Master builder when none
// is left; the unit's +0x30 is cleared.
func (b *buildTask) end() int {
	if b.ended {
		return 0
	}
	b.ended = true
	w := b.w
	b.stopWorking() // The original posts 0x27 while +0x44 is set
	if q := w.sites[b.building]; q.live() {
		for i, id := range q.builders {
			if id == b.unit {
				q.builders = append(q.builders[:i:i], q.builders[i+1:]...)
				break
			}
		}
		if len(q.builders) == 0 {
			if site := w.entity(b.building); site != nil {
				w.postRequest(site, slotBuilder)
			}
		}
	}
	if w.builds[b.unit] == b {
		delete(w.builds, b.unit)
	}
	if u := w.entity(b.unit); u != nil && u.Unit.Task == b.task.ID {
		u.Unit.Task = -1
	}
	return 0
}

// turn is stage 0's facing turn toward corner mod 8: one step per run with
// the .odb +0xC4 >> 2 delay, none for the last step.
func (b *buildTask) turn() int {
	w := b.w
	e := w.entity(b.unit)
	if e == nil {
		return 0
	}
	target := wrap(b.corner, 8)
	cur := int(e.Direction)
	if u := w.units[b.unit]; u != nil {
		cur = int(u.Dir)
	}
	d := target - cur // The original
	alt := d - 8
	if d < 0 {
		alt = d + 8
	}
	if abs(alt) <= abs(d) {
		d = alt
	}
	wait := 0
	if d != 0 {
		step := 1
		if d < 0 {
			step = -1
		}
		cur = wrap(cur+step, 8)
		wait = 1
		if obj, ok := w.object(e.Layer, e.Slot); ok && obj.StepCost[0]&^3 >= 5 {
			wait = obj.StepCost[0] >> 2
		}
	}
	if abs(d) < 2 {
		wait = 0
	}
	e.Direction = uint8(cur)
	if u := w.units[b.unit]; u != nil {
		u.Dir = uint8(cur)
	}
	return wait
}

// nextCorner: the next work cell around the site.
func (b *buildTask) nextCorner(site *assets.Entity, obj assets.ODBObject) {
	x, y := site.X, site.Y
	switch b.corner {
	case 5:
		b.corner = 0
	case 7:
		b.corner = 2
	}
	if b.corner++; b.corner == 4 {
		b.corner = 0
	}
	switch b.corner {
	case 0:
		x, y = x-obj.Cols, y-obj.Rows>>1
		b.corner = 5
	case 1:
		x, y = x+1, y-obj.Cols>>1
	case 2:
		x, y = x-obj.Cols>>1, y+1
		b.corner = 7
	case 3:
		x, y = x-obj.Cols>>1, y-obj.Rows
	}
	n := b.w.n()
	b.work = Point{wrap(x, n), wrap(y, n)}
	b.workZ = int32(site.Z)
}

// save is the build task's save slot: unit, parent, building,
// +0x24..+0x2C (always -1), work cell +0x30..+0x38, stage +0x3C, u8
// +0x44, corner +0x40; then the child.
func (b *buildTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(b.unit))
	r.i32(noParent)
	r.i32(int32(b.building))
	r.i32(-1)
	r.i32(-1)
	r.i32(-1)
	r.i32(int32(b.work.X))
	r.i32(int32(b.work.Y))
	r.i32(b.workZ)
	r.i32(int32(b.stage))
	r = append(r, boolU8(b.working))
	r.i32(int32(b.corner))
	rec.Payload = r
	rec.Child = b.w.childRecords(b.sub, b.unit)
}

// ConstructionStatus holds panel 15's live construction state for a building
// site.
type ConstructionStatus struct {
	Progress int32      // 0..100%
	Paused   bool       // +0x04 > 0
	Inputs   [][2]int32 // head order's remaining (resource, need) pairs
}

// ConstructionInfo returns the live construction queue state for buildingID,
// matching the original.
func (w *World) ConstructionInfo(buildingID uint16) (ConstructionStatus, bool) {
	if w == nil {
		return ConstructionStatus{}, false
	}
	q := w.sites[buildingID]
	if q == nil || q.task == nil || q.task.Dead || len(q.orders) == 0 {
		return ConstructionStatus{}, false
	}
	var pct int32
	if !q.init && q.span > 0 {
		pct = ((q.per - q.rem - q.count + q.span) * 100) / q.span
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
	}
	inputs := make([][2]int32, len(q.orders[0].inputs))
	copy(inputs, q.orders[0].inputs)
	return ConstructionStatus{
		Progress: pct,
		Paused:   q.task.Override > 0,
		Inputs:   inputs,
	}, true
}
