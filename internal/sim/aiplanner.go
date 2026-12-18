package sim

import (
	"slices"

	"github.com/Yeti47/open-nations/internal/assets"
)

// AI planner: the type-0x32 task of an AI city.

// TaskAIPlanner is the AI city's planner task.
const TaskAIPlanner = assets.TaskAIPlanner

const (
	aiPlannerPeriod  = 50 // the original's return
	aiPlannerPhases  = 2  // +0x40
	aiPlannerFirst   = 1  // the Town hall queues +0x1C with delay 1
	aiPlannerMark    = TaskAIPlanner
	aiSiteRadius     = 10 // The original mode 0
	aiSiteJitter     = 9  // 4 - rand() % 9
	aiTowerOffset    = 50 // tower and look-out anchors
	aiPoolMax        = 10 // The original
	aiHousingFull    = 150
	slotMasterBuild  = 11
	slotScholar      = 23
	slotLongbow      = 29
	slotBarracks     = 39
	slotEmbassyB     = 42
	slotAnimalFarm   = 43
	slotConfectioner = 44
	slotCocoaFarm    = 45
	slotLibrary      = 47
	slotMine         = 50
	slotSmallTower   = 52
	slotLargeTower   = 53
	slotPoliceB      = 54
	slotAlchemist    = 56
	slotLookout      = 60
	slotWeaponWorks  = 61
	aiBuildModeCell  = 0 // build entry +4: the entry's own cell
	aiBuildModeNear  = 1 // near a tower or the city cell
)

// aiPriority is the table: the build and training priority of every slot
// (lower first).
var aiPriority = [assets.AISlots]int32{
	9: 1, 10: 15, 11: 2, 12: 99, 13: 10, 14: 5, 15: 14, 16: 14, 17: 12, 18: 14,
	19: 3, 20: 14, 21: 12, 22: 14, 23: 6, 24: 14, 25: 10, 26: 15, 27: 3, 28: 14,
	29: 13, 30: 14, 31: 14, 32: 14, 33: 14, 34: 14, 35: 14, 36: 14, 37: 5, 38: 5,
	39: 8, 40: 0, 41: 7, 42: 14, 43: 13, 44: 14, 45: 9, 46: 4, 47: 15, 48: 12,
	49: 13, 50: 11, 51: 16, 52: 12, 53: 12, 54: 7, 55: 2, 56: 13, 57: 14, 58: 16,
	59: 16, 60: 14, 61: 7,
}

// aiBuild is a build-queue entry: slot +0, mode +4, cell +5, priority +0x14.
type aiBuild struct {
	slot    int
	mode    uint8
	x, y, z int
	prio    int32
}

// aiTrain is a training-queue entry: slot, priority.
type aiTrain struct {
	slot int
	prio int32
}

// aiPlanner is the 0x338-byte 0x32: +0x1C controller, +0x20 city, build
// queue +0x24, training queue +0x30, phase +0x3C / period +0x40, the
// wanted arrays +0x44 (economy), +0x13C (aliased by the military's +0x118)
// and +0x234 (controller quotas), and the builder pool +0x32C.
type aiPlanner struct {
	w          *World
	task       *Task
	owner      *assets.PlayerState
	city       *assets.CityState
	controller int32 // controller task id (-1 none)
	build      []aiBuild
	train      []aiTrain
	econ       [assets.AISlots]int32 // +0x44
	block      [assets.AISlots]int32 // +0x13C
	quota      [assets.AISlots]int32 // +0x234
	phase      int32
	period     int32
	pool       []uint16
}

// mil is +0x118 + 4·s: for s >= 9 the block +0x13C, below it the tail of
// the economy's array.
func (p *aiPlanner) mil(s int) int32 {
	if s >= 9 {
		return p.block[s-9]
	}
	return p.econ[53+s]
}

