package sim

import "github.com/Yeti47/open-nations/internal/assets"

// AI military: the type-0x34 task of an AI city.

// TaskAIMilitary is the AI city's military task.
const TaskAIMilitary = assets.TaskAIMilitary

const (
	aiMilitaryPeriod = 50 // the original's return
	aiMilitaryFirst  = 33 // +0x20 is queued with delay 33
	aiMilitaryMark   = TaskAIMilitary
	aiHunterQuota    = 6  // want[17] = min(q, 6)
	aiPatrolSpread   = 41 // rand() % 41 - 20
	aiGarrisonDelay  = 3  // rand() % 10 + 3
	aiPatrolDelay    = 5  // rand() % 10 + 5
	aiDefendersPer   = 3  // the bucket head advances after 3 defenders
	slotMilitaryLo   = 0x1D
	slotMilitaryHi   = 0x24
	slotDiplomatUnit = 13
)

// aiMilitary is the 0x40-byte 0x34: +0x1C controller, +0x20 city, phase
// +0x24 / period +0x28, the intruder list +0x2C, the reserve percent +0x38
// and the busy byte +0x3C (neither saved).
type aiMilitary struct {
	w          *World
	task       *Task
	owner      *assets.PlayerState
	city       *assets.CityState
	controller int32
	phase      int32
	period     int32
	intruders  []uint16
	reserve    int32
	busy       bool
}

// newAIMilitary creates a city's AI military task (0x34).
func (w *World) newAIMilitary(p *assets.PlayerState, c *assets.CityState, controller int32) *aiMilitary {
	m := &aiMilitary{w: w, owner: p, city: c, controller: controller, period: aiPlannerPhases}
	t := &Task{ID: w.nextTaskID(), Type: TaskAIMilitary}
	m.bind(t)
	return m
}

func (m *aiMilitary) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(m.controller)
		r.cityRef(m.city)
		r.i32(m.phase)
		r.i32(m.period)
		r.i32(int32(len(m.intruders)))
		for _, id := range m.intruders {
			r.i32(int32(id))
		}
		rec.Payload = r
	}
	m.task = t
	t.Run = m.run
	if m.w.militaries == nil {
		m.w.militaries = map[*assets.CityState]*aiMilitary{}
	}
	m.w.militaries[m.city] = m
}

