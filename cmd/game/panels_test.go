package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestSelectionPanelDispatch exercises the original's branch on the
// SAVEGAME.000 Laboratory (entity 1819, city 0, one occupant).
func TestSelectionPanelDispatch(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := assets.LoadInfoTable(filepath.Join(dir, "Amazons", "DV.idb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	lab, ok := sg.EntityByID(1819)
	if !ok || lab.Slot != assets.SlotLaboratory || !lab.Finished() {
		t.Fatalf("laboratory 1819 = %+v", lab)
	}
	g := &game{save: sg, odb: odb, info: info, player: 0, panel: ui.PanelNone,
		researchSel: -1, historySel: -1}

	// Without a selection research has no the original case.
	if got := g.rebuildPanel(ui.PanelResearch); got != panelNoCity {
		t.Fatalf("empty-selection research = %d", got)
	}

	g.setSelection([]assets.Entity{lab})
	g.routeCommand(ui.CommandResearch)
	if g.panel != ui.PanelResearch || g.research == nil || g.research.Event.Active != -1 ||
		len(g.research.List.Rows) != 4 {
		t.Fatalf("research panel %d view %+v", g.panel, g.research)
	}
	g.selectListRow(1)
	if g.researchSel != 9 || !g.research.StartEnabled() {
		t.Fatalf("row click: sel %d start %t", g.researchSel, g.research.StartEnabled())
	}
	g.refreshPanel(0)
	if g.panel != ui.PanelResearch || g.research.List.Selected != 9 {
		t.Fatalf("refresh lost the panel or selection: %d %d", g.panel, g.research.List.Selected)
	}

	g.routeCommand(ui.CommandHistory)
	if g.panel != ui.PanelHistory || g.history == nil || len(g.history.List.Rows) != 8 {
		t.Fatalf("history panel %d view %+v", g.panel, g.history)
	}

	// Command 6 on a selected building is the "In the building" view.
	g.routeCommand(ui.CommandResidents)
	if g.panel != ui.PanelResidents || g.residents == nil || g.residents.Building == 0 {
		t.Fatalf("in-the-building panel %d event %+v", g.panel, g.residents)
	}
	sum := 0
	for _, e := range g.residents.Visible() {
		sum += int(e.Count)
	}
	if sum != len(lab.Occupants) {
		t.Fatalf("occupants listed %d, want %d", sum, len(lab.Occupants))
	}

	// Command 1 reads the building's own city e+0x50.
	g.routeCommand(ui.CommandCityStats)
	if g.panel != ui.PanelCityStats || g.cityStats == nil {
		t.Fatalf("city stats from the laboratory: panel %d", g.panel)
	}

	// A foreign owner forces the command to 0 (Info).
	g.player = 1
	if got := g.rebuildPanel(ui.PanelResearch); got != panelInfo {
		t.Fatalf("foreign laboratory research = %d", got)
	}
	g.player = 0

	// An unfinished local building only keeps command 6.
	for i := range sg.Entities {
		if sg.Entities[i].ID == lab.ID {
			sg.Entities[i].BuildingState = assets.BuildingConstructing
		}
	}
	if got := g.rebuildPanel(ui.PanelResearch); got != panelInfo {
		t.Fatalf("constructing laboratory research = %d", got)
	}
	if got := g.rebuildPanel(ui.PanelResidents); got != panelBuilt {
		t.Fatalf("constructing laboratory residents = %d", got)
	}

	// A player that is out (cleared +0x0C) gets nothing: the original
	// returns at once and a command click keeps the panel.
	p, _ := sg.PlayerByID(0)
	p.Out = true
	if got := g.rebuildPanel(ui.PanelResidents); got != panelUnchanged {
		t.Fatalf("out player's residents = %d", got)
	}
	before := g.panel
	g.routeCommand(ui.CommandResearch)
	if g.panel != before {
		t.Fatalf("out player's command switched the panel %d → %d", before, g.panel)
	}
}

// researchGame opens the research panel of SAVEGAME.000's Laboratory 1819,
// with no research running.
func researchGame(t *testing.T) (*game, *sim.World) {
	t.Helper()
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := assets.LoadInfoTable(filepath.Join(dir, "Amazons", "DV.idb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	lab, _ := sg.EntityByID(1819)
	w := sim.NewWorld(sg, testTiles(t))
	w.SetResearchTables(map[int32]*assets.InfoTable{0: info}, odb)
	g := &game{save: sg, odb: odb, info: info, sim: w, player: 0, panel: ui.PanelNone,
		researchSel: -1, historySel: -1}
	g.setSelection([]assets.Entity{lab})
	g.routeCommand(ui.CommandResearch)
	return g, w
}

// TestResearchRefreshKeepsScroll: with no research running, the original
// rebuilds the list at the top on every draw, but the original draws only a
// changed event, so the 0x2F refresh must not scroll the list back up.
func TestResearchRefreshKeepsScroll(t *testing.T) {
	g, _ := researchGame(t)
	l := &g.research.List
	if g.research.Event.Active != -1 || len(l.Rows) <= ui.ResearchList.Visible() {
		t.Fatalf("want an idle, scrollable list: active %d, %d rows", g.research.Event.Active, len(l.Rows))
	}
	l.Offset = 1
	for range 3 {
		g.refreshPanel(0)
	}
	if l.Offset != 1 {
		t.Fatalf("offset %d after unchanged refreshes, want 1", l.Offset)
	}
}

// TestResearchButtons presses Start and Stop in the SAVEGAME.000 research
// panel: the 0x09/0x0B events act on the active city and the panel follows.
func TestResearchButtons(t *testing.T) {
	g, w := researchGame(t)
	g.selectListRow(1) // Marketplace, id 9
	start := ui.ResearchStartRect.Min.Add(image.Pt(5, 5))
	if g.researchButtonAt(start.X, start.Y) != 1 {
		t.Fatal("start button not enabled")
	}
	g.pressResearchButton(1)
	p, c, _ := w.ResearchCity(0)
	if c.ActiveResearch != 9 || p.Research[9].Flag != 1 || c.ResearchTaskID == -1 {
		t.Fatalf("after start: active %d flag %d task %d", c.ActiveResearch, p.Research[9].Flag, c.ResearchTaskID)
	}
	if g.research.Event.Active != 9 || g.research.StopDisabled || g.research.List.Contains(9) {
		t.Fatalf("panel after start: %+v stop-disabled %t", g.research.Event, g.research.StopDisabled)
	}
	stop := ui.ResearchStopRect.Min.Add(image.Pt(5, 5))
	if g.researchButtonAt(stop.X, stop.Y) != 2 {
		t.Fatal("stop button not enabled")
	}
	g.pressResearchButton(2)
	if c.ActiveResearch != -1 || p.Research[9].Flag != 0 || !g.research.StopDisabled ||
		g.research.List.Selected != -1 || !g.research.List.Contains(9) {
		t.Fatalf("after stop: active %d flag %d panel %+v", c.ActiveResearch, p.Research[9].Flag, g.research.List)
	}
}

// TestTrainingPanel071 drives panel 7 on SAVEGAME.071's human School 559:
// command 4 builds the original's event, an item click (0x16) orders a
// Scout, and a queue click (0x29) cancels it again.
func TestTrainingPanel071(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.071")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	tables := map[int32]*assets.InfoTable{}
	for id, faction := range []string{"Amazons", "Pimons", "Sajiki"} {
		if it, err := assets.LoadInfoTable(filepath.Join(ref, "Data", faction, "DV.idb")); err == nil {
			tables[int32(id)] = it
		}
	}
	school, ok := sg.EntityByID(559)
	if !ok {
		t.Fatal("School 559 missing")
	}
	bobj, _ := odb.At(school.Layer, school.Slot)
	w := sim.NewWorld(sg, testTiles(t))
	w.SetResearchTables(tables, odb)
	g := &game{save: sg, odb: odb, sim: w, player: bobj.Layer, panel: ui.PanelNone,
		researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1}
	g.setSelection([]assets.Entity{school})
	g.routeCommand(ui.CommandTraining)
	if g.panel != ui.PanelTraining || g.training == nil || g.training.Building != ui.TrainingSchool ||
		g.training.Queue[0] != -1 {
		t.Fatalf("panel %d event %+v", g.panel, g.training)
	}
	items := g.trainingItems()
	scout := -1
	for i, e := range items {
		if e.Slot == 24 {
			scout = i
		}
		if o, _ := odb.At(bobj.Layer, int(e.Slot)); o.ProducerSlot != school.Slot {
			t.Errorf("item slot %d is not trained at the School", e.Slot)
		}
	}
	if scout < 0 || items[scout].Status != sim.TrainOK {
		t.Fatalf("Scout item %d in %+v", scout, items)
	}
	p, _ := sg.PlayerByID(int(school.Owner))
	gold := p.Gold
	g.orderTraining(scout)
	if g.training.Queue[0] != 24 || g.training.Queue[1] != -1 || p.Gold >= gold {
		t.Fatalf("after order: queue %v gold %d (was %d)", g.training.Queue, p.Gold, gold)
	}
	// The head waits for its trainee: its button is the queue's first.
	at := image.Pt(ui.DetailX+2+5, ui.DetailY+45+5)
	if got := g.trainOrderAt(at.X, at.Y); got != 0 {
		t.Fatalf("queue button at head = %d", got)
	}
	g.cancelTraining(0)
	if g.training.Queue[0] != -1 || p.Gold != gold {
		t.Fatalf("after cancel: queue %v gold %d (want %d)", g.training.Queue, p.Gold, gold)
	}
}

// TestSendOutPanel037: in the "In the building" view of Maggot culturing
// 1400 (panel 9, command 6), clicking the Grower's item is event 0x3A:
// the Grower leaves with the player flag and, once out, the building is
// deactivated.
func TestSendOutPanel037(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.037")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := sg.EntityByID(1400)
	if !ok || b.Resident != 1376 {
		t.Fatal("037: Maggot culturing 1400 with resident 1376 expected")
	}
	w := sim.NewWorld(sg, testTiles(t))
	w.SetResearchTables(nil, odb)
	g := &game{save: sg, odb: odb, sim: w, player: int(b.Owner), panel: ui.PanelNone,
		researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1, pressedResident: -1}
	g.setSelection([]assets.Entity{b})
	g.routeCommand(ui.CommandResidents)
	if g.panel != ui.PanelResidents || g.residents == nil || len(g.residents.Visible()) != 1 {
		t.Fatalf("in-the-building panel %d event %+v", g.panel, g.residents)
	}
	p := image.Pt(ui.DetailX+ui.ResidentsOriginX+10, ui.DetailY+ui.ResidentsBuildingOriginY+10)
	if i := g.residentAt(p.X, p.Y); i != 0 {
		t.Fatalf("item at %v = %d", p, i)
	}
	g.sendOutResident(0)
	for i := 0; i < 200; i++ {
		w.Update(sim.TickSeconds)
	}
	if e, _ := sg.EntityByID(1400); e.BuildingState != assets.BuildingInactive || e.Resident != -1 {
		t.Fatalf("state %d resident %d", e.BuildingState, e.Resident)
	}
	if u, _ := sg.EntityByID(1376); u.Unit.Target != -1 {
		t.Fatal("Grower still inside")
	}
}

// TestDiplomacyPanel034: with player 0's Embassy 1474 selected, command 12
// builds event 0x25: one tab per other faction with a relation, the first
// selected; the peace check box flips +0x261 (event 0x5A); a treaty button
// sends the resident, after which the rebuilt panel shows the mission and
// offers only the recall (0x60).
func TestDiplomacyPanel034(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.034")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := sg.EntityByID(1474)
	if !ok || b.Resident != 1473 {
		t.Fatal("034: Embassy 1474 with Diplomat 1473 expected")
	}
	w := sim.NewWorld(sg, testTiles(t))
	w.SetResearchTables(nil, odb)
	g := &game{save: sg, odb: odb, sim: w, player: int(b.Owner), panel: ui.PanelNone,
		researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1, pressedResident: -1,
		diplomacyTab: -1}
	g.setSelection([]assets.Entity{b})
	g.routeCommand(ui.CommandDiplomacy)
	ev := g.diplomacy
	if g.panel != ui.PanelDiplomacy || ev == nil || ev.MissionPlayer != ui.NoMission {
		t.Fatalf("panel %d event %+v", g.panel, ev)
	}
	tabs := ev.Tabs(g.player)
	if len(tabs) == 0 || g.diplomacyTab != tabs[0] || ev.Relation[1] != 3 {
		t.Fatalf("tabs %v selected %d relations %v", tabs, g.diplomacyTab, ev.Relation)
	}
	g.diplomacyTab = 1
	ws := ev.Widgets(g.player, 1)
	var peace, send *ui.DiplomacyWidget
	for i := range ws {
		switch {
		case ws[i].Kind == ui.DiplomacyCheck && ws[i].ID == 1:
			peace = &ws[i]
		case ws[i].Kind == ui.DiplomacySend && ws[i].ID == 1:
			send = &ws[i]
		case ws[i].Kind == ui.DiplomacySend && ws[i].ID == 3:
			t.Fatal("treaty button for the current state (peace)")
		}
	}
	if peace == nil || send == nil {
		t.Fatalf("widgets %+v", ws)
	}
	p, _ := sg.PlayerByID(g.player)
	before := p.Diplomacy[1][0]
	at := g.diplomacyAt(peace.Rect.Min.X+3, peace.Rect.Min.Y+3)
	if at == nil || at.Kind != ui.DiplomacyCheck || at.ID != 1 {
		t.Fatalf("widget at the peace box: %+v", at)
	}
	g.pressDiplomacy(*at)
	if p.Diplomacy[1][0] == before || g.diplomacy.Peace[1] != p.Diplomacy[1][0] {
		t.Fatalf("peace consent %d -> %d (event %d)", before, p.Diplomacy[1][0], g.diplomacy.Peace[1])
	}
	g.pressDiplomacy(*send)
	if ev := g.diplomacy; ev.MissionPlayer != 1 || ev.MissionKind != 1 {
		t.Fatalf("mission %d/%d after sending", ev.MissionPlayer, ev.MissionKind)
	}
	ws = g.diplomacy.Widgets(g.player, 1)
	last := ws[len(ws)-1]
	if last.Kind != ui.DiplomacyRecall {
		t.Fatalf("no recall button: %+v", ws)
	}
	g.pressDiplomacy(last)
	if _, _, ok := w.Mission(1474); ok {
		t.Fatal("mission not recalled")
	}
}

// TestUnitInfoButtons exercises panel 0's four buttons: PATROL (0x4E +
// waypoint mode + Ctrl/non-Ctrl event 0x4F), MOVEHOME (0x20),
// WEGWERFEN (0x53) and GRUENDEN.
func TestUnitInfoButtons(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.029")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	w.SetResearchTables(nil, odb)
	if wdb, err := assets.LoadWDB(filepath.Join(ref, "Data", "dv.wdb")); err == nil {
		w.SetWeapons(wdb)
	}
	// Archer 1644 belongs to player 1.
	archer, ok := sg.EntityByID(1644)
	if !ok {
		t.Fatal("029: archer 1644 missing")
	}
	g := &game{save: sg, odb: odb, sim: w, player: int(archer.Owner), panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, diplomacyTab: -1}
	g.camX, g.camY = 0, 0
	g.setSelection([]assets.Entity{archer})
	if g.panel != ui.PanelUnitInfo || g.unitInfo == nil {
		t.Fatalf("panel %d unitInfo %+v", g.panel, g.unitInfo)
	}
	// PATROL button at DetailX+40, DetailY+135 starts patrol and enters waypoint mode.
	pb := g.unitButtonAt(ui.DetailX+45, ui.DetailY+140)
	if pb == nil || pb.Kind != ui.UnitPatrol {
		t.Fatalf("PATROL button = %+v", pb)
	}
	g.pressUnitButton(*pb)
	if !g.patrolMode || g.patrolAdded != 0 || w.Describe(archer.ID).Text != sim.TextPatrols {
		t.Fatalf("after PATROL: mode=%v added=%d describe=%+v", g.patrolMode, g.patrolAdded, w.Describe(archer.ID))
	}
	// Ctrl-click adds a waypoint and keeps patrol waypoint mode active.
	g.releasePatrolWaypoint(ui.MapWidth/2, ui.LogicalHeight/2, true)
	if !g.patrolMode || g.patrolAdded != 1 {
		t.Fatalf("after Ctrl waypoint: mode=%v added=%d", g.patrolMode, g.patrolAdded)
	}
	// Plain click adds a second waypoint and exits patrol waypoint mode.
	g.releasePatrolWaypoint(ui.MapWidth/2+32, ui.LogicalHeight/2, false)
	if g.patrolMode || g.patrolAdded != 0 {
		t.Fatalf("after final waypoint: mode=%v added=%d", g.patrolMode, g.patrolAdded)
	}
	// MOVEHOME button at DetailX+10, DetailY+135 orders unit home.
	mh := g.unitButtonAt(ui.DetailX+15, ui.DetailY+140)
	if mh == nil || mh.Kind != ui.UnitMoveHome {
		t.Fatalf("MOVEHOME button = %+v", mh)
	}
	g.pressUnitButton(*mh)
	if got := w.Describe(archer.ID); got.Text != sim.TextOnTheWay {
		t.Fatalf("after MOVEHOME: describe %+v", got)
	}
	// Give the unit cargo and test WEGWERFEN at DetailX+40, DetailY+135? Wait:
	// Archer is a soldier (slots 0x1D..0x24) which does not increment x, so
	// WEGWERFEN is also at x=40; test WEGWERFEN on a non-soldier (Transporter)
	// where MOVEHOME is at 10 and WEGWERFEN is at 40.
	var tr assets.Entity
	for i := range sg.Entities {
		e := &sg.Entities[i]
		if e.Kind == 0 && e.Active && int(e.Owner) == g.player && e.Slot == sim.SlotTransporter && e.Unit.Target == -1 {
			e.Cargo, e.Load = 1, 3
			tr = *e
			break
		}
	}
	if tr.ID == 0 {
		t.Fatal("no Transporter for player")
	}
	g.setSelection([]assets.Entity{tr})
	dc := g.unitButtonAt(ui.DetailX+45, ui.DetailY+140)
	if dc == nil || dc.Kind != ui.UnitDropCargo {
		t.Fatalf("WEGWERFEN button = %+v", dc)
	}
	g.pressUnitButton(*dc)
	if fresh, _ := sg.EntityByID(tr.ID); fresh.Load != 0 || g.unitInfo.Cargo != -1 {
		t.Fatalf("after WEGWERFEN: load=%d ui.Cargo=%d", fresh.Load, g.unitInfo.Cargo)
	}
}

func TestCityStatsDepotAndResidentsClicks(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	g := &game{save: sg, odb: odb, sim: w, player: 0, panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, pressedResRight: -1, diplomacyTab: -1}
	p, _ := sg.PlayerByID(0)
	c, _ := p.ActiveCity()
	c.MotivationRate, c.ResearchRate = 60, 30
	c.Resources[0], c.Resources[4] = 20, 12 // cap 25 -> room (25-12)/2 = 6

	// Panel 3 (City statistics): drag motivation slider to 80%, clamping research to 20%.
	g.routeCommand(ui.CommandCityStats)
	if g.panel != ui.PanelCityStats || g.cityStats == nil {
		t.Fatalf("city stats panel %d %+v", g.panel, g.cityStats)
	}
	kx := ui.DetailX + 20 + 10 + 70*60/100 + 5
	ky := ui.DetailY + 185 + 5 + 5
	if !g.pressCityStats(kx, ky) {
		t.Fatalf("pressCityStats(%d,%d) missed knob", kx, ky)
	}
	g.mouseX = kx + 70*20/100 // +20% -> 80%
	g.dragCityStats()
	g.statsSlider.End()
	if c.MotivationRate != 80 || c.ResearchRate != 20 {
		t.Fatalf("city rates = %d/%d, want 80/20", c.MotivationRate, c.ResearchRate)
	}

	// Panel 10 (Depot): drag slider to 50%, then click UMWANDELN.
	g.routeCommand(ui.CommandResources)
	if g.panel != ui.PanelResources || g.depot == nil {
		t.Fatalf("depot panel %d %+v", g.panel, g.depot)
	}
	dk := g.depotAt(ui.DetailX+5+10+5, ui.DetailY+225+5+5)
	if dk == nil || dk.Kind != ui.DepotKnob {
		t.Fatalf("depot knob = %+v", dk)
	}
	g.mouseX = ui.DetailX + 5 + 10 + 5
	g.pressDepot(*dk)
	g.mouseX += 35 // +50%
	g.dragDepot()
	g.depotSlider.End()
	if c.TransformRate != 50 || c.TransformPer != 2 {
		t.Fatalf("transform rate/per = %d/%v, want 50/2", c.TransformRate, c.TransformPer)
	}
	convBtn := g.depotAt(ui.DetailX+150, ui.DetailY+220)
	if convBtn == nil || convBtn.Kind != ui.DepotConvert {
		t.Fatalf("UMWANDELN = %+v", convBtn)
	}
	g.pressDepot(*convBtn)
	g.mouseX, g.mouseY = ui.DetailX+150, ui.DetailY+220
	g.releaseDepot()
	// want = 50*20/100 = 10, room = (25-12)/2 = 6 -> conv = 6 -> raw 14, food 24.
	if c.Resources[0] != 14 || c.Resources[4] != 24 || g.depot.Stock[4] != 24 {
		t.Fatalf("after UMWANDELN: raw=%d food=%d panelFood=%d", c.Resources[0], c.Resources[4], g.depot.Stock[4])
	}

	// Panel 9 (Townspeople city view): right-click cycles & jumps camera; left-click jumps & selects.
	g.routeCommand(ui.CommandResidents)
	if g.panel != ui.PanelResidents || g.residents == nil || g.residents.Building != 0 {
		t.Fatalf("residents panel %d %+v", g.panel, g.residents)
	}
	items := g.residents.Visible()
	slot := items[0].Slot
	ids := c.BuildingSlots[slot]
	if len(ids) < 2 {
		t.Fatalf("expected >= 2 units in slot %d", slot)
	}
	u1, _ := sg.EntityByID(uint16(ids[1]))
	g.clickCityResident(0, true) // right-click advances 0 -> 1, keeps panel open
	wantX := float64(u1.Y-u1.X) * gfx.TileStepX
	wantY := float64(u1.X+u1.Y) * gfx.TileStepY
	if g.panel != ui.PanelResidents || g.camX != wantX || g.camY != wantY {
		t.Fatalf("after right-click: panel=%d cam=(%v,%v) want=(%v,%v)", g.panel, g.camX, g.camY, wantX, wantY)
	}
	g.clickCityResident(0, false) // left-click selects current index (1)
	if len(g.selection) != 1 || g.selection[0].ID != u1.ID || g.panel != ui.PanelUnitInfo {
		t.Fatalf("after left-click: selection=%+v panel=%d", g.selection, g.panel)
	}
}

func TestBuildingInfoAndSiteProgress(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.071")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	g := &game{save: sg, odb: odb, sim: w, player: int(sg.LocalFaction), panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, pressedResRight: -1, diplomacyTab: -1}

	var finished, site, res assets.Entity
	for _, e := range sg.Entities {
		if !e.Active {
			continue
		}
		if e.Kind == 1 && e.BuildingState == assets.BuildingFinished && finished.ID == 0 {
			finished = e
		}
		if e.Kind == 1 && e.BuildingState == assets.BuildingConstructing && site.ID == 0 {
			if _, ok := w.ConstructionInfo(e.ID); ok {
				site = e
			}
		}
		if e.Kind == 2 && res.ID == 0 {
			if obj, ok := odb.At(e.Layer, e.Slot); ok && obj.Production != 0 && e.Resource.Capacity > 0 {
				res = e
			}
		}
	}
	if finished.ID == 0 || site.ID == 0 || res.ID == 0 {
		t.Fatalf("missing entities in 071: finished=%d site=%d res=%d", finished.ID, site.ID, res.ID)
	}

	// Finished building -> panel 1 (HP, city, workers).
	g.setSelection([]assets.Entity{finished})
	if g.panel != ui.PanelBuildingInfo || g.buildingInfo == nil || g.buildingInfo.Constructing {
		t.Fatalf("finished building info = %+v (panel %d)", g.buildingInfo, g.panel)
	}
	if g.buildingInfo.HP != finished.HP || g.buildingInfo.City == "" {
		t.Fatalf("finished building HP/City = (%d,%q), want (%d,non-empty)", g.buildingInfo.HP, g.buildingInfo.City, finished.HP)
	}

	// Constructing site -> panel 15 (progress %, HP, needed materials).
	g.setSelection([]assets.Entity{site})
	if g.panel != ui.PanelBuildingInfo || g.buildingInfo == nil || !g.buildingInfo.Constructing {
		t.Fatalf("site info = %+v (panel %d)", g.buildingInfo, g.panel)
	}
	if g.buildingInfo.HP != site.HP || g.buildingInfo.Progress < 0 || g.buildingInfo.Progress > 100 {
		t.Fatalf("site HP/Progress = (%d,%d)", g.buildingInfo.HP, g.buildingInfo.Progress)
	}

	// Resource object -> 0x3E current/max.
	g.setSelection([]assets.Entity{res})
	if g.panel != ui.PanelObjectInfo || !g.objectInfoHasValues() || g.objectInfoMaximum() != int(res.Resource.Capacity) {
		t.Fatalf("resource object info = (%v, %d/%d)", g.objectInfoHasValues(), g.objectInfoCurrent(), g.objectInfoMaximum())
	}

	// Tooltips wired through g.view() on mouse hover (even with nil renderer using fallbacks).
	g.setSelection(nil)
	g.routeCommand(ui.CommandBuildings)
	if g.panel != ui.PanelBuild || len(g.buildItems) == 0 {
		t.Fatalf("build panel %d items %d", g.panel, len(g.buildItems))
	}
	g.mouseIn = true
	g.mouseX, g.mouseY = ui.BuildOriginX+10, ui.BuildOriginY+10
	if got := g.view().Tooltip; got == "" {
		t.Fatal("build item hover produced empty Tooltip")
	}
	g.mouseX, g.mouseY = ui.CommandStripX+5, ui.CommandStripY+5
	if got := g.view().Tooltip; got != "Buildings" {
		t.Fatalf("command strip hover tooltip = %q, want Buildings", got)
	}
	g.mouseIn = false
	if got := g.view().Tooltip; got != "" {
		t.Fatalf("mouse outside window produced non-empty tooltip %q", got)
	}
}

func TestBuildingInfoButtons(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.037")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	w.SetResearchTables(nil, odb)
	g := &game{save: sg, odb: odb, sim: w, player: int(sg.LocalFaction), panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, pressedResRight: -1, diplomacyTab: -1}

	// Staffed local building 1400 (Maggot culturing): Repair disabled at full HP,
	// Deactivate enabled and triggers resident send-out + Deactivating state.
	var staffed assets.Entity
	for _, e := range sg.Entities {
		if e.ID == 1400 && e.Active && e.Kind == 1 {
			staffed = e
			break
		}
	}
	if staffed.ID == 0 {
		t.Fatal("missing entity 1400 in 037")
	}
	g.player = int(staffed.Owner)
	g.setSelection([]assets.Entity{staffed})
	if g.buildingButtonAt(ui.DetailX+45, ui.DetailY+140) != nil {
		t.Fatal("expected Repair button disabled at full HP")
	}
	deact := g.buildingButtonAt(ui.DetailX+75, ui.DetailY+140)
	if deact == nil || deact.Kind != ui.BuildingDeactivate {
		t.Fatalf("expected enabled Deactivate button at (75,140), got %+v", deact)
	}
	g.pressBuildingButton(*deact)
	if !g.buildingInfo.Deactivating {
		t.Fatal("expected Deactivating=true right after clicking Deactivate")
	}
	if g.buildingButtonAt(ui.DetailX+75, ui.DetailY+140) != nil {
		t.Fatal("expected Deactivate button disabled while resident leaves")
	}

	// Damage a local finished building -> Repair becomes enabled and queues 0x0B.
	for i := range sg.Entities {
		if sg.Entities[i].ID == staffed.ID {
			sg.Entities[i].HP -= 10
			break
		}
	}
	g.buildBuildingInfo()
	rep := g.buildingButtonAt(ui.DetailX+45, ui.DetailY+140)
	if rep == nil || rep.Kind != ui.BuildingRepair {
		t.Fatalf("expected enabled Repair button on damaged building, got %+v", rep)
	}
	g.pressBuildingButton(*rep)

	// Demolish -> Anim.Group drops to 0, Repair disables immediately.
	dem := g.buildingButtonAt(ui.DetailX+15, ui.DetailY+140)
	if dem == nil || dem.Kind != ui.BuildingDemolish {
		t.Fatalf("expected enabled Demolish button at (15,140), got %+v", dem)
	}
	g.pressBuildingButton(*dem)
	if g.buildingButtonAt(ui.DetailX+45, ui.DetailY+140) != nil {
		t.Fatal("expected Repair button disabled after collapse starts")
	}

	// Panel 15 (site): BAUSTOP -> BAUWEITER toggle on SAVEGAME.071.
	sg71, err := assets.LoadSavegameODB(filepath.Join(ref, "Savegames", "SAVEGAME.071"), odb)
	if err != nil {
		t.Fatal(err)
	}
	w71 := sim.NewWorld(sg71, testTiles(t))
	w71.SetResearchTables(nil, odb)
	var site assets.Entity
	for _, e := range sg71.Entities {
		if e.Active && e.Kind == 1 && e.BuildingState == assets.BuildingConstructing {
			if st, ok := w71.ConstructionInfo(e.ID); ok && !st.Paused {
				site = e
				break
			}
		}
	}
	if site.ID == 0 {
		t.Fatal("no active construction site in 071")
	}
	g71 := &game{save: sg71, odb: odb, sim: w71, player: int(site.Owner), panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, pressedResRight: -1, diplomacyTab: -1}
	g71.setSelection([]assets.Entity{site})
	pauseBtn := g71.buildingButtonAt(ui.DetailX+45, ui.DetailY+140)
	if pauseBtn == nil || pauseBtn.Kind != ui.BuildingPauseResume || pauseBtn.Sprite != "BAUSTOP" {
		t.Fatalf("expected BAUSTOP button, got %+v", pauseBtn)
	}
	g71.pressBuildingButton(*pauseBtn)
	resumeBtn := g71.buildingButtonAt(ui.DetailX+45, ui.DetailY+140)
	if resumeBtn == nil || resumeBtn.Kind != ui.BuildingPauseResume || resumeBtn.Sprite != "BAUWEITER" || !g71.buildingInfo.Paused {
		t.Fatalf("expected BAUWEITER button after pause, got %+v (paused=%v)", resumeBtn, g71.buildingInfo.Paused)
	}
}

// TestProductionPanel032 opens panel 16 on a Maggotist producer: the event
// is the original's (percentage of the 0x13 queue, the building's stock),
// the percentage moves with the queue.
func TestProductionPanel032(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.032")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	var prod assets.Entity
	var bobj assets.ODBObject
	for _, e := range sg.Entities {
		o, ok := odb.At(e.Layer, e.Slot)
		if !ok || e.Kind != 1 || o.ProductionID < 0 || e.BuildingState != assets.BuildingFinished {
			continue
		}
		if _, ok := w.Production(e.ID); ok {
			prod, bobj = e, o
			break
		}
	}
	if prod.ID == 0 {
		t.Fatal("no finished producer with a 0x13 queue in the save")
	}
	g := &game{save: sg, odb: odb, sim: w, player: bobj.Layer, panel: ui.PanelNone,
		researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1}
	g.setSelection([]assets.Entity{prod})
	g.routeCommand(ui.CommandProduction)
	if g.panel != ui.PanelProduction || g.production == nil {
		t.Fatalf("panel %d event %+v", g.panel, g.production)
	}
	ev := g.production
	st, _ := w.Production(prod.ID)
	if ev.Building != uint32(prod.ID) || int(ev.Percent) != st.Percent() || ev.Product != int(bobj.ProductionID) {
		t.Fatalf("event %+v, queue %+v", ev, st)
	}
	res, _ := odb.At(ui.ResourceLayer, ev.Product)
	if ev.Inputs != [5]uint32(res.Costs[:5]) {
		t.Fatalf("inputs %v, costs %v", ev.Inputs, res.Costs)
	}
	// The 0x2F refresh follows the queue.
	for i := 0; i < 400; i++ {
		w.Update(sim.TickSeconds)
	}
	g.refreshPanel(int32(g.player))
	st, ok := w.Production(prod.ID)
	if g.panel != ui.PanelProduction || !ok || int(g.production.Percent) != st.Percent() {
		t.Fatalf("after update: panel %d percent %d, queue %+v", g.panel, g.production.Percent, st)
	}
}

// TestBuildingOverviewPanel opens panel 18 (command 14, empty selection):
// the original case 0x0E counts the city's finished buildings and sites and
// lists one entry per building object with a non-zero slot list; its icons
// send the same event 0x43 as panel 9; with a selection nothing opens.
func TestBuildingOverviewPanel(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	g := &game{save: sg, odb: odb, sim: w, player: 0, panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, pressedResRight: -1, diplomacyTab: -1}
	p, _ := sg.PlayerByID(0)
	c, _ := p.ActiveCity()

	g.routeCommand(ui.CommandBuildingInfo)
	if g.panel != ui.PanelBuildingOverview || g.overview == nil {
		t.Fatalf("panel %d event %+v", g.panel, g.overview)
	}
	ev := g.overview
	if ev.Finished != c.Finished || ev.Sites != c.Constructing {
		t.Fatalf("counts %d/%d, city %d/%d", ev.Finished, ev.Sites, c.Finished, c.Constructing)
	}
	items := ev.Visible()
	if len(items) == 0 {
		t.Fatal("no building entries")
	}
	listed := 0
	for _, it := range items {
		if int(it.Count) != len(c.BuildingSlots[it.Slot]) {
			t.Errorf("slot %d count %d, list %d", it.Slot, it.Count, len(c.BuildingSlots[it.Slot]))
		}
		if o, ok := odb.At(0, int(it.Slot)); !ok || o.Kind != 1 {
			t.Errorf("slot %d is not a building object", it.Slot)
		}
		listed += int(it.Count)
	}
	if listed == 0 {
		t.Fatal("no listed buildings")
	}

	// An icon click is panel 9's event 0x43: right cycles, left selects.
	slot := items[0].Slot
	ids := c.BuildingSlots[slot]
	e, _ := sg.EntityByID(uint16(ids[0]))
	g.clickCityResident(0, false)
	if len(g.selection) != 1 || g.selection[0].ID != e.ID {
		t.Fatalf("left click selected %+v, want %d", g.selection, e.ID)
	}
	// With a selection command 14 posts nothing: the panel is not rebuilt.
	g.panel, g.overview = ui.PanelNone, nil
	g.routeCommand(ui.CommandBuildingInfo)
	if g.overview != nil {
		t.Fatalf("overview opened with a selection: %+v", g.overview)
	}
}
