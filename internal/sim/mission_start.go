package sim

import (
	"fmt"
	"slices"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Mission start: the new-game setup (steps 1–6).

const (
	// clusterSearchMask is 0x13E: the original's forest/bush/stone cluster check.
	clusterSearchMask = 0x13E
	// clusterPlaceMask is 0x17E: the original's per-cell placement flags.
	clusterPlaceMask = 0x17E
	// clusterSiteMask is 0x117E: the original's check.
	clusterSiteMask = 0x117E
	// clusterMaxSteps is the original's 10,000-step spiral cap.
	clusterMaxSteps = 10000
	// autosaveDelay is * 10; task 0x39 runs at tick 1 and exits.
	autosaveFirstDelay = 1
	// aiControllerFirst is the original's delay for the 0x30 task.
	aiControllerFirst = 1
	// aiControllerStates is - (6 - 3 = 3).
	aiControllerStates = 3
)

// MissionOptions configures a new mission start.
type MissionOptions struct {
	Campaign        uint32
	Mission         assets.Mission
	LocalFaction    int32 // < 0 auto-detects the unique Present && !AI slot (else 0)
	MapSize         uint32
	Seed            int32
	ClusterSeed     uint32 // replaces srand(time(0)) (0 defaults to uint32(Seed) or 1)
	ResourceDensity int    // 0..2 (sparse, normal, rich)
	TechLevel       int    // 0..2 (in campaign 4: 0, 1->12, 2->20)
	WealthLevel     int    // 0..2 (in campaign 4: 300/3000/10000 gold, 15/20/25 stock)
	// DisableAutosaveTask skips queueing the tick-1 0x39 stub (== 0).
	DisableAutosaveTask bool
	// Humans are the human factions of a network game; every other present
	// slot is AI. Nil: LocalFaction alone is human. LocalFaction is then
	// the reference faction (the lobby host's), the same on every peer.
	Humans []int32
	// Network selects the networked mission check (with set: last player
	// standing) and skips the autosave stub.
	Network bool

	Tiles   *assets.GlobalTiles
	DVM     *assets.DVM
	ODB     ObjectLookup
	IDB     map[int32]*assets.InfoTable
	Weapons *assets.WDB
	Texts   *assets.TextTable
}

// StartMission runs the single-player mission-start setup (steps 1–6) and
// returns the new World at tick 0.
func StartMission(opts MissionOptions) (*World, error) {
	ms := opts.Mission
	localFaction := resolveLocalFaction(opts.LocalFaction, ms)

	if opts.Campaign == 4 {
		applyInfiniteWealth(&ms, opts.WealthLevel)
	}

	log2Size := ms.MapSize
	if ms.Seed == -1 || log2Size == 0 {
		if opts.MapSize != 0 {
			log2Size = opts.MapSize
		} else {
			log2Size = 8
		}
	}
	if log2Size < 4 || log2Size > 10 {
		return nil, fmt.Errorf("mission map log2Size %d out of range [4, 10]", log2Size)
	}

	seed := ms.Seed
	if ms.Seed == -1 {
		seed = opts.Seed
	}

	var cells []assets.Cell
	var rngState uint32
	if seed == -2 {
		cells = InitTerrainCells(log2Size)
		rngState = 1
	} else {
		var err error
		cells, rngState, err = GenerateTerrain(log2Size, seed, opts.Tiles)
		if err != nil {
			return nil, err
		}
	}

	n := 1 << log2Size
	half := n / 2
	terrMap := make([]byte, half*half)
	for i := range terrMap {
		terrMap[i] = assets.MapUnclaimed
	}

	save := &assets.Savegame{
		Version:      0x6A,
		Campaign:     opts.Campaign,
		Mission:      ms.ID,
		LocalFaction: localFaction,
		N:            n,
		Cells:        cells,
		Territory:    assets.Territory{Map: terrMap},
		Relations: assets.Relations{
			Head: 3,
			Pairs: []assets.Relation{
				{A: 0, B: 1, State: 0},
				{A: 0, B: 2, State: 0},
				{A: 1, B: 2, State: 0},
			},
		},
		Raw: assets.SaveRaw{
			PlayerSlotCnt: 3,
			Minimap:       assets.MinimapState{MapN: uint32(n)},
		},
	}

	// Pre-populate all participating players in ascending faction order (0..2)
	// before creating any tasks so PlayerState pointers stay stable.
	// [deviation] A network game fills the factions without a player with
	// AI players; the original's network games have none.
	human := func(k int32) bool {
		if opts.Humans == nil {
			return k == localFaction
		}
		return slices.Contains(opts.Humans, k)
	}
	for k := 0; k < len(ms.Factions); k++ {
		if !human(int32(k)) && !(ms.Factions[k].Present && ms.Factions[k].AI) {
			continue
		}
		ai := !human(int32(k))
		p := assets.PlayerState{
			ID:           int32(k),
			Field14:      1,
			Name:         "Spieler",
			AI:           ai,
			ActiveCityID: -1,
			Diplomacy:    [3][2]uint8{{1, 1}, {1, 1}, {1, 1}},
			Raw: assets.PlayerRaw{
				Field20: 2,
				Field24: 8,
			},
		}
		save.Players = append(save.Players, p)
	}

	w := NewWorld(save, opts.Tiles)
	w.SetResearchTables(opts.IDB, opts.ODB)
	w.SetMission(&ms)
	w.SetTexts(opts.Texts)
	w.SetWeapons(opts.Weapons)
	w.rng.state = rngState

	// Step 1–3: fresh ring (slot 0, tick 0), respawn 0x37 at 299, and autosave
	// stub 0x39 at 1 when != 0.
	w.sched = NewScheduler(0, 0)
	w.save.Scheduler.NextTaskID = 0
	rs := &respawnTask{w: w}
	rt := &Task{ID: w.nextTaskID(), Type: TaskRespawn}
	rs.task, rt.Run, rt.Save = rt, rs.run, rs.save
	w.respawn = rs
	w.sched.Schedule(rt, respawnPeriod)

	w.network = opts.Network
	if !opts.DisableAutosaveTask && !opts.Network { // not under DirectPlay
		w.armAutosave()
	}

	// Step 4: seed -1 cluster & resource generation.
	if ms.Seed == -1 {
		cseed := opts.ClusterSeed
		if cseed == 0 {
			if seed != 0 {
				cseed = uint32(seed)
			} else {
				cseed = 1
			}
		}
		w.generateClusters(cseed, opts.ResourceDensity)
	}

	// Step 5: the original research init for local human + AI players, and
	// the original AI controller 0x30 (delay 1) for each AI player.
	for i := range w.save.Players {
		p := &w.save.Players[i]
		w.initPlayerResearch(p, ms.Factions[p.ID])
		if p.AI {
			w.initAIController(p, ms.Factions[p.ID])
		}
	}

	// Step 6: the original per player (0..2) and no-.dvm start spawn.
	for i := range w.save.Players {
		p := &w.save.Players[i]
		w.setupPlayer(p, ms.Factions[p.ID], opts.Campaign, opts.TechLevel)
		if ms.MapFile == "" {
			w.spawnSkirmishStart(p)
		}
	}

	// Step 7.dvm placement when a mission map is present.
	if ms.MapFile != "" && opts.DVM != nil {
		w.placeDVM(opts.DVM, ms)
	}

	return w, nil
}

func resolveLocalFaction(explicit int32, ms assets.Mission) int32 {
	if explicit >= 0 && explicit < int32(len(ms.Factions)) {
		return explicit
	}
	for k, f := range ms.Factions {
		if f.Present && !f.AI {
			return int32(k)
		}
	}
	return 0
}

// applyInfiniteWealth applies the Infinite map's wealth option.
func applyInfiniteWealth(ms *assets.Mission, wealth int) {
	var stock, gold int32
	switch wealth {
	case 0:
		stock, gold = 15, 300
	case 1:
		stock, gold = 20, 3000
	case 2:
		stock, gold = 25, 10000
	default:
		return
	}
	for k := range ms.Factions {
		ms.Factions[k].Gold = gold
		for r := 0; r < 6; r++ {
			ms.Factions[k].StartStock[0][r] = stock
		}
	}
}

// initPlayerResearch: apply tech level, locked building/unit slots (.odb
// +0xE4), and pre-researched flags.
func (w *World) initPlayerResearch(p *assets.PlayerState, f assets.MissionFaction) {
	info := w.table(p)
	if info == nil {
		return
	}
	if f.Tech != 0 {
		w.applyTechLevel(p, f.Tech)
	}
	flags := f.ResearchFlags
	lockSlot := func(slot uint32) {
		if slot == 0 {
			return
		}
		o, ok := w.object(int(p.ID), int(slot))
		if !ok {
			return
		}
		if e := p.ResearchRef(o.ResearchID); e != nil {
			e.Flag = 1
			if int(o.ResearchID) < len(flags) {
				flags[o.ResearchID] = 1
			}
		}
		if w.lockedSlots == nil {
			w.lockedSlots = map[[2]int]int32{}
		}
		w.lockedSlots[[2]int{int(p.ID), int(slot)}] = researchLocked
	}
	for _, slot := range f.LockedBuildings {
		lockSlot(slot)
	}
	for _, slot := range f.LockedUnits {
		lockSlot(slot)
	}
	for i := 0; i < len(flags) && i < len(p.Research); i++ {
		if flags[i] != 0 {
			if rec, ok := info.At(uint32(i)); ok {
				p.Research[i].Progress = float32(int32(rec.Cost))
			}
		}
	}
}

// applyTechLevel: enable entries with id <= tech.
func (w *World) applyTechLevel(p *assets.PlayerState, tech uint32) {
	info := w.table(p)
	if info == nil {
		return
	}
	n := uint32(info.Len())
	for id := uint32(0); id < n && id <= tech; id++ {
		rec, ok := info.At(id)
		if !ok || int(id) >= len(p.Research) {
			break
		}
		p.Research[id].Flag = 1
		p.Research[id].Progress = float32(int32(rec.Cost))
	}
	// Content packs: new research with a tech level starts researched
	// from that level on.
	for _, rec := range info.Records() {
		if rec.Custom && rec.Tech >= 0 && uint32(rec.Tech) <= tech {
			e := p.ResearchRef(int32(rec.ID))
			e.Flag, e.Progress = 1, float32(int32(rec.Cost))
		}
	}
}

// researchLocked is the research id mission locks give an object: one past
// the original table (len(idb) is always 30), so never done.
const researchLocked = 30

// initAIController creates player's AI controller, scheduled at delay 1.
func (w *World) initAIController(p *assets.PlayerState, f assets.MissionFaction) {
	param := int32(f.AIParam) - 1
	state := param
	if state == -1 {
		state = w.rng.next() % aiControllerStates
	}
	cooldown := int32(15)
	if state == 0 {
		cooldown = 10
	}
	switch p.ID {
	case 0:
		cooldown = (cooldown * 15) / 10
	case 1:
		cooldown *= 2
	}
	ctl := &aiController{
		w:        w,
		player:   p,
		state:    state,
		cooldown: cooldown,
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskAIController}
	ctl.bind(t)
	p.Field14++
	w.sched.Schedule(t, aiControllerFirst)
}

// setupPlayer sets up one mission player.
func (w *World) setupPlayer(p *assets.PlayerState, f assets.MissionFaction, campaign uint32, techLevel int) {
	p.Gold = 0
	if w.playerTasks == nil {
		w.playerTasks = map[int32][]*Task{}
	}
	income := &Task{
		ID:   w.nextTaskID(),
		Type: assets.TaskIncome,
		Run:  func() int { return w.IncomeTick(p) },
		Save: savePlayerTask(p),
	}
	w.playerTasks[p.ID] = append(w.playerTasks[p.ID], income)
	w.sched.Schedule(income, incomePeriod)

	if campaign == 4 {
		switch techLevel {
		case 1:
			w.applyTechLevel(p, 12)
		case 2:
			w.applyTechLevel(p, 20)
		}
	}

	if !p.AI {
		mcheck := &Task{
			ID:   w.nextTaskID(),
			Type: assets.TaskPlayer2D,
			Run:  func() int { return w.runMissionCheck(p) },
			Save: savePlayerTask(p),
		}
		w.sched.Schedule(mcheck, missionPeriod)

		id := p.ID
		refresh := &Task{
			ID:   w.nextTaskID(),
			Type: assets.TaskPlayer2F,
			Run: func() int {
				if w.OnPanelRefresh != nil {
					w.OnPanelRefresh(id)
				}
				return panelRefreshPeriod
			},
			Save: savePlayerTask(p),
		}
		w.playerTasks[p.ID] = append(w.playerTasks[p.ID], refresh)
		w.sched.Schedule(refresh, panelRefreshPeriod)

		for slot := 37; slot < len(p.SlotArrayA); slot++ {
			o, ok := w.object(int(p.ID), slot)
			switch {
			case !ok:
				p.SlotArrayA[slot] = 0
			case o.ProductionID != -1:
				p.SlotArrayA[slot] = 0xD
			case o.Class == 5:
				p.SlotArrayA[slot] = 4
			default:
				p.SlotArrayA[slot] = 0
			}
		}
		p.SlotArrayA[46] = 2
		p.SlotArrayA[48] = 9
	}

	// The original adds +0xB28, clamps >= 0, and posts MsgLowGold if < 6.
	w.addGold(p, f.Gold)
}

// spawnSkirmishStart is the mission start's step 6 when the mission has no
// .dvm map.
func (w *World) spawnSkirmishStart(p *assets.PlayerState) {
	n := w.n()
	pos := Point{0, 0}
	if len(w.save.Clusters[4]) > 0 {
		c0 := w.save.Clusters[4][0]
		pos = Point{int(c0[0]), int(c0[1])}
		w.save.Clusters[4] = w.save.Clusters[4][1:]
	}
	if hit, ok := w.siteSearch(pos, 6, 6, n>>1, clusterSiteMask, -1); ok {
		pos = hit
	}

	if p.AI {
		c := w.newCity(p, [3]int{pos.X, pos.Y, 0}, -1)
		if c == nil || len(c.BuildingSlots[slotTownHall]) == 0 {
			return
		}
		thID := uint16(c.BuildingSlots[slotTownHall][0])
		thObj, _ := w.object(int(p.ID), slotTownHall)
		if th := w.entity(thID); th != nil {
			w.finishConstruction(th, thObj)
		}
		if th := w.entity(thID); th != nil && th.Anim.Group != buildingFinishedSet {
			w.setAnimState(thID, buildingFinishedSet)
		}
		if th := w.entity(thID); th != nil {
			w.finishBuilding(th, thObj)
		}
		w.spawnIndoorFounder(p, c, thID, thObj)
		return
	}

	w.spawnOutdoorFounder(p, pos)
}

func (w *World) spawnIndoorFounder(p *assets.PlayerState, c *assets.CityState, thID uint16, thObj assets.ODBObject) {
	th := w.entity(thID)
	if th == nil {
		return
	}
	id, ok := w.allocID()
	if !ok {
		return
	}
	n := w.n()
	x, y := wrap(th.X+int(thObj.DoorDX), n), wrap(th.Y+int(thObj.DoorDY), n)
	uobj, _ := w.object(int(p.ID), slotFounder)
	workplace := int32(-1)
	if thObj.MaxWorkers != 0 {
		workplace = int32(th.ID)
	}
	e := assets.Entity{
		ID: id, Kind: 0, Sub: subUnit, X: x, Y: y, Z: th.Z, W: 1, H: 1,
		Layer: int(p.ID), Slot: slotFounder, Owner: p.ID, CityID: c.ID, BuildingState: -1,
		Active: true, HasArt: false, BodyDecoded: true, HP: uobj.MaxHP,
		Threat: int32(threatClass(slotFounder, 0)), Cargo: -1,
		Unit: assets.UnitState{Active: true, Task: -1, Job: 0, Target: int32(th.ID), Workplace: workplace},
	}
	th.Occupants = append(th.Occupants, uint32(id))
	if workplace != -1 {
		th.WorkerList = append(th.WorkerList, uint32(id))
	}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	c.AddToSlot(slotFounder, uint32(id))
	c.Population++
	c.Residents++
	c.CityFlag++
	p.Field14++
	w.recomputeWishes(p, c)
}

func (w *World) spawnOutdoorFounder(p *assets.PlayerState, pos Point) {
	id, ok := w.allocID()
	if !ok {
		return
	}
	n := w.n()
	x, y := wrap(pos.X, n), wrap(pos.Y, n)
	idx := y*n + x
	uobj, _ := w.object(int(p.ID), slotFounder)
	dir := uint8(w.rng.next() & 7)
	z := int(w.save.Cells[idx].Height)
	e := assets.Entity{
		ID: id, Kind: 0, Sub: subUnit, X: x, Y: y, Z: z, W: 1, H: 1,
		Layer: int(p.ID), Slot: slotFounder, Owner: p.ID, CityID: -1, BuildingState: -1,
		Direction: dir, Active: true, HasArt: true, BodyDecoded: true, HP: uobj.MaxHP,
		Threat: int32(threatClass(slotFounder, 0)), Cargo: -1,
		Unit: assets.UnitState{Active: true, Task: -1, Job: 0, Target: -1, Workplace: -1},
	}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	w.save.Cells[idx].Entity = id
	w.save.Cells[idx].Fog |= fogAnchor
	w.occ[idx] = id
	u := &Unit{ID: id, X: x, Y: y, Z: z, Dir: dir, FrameCount: 1, StepCost: defaultStepCost}
	w.units[id] = u
	w.order = append(w.order, id)
	p.Field14++
	ent := w.entity(id)
	w.unitReveal(ent)
	w.applyRoadWear(ent, x, y)
	w.intrude(ent)
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
}

// generateClusters generates the seed -1 resource clusters and start points.
func (w *World) generateClusters(seed uint32, density int) {
	for i := range w.save.Clusters {
		w.save.Clusters[i] = nil
	}
	w.rng.state = seed
	n := w.n()
	count := density*2 + 6
	if n == 128 {
		count = density + 4
	}
	grid := n >> 3
	for i := 0; i < count; i++ {
		x := (int(w.rng.next()) % grid) << 3
		y := (int(w.rng.next()) % grid) << 3
		r1 := w.placeForestCluster(x, y, 12, density)
		r2 := w.placeBushCluster(x, y, 6, density)
		r3 := w.placeStoneCluster(x, y, 8, density)
		if r1 && r2 && r3 {
			w.save.Clusters[3] = append(w.save.Clusters[3], [3]int32{int32(x), int32(y), 0})
		}
	}
	w.scatterMapResources(density)
	for _, c := range w.save.Clusters[3] {
		pt := Point{wrap(int(c[0]), n), wrap(int(c[1]), n)}
		if minClusterDist(pt, w.save.Clusters[4], n) > n/3 {
			if hit, ok := w.siteSearch(pt, 9, 9, 35, clusterSiteMask, -1); ok {
				w.save.Clusters[4] = append(w.save.Clusters[4], [3]int32{int32(hit.X - 3), int32(hit.Y - 3), c[2]})
			}
		}
	}
}

// placeForestCluster places a forest cluster of radius 12 at (x, y).
func (w *World) placeForestCluster(x, y, radius, density int) bool {
	pt, ok := w.clusterSearch(Point{x, y}, 15, radius+1, clusterSearchMask)
	if !ok {
		return false
	}
	u3 := int(w.rng.next()) % 3
	u4 := int(w.rng.next()) % 5
	u5 := int(w.rng.next()) % 3
	w.placeResourceCluster(pt.X, pt.Y, u4+5+density*10, density*3+1+u3, u5, 0, 2)
	w.save.Clusters[0] = append(w.save.Clusters[0], [3]int32{int32(pt.X), int32(pt.Y), 0})
	return true
}

// placeBushCluster places a bush cluster of radius 6 at (x, y).
func (w *World) placeBushCluster(x, y, radius, density int) bool {
	_ = w.rng.next()
	pt, ok := w.clusterSearch(Point{x, y}, 15, radius+1, clusterSearchMask)
	if !ok {
		return false
	}
	u3 := int(w.rng.next()) % 3
	u4 := int(w.rng.next()) % 3
	u5 := int(w.rng.next()) & 1
	w.placeResourceCluster(pt.X, pt.Y, u4, 0, density*3+4+u3, u5, 1)
	w.save.Clusters[2] = append(w.save.Clusters[2], [3]int32{int32(pt.X), int32(pt.Y), 0})
	return true
}

// placeStoneCluster places a stone cluster of radius 8 at (x, y).
func (w *World) placeStoneCluster(x, y, radius, density int) bool {
	pt, ok := w.clusterSearch(Point{x, y}, 25, radius+1, clusterSearchMask)
	if !ok {
		return false
	}
	u3 := int(w.rng.next()) % 3
	u4 := int(w.rng.next()) % 3
	w.placeResourceCluster(pt.X, pt.Y, u4, 0, 0, u3+(density+1)*3, 3)
	w.save.Clusters[1] = append(w.save.Clusters[1], [3]int32{int32(pt.X), int32(pt.Y), 0})
	return true
}

// clusterSearch: spiral around c with step 1 (radius <= 15) or 2 (radius > 15),
// testing placementFlags(box, box, -1, mask) == 0.
func (w *World) clusterSearch(c Point, radius, box int, mask uint32) (Point, bool) {
	step := 1
	if radius > 15 {
		step = 2
	}
	n := w.n()
	c = Point{wrap(c.X, n), wrap(c.Y, n)}
	var hit Point
	found := false
	spiralStep(c, radius, step, func(p Point) bool {
		q := Point{wrap(p.X, n), wrap(p.Y, n)}
		if w.placementFlags(q.X, q.Y, box, box, -1, mask) == 0 {
			hit, found = q, true
		}
		return found
	})
	return hit, found
}

// spiralStep is the original's exact spiral when step may be 1 or 2.
func spiralStep(c Point, radius, step int, visit func(p Point) bool) {
	if visit(c) {
		return
	}
	ring := 0
	dirX, dirY := 0, 0
	segEnd, segPos := 0, 0
	x, y := c.X, c.Y
	for {
		if ring >= radius {
			return
		}
		if segPos == segEnd {
			u := 8
			if ring != 0 {
				u = segEnd / ring
			}
			switch u {
			case 0:
				segEnd = ring * 2
				dirX, dirY = 0, step
			case 2:
				segEnd = ring * 4
				dirX, dirY = -step, 0
			case 4:
				segEnd = ring * 6
				dirX, dirY = 0, -step
			case 6:
				segEnd = ring * 8
				dirX, dirY = step, 0
			default:
				ring += step
				dirX, dirY = step, -step
				segEnd = 0
				segPos = -step
			}
		}
		x += dirX
		y += dirY
		segPos += step
		if visit(Point{x, y}) {
			return
		}
	}
}

// scatterMapResources scatters the resources of a random (seed -1) map.
func (w *World) scatterMapResources(density int) {
	n := w.n()
	stepY := density*0x24 + 0x30
	for y := 0; y < n; y += stepY {
		for x := 0; x < n; {
			py := n - 1
			if int(w.rng.next())%0x30+y < n-1 {
				py = int(w.rng.next())%0x30 + y
			}
			if w.cellFlags(x, y)&0x100 == 0 {
				if w.rng.next()&1 == 0 {
					if w.cellFlags(x, py)&clusterPlaceMask == 0 {
						u1 := int(w.rng.next()) & 3
						u3 := int(w.rng.next()) & 1
						w.placeResourceCluster(x, py, u3, 0, 0, u1+2+density*2, 3)
						w.save.Clusters[1] = append(w.save.Clusters[1], [3]int32{int32(x), int32(py), 0})
					}
				} else {
					w.save.Clusters[0] = append(w.save.Clusters[0], [3]int32{int32(x), int32(py), 0})
					w.save.Clusters[2] = append(w.save.Clusters[2], [3]int32{int32(x), int32(py), 0})
					u1 := int(w.rng.next()) & 3
					u3 := int(w.rng.next()) & 3
					u4 := int(w.rng.next()) % 10
					w.placeResourceCluster(x, py, u4+15+density*8, u3+3, u1+2+density*2, 0, 2)
				}
			}
			x += int(w.rng.next())%0x30 + 0x30 + density*0x24
		}
	}

	odds := 10 - density*3
	for y := 0; y < n; y += 0x0C {
		for x := 0; x < n; {
			py := n - 1
			if int(w.rng.next())%0x0C+y < n-1 {
				py = int(w.rng.next())%0x0C + y
			}
			if w.cellFlags(x, y)&0x100 == 0 {
				switch int(w.rng.next()) % odds {
				case 0:
					b := int(w.rng.next())%3 + 1
					w.placeResourceCluster(x, py, 0, 0, b, 0, 3)
				case 1:
					r := int(w.rng.next())%3 + 1
					w.placeResourceCluster(x, py, 0, 0, 0, r, 5)
				case 2:
					t := int(w.rng.next())%3 + 1
					w.placeResourceCluster(x, py, t, 0, 0, 0, 5)
				}
			}
			x += 0x0C + int(w.rng.next())%0x0C
		}
	}
}

// placeResourceCluster places one resource cluster through the spiral search.
func (w *World) placeResourceCluster(cx, cy, trees, animals, bushes, rocks, spread int) {
	n := w.n()
	x := wrap(cx, n)
	y := wrap(cy, n)
	animalPool := w.animalSlotCount() - 1
	ring := 0
	nextRing := 0
	dx, dy := 0, 0
	segEnd, segPos := 0, 0

	for steps := 1; steps <= clusterMaxSteps; steps++ {
		if trees == 0 && animals == 0 && bushes == 0 && rocks == 0 {
			return
		}
		if segPos == segEnd {
			u := 8
			if ring != 0 {
				u = segEnd / ring
			}
			switch u {
			case 0:
				segEnd = ring * 2
				dx, dy = 0, 1
			case 2:
				segEnd = ring * 4
				dx, dy = -1, 0
			case 4:
				segEnd = ring * 6
				dx, dy = 0, -1
			case 6:
				segEnd = ring * 8
				dx, dy = 1, 0
			default:
				nextRing = ring + 1
				dx, dy = 1, -1
				segEnd = 0
				segPos = -1
			}
		}
		x = wrap(x+dx, n)
		y = wrap(y+dy, n)
		segPos++

		odx := abs(wrapDelta(x-cx, n))
		ody := abs(wrapDelta(y-cy, n))
		dist := octile2(odx, ody) / 2
		topFlags := w.cellFlags(x, y)
		if int(w.rng.next())%(dist+spread) == 0 && w.cellFlags(x, y)&clusterPlaceMask == 0 {
			tRoll := -2
			if trees != 0 {
				tRoll = int(w.rng.next()) % (trees + 1)
			}
			aRoll := -2
			if animals != 0 {
				aRoll = int(w.rng.next()) % (animals + 1)
			}
			bRoll := -2
			if bushes != 0 {
				bRoll = int(w.rng.next()) % (bushes + 1)
			}
			rRoll := -2
			if rocks != 0 {
				rRoll = int(w.rng.next()) % (rocks + 1)
			}
			tWeight := tRoll
			if topFlags&0x200 == 0 {
				aRoll *= 2
				bRoll *= 2
				tWeight = tRoll * 2
			} else {
				rRoll *= 2
			}

			switch {
			case tWeight < aRoll && bRoll < aRoll && rRoll < aRoll && animals > 0:
				animals--
				slot := 0x21
				if animalPool > 0 {
					slot += int(w.rng.next()) % animalPool
				}
				w.createResource(Point{x, y}, slot, false)
			case tWeight < bRoll && rRoll < bRoll && bushes > 0:
				bushes--
				slot := 0x0D + int(w.rng.next()&3)
				w.createResource(Point{x, y}, slot, false)
			case bRoll < rRoll && rocks > 0:
				rocks--
				slot := 0x1D + int(w.rng.next()&3)
				w.createResource(Point{x, y}, slot, false)
			case trees > 0:
				trees--
				slot := 0x09 + int(w.rng.next()&3)
				w.createResource(Point{x, y}, slot, false)
			}
		}
		ring = nextRing
	}
}

func (w *World) animalSlotCount() int {
	cnt := 0
	for s := 0; s < 62; s++ {
		if o, ok := w.object(pileLayer, s); ok && o.Kind == 2 && o.Class == classAnimal {
			cnt++
		}
	}
	return cnt
}

// minClusterDist: minimum toroidal octile distance from pt to any item in
// list, or 0x7FFF when empty.
func minClusterDist(pt Point, list [][3]int32, n int) int {
	best := 0x7FFF
	for _, item := range list {
		ix := wrap(int(item[0]), n)
		iy := wrap(int(item[1]), n)
		d := octile2(abs(wrapDelta(pt.X-ix, n)), abs(wrapDelta(pt.Y-iy, n))) / 2
		if d < best {
			best = d
		}
	}
	return best
}
