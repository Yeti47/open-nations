package sim

import (
	"slices"

	"github.com/Yeti47/open-nations/internal/assets"
)

// City founding: the original makes a City founder found a city at a
// cell; the original and the city constructor the original create it with
// its Town-hall site, whose event 0x55 grows the city's territory.

const (
	cityNameBase     = 142  // dv.tdb id of faction 0's first city name
	cityNamesPerSide = 10   // The original tries name indices 0..9
	tradeDefaultBuy  = 25   // city +0x4EC row default buy target
	motivationFull   = 100  // +0x4A8..+0x4B4
	aiResearchRate   = 40   // +0x40 of a new AI city
	foodFirst        = 299  // food task's first delay
	motivationFirst  = 1    // motivation task's first delay
	idleFirst        = 199  // idle dispatch's first delay (human owner)
	foundFirst       = 1    // The original queues the 0x0E with delay 1
	placeBlocked     = 0x7E // event 0x13's the original mask
	steepSpan        = 0x40 // ring heights span more than 64
	maskRegion       = 0x800
	maskTerritory    = 0x1000
	aiEconomyFirst   = 16 // city +0x18 (0x33); 0x32/0x34 take 1/33
)

// cityAITasks are an AI city's +0x1C/+0x18/+0x20 tasks, constructed by the
// original and queued only when its Town hall finishes.
type cityAITasks struct {
	planner, economy, military *Task
}

// SetTexts gives the world the dv.tdb text table; the original names new
// cities from it (id 142 + faction*10 + index).
func (w *World) SetTexts(t *assets.TextTable) { w.texts = t }

// FoundCity is event 0x13's execute: the player's founder unit (the
// first selected) founds a city at (x, y) when the faction's Town-hall
// footprint with its margin (the original(x+1, y+1, rows+2, cols+2))
// has none of the flags 0x7E and the unit is not inside a building. It
// reports whether the city was founded.
// [deviation] The selection's "first unit" is the caller's.
func (w *World) FoundCity(unit uint16, x, y int) bool {
	u := w.entity(unit)
	if u == nil || !u.Active || u.Kind != 0 || u.Unit.Target != -1 {
		return false
	}
	th, ok := w.object(int(u.Owner), slotTownHall)
	if !ok {
		return false
	}
	if w.placementFlags(x+1, y+1, th.Rows+2, th.Cols+2, -1, ^uint32(0))&placeBlocked != 0 {
		return false
	}
	return w.foundCity(unit, [3]int{x, y, 1}) != nil
}

// foundCity founds a new city with the City founder unit at cell.
func (w *World) foundCity(unit uint16, at [3]int) *assets.CityState {
	u := w.entity(unit)
	if u == nil {
		return nil
	}
	p, ok := w.save.PlayerByID(int(u.Owner))
	if !ok {
		return nil
	}
	w.dropTask(unit)
	c := w.newCity(p, at, -1)
	if c == nil {
		return nil
	}
	u = w.entity(unit)
	if wp := u.Unit.Workplace; wp != -1 {
		w.leaveWorkplace(unit, uint16(wp))
		u = w.entity(unit)
		u.Unit.Workplace = -1
	}
	if old, ok := p.CityByID(u.CityID); ok {
		old.SetSlot(u.Slot, removeID(old.Slot(u.Slot), uint32(unit)))
		old.Population--
		old.Residents--
		old.CityFlag--
		w.recomputeWishes(p, old)
	}
	u.CityID = c.ID
	c.CityFlag++
	c.AddToSlot(u.Slot, uint32(unit))
	c.Population++
	c.Residents++
	w.recomputeWishes(p, c)
	site := w.entity(uint16(c.BuildingSlots[slotTownHall][0])) // the new city's own site
	f := w.newFound(unit, site)
	t := f.task
	w.founds[unit] = f
	u.Unit.Task = t.ID
	w.sched.Schedule(t, foundFirst)
	w.scriptFire(ScriptEvent{Kind: ScriptCityFounded, Player: p.ID, City: c.ID}) // [enhancement] sim_scripts
	return c
}

