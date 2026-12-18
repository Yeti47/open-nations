package sim

import "github.com/Yeti47/open-nations/internal/assets"

// AI economy: the type-0x33 task of an AI city.

// TaskAIEconomy is the AI city's economy task.
const TaskAIEconomy = assets.TaskAIEconomy

const (
	aiPeriod       = 50            // the original's return
	aiPhases       = 3             // +0x38
	aiNearRadius   = 20            // around the city cell
	aiClusterReach = 59            // nearest cluster centre beyond this ends the search
	aiClusterSpan  = 10            // search radius around a cluster centre
	aiUnitMark     = TaskAIEconomy // +0x48 of a claimed unit: the task type +0x10
	aiSlack        = 5             // a stock this close to the cap is not refilled
	slotLaboratory = 46            // city +0x2E0
	slotSchool     = 0x37          // city +0x34C
	resWood        = 1
	resStone       = 2
	resIron        = 3
	resFood        = 4
)

// aiEconomy is the 0x78-byte 0x33 task: +0x20 city, flags +0x24 wood,
// +0x28 stone, +0x30 food, phase +0x34 and the unit lists +0x3C Miners,
// +0x48 Woodcutters, +0x54 Transporters, +0x60 Hunters (assets.AIMiners...).
type aiEconomy struct {
	w                 *World
	task              *Task
	owner             *assets.PlayerState
	city              *assets.CityState
	wood, stone, food bool
	phase             int32
	lists             [4][]uint16
	// controller is +0x1C (the AI controller's task id), x2c the saved
	// +0x2C and period the second word the original writes after the
	// phase (aiPhases in every save).
	controller int32
	x2c        int32
	period     int32
}

// save is the 0x33's save slot the original: +0x1C, the city reference,
// +0x24 wood, +0x28 stone, +0x2C, +0x30 food, phase and period, then the
// Miner, Woodcutter, Transporter and Hunter lists.
func (e *aiEconomy) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(e.controller)
	r.cityRef(e.city)
	flag := func(v bool) int32 {
		if v {
			return 1
		}
		return 0
	}
	r.i32(flag(e.wood))
	r.i32(flag(e.stone))
	r.i32(e.x2c)
	r.i32(flag(e.food))
	r.i32(e.phase)
	r.i32(e.period)
	for _, l := range e.lists {
		r.i32(int32(len(l)))
		for _, id := range l {
			r.i32(int32(id))
		}
	}
	rec.Payload = r
}

// restoreAIEconomy rebuilds a saved 0x33.
func (w *World) restoreAIEconomy(st assets.SchedTask) *Task {
	a := st.AIEconomy
	p, ok := w.save.PlayerByID(int(a.Player))
	if !ok {
		return nil
	}
	c, ok := p.CityByID(a.City)
	if !ok {
		return nil
	}
	e := &aiEconomy{w: w, owner: p, city: c, wood: a.Wood != 0, stone: a.Stone != 0,
		food: a.Food != 0, phase: a.Phase, controller: i32(st.Record, 0), x2c: a.Field2C,
		period: aiPhases}
	if r := st.Record; r != nil {
		k := 2 // controller, city id
		if a.City != -1 {
			k++
		}
		e.period = i32(r, k+5)
	}
	for i, l := range a.Lists {
		for _, id := range l {
			e.lists[i] = append(e.lists[i], uint16(id))
		}
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: e.save}
	e.task = t
	t.Run = e.run
	w.aiEconomies = append(w.aiEconomies, e)
	return t
}

// run: one phase every 50 ticks while the city is founded
// (+0x34); the task ends otherwise. Phase 2 is trade.go.
func (e *aiEconomy) run() int {
	if !e.city.Founded {
		return 0
	}
	switch e.phase {
	case 0:
		e.gatherAndFood()
		e.sliders()
	case 1:
		e.staff()
	case 2:
		e.trade()
	}
	e.phase = (e.phase + 1) % aiPhases
	return aiPeriod
}

// room: the cap +0x54 less the stock, at least 0.
func room(c *assets.CityState, r int) int32 {
	return max(c.StorageCap-c.Resources[r], 0)
}

