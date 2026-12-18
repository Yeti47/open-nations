package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Research.

// researchPeriod is the 0x1E delay the original queues the 0x2E task with
// and the value returns while the research is incomplete.
const researchPeriod = 30

// researchRate is the f32 (0.025f); libraryFactor the f64 (1.5) applied
// with a finished Library.
var researchRate = float64(float32(0.025))

const libraryFactor = 1.5

// AI research priorities: tries the owner layer's object slots 27 (+0x6C)
// and then 19 (+0x4C) before the iterator's pick.
var aiResearchSlots = [2]int{27, 19}

// researchTask is one 0x2E task: task +0x1C city and +0x20 research id.
type researchTask struct {
	task *Task
	city *assets.CityState
	id   int32
}

// cityKey identifies a city by owner and +0x24 id.
type cityKey struct{ owner, city int32 }

// ObjectLookup is implemented by *assets.ODB (object[layer*0x10+4][slot]).
type ObjectLookup interface {
	At(layer, slot int) (assets.ODBObject, bool)
}

// SetResearchTables gives the world each faction's DV.idb, indexed by player
// id (= object layer [player+0x10]), and the object table the AI research
// priorities read. The research tasks need them for costs and prerequisites.
func (w *World) SetResearchTables(tables map[int32]*assets.InfoTable, objects ObjectLookup) {
	w.idb, w.objects = tables, objects
	// Content packs: roles come from the merged table (roles.go).
	w.roles, _ = objects.(*assets.ODB)
	if w.save != nil {
		w.save.RoleTable = w.roles
	}
	if objects != nil && !w.workRestored {
		// The loaded displays' work layers need the object table.
		w.workRestored = true
		w.restoreWork()
		w.restoreFog()
	}
}

// researchDone reports a human player's completed research: the
// original's message 0x0F at the city cell, and event 0x38 through
// OnResearchDone.
func (w *World) researchDone(p *assets.PlayerState, c *assets.CityState, id int32) {
	w.messageCity(p, c, MsgResearchDone, 0)
	if w.OnResearchDone != nil {
		w.OnResearchDone(p.ID, c.ID, id)
	}
}

func (w *World) table(p *assets.PlayerState) *assets.InfoTable {
	if p == nil {
		return nil
	}
	return w.idb[p.ID]
}

// researchCost returns entry id's .idb cost, or false out of range.
//
// Content packs: pack research ids (>= 256) count when the table has
// them; in the original the ids are 0..info.Len()-1.
func researchCost(info *assets.InfoTable, p *assets.PlayerState, id int32) (int32, bool) {
	if _, has := p.ResearchOf(id); !has || id < 0 {
		return 0, false
	}
	rec, ok := info.At(uint32(id))
	return int32(rec.Cost), ok
}

// ResearchDone: -1 is done; an id outside the table is not; otherwise
// progress >= cost.
func ResearchDone(info *assets.InfoTable, p *assets.PlayerState, id int32) bool {
	if id == -1 {
		return true
	}
	cost, ok := researchCost(info, p, id)
	e, _ := p.ResearchOf(id)
	return ok && e.Progress >= float32(cost)
}

// nextResearch: from the cursor, the first id whose flag is clear,
// progress below its cost, and every prerequisite -1 or done. The cursor
// advances past every examined entry. It walks the original ids only: the
// AI never picks pack research.
func nextResearch(info *assets.InfoTable, p *assets.PlayerState, cursor *int) int32 {
	n := info.Len()
	if n > len(p.Research) {
		n = len(p.Research)
	}
	for *cursor < n {
		id := int32(*cursor)
		*cursor++
		rec, ok := info.At(uint32(id))
		if !ok || p.Research[id].Flag != 0 || p.Research[id].Progress >= float32(int32(rec.Cost)) {
			continue
		}
		ready := true
		for _, pre := range rec.Prerequisites {
			if pre != -1 && !ResearchDone(info, p, pre) {
				ready = false
				break
			}
		}
		if ready {
			return id
		}
	}
	return -1
}

// StartResearch starts research on city c owned by p.
func (w *World) StartResearch(p *assets.PlayerState, c *assets.CityState, id int32) {
	if c == nil || p == nil || id == -1 {
		return
	}
	key := cityKey{p.ID, c.ID}
	if rt := w.research[key]; rt != nil && rt.id == id {
		rt.task.Dead = true
		delete(w.research, key)
		c.ResearchTaskID = -1
		return
	}
	c.ActiveResearch = id
	if e := p.ResearchRef(id); e != nil {
		e.Flag = 1
	}
	if rt := w.research[key]; rt != nil {
		rt.task.Dead = true
	}
	t := &Task{ID: w.nextTaskID(), Type: assets.TaskResearch}
	rt := &researchTask{task: t, city: c, id: id}
	t.Run = func() int { return w.runResearch(p, rt) }
	t.Save = saveCityValue(c, func() uint32 { return uint32(rt.id) })
	w.research[key] = rt
	c.ResearchTaskID = t.ID
	w.sched.Schedule(t, researchPeriod)
}