// newCity creates a city of player at cell with id. id -1 takes
// the next city id. The views' city name entry (event 0x1C) is posted with
// it.
func (w *World) newCity(p *assets.PlayerState, at [3]int, id int32) *assets.CityState {
	n := w.n()
	c := &assets.CityState{X: int32(at[0]), Y: int32(at[1]), Z: int32(at[2]),
		OwnerPlayerID: p.ID, Founded: true, CityFlag: 1, ActiveResearch: -1, ResearchTaskID: -1}
	if n > 0 {
		c.X, c.Y = int32(wrap(at[0], n)), int32(wrap(at[1], n))
	}
	for i := range c.TaskRefs {
		c.TaskRefs[i] = -1
	}
	c.NameIndex = -1
	for i := uint32(0); i < cityNamesPerSide; i++ {
		if !slices.Contains(p.UsedNames, i) {
			p.UsedNames = append(p.UsedNames, i)
			slices.Sort(p.UsedNames)
			c.NameIndex = int32(i)
			break
		}
	}
	if w.texts != nil {
		c.Name, _ = w.texts.Text(uint32(cityNameBase + p.ID*cityNamesPerSide + c.NameIndex))
	}
	p.Field14++
	if id == -1 {
		id = int32(w.save.NextCityID)
	}
	w.save.NextCityID = uint32(id + 1)
	c.ID = id
	for k := 1; k < len(c.Motivation); k++ {
		c.Motivation[k] = motivationFull
	}
	for r := range c.TradeSettings {
		price := int32(0)
		if o, ok := w.object(pileLayer, r); ok {
			price = o.Upkeep
		}
		c.TradeSettings[r] = [6]int32{tradeDefaultBuy, price, 0, 0, price, 0}
	}
	c.Requirements = w.cityRequirements(int(p.ID))
	// The original lists the city first, so the site's ownerCity resolves.
	p.Cities = append(p.Cities, c)
	site, ok := w.placeSite(p, c, at, slotTownHall)
	if !ok {
		p.Cities = p.Cities[:len(p.Cities)-1]
		return nil
	}
	c.AddToSlot(slotTownHall, uint32(site))
	cityTask := func(typ int32, delay int, ref int) {
		t := w.restoreCityTask(assets.SchedTask{ID: w.nextTaskID(), Type: typ, Player: p.ID, City: c.ID})
		if t == nil {
			return
		}
		c.CityFlag++
		c.TaskRefs[ref] = t.ID
		w.sched.Schedule(t, delay)
	}
	cityTask(assets.TaskFood, foodFirst, 3)
	cityTask(assets.TaskMotivation, motivationFirst, 1)
	if !p.AI {
		cityTask(TaskIdleDispatch, idleFirst, 2)
	} else {
		c.ResearchRate = aiResearchRate
	}
	p.ActiveCityID = c.ID
	w.AnnounceCity(p, c)
	if p.AI {
		w.newCityAI(p, c)
	}
	return c
}

// newCityAI: planner 0x32 (+0x1C), economy 0x33 (+0x18) and military
// 0x34 (+0x20), constructed in that order and not queued. The three
// join the controller's helper list.
func (w *World) newCityAI(p *assets.PlayerState, c *assets.CityState) {
	ctl := w.controllerID(p)
	planner := w.newAIPlanner(p, c, ctl)
	e := &aiEconomy{w: w, owner: p, city: c, wood: true, stone: true, food: true,
		controller: ctl, period: aiPhases}
	t := &Task{ID: w.nextTaskID(), Type: TaskAIEconomy}
	e.task, t.Run, t.Save = t, e.run, e.save
	military := w.newAIMilitary(p, c, ctl)
	w.addHelper(ctl, planner.task.ID)
	w.addHelper(ctl, t.ID)
	w.addHelper(ctl, military.task.ID)
	c.TaskRefs[5], c.TaskRefs[4], c.TaskRefs[6] = planner.task.ID, t.ID, military.task.ID
	c.CityFlag += 3
	w.aiEconomies = append(w.aiEconomies, e)
	if w.cityAI == nil {
		w.cityAI = map[int32]*cityAITasks{}
	}
	w.cityAI[c.ID] = &cityAITasks{planner: planner.task, economy: t, military: military.task}
}

// startCityAI: the city's AI tasks are queued (delays 1, 16, 33). A city
// loaded with them off the ring has none (resolves them to null).
func (w *World) startCityAI(p *assets.PlayerState, c *assets.CityState) {
	if !p.AI {
		return
	}
	a := w.cityAI[c.ID]
	if a == nil {
		return
	}
	delete(w.cityAI, c.ID)
	if a.planner != nil {
		w.sched.Schedule(a.planner, aiPlannerFirst)
	}
	if a.economy != nil {
		w.sched.Schedule(a.economy, aiEconomyFirst)
	}
	if a.military != nil {
		w.sched.Schedule(a.military, aiMilitaryFirst)
	}
}