// gatherAndFood is the AI economy's phase 0.
func (e *aiEconomy) gatherAndFood() {
	w, c := e.w, e.city
	floorless := true // false once the wood floor was booked
	if e.wood {
		if d := c.StorageCap - c.Resources[resWood]; d > aiSlack {
			if !e.gather(classTree, assets.AIWoodcutters) && c.Resources[resWood] == 0 {
				floorless = false
				c.Resources[resWood] = min(2, c.StorageCap)
			}
		}
	}
	if e.stone {
		if d := c.StorageCap - c.Resources[resStone]; d > aiSlack {
			if !e.gather(classStone, assets.AIMiners) && c.Resources[resStone] == 0 {
				c.Resources[resStone] = min(2, c.StorageCap)
			}
		}
	}
	if e.food {
		if d := c.StorageCap - c.Resources[resFood]; d > aiSlack {
			hunted := e.gather(classAnimal, assets.AIHunters)
			picked := e.gather(classBush, assets.AITransporters)
			if !hunted && !picked {
				// No unit involved: the food is booked directly.
				c.FoodProduced += 2
				c.Resources[resFood] = min(c.Resources[resFood]+2, c.StorageCap)
			}
		}
	}
	if room(c, resIron) > aiSlack && c.Resources[resWood] > 1 &&
		len(e.lists[assets.AIWoodcutters]) != 0 && floorless {
		if w.rng.next()%10 != 0 {
			CityDeposit(c, resIron, 1)                            // The original
			c.Resources[resWood] = max(c.Resources[resWood]-2, 0) // The original
		}
	}
}

// gather: it reports whether an object of the class was found for the
// list's units. With an empty list it finds nothing. The nearest object
// within 20 cells of the city cell wins; else the class's cluster centres
// are tried nearest first up to distance 59, each searched within 10
// cells and dropped when empty. Every unit of the list without a task
// gets a retargeting gather (0x16, +0x38 = 1) on the object; inactive
// units leave the list (+0x48 = 0).
func (e *aiEconomy) gather(class int32, list int) bool {
	if len(e.lists[list]) == 0 {
		return false
	}
	w, c := e.w, e.city
	home := Point{int(c.X), int(c.Y)}
	if o := w.nearestOfClass(home, home, class, aiNearRadius); o != nil {
		e.assign(list, o.ID)
		return true
	}
	centres := append([][3]int32(nil), w.clusters(class)...)
	for {
		best, bestD := -1, 0x7FFF
		for i, cc := range centres {
			if d := mapDistance(w.n(), int(cc[0]), int(cc[1]), home.X, home.Y); d < bestD {
				best, bestD = i, d
			}
		}
		if best < 0 || bestD > aiClusterReach {
			return false
		}
		at := centres[best]
		if o := w.nearestOfClass(Point{int(at[0]), int(at[1])}, home, class, aiClusterSpan); o != nil {
			e.assign(list, o.ID)
			return true
		}
		kept := centres[:0]
		for _, cc := range centres {
			if cc != at {
				kept = append(kept, cc)
			}
		}
		centres = kept
	}
}

// assign is the original's unit loop on object o.
func (e *aiEconomy) assign(list int, o uint16) {
	w := e.w
	kept := e.lists[list][:0]
	for _, id := range e.lists[list] {
		u := w.entity(id)
		if u == nil || !u.Active {
			if u != nil {
				u.Unit.Mode = 0
			}
			continue
		}
		kept = append(kept, id)
		if u.Unit.Task != -1 {
			continue
		}
		if w.StartGather(id, o) {
			w.gathers[id].retarget = true
		}
	}
	e.lists[list] = kept
}

// clusters: the global cluster list of the class.
func (w *World) clusters(class int32) [][3]int32 {
	switch class {
	case classAnimal, classTree:
		return w.save.Clusters[0]
	case classStone:
		return w.save.Clusters[1]
	case classBush:
		return w.save.Clusters[2]
	}
	return nil
}

