package main

import (
	"fmt"
	"image"
	"log"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// panelOutcome is what the original produced for an open panel.
type panelOutcome int

const (
	panelBuilt  panelOutcome = iota
	panelNoCity              // 0x3D "no city"; [deviation] the port closes the panel
	panelInfo                // the command was forced to 0 (Info)
	// panelUnchanged: the player is out (live flag +0x0C clear)
	// and the original returned at once.
	panelUnchanged
)

// panelCommand is the menu command whose the original case builds the
// given panel from a city or a selected building.
func panelCommand(p ui.PanelID) (ui.Command, bool) {
	switch p {
	case ui.PanelCityStats:
		return ui.CommandCityStats, true
	case ui.PanelResearch:
		return ui.CommandResearch, true
	case ui.PanelHistory:
		return ui.CommandHistory, true
	case ui.PanelResources:
		return ui.CommandResources, true
	case ui.PanelResidents:
		return ui.CommandResidents, true
	case ui.PanelMotivation:
		return ui.CommandMotivation, true
	case ui.PanelTraining:
		return ui.CommandTraining, true
	case ui.PanelProduction:
		return ui.CommandProduction, true
	case ui.PanelBuildingOverview:
		return ui.CommandBuildingInfo, true
	case ui.PanelDiplomacy:
		return ui.CommandDiplomacy, true
	case ui.PanelSell:
		return ui.CommandSell, true
	case ui.PanelBuy:
		return ui.CommandBuy, true
	case ui.PanelTrade:
		return ui.CommandTrade, true
	}
	return 0, false
}

// panelCity is the active city the original uses without a selection:
// player +0x258 while it is founded and its Town hall is finished.
func (g *game) panelCity() (*assets.CityState, *assets.PlayerState, bool) {
	p, ok := g.save.PlayerByID(g.player)
	if !ok {
		return nil, nil, false
	}
	c, ok := g.save.PanelCity(p)
	return c, p, ok
}

// entityCity resolves a selected entity's own city (e +0x50) through its
// owner's city list; the jump-table cases read it without the founded or
// Town-hall checks of +0x258.
func (g *game) entityCity(e assets.Entity) (*assets.CityState, *assets.PlayerState, bool) {
	p, ok := g.save.PlayerByID(int(e.Owner))
	if !ok {
		return nil, nil, false
	}
	c, ok := p.CityByID(e.CityID)
	return c, p, ok
}

// rebuildPanel rebuilds the city/selection panels (commands
// 1, 2, 3, 5, 6, 7).
func (g *game) rebuildPanel(panel ui.PanelID) panelOutcome {
	cmd, ok := panelCommand(panel)
	if !ok {
		return panelInfo
	}
	if p, ok := g.save.PlayerByID(g.player); ok && p.Out {
		return panelUnchanged
	}
	if len(g.selection) == 0 {
		// only 1, 5, 6, 7 (and 14) have a case; anything else emits 0x3D
		// (-2), a null city 0x3D (-1).
		switch cmd {
		case ui.CommandCityStats, ui.CommandResources, ui.CommandResidents, ui.CommandMotivation,
			ui.CommandBuildingInfo:
		default:
			return panelNoCity
		}
		c, p, ok := g.panelCity()
		if !ok {
			return panelNoCity
		}
		g.buildCityPanel(panel, c, p)
		return panelBuilt
	}
	if len(g.selection) != 1 {
		return panelInfo // The original reports 0 or 8 for a group
	}
	if cmd == ui.CommandBuildingInfo {
		// The original has no case for command 14: nothing is posted.
		return panelUnchanged
	}
	e := g.selection[0]
	if fresh, ok := g.save.EntityByID(e.ID); ok {
		e = fresh
	}
	if cmd == ui.CommandSell || cmd == ui.CommandBuy {
		// 0x0044FFxx: an active finished market of the local faction or
		// one at peace with it builds 0x34 / 0x33.
		return g.buildMarket(e, cmd == ui.CommandBuy)
	}
	// An inactive entity (+0x34 == 0) emits 0x3D and still enters the jump
	// table without the owner/finished checks.
	if e.Active {
		local := false
		if g.odb != nil {
			if obj, ok := g.odb.At(e.Layer, e.Slot); ok {
				local = obj.Layer == g.player // .odb +0xA0 == player +0x10
			}
		}
		if !local || !(cmd == ui.CommandResidents || e.Kind != 1 || e.BuildingState == assets.BuildingFinished) {
			return panelInfo
		}
	}
	if cmd == ui.CommandTrade {
		// the first selected unit.
		return g.buildTradeRoute(e)
	}
	if cmd == ui.CommandDiplomacy {
		// the local player and the first selected building's
		// resident.
		return g.buildDiplomacy(e)
	}
	if cmd == ui.CommandProduction {
		// the first selected entity.
		return g.buildProduction(e)
	}
	if cmd == ui.CommandTraining {
		// the first selected entity.
		return g.buildTraining(e)
	}
	if cmd == ui.CommandResidents {
		// A selected building: e and its +0x58 occupants.
		if e.Kind != 1 {
			return panelInfo
		}
		var objects []assets.ODBObject
		var lookup ui.ObjectLookup
		if g.odb != nil {
			objects, lookup = g.odb.Objects(), g.odb
		}
		ev := ui.NewBuildingResidents(g.save, e, objects, lookup, g.player)
		g.residents = &ev
		return panelBuilt
	}
	c, p, ok := g.entityCity(e)
	if !ok {
		return panelNoCity
	}
	g.buildCityPanel(panel, c, p)
	return panelBuilt
}

// panelFinance is the city statistics panel's finance block. The
// original's panel builder stores the recomputed figures in the city's
// cached +0x494/+0x498/+0x49C, which the research step and the motivation
// task read.
// [deviation] In a network game the panel only reads them: a panel is one
// peer's view, so a store from it would change one peer's World and halt
// the game out of sync. The caches are then refreshed by the income task
// alone, on every peer at the same tick.
func (g *game) panelFinance(p *assets.PlayerState, c *assets.CityState) sim.Finance {
	if g.net != nil {
		return sim.PeekFinance(g.save, p, c)
	}
	return sim.UpdateFinance(g.save, p, c)
}

// buildCityPanel builds one panel's event from city c owned by p: the
// original (recomputing), the original, the inline 0x37 and 0x22 events.
func (g *game) buildCityPanel(panel ui.PanelID, c *assets.CityState, p *assets.PlayerState) {
	switch panel {
	case ui.PanelCityStats:
		ev := ui.NewCityStats(c, g.panelFinance(p, c))
		if g.sim != nil { // [enhancement] sim_scripts
			ev.OtherEarnings, ev.ShowOther = g.sim.CityEarnings(c)
		}
		g.cityStats = &ev
	case ui.PanelResources:
		ev := ui.NewDepot(c)
		g.depot = &ev
	case ui.PanelResidents:
		var objects []assets.ODBObject
		if g.odb != nil {
			objects = g.odb.Objects()
		}
		ev := ui.NewResidents(c, objects, int(p.ID), sim.IdleTransporters(g.save, p, c))
		g.residents = &ev
	case ui.PanelMotivation:
		ev := ui.NewMotivation(c, g.odb, int(p.ID))
		g.motivation = &ev
	case ui.PanelBuildingOverview:
		var objects []assets.ODBObject
		if g.odb != nil {
			objects = g.odb.Objects()
		}
		ev := ui.NewBuildingOverview(c, objects, int(p.ID))
		g.overview = &ev
	case ui.PanelResearch:
		ev := ui.NewResearch(g.save, c, p, g.info)
		if !postPanelEvent(g, ev) && g.research != nil {
			// Unchanged: no draw, so an idle list keeps its scroll offset.
			return
		}
		if g.research == nil {
			g.research = ui.NewResearchView(g.researchSel)
		}
		// The list reads the local faction's table ([ ]).
		local, _ := g.save.PlayerByID(g.player)
		format := g.label(23, "%s (%d)")
		g.research.Update(ev, func() []ui.ListRow {
			return ui.ResearchRows(local, g.info, ev.Library, format)
		})
		g.researchSel = g.research.List.Selected
	case ui.PanelHistory:
		ev := ui.NewHistory(c)
		if g.history == nil {
			g.history = ui.NewHistoryView(g.historySel)
		}
		local, _ := g.save.PlayerByID(g.player)
		g.history.Update(ev, func() []ui.ListRow { return ui.HistoryRows(local, g.info) })
	}
}

// buildTraining builds the training panel for the selected building e: its
// queue (b +0x30, type 0x12), CanTrain for every unit of its layer, its
// occupants and stocks.
func (g *game) buildTraining(e assets.Entity) panelOutcome {
	if g.sim == nil || g.odb == nil || e.Kind != 1 {
		return panelInfo
	}
	var queue *ui.TrainingQueue
	if st, ok := g.sim.Training(e.ID); ok {
		queue = &ui.TrainingQueue{Slots: st.Slots, Percent: st.Progress}
	}
	c, _, _ := g.entityCity(e)
	ev := ui.NewTraining(e, c, g.odb.Objects(), g.odb,
		func(slot int) int { return g.sim.CanTrain(e.ID, slot) }, queue)
	g.training = &ev
	return panelBuilt
}

// buildProduction builds the production panel for the selected building e:
// the
// percentage of its 0x13 queue (b +0x30) and its stock.
func (g *game) buildProduction(e assets.Entity) panelOutcome {
	if g.sim == nil || g.odb == nil || e.Kind != 1 {
		return panelInfo
	}
	c, _, _ := g.entityCity(e)
	ev, ok := ui.NewProduction(e, c, g.odb, func() (int, bool) {
		st, ok := g.sim.Production(e.ID)
		return st.Percent(), ok
	})
	if !ok {
		return panelInfo // the original indexes before its table; the menu never offers it
	}
	g.production = &ev
	return panelBuilt
}

// buildDiplomacy builds the diplomacy panel for the local player with Embassy e
// selected; the draw then defaults to the first tab.
func (g *game) buildDiplomacy(e assets.Entity) panelOutcome {
	p, ok := g.save.PlayerByID(g.player)
	if !ok {
		return panelInfo
	}
	var mission func() (int32, int32, bool)
	if g.sim != nil {
		mission = func() (int32, int32, bool) { return g.sim.Mission(e.ID) }
	}
	ev := ui.NewDiplomacy(&g.save.Relations, p, mission)
	g.diplomacy = &ev
	g.diplomacyTab = ev.SelectedTab(g.diplomacyTab, g.player)
	return panelBuilt
}

// diplomacyAt is the panel-14 widget under the mouse, or nil.
func (g *game) diplomacyAt(x, y int) *ui.DiplomacyWidget {
	if g.panel != ui.PanelDiplomacy || g.diplomacy == nil {
		return nil
	}
	if w, ok := ui.DiplomacyAt(g.diplomacy.Widgets(g.player, g.diplomacyTab), x, y); ok {
		return &w
	}
	return nil
}

// pressDiplomacy runs a panel-14 widget's callback: a tab is the
// original (no event); a check box posts 0x5A (tab, id, 0) and a
// treaty button 0x5A (tab, kind, 1), both ending; the recall posts
// 0x60, which does not rebuild the panel.
func (g *game) pressDiplomacy(w ui.DiplomacyWidget) {
	tab := int32(g.diplomacyTab)
	switch w.Kind {
	case ui.DiplomacyTab:
		g.diplomacyTab = w.ID
		return
	case ui.DiplomacyCheck:
		if g.sim != nil {
			g.issue(sim.Command{Op: sim.CmdDiplomacy, Args: []int32{tab, int32(w.ID), 0}})
		}
		log.Printf("ui: event 0x5A consent faction %d id %d", tab, w.ID)
	case ui.DiplomacySend:
		if b, ok := g.selectedEntity(); ok && g.sim != nil {
			sent := g.issue(sim.Command{Op: sim.CmdDiplomacy, IDs: []uint16{b.ID}, Args: []int32{tab, int32(w.ID), 1}}) != 0
			log.Printf("ui: event 0x5A diplomat from %d to %d kind %d: %v", b.ID, tab, w.ID, sent)
		}
	case ui.DiplomacyRecall:
		if b, ok := g.selectedEntity(); ok && g.sim != nil {
			log.Printf("ui: event 0x60 recall from %d: %v", b.ID, g.issue(sim.Command{Op: sim.CmdRecall, IDs: []uint16{b.ID}}) != 0)
		}
		return
	}
	g.refreshPanel(int32(g.player))
}

// selectedEntity is the first selected entity (the head of the selection) the
// training clicks act on, re-read from the save.
func (g *game) selectedEntity() (assets.Entity, bool) {
	if len(g.selection) == 0 {
		return assets.Entity{}, false
	}
	e := g.selection[0]
	if fresh, ok := g.save.EntityByID(e.ID); ok {
		e = fresh
	}
	return e, true
}

// trainingItems is the open training panel's item list.
func (g *game) trainingItems() []ui.TrainingEntry {
	if g.panel != ui.PanelTraining || g.training == nil {
		return nil
	}
	var objects []assets.ODBObject
	var lookup ui.ObjectLookup
	if g.odb != nil {
		objects, lookup = g.odb.Objects(), g.odb
	}
	return g.training.Items(lookup, objects, g.player)
}

// orderTraining is the item click: event 0x16.
func (g *game) orderTraining(index int) {
	items := g.trainingItems()
	b, ok := g.selectedEntity()
	if g.sim == nil || !ok || index < 0 || index >= len(items) {
		return
	}
	slot := int(items[index].Slot)
	switch r := int(g.issue(sim.Command{Op: sim.CmdTrain, IDs: []uint16{b.ID}, Args: []int32{int32(slot)}})); r {
	case sim.TrainOK, sim.TrainNoResources:
		log.Printf("ui: event 0x16 training slot %d at %d", slot, b.ID)
		g.refreshPanel(int32(g.player)) // The original
	default:
		log.Printf("ui: event 0x16 training slot %d at %d refused (%d)", slot, b.ID, r)
	}
}

// sendOutResident is the panel-9 item click in the building view: event
// 0x3A (with the item's slot) -> on the first selected building,
// then the original.
func (g *game) sendOutResident(index int) {
	b, ok := g.selectedEntity()
	if g.sim == nil || g.residents == nil || !ok {
		return
	}
	items := g.residents.Visible()
	if index < 0 || index >= len(items) {
		return
	}
	slot := int(items[index].Slot)
	n := int(g.issue(sim.Command{Op: sim.CmdSendOut, IDs: []uint16{b.ID}, Args: []int32{int32(slot)}}))
	log.Printf("ui: event 0x3A send out slot %d from %d: %d unit(s)", slot, b.ID, n)
	g.refreshPanel(int32(g.player))
}

// cancelTraining is the queue click: event 0x29.
func (g *game) cancelTraining(index int) {
	b, ok := g.selectedEntity()
	if g.sim == nil || g.training == nil || !ok || index < 0 || index >= len(g.training.Queue) {
		return
	}
	slot := int(g.training.Queue[index])
	g.issue(sim.Command{Op: sim.CmdCancelTraining, IDs: []uint16{b.ID}, Args: []int32{int32(slot), int32(index)}})
	log.Printf("ui: event 0x29 cancel training slot %d index %d at %d", slot, index, b.ID)
	g.refreshPanel(int32(g.player))
}

// buildInfo builds the event of the open information panel.
func (g *game) buildInfo() {
	switch g.panel {
	case ui.PanelUnitInfo:
		g.buildUnitInfo()
	case ui.PanelBuildingInfo:
		g.buildBuildingInfo()
	case ui.PanelGroupInfo:
		g.buildGroupInfo()
	}
}

// buildGroupInfo builds the group info (event 0x10, panel 2) over the selection
// list, with each member's current HP and level.
func (g *game) buildGroupInfo() {
	g.groupInfo = nil
	if len(g.selection) < 2 {
		return
	}
	fresh := make([]assets.Entity, len(g.selection))
	for i, e := range g.selection {
		if cur, ok := g.save.EntityByID(e.ID); ok {
			e = cur
		}
		fresh[i] = e
	}
	ev := ui.NewGroupInfo(fresh)
	g.groupInfo = &ev
}

// groupIconAt is the panel-2 icon button under (x, y), or -1.
func (g *game) groupIconAt(x, y int) int {
	if g.panel != ui.PanelGroupInfo || g.groupInfo == nil {
		return -1
	}
	return g.groupInfo.IconAt(x, y)
}

// groupMember resolves a panel-2 icon's entity id the way the callbacks do:
// the object must exist and be shown on the map (second object +0x1FC, the
// port's HasArt: not indoors).
func (g *game) groupMember(id uint16) (assets.Entity, bool) {
	e, ok := g.save.EntityByID(id)
	return e, ok && e.HasArt
}

// groupKeepOnly is the icon's left-click callback the original: every other
// object is deselected and the clicked one alone is selected (event 0x28).
// [open] The original stores it in the own-unit container even when it is a
// foreign unit; the port keeps one flat selection.
func (g *game) groupKeepOnly(id uint16) {
	if e, ok := g.groupMember(id); ok {
		g.setSelection([]assets.Entity{e})
	}
}

// groupDrop is the icon's right-release callback: the
// object leaves the selection and the rest is re-posted as event 0x28.
func (g *game) groupDrop(id uint16) {
	if _, ok := g.groupMember(id); !ok {
		return
	}
	rest := make([]assets.Entity, 0, len(g.selection))
	for _, e := range g.selection {
		if e.ID != id {
			rest = append(rest, e)
		}
	}
	g.setSelection(rest)
}

// buildUnitInfo builds the unit info for a single selected unit; other
// selections keep the generic information layout.
func (g *game) buildUnitInfo() {
	g.unitInfo = nil
	if len(g.selection) != 1 || g.selection[0].Kind != 0 {
		return
	}
	e, _ := g.selectedEntity()
	ev := ui.UnitInfo{ID: e.ID, HP: e.HP, Level: uint8(e.Unit.Level), Cargo: -1}
	if e.Load != 0 {
		ev.Cargo, ev.Amount = e.Cargo, e.Load
	}
	if c, p, ok := g.entityCity(e); ok {
		ev.City = c.Name
		switch len(p.Cities) { // player +0x238
		case 0:
			ev.Flags = ui.UnitNoCity
		case 10:
			ev.Flags = ui.UnitMaxCities
		}
	} else if p, ok := g.save.PlayerByID(int(e.Owner)); ok && len(p.Cities) == 0 {
		ev.Flags = ui.UnitNoCity
	}
	if g.sim != nil {
		a := g.sim.Describe(e.ID)
		if a.Text == sim.TextInBuilding {
			ev.Flags |= 3
		}
		ev.Text = g.actionText(a)
	}
	g.unitInfo = &ev
}

// buildBuildingInfo builds the building info (panel 1, 0x0F) for a finished/
// damaged building or the site info (panel 15, 0x31) for a constructing site.
func (g *game) buildBuildingInfo() {
	g.buildingInfo = nil
	if len(g.selection) != 1 || g.selection[0].Kind != 1 {
		return
	}
	e, _ := g.selectedEntity()
	ev := ui.BuildingInfo{
		ID:           e.ID,
		Constructing: e.BuildingState == assets.BuildingConstructing,
		HP:           e.HP,
		Group:        e.Anim.Group,
		Deactivating: g.sim != nil && g.sim.BuildingDeactivating(e.ID),
	}
	if c, _, ok := g.entityCity(e); ok {
		ev.City = c.Name
	}
	var obj assets.ODBObject
	hasObj := false
	if g.odb != nil {
		obj, hasObj = g.odb.At(e.Layer, e.Slot)
	}
	if ev.Constructing {
		if g.sim != nil {
			if st, ok := g.sim.ConstructionInfo(e.ID); ok {
				ev.Progress = st.Progress
				ev.Paused = st.Paused
				c, _, hasCity := g.entityCity(e)
				for _, in := range st.Inputs {
					if len(ev.Materials) >= 3 {
						break
					}
					r := in[0]
					var have int32
					if r >= 0 && int(r) < len(e.Stock) {
						if !hasObj || obj.Flags&1 == 0 || e.BuildingState == assets.BuildingConstructing {
							have = e.Stock[r]
						} else if hasCity && int(r) < len(c.Resources) {
							have = int32(c.Resources[r])
						}
					}
					ev.Materials = append(ev.Materials, ui.BuildingMaterial{
						Resource: r,
						Have:     have,
						Need:     in[1],
					})
				}
			}
		}
	} else {
		var w int32
		switch {
		case e.Resident != -1:
			w = 1
		case hasObj && obj.MaxWorkers == 0:
			w = int32(len(e.Occupants))
		default:
			w = e.Workers
		}
		ev.Workers = w
		ev.HasResident = w != 0
	}
	g.buildingInfo = &ev
}

func (g *game) objectInfoHasValues() bool {
	if len(g.selection) != 1 || g.selection[0].Kind != 2 || g.odb == nil {
		return false
	}
	e, _ := g.selectedEntity()
	obj, ok := g.odb.At(e.Layer, e.Slot)
	return ok && obj.Production != 0 && e.BodyDecoded
}

func (g *game) objectInfoCurrent() int {
	if !g.objectInfoHasValues() {
		return 0
	}
	e, _ := g.selectedEntity()
	return int(e.Load)
}

func (g *game) objectInfoMaximum() int {
	if !g.objectInfoHasValues() {
		return 0
	}
	e, _ := g.selectedEntity()
	return int(e.Resource.Capacity)
}

// unitButtonAt returns the enabled panel-0 command button under (x, y), or nil.
func (g *game) unitButtonAt(x, y int) *ui.UnitButton {
	if g.panel != ui.PanelUnitInfo || g.unitInfo == nil || g.odb == nil {
		return nil
	}
	e, ok := g.selectedEntity()
	if !ok || e.Kind != 0 {
		return nil
	}
	obj, ok := g.odb.At(e.Layer, e.Slot)
	if !ok {
		return nil
	}
	if b, ok := ui.UnitButtonAt(g.unitInfo.Buttons(obj, g.player), x, y); ok {
		return &b
	}
	return nil
}

// pressUnitButton executes panel 0's button click: MOVEHOME (0x20), PATROL
// (0x4E + waypoint mode), GRUENDEN (Town-hall placement), WEGWERFEN
// (0x53).
func (g *game) pressUnitButton(b ui.UnitButton) {
	e, ok := g.selectedEntity()
	if !ok || e.Kind != 0 {
		return
	}
	switch b.Kind {
	case ui.UnitMoveHome:
		if g.sim != nil {
			moved := g.issue(sim.Command{Op: sim.CmdMoveHome, IDs: []uint16{e.ID}}) != 0
			log.Printf("ui: event 0x20 move home unit %d: %v", e.ID, moved)
		}
	case ui.UnitPatrol:
		if g.sim != nil {
			started := g.issue(sim.Command{Op: sim.CmdPatrol, IDs: []uint16{e.ID}}) != 0
			log.Printf("ui: event 0x4E patrol unit %d: %v", e.ID, started)
		}
		// cancel placement and enter patrol waypoint mode.
		g.cancelPlacement()
		g.patrolMode, g.patrolAdded = true, 0
		g.notice = "Patrol: click a waypoint (hold Ctrl for more, right-click to stop)"
	case ui.UnitFound:
		// Town-hall placement mode (slot 0x28).
		g.startPlacement(slotTownHall)
		g.notice = "Found city: place with the left button, cancel with the right"
		log.Printf("ui: GRUENDEN unit %d placement mode", e.ID)
		return
	case ui.UnitDropCargo:
		if g.sim != nil {
			dropped := g.issue(sim.Command{Op: sim.CmdDropCargo, IDs: []uint16{e.ID}}) != 0
			log.Printf("ui: event 0x53 drop cargo unit %d: %v", e.ID, dropped)
		}
	}
	g.buildUnitInfo()
}

// buildingButtonAt returns the enabled panel-1/panel-15 command button under
// (x, y), or nil.
func (g *game) buildingButtonAt(x, y int) *ui.BuildingButton {
	if g.panel != ui.PanelBuildingInfo || g.buildingInfo == nil || g.odb == nil {
		return nil
	}
	e, ok := g.selectedEntity()
	if !ok || e.Kind != 1 {
		return nil
	}
	obj, ok := g.odb.At(e.Layer, e.Slot)
	if !ok {
		return nil
	}
	if b, ok := ui.BuildingButtonAt(g.buildingInfo.Buttons(obj, g.player), x, y); ok {
		return &b
	}
	return nil
}

// pressBuildingButton executes panel 1 / panel 15's button click: ABREISSEN
// (0x21), REPAIR (0x54), DEAKTIVIEREN (0x08), BAUSTOP/BAUWEITER (0x5F).
func (g *game) pressBuildingButton(b ui.BuildingButton) {
	e, ok := g.selectedEntity()
	if !ok || e.Kind != 1 || g.sim == nil {
		return
	}
	switch b.Kind {
	case ui.BuildingDemolish:
		demolished := g.issue(sim.Command{Op: sim.CmdDemolish, IDs: []uint16{e.ID}}) != 0
		log.Printf("ui: event 0x21 demolish building %d: %v", e.ID, demolished)
	case ui.BuildingRepair:
		repaired := g.issue(sim.Command{Op: sim.CmdRepair, IDs: []uint16{e.ID}}) != 0
		log.Printf("ui: event 0x54 repair building %d: %v", e.ID, repaired)
	case ui.BuildingDeactivate:
		deactivated := g.issue(sim.Command{Op: sim.CmdDeactivate, IDs: []uint16{e.ID}}) != 0
		log.Printf("ui: event 0x08 deactivate building %d: %v", e.ID, deactivated)
	case ui.BuildingPauseResume:
		toggled := g.issue(sim.Command{Op: sim.CmdBuildPause, IDs: []uint16{e.ID}}) != 0
		log.Printf("ui: event 0x5F toggle construction pause %d: %v", e.ID, toggled)
	case ui.BuildingRename:
		cityName := ""
		if g.buildingInfo != nil {
			cityName = g.buildingInfo.City
		}
		g.openRenameDialog(e.ID, cityName)
		return
	}
	g.buildBuildingInfo()
}

// releasePatrolWaypoint is the viewport left release while in patrol
// waypoint mode: picks the map cell with ScreenCell, posts
// event 0x4F (AddPatrolWaypoint), and exits mode unless Ctrl is held and
// fewer than 8 clicks have been made.
func (g *game) releasePatrolWaypoint(sx, sy int, ctrl bool) {
	g.patrolAdded++
	if x, y, ok := ui.ScreenCell(g.save, sx, sy, g.camX, g.camY, g.zoom, g.layout.MapWidth(), g.layout.Height()); ok {
		if len(g.selection) == 1 && g.sim != nil {
			added := g.issue(sim.Command{Op: sim.CmdPatrolPoint, IDs: []uint16{g.selection[0].ID}, Args: []int32{int32(x), int32(y)}}) != 0
			log.Printf("ui: event 0x4F patrol waypoint unit %d -> (%d,%d): %v", g.selection[0].ID, x, y, added)
		}
	}
	if !ctrl || g.patrolAdded >= 8 {
		g.patrolMode, g.patrolAdded = false, 0
	}
}

// actionText formats a describer's DV.tdb text with its %s arguments.
func (g *game) actionText(a sim.Action) string {
	if a.Text < 0 {
		return ""
	}
	args := make([]any, len(a.Args))
	for i, arg := range a.Args {
		name := ""
		switch {
		case arg.Resource && arg.Slot == 0:
			name = g.label(uint32(sim.TextFactionRaw+arg.Layer), "")
		case arg.Resource:
			if o, ok := g.odb.At(6, arg.Slot); ok {
				name = o.Name
			}
		default:
			if o, ok := g.odb.At(arg.Layer, arg.Slot); ok {
				name = o.Name
			}
		}
		args[i] = name
	}
	return fmt.Sprintf(g.label(uint32(a.Text), ""), args...)
}

// label reads DV.tdb through the UI renderer, if one is loaded.
func (g *game) label(id uint32, fallback string) string {
	if g.uiRenderer == nil {
		return fallback
	}
	return g.uiRenderer.Label(id, fallback)
}

// infoPanel is the panel command 0 opens for the current selection.
func (g *game) infoPanel() ui.PanelID {
	if len(g.selection) == 0 {
		return ui.PanelNone
	}
	if len(g.selection) > 1 {
		return ui.PanelGroupInfo
	}
	switch g.selection[0].Kind {
	case 0:
		return ui.PanelUnitInfo
	case 1:
		return ui.PanelBuildingInfo
	default:
		return ui.PanelObjectInfo
	}
}

// refreshPanel is the type-0x2F task: every 10 ticks the local player's
// open panel is rebuilt from the current state.
func (g *game) refreshPanel(player int32) {
	if int(player) != g.player {
		return
	}
	// The original posts the rebuilt panel event, whose execute the
	// original rebuilds the command strip first; that is how a newly
	// founded city's GEBAEUDEBAUEN appears while the founder stays
	// selected.
	// [deviation] The strip is rebuilt on every refresh, not only when the
	// event differs from the last posted one; equal inputs give an equal strip.
	// Panels whose draw resets view state check postPanelEvent themselves.
	g.refreshMenu()
	if g.panel == ui.PanelBuild {
		g.refreshBuildItems()
		return
	}
	if g.panel == ui.PanelUnitInfo {
		g.buildUnitInfo() // command 0, kind 0: the original
		return
	}
	if g.panel == ui.PanelBuildingInfo {
		g.buildBuildingInfo() // command 0, kind 1: the original
		return
	}
	if g.panel == ui.PanelGroupInfo {
		g.buildGroupInfo() // command 0 unless exactly one is selected
		return
	}
	if _, ok := panelCommand(g.panel); !ok {
		return
	}
	switch g.rebuildPanel(g.panel) {
	case panelNoCity:
		g.panel = ui.PanelNone
	case panelInfo:
		g.panel = g.infoPanel()
		g.buildInfo()
	}
}

// postPanelEvent: the rebuilt panel event is posted, and the open panel
// drawn, only when its type or bytes differ from the last event posted.
// Panels whose draw resets view state need it: the research list rebuilds
// at the top on every draw while no research runs, and the trade route's
// draw takes its globals, tab and new lists from the event. It reports
// whether to draw.
func postPanelEvent[E comparable](g *game, ev E) bool {
	if last, ok := g.panelPosted.(E); ok && last == ev {
		return false
	}
	g.panelPosted = ev
	return true
}

// panelLists are the open panel's lists: research or history, or the
// trade route's home (0) and target (1) lists.
func (g *game) panelLists() []panelList {
	switch {
	case g.panel == ui.PanelResearch && g.research != nil:
		return []panelList{{ui.ResearchList, &g.research.List}}
	case g.panel == ui.PanelHistory && g.history != nil:
		return []panelList{{ui.HistoryList, &g.history.List}}
	case g.panel == ui.PanelTrade:
		return []panelList{{ui.RouteHomeList, &g.tradeRoute.HomeList}, {ui.RouteTargetList, &g.tradeRoute.TargetList}}
	}
	return nil
}

type panelList struct {
	box   ui.ListBox
	state *ui.ListState
}

// pickList sets listIndex to the list whose box holds (x, y), else 0.
func (g *game) pickList(x, y int) {
	g.listIndex = 0
	for i, l := range g.panelLists() {
		if l.box.Contains(x, y) {
			g.listIndex = i
		}
	}
}

// listPanel returns the list listIndex names and its state.
func (g *game) listPanel() (ui.ListBox, *ui.ListState, bool) {
	ls := g.panelLists()
	if g.listIndex < 0 || g.listIndex >= len(ls) {
		return ui.ListBox{}, nil, false
	}
	return ls[g.listIndex].box, ls[g.listIndex].state, true
}

// selectListRow is the row callback: the original for research, the
// original for history. Both store the id in their selection global and
// show its description. The trade route's lists post event 0x46
// (selectRouteCity).
func (g *game) selectListRow(index int) {
	_, s, ok := g.listPanel()
	if !ok || index < 0 || index >= len(s.Rows) {
		return
	}
	switch g.panel {
	case ui.PanelTrade:
		g.selectRouteCity(g.listIndex, s.Rows[index].ID)
	case ui.PanelResearch:
		s.Selected = s.Rows[index].ID
		g.researchSel = s.Selected
	default:
		s.Selected = s.Rows[index].ID
		g.historySel = s.Selected
	}
}

// researchButtonAt returns 1 over an enabled FORSCHUNGEIN, 2 over an enabled
// FORSCHUNGSTOP, else 0 (disabled buttons do not react).
func (g *game) researchButtonAt(x, y int) int {
	if g.panel != ui.PanelResearch || g.research == nil || g.sim == nil {
		return 0
	}
	pt := image.Pt(x, y)
	switch {
	case pt.In(ui.ResearchStartRect) && g.research.StartEnabled():
		return 1
	case pt.In(ui.ResearchStopRect) && !g.research.StopDisabled:
		return 2
	}
	return 0
}

// pressResearchButton runs the button callback and then its event: 0x09 or
// 0x0B, which act on the local player's active city +0x258, not the selected
// Laboratory's.
func (g *game) pressResearchButton(button int) {
	_, c, ok := g.sim.ResearchCity(g.player)
	switch button {
	case 1:
		id := g.research.List.Selected
		g.research.PressStart()
		if !ok {
			break
		}
		g.issue(sim.Command{Op: sim.CmdResearchStart, Args: []int32{id}})
		log.Printf("ui: event 0x09 research %d city %d", id, c.ID)
		if c.ResearchRate == 0 || c.ResearchMoney <= 0 {
			// The original.
			g.messages.Post(g.msgClock(time.Now()), sim.MsgNoResearchMoney, 0, -1, -1)
		}
	case 2:
		row := int32(-1)
		if sel := g.research.PressStop(); sel >= 0 {
			row = int32(sel)
		}
		g.researchSel = -1
		g.issue(sim.Command{Op: sim.CmdResearchStop, Args: []int32{row}})
		if ok {
			log.Printf("ui: event 0x0B city %d", c.ID)
		}
	}
	g.refreshPanel(int32(g.player)) // The original
}

// researchDone is the original's event 0x38 (the sim posts message
// 0x0F).
func (g *game) researchDone(player, city, id int32) {
	if int(player) == g.player {
		log.Printf("sim: research %d done in city %d", id, city)
	}
}

// pressCityStats starts dragging a panel-3 RING knob if (x, y) hits one.
func (g *game) pressCityStats(x, y int) bool {
	if g.panel != ui.PanelCityStats || g.cityStats == nil {
		return false
	}
	id, ok := g.cityStats.KnobAt(x, y)
	if !ok {
		return false
	}
	val := int(g.cityStats.MotivationRate)
	if id == 1 {
		val = int(g.cityStats.ResearchRate)
	}
	g.statsSlider.Start(id, val, x)
	return true
}

// dragCityStats updates a dragged panel-3 slider and posts events 0x48 / 0x52.
func (g *game) dragCityStats() {
	if g.panel != ui.PanelCityStats || g.cityStats == nil || !g.statsSlider.Dragging() {
		return
	}
	id, val, ok := g.statsSlider.DragTo(g.layout.PanelInputX(g.mouseX))
	if !ok {
		return
	}
	mc, rc := g.cityStats.SetRate(id, val)
	if g.sim == nil {
		return
	}
	if mc {
		g.issue(sim.Command{Op: sim.CmdMotivationRate, Args: []int32{int32(g.cityStats.MotivationRate)}})
	}
	if rc {
		g.issue(sim.Command{Op: sim.CmdResearchRate, Args: []int32{int32(g.cityStats.ResearchRate)}})
	}
}

// depotAt returns the panel-10 widget under (x, y), or nil.
func (g *game) depotAt(x, y int) *ui.DepotWidget {
	if g.panel != ui.PanelResources || g.depot == nil {
		return nil
	}
	if w, ok := ui.DepotAt(g.depot.Widgets(), x, y); ok {
		return &w
	}
	return nil
}

// pressDepot handles a left-down on panel 10's knob or UMWANDELN button.
func (g *game) pressDepot(w ui.DepotWidget) {
	if w.Kind == ui.DepotKnob {
		g.depotSlider.Start(0, int(g.depot.TransformRate), g.layout.PanelInputX(g.mouseX))
		return
	}
	g.pressedDepotConv = true
}

// dragDepot updates a dragged panel-10 slider and posts event 0x57.
func (g *game) dragDepot() {
	if g.panel != ui.PanelResources || g.depot == nil || !g.depotSlider.Dragging() {
		return
	}
	_, val, ok := g.depotSlider.DragTo(g.layout.PanelInputX(g.mouseX))
	if !ok || !g.depot.SetTransformRate(val) {
		return
	}
	if g.sim != nil {
		sel, hasSel := g.selectedEntity()
		g.issue(sim.Command{Op: sim.CmdTransform, IDs: selectionArg(sel.ID, hasSel), Args: []int32{int32(val)}})
	}
}

// releaseDepot ends any panel-10 knob drag and fires UMWANDELN if released on itself.
func (g *game) releaseDepot() {
	g.depotSlider.End()
	conv := g.pressedDepotConv
	g.pressedDepotConv = false
	if !conv || g.depot == nil {
		return
	}
	at := g.depotAt(g.layout.PanelInputX(g.mouseX), g.mouseY)
	if at == nil || at.Kind != ui.DepotConvert || g.sim == nil {
		return
	}
	sel, hasSel := g.selectedEntity()
	n := g.issue(sim.Command{Op: sim.CmdTransform, IDs: selectionArg(sel.ID, hasSel), Args: []int32{0xFF}})
	log.Printf("ui: event 0x57 UMWANDELN converted %d raw -> %d food", n, 2*n)
	g.refreshPanel(int32(g.player))
}

// cityIcons are the icon items of the open panel 9 city view or panel 18
// (both send event 0x43 from their icons), or false.
func (g *game) cityIcons() ([]ui.ResidentEntry, bool) {
	switch {
	case g.panel == ui.PanelResidents && g.residents != nil && g.residents.Building == 0:
		return g.residents.Visible(), true
	case g.panel == ui.PanelBuildingOverview && g.overview != nil:
		return g.overview.Visible(), true
	}
	return nil, false
}

// clickCityResident handles panel-9 city-view clicks (0x43 ->): both
// left-click (advance=false) and right-click (advance=true) jump the
// camera to the entity (0x1F); left-click also selects it (0x61).
func (g *game) clickCityResident(index int, advance bool) {
	items, ok := g.cityIcons()
	if !ok || g.save == nil {
		return
	}
	if index < 0 || index >= len(items) {
		return
	}
	slot := items[index].Slot
	if g.residentCycle == nil {
		g.residentCycle = map[int]int{}
	}
	e, ok := ui.PickCityResident(g.save, g.player, g.residentCycle, slot, advance)
	if !ok {
		return
	}
	g.camX = float64(e.Y-e.X) * gfx.TileStepX
	g.camY = float64(e.X+e.Y) * gfx.TileStepY
	if !advance {
		g.setSelection([]assets.Entity{e})
	}
	log.Printf("ui: event 0x43 slot %d advance=%v -> unit %d (%d,%d)", slot, advance, e.ID, e.X, e.Y)
}