// restoreAIMilitary rebuilds a saved 0x34.
func (w *World) restoreAIMilitary(st assets.SchedTask) *Task {
	a := st.AIMilitary
	p, ok := w.save.PlayerByID(int(a.Player))
	if !ok {
		return nil
	}
	c, ok := p.CityByID(a.City)
	if !ok {
		return nil
	}
	m := &aiMilitary{w: w, owner: p, city: c, controller: a.Controller,
		phase: a.Phase, period: a.Period}
	if m.period <= 0 {
		m.period = aiPlannerPhases
	}
	for _, id := range a.Intruders {
		m.intruders = append(m.intruders, uint16(id))
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	m.bind(t)
	return t
}

func (m *aiMilitary) count(s int) int32 { return int32(m.w.roleCount(m.city, s)) }

// run: with Hunters, a military unit or a Barracks, phase 0 sets the
// quotas and garrisons, phase 1 defends; the task never ends.
func (m *aiMilitary) run() int {
	armed := m.count(slotHunter) + m.count(slotBarracks)
	for s := slotLongbow; s < slotLongbow+8; s++ {
		armed += m.count(s)
	}
	if armed == 0 {
		return aiMilitaryPeriod
	}
	if m.phase == 0 {
		m.quotas()
		m.garrisons()
	} else {
		m.defend()
	}
	m.phase = (m.phase + 1) % m.period
	return aiMilitaryPeriod
}

// quotas: Long-bows for the towers' garrison room (.odb +0xDC), q =
// residents/10 + (Transporters - 15) / 4 split over the slots 0x24 down
// to 0x1D (half of the rest to each slot whose producer's first building
// is finished and accepts it), min(q, 6) Hunters. The planner's +0x118
// takes each unit's want; the claimed units (+0x48 = 0x34, outside
// buildings) are topped up from the free ones or released from the head
// to (100 - reserve) % of it.
func (m *aiMilitary) quotas() {
	w, c := m.w, m.city
	layer := int(m.owner.ID)
	var want [assets.AISlots]int32
	room := func(s int) int32 {
		o, _ := w.object(layer, s)
		return o.MaxOccupants
	}
	want[slotLongbow] = m.count(slotLargeTower)*room(slotLargeTower) + m.count(slotSmallTower)*room(slotSmallTower)
	q := c.Residents / 10
	if n := m.count(SlotTransporter); n > 15 {
		q += (n - 15) >> 2
	}
	for s := slotMilitaryHi; s >= slotMilitaryLo; s-- {
		o, _ := w.object(layer, s)
		head, ok := w.roleHead(c, o.ProducerSlot)
		if o.ProducerSlot < 0 || !ok {
			continue
		}
		b := w.entity(head)
		if b == nil || b.BuildingState != assets.BuildingFinished || w.CanTrain(b.ID, s) != TrainOK {
			continue
		}
		half := q >> 1
		q -= half
		want[s] += half
	}
	want[slotHunter] = min(q, aiHunterQuota)
	pl := w.planners[c]
	for _, s := range w.factionSlots(layer, kindUnit) {
		if s >= assets.AISlots {
			continue
		}
		if pl != nil {
			pl.setMil(s, want[s])
		}
		claimed := w.outsideUnits(c, s, aiMilitaryMark)
		target := uint32((100-m.reserve)*want[s]) / 100
		switch {
		case uint32(len(claimed)) < target:
			for _, id := range w.outsideUnits(c, s, 0) {
				if uint32(len(claimed)) >= target {
					break
				}
				w.entity(id).Unit.Mode = aiMilitaryMark
				claimed = append(claimed, id)
			}
		case uint32(len(claimed)) > target:
			for uint32(len(claimed)) > target {
				w.entity(claimed[0]).Unit.Mode = 0
				claimed = claimed[1:]
			}
		}
	}
}

// garrisons: the idle claimed Long-bows go, one per tower, into the
// finished large then small towers with room (+0x5C below .odb +0xB4): an
// approach 0x07 stored straight in unit +0x30 and queued rand() % 10 + 3.
func (m *aiMilitary) garrisons() {
	w, c := m.w, m.city
	bows := w.cityUnits(c, slotLongbow, aiMilitaryMark)
	small := append([]uint32(nil), w.roleList(c, slotSmallTower)...)
	large := append([]uint32(nil), w.roleList(c, slotLargeTower)...)
	for _, list := range [2][]uint32{large, small} {
		for _, id := range list {
			if len(bows) == 0 {
				return
			}
			b := w.entity(uint16(id))
			if b == nil || b.BuildingState != assets.BuildingFinished {
				continue
			}
			o, _ := w.object(b.Layer, b.Slot)
			if uint32(len(b.Occupants)) >= uint32(o.MaxWorkers) {
				continue
			}
			unit := bows[0]
			bows = bows[1:]
			t := w.newApproachTask(unit, b.ID)
			if u := w.entity(unit); u != nil {
				u.Unit.Task = t.ID
			}
			w.sched.Schedule(t, int(w.rng.next()%10)+aiGarrisonDelay)
		}
	}
}

// addIntruder: an active object joins the list (its reference count
// +0x2C grows).
func (m *aiMilitary) addIntruder(e *assets.Entity) {
	if e != nil && e.Active {
		m.intruders = append(m.intruders, e.ID)
	}
}

// intruderValid: a unit not attacking stays an intruder while it stands
// in this city's territory and is no Diplomat or Trader; an attacking
// one while its target is of the controller's faction.
func (m *aiMilitary) intruderValid(e *assets.Entity) bool {
	w := m.w
	if a := w.attacks[e.ID]; a != nil && e.Unit.Task == a.task.ID {
		t := w.entity(a.target)
		if t == nil {
			return false
		}
		o, _ := w.object(t.Layer, t.Slot)
		return int32(o.Layer) == m.owner.ID
	}
	rg := w.territoryAt(e.X, e.Y)
	return rg != nil && int32(rg.ID) == m.city.ID && w.roleOf(e) != slotDiplomatUnit && w.roleOf(e) != slotTrader
}

// defend: the defenders are the claimed and the idle free Hunters and
// military units. Inactive and no longer valid intruders leave the list;
// the others of a faction at war (or without a relation state) go into
// three buckets by threat +0x20. With none, one run in ten sends every
// idle defender outside the territory back to the city cell ± 20.
// Otherwise the head of the first bucket is attacked by every defender
// without an attack, or attacking something less dangerous; the head
// advances after every three.
func (m *aiMilitary) defend() {
	w, c := m.w, m.city
	var defenders []uint16
	for _, s := range []int{slotHunter, 0x1D, 0x1E, 0x1F, 0x20, 0x21, 0x22, 0x23, 0x24} {
		defenders = append(defenders, w.outsideUnits(c, s, aiMilitaryMark)...)
		defenders = append(defenders, w.cityUnits(c, s, 0)...)
	}
	var buckets [3][]uint16
	kept := m.intruders[:0]
	for _, id := range m.intruders {
		e := w.entity(id)
		if e == nil || !e.Active || !m.intruderValid(e) {
			continue
		}
		kept = append(kept, id)
		o, _ := w.object(e.Layer, e.Slot)
		st := w.save.Relations.Relation(int32(o.Layer), m.owner.ID)
		if (st == 1 || st == 0) && e.Threat >= 0 && int(e.Threat) < len(buckets) {
			buckets[e.Threat] = append(buckets[e.Threat], id)
		}
	}
	m.intruders = kept
	level := 0
	for level < 2 && len(buckets[level]) == 0 {
		level++
	}
	m.busy = false
	bucket := buckets[level]
	if len(bucket) == 0 {
		if w.rng.next()%10 != 0 {
			return
		}
		n := w.n()
		for _, id := range defenders {
			u := w.entity(id)
			if u == nil || !u.Active || u.Unit.Task != -1 || u.Unit.Target != -1 {
				continue
			}
			if rg := w.territoryAt(u.X, u.Y); rg != nil && int32(rg.ID) == c.ID {
				continue
			}
			gx := wrap(int(w.rng.next()%aiPatrolSpread)-20+int(c.X), n)
			gy := wrap(int(c.Y)-20+int(w.rng.next()%aiPatrolSpread), n)
			delay := int(w.rng.next()%10) + aiPatrolDelay
			if w.OrderMove(id, Point{gx, gy}) {
				if mv := w.units[id]; mv != nil && mv.Moving {
					mv.ReadyTick = max(mv.ReadyTick, w.tick+int64(delay))
					w.setTopMove(id, &Task{ID: w.nextTaskID(), Type: 0x06})
				}
			}
		}
		return
	}
	m.busy = true
	head, sent := 0, 0
	for _, id := range defenders {
		u := w.entity(id)
		if u == nil || !u.Active {
			continue
		}
		attack := false
		switch top := w.currentTask(id); {
		case u.Unit.Task == -1:
			attack = true
		case top == nil || top.Type != TaskAttack:
			w.dropTask(id)
			attack = true
		default:
			if at := w.attacks[id]; at != nil {
				if t := w.entity(at.target); t == nil || int32(level) < t.Threat {
					attack = true
				}
			}
		}
		if attack {
			target := w.entity(bucket[head])
			if w.mayAct(u, target, false) {
				w.StartAttack(id, target.ID)
			}
			sent++
		}
		if sent > aiDefendersPer-1 {
			head, sent = (head+1)%len(bucket), 0
		}
	}
}

// intrude runs on a unit's hop and on a unit created on the map:
//
//  1. if the unit's own owner is AI, the cell's territory city id joins that
//     owner's controller +0x3C set;
//  2. if the cell's territory belongs to another AI player, the unit joins
//     that city's military intruder list.
func (w *World) intrude(e *assets.Entity) {
	if e == nil || e.Kind != 0 {
		return
	}
	rg := w.territoryAt(e.X, e.Y)
	if rg == nil {
		return
	}
	p, ok := w.save.PlayerByID(int(rg.Faction))
	if !ok {
		return
	}
	if own, ok := w.save.PlayerByID(int(e.Owner)); ok && own.AI {
		if ctl := w.controllers[own.ID]; ctl != nil {
			ctl.addKnownCity(int32(rg.ID))
		}
	}
	if !p.AI || p.ID == e.Owner {
		return
	}
	c, ok := p.CityByID(int32(rg.ID))
	if !ok {
		return
	}
	if m := w.militaries[c]; m != nil {
		m.addIntruder(e)
	}
}