// sliders: both sliders are cleared; with an income (+0x494), a
// finished first Laboratory and a running research (+0x58) the
// research slider +0x40 takes what the income leaves after the upkeep
// (+0x4A0) and a reserve by the owner's gold (+0x1C): a third below
// 150, a fifth below 250, a tenth below 600.
func (e *aiEconomy) sliders() {
	w, c := e.w, e.city
	c.MotivationRate, c.ResearchRate = 0, 0
	income := c.Income
	if income == 0 {
		return
	}
	labs := w.roleList(c, slotLaboratory)
	if len(labs) == 0 {
		return
	}
	if lab := w.entity(uint16(labs[0])); lab == nil || lab.BuildingState != assets.BuildingFinished {
		return
	}
	if c.ActiveResearch == -1 {
		return
	}
	left := income - c.StandingCharges
	switch gold := e.owner.Gold; {
	case gold < 150:
		left -= income / 3
	case gold < 250:
		left -= income / 5
	case gold < 600:
		left -= income / 10
	}
	c.ResearchRate = max(left*100/income, 0)
}

// staff is the AI economy's phase 1: Woodcutters max(1, workers(1)),
// Miners max(1, workers(2)), Hunters min(3, residents/10), Transporters min(2, residents/5) or 0 while
// there are Hunters.
func (e *aiEconomy) staff() {
	c := e.city
	var woodN, stoneN, huntN int32
	if e.wood {
		woodN = max(e.workers(resWood), 1)
		e.fill(assets.AIWoodcutters, slotWoodcutter, woodN)
	}
	if e.stone {
		stoneN = max(e.workers(resStone), 1)
		e.fill(assets.AIMiners, slotMiner, stoneN)
	}
	if e.food {
		huntN = min(c.Residents/10, 3)
		e.fill(assets.AIHunters, slotHunter, huntN)
		pick := int32(0)
		if len(e.lists[assets.AIHunters]) == 0 {
			pick = min(c.Residents/5, 2)
		}
		e.fill(assets.AITransporters, SlotTransporter, pick)
	}
	// The list sizes go to the city's planner +0x1C (+0x44 + 4·slot:
	// +0x90 Woodcutters, +0xB0 Miners, +0x88 Hunters).
	if pl := e.w.planners[c]; pl != nil {
		pl.econ[slotWoodcutter], pl.econ[slotMiner], pl.econ[slotHunter] = woodN, stoneN, huntN
	}
}

// workers is the wanted worker count for wood (1) or stone (2): a base by the
// owner's faction (wood 4/2/3, stone 2/4/3 for factions 0/1/2), times
// 0, 1 or 2 by residents (<= 8 with a base of 1 or less, < 16, else),
// halved; at least 1 while the stock is below 10 % of the cap.
func (e *aiEconomy) workers(r int) int32 {
	c := e.city
	bases := map[int][3]int32{resWood: {4, 2, 3}, resStone: {2, 4, 3}}[r]
	f := e.owner.ID
	if f < 0 || f > 2 {
		return 0
	}
	k := bases[f]
	var m int32
	switch {
	case c.Residents >= 16:
		m = 2
	case c.Residents > 8 || k > 1:
		m = 1
	}
	n := k * m >> 1
	pct := int32(0)
	if c.StorageCap != 0 {
		pct = c.Resources[r] * 100 / c.StorageCap
	}
	if pct < 10 && n == 0 {
		return 1
	}
	return n
}

// fill: the list grows from the city's idle units of the slot (with +0x48
// == 0), marking them +0x48 = 0x33, and shrinks from the front: a dropped
// unit gets +0x48 = 0 and, when the city has a School, an approach to its
// first one.
func (e *aiEconomy) fill(list, slot int, n int32) {
	w, c := e.w, e.city
	var idle []uint16
	for _, id := range w.roleList(c, slot) {
		if id > 0xFFFF {
			continue
		}
		u := w.entity(uint16(id))
		if u == nil || !u.BodyDecoded || u.Kind != 0 {
			continue
		}
		if transporterIdle(u.Unit, 0, w.taskOverride) {
			idle = append(idle, u.ID)
		}
	}
	for int32(len(e.lists[list])) < n && len(idle) != 0 {
		id := idle[0]
		idle = idle[1:]
		w.entity(id).Unit.Mode = aiUnitMark
		e.lists[list] = append(e.lists[list], id)
	}
	for int32(len(e.lists[list])) > n {
		id := e.lists[list][0]
		e.lists[list] = e.lists[list][1:]
		u := w.entity(id)
		if u == nil {
			continue
		}
		u.Unit.Mode = 0
		if school, ok := w.roleHead(c, slotSchool); ok {
			w.retire(id)
			w.queueAssigned(id, w.newApproachTask(id, school))
		}
	}
}