// StopResearch stops research on city c owned by p.
func (w *World) StopResearch(p *assets.PlayerState, c *assets.CityState) {
	if c == nil || p == nil || c.ActiveResearch == -1 {
		return
	}
	if e := p.ResearchRef(c.ActiveResearch); e != nil {
		e.Flag = 0
	}
	key := cityKey{p.ID, c.ID}
	if rt := w.research[key]; rt != nil {
		rt.task.Dead = true
	}
	delete(w.research, key)
	c.ResearchTaskID = -1
	c.ActiveResearch = -1
}

// ResearchStep is one research step for city c owned by p; it reports whether
// the active research reached its cost exactly.
// [deviation] float64 stands in for the x87 80-bit intermediates.
func ResearchStep(save *assets.Savegame, info *assets.InfoTable, p *assets.PlayerState, c *assets.CityState) bool {
	if p.Gold <= c.ResearchMoney || !save.SlotFinished(c, assets.SlotLaboratory) {
		return false
	}
	a := float64(c.ResearchMoney) * researchRate
	if save.SlotFinished(c, assets.SlotLibrary) {
		a *= libraryFactor
	}
	c.ResearchAccrued = float32(a + float64(c.ResearchAccrued))
	id := c.ActiveResearch
	cost, ok := researchCost(info, p, id)
	if !ok {
		return false // the original indexes out of range here
	}
	e := p.ResearchRef(id)
	over := a + float64(e.Progress) - float64(cost)
	if !(over > 0) {
		over = 0
	}
	e.Progress = float32(float64(e.Progress) + (a - over))
	return float32(cost) == e.Progress
}

// runResearch is the 0x2E task's Run.
func (w *World) runResearch(p *assets.PlayerState, rt *researchTask) int {
	c := rt.city
	info := w.table(p)
	if !ResearchStep(w.save, info, p, c) {
		return researchPeriod
	}
	key := cityKey{p.ID, c.ID}
	clear := func() {
		if w.research[key] == rt {
			c.ActiveResearch = -1
			c.ResearchTaskID = -1
			delete(w.research, key)
		}
	}
	// research_done for every player, AI too [enhancement] sim_scripts
	w.scriptFire(ScriptEvent{Kind: ScriptResearchDone, Player: p.ID, City: c.ID, Research: c.ActiveResearch})
	if p.AI {
		next := nextResearch(info, p, w.cursor(p.ID))
		if w.objects != nil {
			for _, slot := range aiResearchSlots {
				obj, ok := w.object(int(p.ID), slot)
				if !ok {
					continue
				}
				if !ResearchDone(info, p, obj.ResearchID) && obj.ResearchID != next {
					w.StartResearch(p, c, obj.ResearchID)
					return 0
				}
			}
		}
		if next == -1 {
			clear()
		} else {
			w.StartResearch(p, c, next)
		}
		return 0
	}
	if w.OnPanelRefresh != nil {
		w.OnPanelRefresh(p.ID)
	}
	w.researchDone(p, c, c.ActiveResearch)
	clear()
	return 0
}

// cursor returns the faction table's the original cursor (+0x14).
func (w *World) cursor(player int32) *int {
	if w.cursors == nil {
		w.cursors = map[int32]*int{}
	}
	if w.cursors[player] == nil {
		w.cursors[player] = new(int)
	}
	return w.cursors[player]
}

// nextTaskID is the original's ++.
func (w *World) nextTaskID() int32 {
	id := int32(w.save.Scheduler.NextTaskID)
	w.save.Scheduler.NextTaskID++
	return id
}

// restoreResearch rebuilds a saved 0x2E task (bucket, +0x04, +0x18, city,
// +0x20) and links it to its city's +0x14 reference.
func (w *World) restoreResearch(st assets.SchedTask) *Task {
	p, ok := w.save.PlayerByID(int(st.Player))
	if !ok {
		return nil
	}
	c, ok := p.CityByID(st.City)
	if !ok {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	rt := &researchTask{task: t, city: c, id: st.Research}
	t.Run = func() int { return w.runResearch(p, rt) }
	t.Save = saveCityValue(c, func() uint32 { return uint32(rt.id) })
	if c.ResearchTaskID == st.ID {
		w.research[cityKey{p.ID, c.ID}] = rt
	}
	return t
}

// ResearchCity resolves the player's active city +0x258 that the 0x09/0x0B
// handlers act on.
func (w *World) ResearchCity(player int) (*assets.PlayerState, *assets.CityState, bool) {
	p, ok := w.save.PlayerByID(player)
	if !ok {
		return nil, nil, false
	}
	c, ok := p.ActiveCity()
	return p, c, ok
}