func (p *aiPlanner) setMil(s int, v int32) {
	if s >= 9 {
		if s-9 < len(p.block) {
			p.block[s-9] = v
		}
		return
	}
	p.econ[53+s] = v
}

// newAIPlanner: empty queues, phase 0, period 2, the arrays zeroed; the
// city's reference count +0x38 grows.
func (w *World) newAIPlanner(p *assets.PlayerState, c *assets.CityState, controller int32) *aiPlanner {
	pl := &aiPlanner{w: w, owner: p, city: c, controller: controller, period: aiPlannerPhases}
	t := &Task{ID: w.nextTaskID(), Type: TaskAIPlanner}
	pl.bind(t)
	return pl
}

func (p *aiPlanner) bind(t *Task) {
	t.Save = p.save
	p.task = t
	t.Run = p.run
	if p.w.planners == nil {
		p.w.planners = map[*assets.CityState]*aiPlanner{}
	}
	p.w.planners[p.city] = p
}

// save is the 0x32's save slot: controller, city reference, the build
// queue (slot, u8 mode, priority, x, y, z), the training queue (slot,
// priority), the arrays +0x234, +0x234 (again) and +0x13C, phase, period
// and the builder pool. The second copy of +0x234 is the original's: a
// save written right after a load therefore differs from the loaded file
// in the third array (the loader put it in +0x44).
func (p *aiPlanner) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(p.controller)
	r.cityRef(p.city)
	r.i32(int32(len(p.build)))
	for _, b := range p.build {
		r.i32(int32(b.slot))
		r = append(r, b.mode)
		r.i32(b.prio)
		r.i32(int32(b.x))
		r.i32(int32(b.y))
		r.i32(int32(b.z))
	}
	r.i32(int32(len(p.train)))
	for _, e := range p.train {
		r.i32(int32(e.slot))
		r.i32(e.prio)
	}
	for _, a := range [][assets.AISlots]int32{p.quota, p.quota, p.block} {
		for _, v := range a {
			r.i32(v)
		}
	}
	r.i32(p.phase)
	r.i32(p.period)
	r.i32(int32(len(p.pool)))
	for _, id := range p.pool {
		r.i32(int32(id))
	}
	rec.Payload = r
}