// cityRequirements: every object of the faction's table with .odb
// +0x128 != 0, inserted before the first entry whose threshold is not
// below its own.
func (w *World) cityRequirements(faction int) []assets.WishRequirement {
	var out []assets.WishRequirement
	for slot := 0; slot < len(assets.CityState{}.BuildingSlots); slot++ {
		o, ok := w.object(faction, slot)
		if !ok || o.WishResidents == 0 {
			continue
		}
		r := assets.WishRequirement{Slot: int32(slot), Residents: o.WishResidents, MinResidents: o.MinResidents}
		i := 0
		for i < len(out) && out[i].Residents < r.Residents {
			i++
		}
		out = slices.Insert(out, i, r)
	}
	return out
}

// placeSite: a building site of the player's faction (base, owner) with
// state 1, a tenth of its condition, the footprint in the grid and city
// +0x50 + 1; a Town hall grows the city's territory (event 0x55).
// [deviation] Slot 0x34's write of .odb +0xDC = 2 into the shared object
// table is not modelled; the display event 0x15 is OnEntityPlaced.
func (w *World) placeSite(p *assets.PlayerState, c *assets.CityState, at [3]int, slot int) (uint16, bool) {
	layer := int(p.ID)
	obj, ok := w.object(layer, slot)
	if !ok {
		return 0, false
	}
	id, ok := w.allocID()
	if !ok {
		return 0, false
	}
	n := w.n()
	x, y := wrap(at[0], n), wrap(at[1], n)
	e := assets.Entity{ID: id, Kind: 1, Sub: subStatic, X: x, Y: y, Z: int(w.save.Cells[y*n+x].Height),
		W: max(obj.Cols, 1), H: max(obj.Rows, 1), Layer: layer, Slot: slot,
		Owner: p.ID, CityID: c.ID, BuildingState: assets.BuildingConstructing,
		Active: true, HasArt: true, BodyDecoded: true, HP: obj.MaxHP / 10,
		Threat: int32(threatClass(w.role(slot), obj.Kind)), Cargo: -1, Resident: -1,
		Unit: assets.UnitState{Task: -1, Job: -1, Target: -1, Workplace: -1}}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	b := w.entity(id)
	w.flattenBuildingTerrain(x, y, obj)
	x0, y0, x1, y1 := w.footprint(b)
	for yy := y0; yy <= y1; yy++ {
		for xx := x0; xx <= x1; xx++ {
			w.save.Cells[wrap(yy, n)*n+wrap(xx, n)].Entity = id
		}
	}
	p.Field14++
	c.CityFlag++
	c.Constructing++
	if w.role(slot) == slotTownHall {
		w.growTerritory(uint32(c.ID), uint32(obj.Layer), x, y, int(obj.Radius))
	}
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
	return id, true
}

// placementFlags: the the original flags of the cells (x - w + 1.. x, y -
// h + 1.. y) (the inner box), 0x40 when the heights of the ring around
// them span more than 64, masked; with none, mask 0x800 and a region:
// 0x800 unless the region owns the four corner half-cells; mask 0x1000:
// 0x1000 when a corner is in any territory.
func (w *World) placementFlags(x, y, h, wd int, region int64, mask uint32) uint32 {
	return w.placementFlagsFor(int(w.save.LocalFaction), x, y, h, wd, region, mask)
}

func (w *World) placementFlagsFor(viewer, x, y, h, wd int, region int64, mask uint32) uint32 {
	n := w.n()
	var f uint32
	lo, hi := 0xFFFF, 0
	for i := 0; i > -(wd + 2); i-- {
		cx := wrap(x+1+i, n)
		for j := 0; j > -(h + 2); j-- {
			cy := wrap(y+1+j, n)
			if i < 0 && j < 0 && i > -(wd+1) && j > -(h+1) {
				flags := w.cellFlags(cx, cy)
				if mask&cellHidden != 0 && viewer != int(w.save.LocalFaction) {
					flags &^= cellHidden
					if w.FogAt(viewer, cx, cy)>>8 == 0 {
						flags |= cellHidden
					}
				}
				f |= flags
			}
			if i == 0 || j == 0 || i == -(wd+1) || j == -(h+1) {
				hgt := int(w.save.Cells[cy*n+cx].Height)
				lo, hi = min(lo, hgt), max(hi, hgt)
			}
		}
	}
	if hi-lo > steepSpan {
		f |= steepSpan
	}
	if f&mask != 0 {
		return f & mask
	}
	if mask&maskRegion != 0 && region != -1 {
		if rg := w.region(uint32(region)); rg == nil || !w.ownsCorners(rg, x, y, h, wd, false) {
			return maskRegion
		}
		return 0
	}
	if mask&maskTerritory != 0 {
		for _, c := range [4][2]int{{x, y}, {x - h, y}, {x, y - wd}, {x - h, y - wd}} {
			if w.territoryAt(c[0], c[1]) != nil {
				return maskTerritory
			}
		}
	}
	return 0
}