// restoreAIPlanner rebuilds a saved 0x32. The arrays stay where the
// loader puts them (the saved +0x234 copy in +0x13C).
func (w *World) restoreAIPlanner(st assets.SchedTask) *Task {
	a := st.AIPlanner
	p, ok := w.save.PlayerByID(int(a.Player))
	if !ok {
		return nil
	}
	c, ok := p.CityByID(a.City)
	if !ok {
		return nil
	}
	pl := &aiPlanner{w: w, owner: p, city: c, controller: a.Controller,
		quota: a.Wanted, block: a.Block13C, econ: a.Economy,
		phase: a.Phase, period: a.Period}
	if pl.period <= 0 {
		pl.period = aiPlannerPhases
	}
	for _, e := range a.Build {
		pl.build = append(pl.build, aiBuild{slot: int(e.Slot), mode: e.Mode,
			x: int(e.X), y: int(e.Y), z: int(e.Z), prio: e.Prio})
	}
	for _, e := range a.Train {
		pl.train = append(pl.train, aiTrain{slot: int(e.Slot), prio: e.Prio})
	}
	for _, id := range a.Pool {
		pl.pool = append(pl.pool, uint16(id))
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	pl.bind(t)
	return t
}

// run: the task ends once the city is not founded (+0x34); phase 0 is the
// building demand, phase 1 the training demand, and every run starts one
// construction and one training.
func (p *aiPlanner) run() int {
	if !p.city.Founded {
		if p.w.planners[p.city] == p {
			delete(p.w.planners, p.city)
		}
		return 0
	}
	ph := p.phase
	p.phase = (ph + 1) % p.period
	switch ph {
	case 0:
		p.buildingDemand()
	case 1:
		p.trainingDemand()
	}
	p.startConstruction()
	p.startTraining()
	return aiPlannerPeriod
}

func (p *aiPlanner) count(s int) int32 {
	if s < 0 {
		return 0
	}
	return int32(p.w.roleCount(p.city, s))
}

func (p *aiPlanner) queued(s int) int32 { return p.city.TrainingAt(s) }

// factionSlots is the faction's object list + 0x80 + 12·layer (kind 1) or
// + 0xE0 + 12·layer (kind 0): the slots in .odb file order. Without a
// file-ordered table the slots ascend.
func (w *World) factionSlots(layer, kind int) []int {
	if w.slotLists == nil {
		w.slotLists = map[[2]int][]int{}
	}
	key := [2]int{layer, kind}
	if l, ok := w.slotLists[key]; ok {
		return l
	}
	var out []int
	if all, ok := w.objects.(interface{ Objects() []assets.ODBObject }); ok {
		for _, o := range all.Objects() {
			// Content packs: the AI never builds or trains a pack
			// object.
			if o.Layer == layer && o.Kind == kind && !o.Custom {
				out = append(out, o.Slot)
			}
		}
	} else {
		for s := 0; s < assets.AISlots; s++ {
			if o, ok := w.object(layer, s); ok && o.Kind == kind {
				out = append(out, s)
			}
		}
	}
	w.slotLists[key] = out
	return out
}

// cityUnits: the slot list's units that are idle for the original with
// +0x48 == mode, in list order.
func (w *World) cityUnits(c *assets.CityState, slot int, mode int32) []uint16 {
	var out []uint16
	for _, id := range w.roleList(c, slot) {
		if id > 0xFFFF {
			continue
		}
		u := w.entity(uint16(id))
		if u != nil && u.BodyDecoded && u.Kind == 0 && transporterIdle(u.Unit, mode, w.taskOverride) {
			out = append(out, u.ID)
		}
	}
	return out
}

// outsideUnits: the slot list's units outside buildings (+0x6C null) with
// +0x48 == mode, active or not.
func (w *World) outsideUnits(c *assets.CityState, slot int, mode int32) []uint16 {
	var out []uint16
	for _, id := range w.roleList(c, slot) {
		if id > 0xFFFF {
			continue
		}
		u := w.entity(uint16(id))
		if u != nil && u.BodyDecoded && u.Kind == 0 && u.Unit.Target == -1 && u.Unit.Mode == mode {
			out = append(out, u.ID)
		}
	}
	return out
}

// wishHead: the slot of the first wish requirement when its threshold
// is below the residents +0x44, else -1.
func wishHead(c *assets.CityState) int {
	if len(c.Requirements) == 0 || c.Requirements[0].Residents >= c.Residents {
		return -1
	}
	return int(c.Requirements[0].Slot)
}

// regionArea: region +0x28 << 2. Region +0x28 is not saved, so it starts
// at 0 after a load and tracks half-cells claimed minus cleanup releases
// in fillRegion.
func (w *World) regionArea(id int32) int32 {
	w.regionFor(uint32(id))
	return w.regionAreas[uint32(id)] << 2
}

// buildingDemand is the planner's phase 0: while the sites +0x50 are at
// most twice the Master builders (with queued ones), the wanted building
// counts are set by the city's stage and the controller's quotas +0x234
// are added; a building short of its want with no site of its slot gets
// a build entry.
func (p *aiPlanner) buildingDemand() {
	w, c := p.w, p.city
	if c.Constructing > (p.count(slotMasterBuild)+p.queued(slotMasterBuild))*2 {
		return
	}
	r := c.Residents
	if r < 2 {
		r = 1
	}
	wish := wishHead(c)
	idleT := int32(len(w.cityUnits(c, SlotTransporter, 0)))
	idleM := int32(len(w.cityUnits(c, slotMasterBuild, 0)))
	tPct := int32(uint32(p.count(SlotTransporter)*100) / uint32(r))
	iPct := int32(uint32(idleT*100) / uint32(r))
	layer := int(p.owner.ID)
	room := func(s int) int32 {
		o, _ := w.object(layer, s)
		return o.MaxWorkers
	}
	housing := room(slotDwelling)*p.count(slotDwelling) + room(slotLargeDwelling)*p.count(slotLargeDwelling)
	if housing < 2 {
		housing = 1
	}
	occupancy := r * 100 / housing
	b2i := func(b bool) int32 {
		if b {
			return 1
		}
		return 0
	}
	var want [assets.AISlots]int32
	switch c.Finished {
	case 1:
		want[slotSchool] = 1
	case 2:
		want[slotSchool], want[slotDwelling] = 1, 1
	case 3:
		want[slotSchool] = 1
		p.quota[slotLaboratory] = 1
		want[slotDwelling] = 1
	case 4:
		want[slotSchool], want[slotDwelling] = 1, 2
	default:
		if uint32(p.count(SlotTransporter)*10) < uint32(c.Population) {
			for _, s := range w.factionSlots(layer, kindBuilding) {
				if s < assets.AISlots {
					want[s] = p.count(s)
				}
			}
			want[slotDwelling]++
			break
		}
		if w.regionArea(c.ID) < (c.Constructing+c.Finished)*20+40 {
			if w.BuildStatus(p.owner, c, slotLargeTower) == BuildAvailable {
				want[slotLargeTower] = p.count(slotLargeTower) + 1
			} else {
				want[slotSmallTower] = p.count(slotSmallTower) + 1
			}
		}
		if wish != -1 && w.rng.next()%30 == 0 {
			done := true
			for _, id := range w.roleList(c, wish) {
				if b := w.entity(uint16(id)); b == nil || b.BuildingState != assets.BuildingFinished {
					done = false
					break
				}
			}
			if done {
				want[wish] = p.count(wish) + 1
			}
		}
		want[slotSchool] = 1
		switch {
		case r > 25:
			want[slotStorehouse] = 2
		case r > 15:
			want[slotStorehouse] = 1
		}
		want[slotStorehouse] += p.count(slotMine)
		switch {
		case r > 60:
			want[slotMine] = 2
		case r > 25:
			want[slotMine] = 1
		}
		want[slotWeaponWorks] = p.count(slotMine)
		want[SlotBank] = b2i(c.Income > 110)
		want[slotLibrary] = b2i(c.ResearchMoney > 100)
		want[slotDwelling] = p.count(slotDwelling)
		if housing < aiHousingFull {
			freeS := c.StorageCap - c.Resources[resStone]
			freeW := c.StorageCap - c.Resources[resWood]
			busy := tPct > 49 && iPct > 4 && idleT != 0 &&
				(idleM == 0 || r > 69 || freeS > 19 || freeW > 19)
			if occupancy >= 51 && !busy {
				want[slotDwelling]++
			}
		}
		want[slotLargeDwelling] = p.count(slotLargeDwelling)
		want[slotLookout] = r / 20
		switch {
		case r > 40:
			want[slotCocoaFarm] = 2
		case r > 25:
			want[slotCocoaFarm] = 1
		}
		want[slotConfectioner] = p.count(slotCocoaFarm)
		want[slotBarracks] = b2i(r > 15)
		want[slotAnimalFarm] = b2i(r > 40 && c.ID&1 != 0)
		want[slotAlchemist] = b2i(r > 40 && c.ID&1 == 0)
		want[slotEmbassyB] = b2i(r > 15 && len(p.owner.Cities) != 0 && p.owner.Cities[0] == c)
		want[slotPoliceB] = b2i(r > 17)
		want[slotMarket] = b2i(r > 20)
	}
	for _, s := range w.factionSlots(layer, kindBuilding) {
		if s >= assets.AISlots {
			continue
		}
		want[s] += p.quota[s]
		if uint32(p.count(s)) >= uint32(want[s]) {
			continue
		}
		site := false
		for _, id := range w.roleList(c, s) {
			if b := w.entity(uint16(id)); b != nil && b.BuildingState == assets.BuildingConstructing {
				site = true
				break
			}
		}
		if site {
			continue
		}
		switch s {
		case slotStorehouse:
			p.queueStorage()
		case slotSmallTower, slotLargeTower:
			x, y := int(c.X), int(c.Y)
			d := aiTowerOffset
			if w.rng.next()&1 != 0 {
				d = -d
			}
			if p.count(s)&1 == 0 {
				x += d
			} else {
				y += d
			}
			p.queueAt(s, x, y)
		case slotLookout:
			x, y := int(c.X), int(c.Y)
			even := w.rng.next()&1 == 0
			if p.count(s)&1 == 0 {
				if even {
					x, y = x+aiTowerOffset, y+aiTowerOffset
				} else {
					x, y = x-aiTowerOffset, y-aiTowerOffset
				}
			} else if even {
				x, y = x+aiTowerOffset, y-aiTowerOffset
			} else {
				x, y = x-aiTowerOffset, y+aiTowerOffset
			}
			p.queueAt(s, x, y)
		default:
			p.queueBuilding(aiPriority[s], s, -1)
		}
	}
}

// queueStorage: the anchor is the nearest centre of cluster class 8 or
// 13 (by faction and count parity) while the city has fewer than two,
// else the first Mine, else the city cell.
func (p *aiPlanner) queueStorage() {
	w, c := p.w, p.city
	classes := [2]int32{classTree, classStone}
	if p.owner.ID == 1 || p.owner.ID == 2 {
		classes = [2]int32{classStone, classTree}
	}
	var x, y int
	switch n := p.count(slotStorehouse); {
	case uint32(n) < 2:
		best := 0x7FFF
		for _, cc := range w.clusters(classes[n&1]) {
			if d := mapDistance(w.n(), int(c.X), int(c.Y), int(cc[0]), int(cc[1])); d < best {
				best, x, y = d, int(cc[0]), int(cc[1])
			}
		}
	case p.count(slotMine) == 0:
		x, y = int(c.X), int(c.Y)
	default:
		if head, ok := w.roleHead(c, slotMine); ok {
			if m := w.entity(head); m != nil {
				x, y = m.X, m.Y
			}
		}
	}
	p.queueAt(slotStorehouse, x, y)
}

// queueAt is the mode-0 entry: with the slot buildable and no entry of it
// (or of slot -1) queued, the cell is the city's nearest territory border
// cell to the anchor; the original sorts it in.
func (p *aiPlanner) queueAt(s, x, y int) {
	if p.w.BuildStatus(p.owner, p.city, s) != BuildAvailable || p.queuedBuild(s) != 0 {
		return
	}
	cx, cy, cz := p.borderCell(x, y)
	p.insertBuild(aiBuild{slot: s, mode: aiBuildModeCell, x: cx, y: cy, z: cz, prio: aiPriority[s]})
}

// queuedBuild: the entries of the slot or of slot -1.
func (p *aiPlanner) queuedBuild(s int) int {
	n := 0
	for _, e := range p.build {
		if e.slot == s || e.slot == -1 {
			n++
		}
	}
	return n
}

// insertBuild: before the first entry of equal or higher priority.
func (p *aiPlanner) insertBuild(e aiBuild) {
	i := 0
	for i < len(p.build) && p.build[i].prio < e.prio {
		i++
	}
	p.build = slices.Insert(p.build, i, e)
}

// queueBuilding: a mode-1 entry when the slot is buildable and no entry
// of slot or alt is queued; a Dwelling becomes a Large dwelling when that
// is buildable, the residents exceed 20 and rand() % 3 != 0.
func (p *aiPlanner) queueBuilding(prio int32, s, alt int) {
	w, c := p.w, p.city
	if w.BuildStatus(p.owner, c, s) != BuildAvailable {
		return
	}
	for _, e := range p.build {
		if e.slot == s || e.slot == alt {
			return
		}
	}
	if s == slotDwelling && w.BuildStatus(p.owner, c, slotLargeDwelling) == BuildAvailable &&
		c.Residents > 20 && w.rng.next()%3 != 0 {
		s = slotLargeDwelling
	}
	p.insertBuild(aiBuild{slot: s, mode: aiBuildModeNear, prio: prio})
}

// borderCell: the city region's border half-cell (list +0x14) nearest to
// the cell by the toroidal max + min/2 distance, doubled, z -1; (-1, -1,
// -1) without a region.
func (p *aiPlanner) borderCell(x, y int) (int, int, int) {
	w := p.w
	rg := w.regionFor(uint32(p.city.ID))
	n := w.n()
	bx, by := -1, -1
	best := 0x7FFF
	for _, b := range rg.Border {
		cx, cy := wrap(int(b[0])*2, n), wrap(int(b[1])*2, n)
		if d := mapDistance(n, x, y, cx, cy); d < best {
			best, bx, by = d, cx, cy
		}
	}
	return bx, by, -1
}

// pool: the builder pool keeps count[9] <= 5 ? 2: min(count[9] / 2, 10)
// Transporters. Inactive members leave; below the target it takes idle
// free ones (+0x48 = 0x32) but leaves want/4 + 1 of them free (none
// while want <= 2); above it releases from the head.
func (p *aiPlanner) refillPool() {
	w, c := p.w, p.city
	n := uint32(p.count(SlotTransporter))
	want := uint32(aiPoolMax)
	switch {
	case n&^1 < 5:
		want = 2
	case n>>1 < aiPoolMax:
		want = n >> 1
	}
	kept := p.pool[:0]
	for _, id := range p.pool {
		if u := w.entity(id); u != nil && u.Active {
			kept = append(kept, id)
		}
	}
	p.pool = kept
	switch {
	case uint32(len(p.pool)) < want:
		idle := w.cityUnits(c, SlotTransporter, 0)
		leave := uint32(0)
		if want > 2 {
			leave = want>>2 + 1
		}
		for uint32(len(p.pool)) < want && leave < uint32(len(idle)) {
			id := idle[0]
			idle = idle[1:]
			w.entity(id).Unit.Mode = aiPlannerMark
			p.pool = append(p.pool, id)
		}
	case uint32(len(p.pool)) > want:
		for uint32(len(p.pool)) > want {
			if u := w.entity(p.pool[0]); u != nil {
				u.Unit.Mode = 0
			}
			p.pool = p.pool[1:]
		}
	}
}

// bootstrap: the first of Woodcutter, Miner, Master builder (faction 0),
// Miner, Woodcutter, Master builder (faction 1), or Master builder,
// Miner, Woodcutter (faction 2) the city has neither of nor queued.
func (p *aiPlanner) bootstrap() (int, bool) {
	none := func(s int) bool { return p.count(s)+p.queued(s) == 0 && p.queued(s) == 0 }
	var order []int
	switch p.owner.ID {
	case 0:
		order = []int{slotWoodcutter, slotMiner, slotMasterBuild}
	case 1:
		order = []int{slotMiner, slotWoodcutter, slotMasterBuild}
	case 2:
		order = []int{slotMasterBuild, slotMiner, slotWoodcutter}
	}
	for _, s := range order {
		if none(s) {
			return s, true
		}
	}
	return 0, false
}

// trainingDemand is the planner's phase 1: the builder pool, then the
// workers the buildings need (.odb +0xD8 per building), one bootstrap
// unit with priority 0 if the city lacks a first worker (a Scholar
// instead while it is not researched and there is none), else every
// unit short of its demand is queued at its priority.
func (p *aiPlanner) trainingDemand() {
	w, c := p.w, p.city
	r := c.Residents
	p.refillPool()
	layer := int(p.owner.ID)
	var need [assets.AISlots]int32
	for _, s := range w.factionSlots(layer, kindBuilding) {
		o, _ := w.object(layer, s)
		if o.ResidentSlot != -1 && o.ResidentSlot >= 0 && int(o.ResidentSlot) < len(need) {
			need[o.ResidentSlot] += p.count(s)
		}
	}
	if s, ok := p.bootstrap(); ok {
		if o, _ := w.object(layer, s); !w.researched(p.owner, o.ResearchID) &&
			p.count(slotScholar)+p.queued(slotScholar) == 0 && p.queued(slotScholar) == 0 {
			s = slotScholar
		}
		for _, e := range p.train {
			if e.slot == s {
				return
			}
		}
		p.insertTrain(aiTrain{slot: s, prio: 0})
		return
	}
	if len(p.train) != 0 && p.train[0].prio == 0 {
		return
	}
	if r > 20 {
		need[slotMasterBuild] += 2
	} else {
		need[slotMasterBuild]++
	}
	for _, s := range w.factionSlots(layer, kindUnit) {
		if s >= assets.AISlots {
			continue
		}
		need[s] += p.quota[s] - p.queued(s) - p.count(s) + p.mil(s) + p.econ[s]
		if need[s] <= 0 {
			continue
		}
		queued := false
		for _, e := range p.train {
			if e.slot == s {
				queued = true
				break
			}
		}
		if !queued {
			p.insertTrain(aiTrain{slot: s, prio: aiPriority[s]})
		}
	}
}

// insertTrain: before the first entry of equal or higher priority.
func (p *aiPlanner) insertTrain(e aiTrain) {
	i := 0
	for i < len(p.train) && p.train[i].prio < e.prio {
		i++
	}
	p.train = slices.Insert(p.train, i, e)
}

// startConstruction: while the sites do not outnumber the Master builders
// (with queued ones), the head entry is popped and its site searched with
// a footprint enlarged by 2 + rand() % 3 per side: mode 0 within 10 of its
// cell, mode 1 within twice the Town hall's radius of a small tower (rand()
// & 1), a large tower or the city cell, jittered by 4 - rand() % 9. A found
// site (cell - (1, 1)) is placed, listed and gets its construction queue;
// no cost is charged.
func (p *aiPlanner) startConstruction() {
	w, c := p.w, p.city
	if len(p.build) == 0 || p.count(slotMasterBuild)+p.queued(slotMasterBuild) < c.Constructing {
		return
	}
	e := p.build[0]
	p.build = p.build[1:]
	layer := int(p.owner.ID)
	o, ok := w.object(layer, e.slot)
	if !ok {
		return
	}
	h := o.Rows + 2 + int(w.rng.next()%3)
	wd := o.Cols + 2 + int(w.rng.next()%3)
	at := Point{e.x, e.y}
	radius := aiSiteRadius
	if e.mode != aiBuildModeCell {
		at = Point{int(c.X), int(c.Y)}
		small, large := w.roleList(c, slotSmallTower), w.roleList(c, slotLargeTower)
		var tower []uint32
		towerSlot := slotSmallTower
		switch {
		case len(small) != 0 && w.rng.next()&1 != 0:
			tower = small
		case len(large) != 0:
			tower, towerSlot = large, slotLargeTower
		}
		if len(tower) != 0 {
			if b := w.entity(uint16(tower[0])); b != nil {
				at = Point{b.X, b.Y}
			}
			// The head is rotated to the tail (of the list storing it).
			w.roleRotate(c, towerSlot, tower[0])
		}
		n := w.n()
		at.X = wrap(at.X+4-int(w.rng.next()%aiSiteJitter), n)
		at.Y = wrap(at.Y+4-int(w.rng.next()%aiSiteJitter), n)
		th := w.townHall(c, layer)
		radius = int(th.Radius) * 2
	}
	mask := PlacementMask(w.role(e.slot))
	if e.slot != slotMine && e.slot != slotSmallTower && e.slot != slotLargeTower {
		mask |= 0x100
	}
	cell, ok := w.siteSearch(at, h, wd, radius, mask, int64(c.ID))
	if !ok {
		return
	}
	id, ok := w.placeSite(p.owner, c, [3]int{cell.X - 1, cell.Y - 1, 0}, e.slot)
	if !ok {
		return
	}
	c.AddToSlot(e.slot, uint32(id))
	w.newConstruction(id, e.slot)
}

// townHall is the object of the city's first Town hall (city +0x298),
// the faction's Town-hall record when it has none.
func (w *World) townHall(c *assets.CityState, layer int) assets.ODBObject {
	if head, ok := w.roleHead(c, slotTownHall); ok {
		if b := w.entity(head); b != nil {
			if o, ok := w.object(b.Layer, b.Slot); ok {
				return o
			}
		}
	}
	o, _ := w.object(layer, slotTownHall)
	return o
}

// siteSearch: the spiral of the original around the wrapped cell, the
// ring counter stepping by 2 when both sizes are at least 2, rings with
// step·k >= radius not searched; the first cell whose the original flags
// are clear.
func (w *World) siteSearch(c Point, h, wd, radius int, mask uint32, region int64) (Point, bool) {
	step := 1
	if h >= 2 && wd >= 2 {
		step = 2
	}
	n := w.n()
	c = Point{wrap(c.X, n), wrap(c.Y, n)}
	var hit Point
	found := false
	spiral(c, (radius+step-1)/step, func(p Point, _ int) bool {
		q := Point{wrap(p.X, n), wrap(p.Y, n)}
		if w.placementFlags(q.X, q.Y, h, wd, region, mask) == 0 {
			hit, found = q, true
		}
		return found
	})
	return hit, found
}

// startTraining: without an idle free Transporter or with an empty builder
// pool, a pool below two has every non-site School order one Transporter
// per occupant its queue does not cover yet; otherwise training entries
// are popped until one is placed at the first non-site producer (.odb
// +0xE8) accepting it (== 1), which is rotated to the tail of its slot
// list.
func (p *aiPlanner) startTraining() {
	w, c := p.w, p.city
	idle := w.cityUnits(c, SlotTransporter, 0)
	if len(idle) == 0 || len(p.pool) == 0 {
		if len(p.pool) >= 2 {
			return
		}
		for _, id := range w.roleList(c, slotSchool) {
			b := w.entity(uint16(id))
			if b == nil || b.BuildingState == assets.BuildingConstructing {
				continue
			}
			covered := 0
			if q := w.trainings[b.ID]; q != nil {
				covered = len(q.orders)
			}
			for k := len(b.Occupants) - covered; k > 0; k-- {
				w.queueTraining(b.ID, SlotTransporter)
			}
		}
		return
	}
	layer := int(p.owner.ID)
	for len(p.train) != 0 {
		e := p.train[0]
		p.train = p.train[1:]
		o, ok := w.object(layer, e.slot)
		if !ok || o.ProducerSlot < 0 {
			continue
		}
		for _, id := range w.roleList(c, o.ProducerSlot) {
			b := w.entity(uint16(id))
			if b == nil || b.BuildingState == assets.BuildingConstructing || w.CanTrain(b.ID, e.slot) != TrainOK {
				continue
			}
			w.roleRotate(c, o.ProducerSlot, id)
			w.queueTraining(b.ID, e.slot)
			return
		}
	}
}

// researched is the research test against the owner's table (none: only
// -1 is done).
func (w *World) researched(p *assets.PlayerState, id int32) bool {
	if info := w.idb[p.ID]; info != nil {
		return ResearchDone(info, p, id)
	}
	return id == -1
}
