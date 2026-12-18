package ui

import (
	"image"
	"os"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestTooltipResolution(t *testing.T) {
	objs := testObjects{
		{ResourceLayer, 0}: {Layer: ResourceLayer, Slot: 0, Name: "Cocoa"},
		{ResourceLayer, 1}: {Layer: ResourceLayer, Slot: 1, Name: "Wood"},
		{ResourceLayer, 2}: {Layer: ResourceLayer, Slot: 2, Name: "Stone"},
		{ResourceLayer, 3}: {Layer: ResourceLayer, Slot: 3, Name: "Iron"},
		{ResourceLayer, 4}: {Layer: ResourceLayer, Slot: 4, Name: "Food"},
		{0, 10}:            {Layer: 0, Slot: 10, Name: "City founder"},
		{0, 0x1D}:          {Layer: 0, Slot: 0x1D, Name: "Spearwoman"},
	}

	var r *Renderer // nil-safe receiver must use fallback labels

	// Root minimap toggles and Options button.
	toggles := MinimapToggleRects()
	if got := r.TooltipAt(View{}, toggles[0].Min.X+2, toggles[0].Min.Y+2); got != "Buildings" {
		t.Fatalf("minimap toggle 0 tooltip = %q", got)
	}
	if got := r.TooltipAt(View{}, toggles[2].Min.X+2, toggles[2].Min.Y+2); got != "Raw materials" {
		t.Fatalf("minimap toggle 2 tooltip = %q", got)
	}
	if got := r.TooltipAt(View{}, OptionsButtonRect.Min.X+5, OptionsButtonRect.Min.Y+5); got != "Options" {
		t.Fatalf("options tooltip = %q", got)
	}

	// Context command strip (disabled entries and selection-sensitive residents).
	menuView := View{
		Menu: []MenuEntry{
			{Command: CommandBuildings, Enabled: true},
			{Command: CommandResidents, Enabled: false},
		},
	}
	if got := r.TooltipAt(menuView, CommandStripX+5, CommandStripY+5); got != "Buildings" {
		t.Fatalf("command 0 tooltip = %q", got)
	}
	if got := r.TooltipAt(menuView, CommandStripX+CommandStride+5, CommandStripY+5); got != "Townspeople" {
		t.Fatalf("empty-selection residents tooltip = %q", got)
	}
	menuView.Selection = []assets.Entity{{ID: 1}}
	if got := r.TooltipAt(menuView, CommandStripX+CommandStride+5, CommandStripY+5); got != "In the building" {
		t.Fatalf("selected residents tooltip = %q", got)
	}

	// Build panel: header resources, disabled items (research/unique), Mine, and item costs.
	buildView := View{
		Panel:   PanelBuild,
		Objects: objs,
		BuildItems: []BuildItem{
			{Object: assets.ODBObject{Slot: 0x30, Name: "Farm", Costs: [9]uint32{0, 2}}, Status: StatusResearch},
			{Object: assets.ODBObject{Slot: 0x31, Name: "School", Costs: [9]uint32{0, 1, 3}}, Status: StatusAlreadyBuilt},
			{Object: assets.ODBObject{Slot: 0x32, Name: "Goldmine"}, Status: StatusAvailable},
			{Object: assets.ODBObject{Slot: 0x33, Name: "Warehouse", Costs: [9]uint32{0, 4}}, Status: StatusResources},
		},
	}
	if got := r.TooltipAt(buildView, DetailX+25+50+3, DetailY+35+3); got != "Stone" {
		t.Fatalf("header stone icon tooltip = %q", got)
	}
	if got := r.TooltipAt(buildView, BuildOriginX+10, BuildOriginY+10); got != "Not researched yet!" {
		t.Fatalf("research-locked build tooltip = %q", got)
	}
	if got := r.TooltipAt(buildView, BuildOriginX+BuildStrideX+10, BuildOriginY+10); got != "Only once per city!" {
		t.Fatalf("already-built build tooltip = %q", got)
	}
	if got := r.TooltipAt(buildView, BuildOriginX+BuildStrideX+52, BuildOriginY+20); got != "Stone" {
		t.Fatalf("second cost icon tooltip = %q", got)
	}
	if got := r.TooltipAt(buildView, BuildOriginX+BuildStrideX+10, BuildOriginY+BuildStrideY+10); got != "Warehouse" {
		t.Fatalf("resource-short build tooltip = %q", got)
	}

	// Unit info buttons & carried cargo resource.
	settlerView := View{
		Panel:     PanelUnitInfo,
		Objects:   objs,
		Selection: []assets.Entity{{Layer: 0, Slot: 10}},
		UnitInfo:  &UnitInfo{Flags: UnitNoCity | UnitMaxCities, Cargo: -1},
	}
	settlerBtns := settlerView.UnitInfo.Buttons(objs[[2]int{0, 10}], 0)
	if len(settlerBtns) < 2 {
		t.Fatalf("unexpected settler buttons: %+v", settlerBtns)
	}
	if got := r.TooltipAt(settlerView, settlerBtns[0].Rect.Min.X+5, settlerBtns[0].Rect.Min.Y+5); got != "Back to home" {
		t.Fatalf("move home tooltip = %q", got)
	}
	if got := r.TooltipAt(settlerView, settlerBtns[1].Rect.Min.X+5, settlerBtns[1].Rect.Min.Y+5); got != "Maximum number of cities is reached!" {
		t.Fatalf("max-cities found tooltip = %q", got)
	}
	patrolView := View{
		Panel:     PanelUnitInfo,
		Objects:   objs,
		Selection: []assets.Entity{{Layer: 0, Slot: 0x1D}},
		UnitInfo:  &UnitInfo{Flags: 0, Cargo: 4},
	}
	if got := r.TooltipAt(patrolView, DetailX+105, DetailY+205); got != "Food" {
		t.Fatalf("unit cargo resource tooltip = %q", got)
	}
	patrolBtns := patrolView.UnitInfo.Buttons(objs[[2]int{0, 0x1D}], 0)
	if got := r.TooltipAt(patrolView, patrolBtns[1].Rect.Min.X+5, patrolBtns[1].Rect.Min.Y+5); got != "Patrol (+STRG for waypoints)" {
		t.Fatalf("patrol tooltip = %q", got)
	}

	// Research, Market, Trade route.
	if got := r.TooltipAt(View{Panel: PanelResearch}, ResearchStartRect.Min.X+5, ResearchStartRect.Min.Y+5); got != "Start research" {
		t.Fatalf("research start tooltip = %q", got)
	}
	if got := r.TooltipAt(View{Panel: PanelResearch}, ResearchStopRect.Min.X+5, ResearchStopRect.Min.Y+5); got != "Discontinue research" {
		t.Fatalf("research stop tooltip = %q", got)
	}

	mv := &MarketView{Open: true}
	mkt := &Market{Faction: 0, Buy: true}
	mktView := View{Panel: PanelBuy, Objects: objs, Market: mkt, MarketView: mv}
	if got := r.TooltipAt(mktView, DetailX+marketStartX+5, DetailY+marketButtonY+5); got != "Begin purchasing" {
		t.Fatalf("market start tooltip = %q", got)
	}
	if got := r.TooltipAt(mktView, DetailX+marketResX0+5, DetailY+marketResY0+5); got != "Wood" {
		t.Fatalf("market resource tooltip = %q", got)
	}

	routeView := View{
		Panel:      PanelTrade,
		TradeRoute: &TradeRouteView{Event: TradeRoute{Cities: [3][10]uint8{{0, NoCity}, {NoCity}, {NoCity}}}, Faction: 0},
	}
	if got := r.TooltipAt(routeView, RouteStopRect.Min.X+5, RouteStopRect.Min.Y+5); got != "Stop trade route" {
		t.Fatalf("trade route disabled stop tooltip = %q", got)
	}

	// Object info production icon.
	objInfoView := View{
		Panel:         PanelObjectInfo,
		Objects:       testObjects{{2, 5}: {Layer: 2, Slot: 5, Kind: 2, Production: 10, ProductionID: 2}, {ResourceLayer, 2}: {Name: "Stone"}},
		Selection:     []assets.Entity{{Layer: 2, Slot: 5}},
		InfoHasValues: true,
	}
	if got := r.TooltipAt(objInfoView, DetailX+70, DetailY+135); got != "Stone" {
		t.Fatalf("object info resource tooltip = %q", got)
	}

	// Building info (panel 1 & panel 15) buttons, disabled rules and tooltips.
	bObjs := testObjects{
		{ResourceLayer, 1}: {Layer: ResourceLayer, Slot: 1, Name: "Wood"},
		{0, 11}:            {Layer: 0, Slot: 11, Name: "Master builder"},
		{0, 13}:            {Layer: 0, Slot: 13, Name: "Diplomat"},
		{0, slotTownHall}:  {Layer: 0, Slot: slotTownHall, Kind: 1, Name: "Town hall", MaxHP: 200, ResidentSlot: 11},
		{0, slotEmbassy}:   {Layer: 0, Slot: slotEmbassy, Kind: 1, Name: "Embassy", MaxHP: 100, ResidentSlot: 13},
	}
	thInfo := BuildingInfo{ID: 1, HP: 150, Group: 1, HasResident: true}
	thBtns := thInfo.Buttons(bObjs[[2]int{0, slotTownHall}], 0)
	if len(thBtns) != 4 || thBtns[0].Disabled || thBtns[1].Disabled || !thBtns[2].Disabled || thBtns[3].Disabled {
		t.Fatalf("town hall buttons = %+v, want Demolish/Repair/Rename enabled and Deactivate disabled", thBtns)
	}
	thView := View{Panel: PanelBuildingInfo, Objects: bObjs, Selection: []assets.Entity{{Layer: 0, Slot: slotTownHall}}, BuildingInfo: &thInfo}
	if got := r.TooltipAt(thView, thBtns[0].Rect.Min.X+5, thBtns[0].Rect.Min.Y+5); got != "Pull down" {
		t.Fatalf("demolish tooltip = %q", got)
	}
	if got := r.TooltipAt(thView, thBtns[1].Rect.Min.X+5, thBtns[1].Rect.Min.Y+5); got != "Restore" {
		t.Fatalf("repair tooltip = %q", got)
	}
	if got := r.TooltipAt(thView, thBtns[2].Rect.Min.X+5, thBtns[2].Rect.Min.Y+5); got != "Shut down operations" {
		t.Fatalf("deactivate tooltip = %q", got)
	}
	if got := r.TooltipAt(thView, thBtns[3].Rect.Min.X+5, thBtns[3].Rect.Min.Y+5); got != "Choose a new name for the city!" {
		t.Fatalf("rename tooltip = %q", got)
	}
	if got := r.TooltipAt(thView, DetailX+135, DetailY+195); got != "Master builder" {
		t.Fatalf("resident icon tooltip = %q", got)
	}

	embInfo := BuildingInfo{ID: 2, HP: 100, Group: 1, HasResident: true}
	embBtns := embInfo.Buttons(bObjs[[2]int{0, slotEmbassy}], 0)
	if len(embBtns) != 3 || !embBtns[1].Disabled || embBtns[2].Disabled {
		t.Fatalf("embassy buttons = %+v, want Repair disabled (full HP) and Deactivate enabled", embBtns)
	}
	embView := View{Panel: PanelBuildingInfo, Objects: bObjs, Selection: []assets.Entity{{Layer: 0, Slot: slotEmbassy}}, BuildingInfo: &embInfo}
	if got := r.TooltipAt(embView, embBtns[2].Rect.Min.X+5, embBtns[2].Rect.Min.Y+5); got != "Break off diplomatic relations" {
		t.Fatalf("embassy deactivate tooltip = %q", got)
	}

	siteInfo := BuildingInfo{ID: 3, Constructing: true, Paused: true, Materials: []BuildingMaterial{{Resource: 1, Have: 0, Need: 2}}}
	siteBtns := siteInfo.Buttons(bObjs[[2]int{0, slotEmbassy}], 0)
	if len(siteBtns) != 2 || siteBtns[1].Sprite != "BAUWEITER" {
		t.Fatalf("paused site buttons = %+v", siteBtns)
	}
	siteView := View{Panel: PanelBuildingInfo, Objects: bObjs, Selection: []assets.Entity{{Layer: 0, Slot: slotEmbassy}}, BuildingInfo: &siteInfo}
	if got := r.TooltipAt(siteView, siteBtns[1].Rect.Min.X+5, siteBtns[1].Rect.Min.Y+5); got != "Continue construction work" {
		t.Fatalf("paused site tooltip = %q", got)
	}
	if got := r.TooltipAt(siteView, DetailX+5, DetailY+198); got != "Wood" {
		t.Fatalf("site material tooltip = %q", got)
	}
}

func TestRenameDialogGeometry(t *testing.T) {
	if RenamePromptRect != image.Rect(200, 190, 600, 350) {
		t.Fatalf("RenamePromptRect = %v", RenamePromptRect)
	}
	if RenameTextRect != image.Rect(267, 311, 533, 330) {
		t.Fatalf("RenameTextRect = %v", RenameTextRect)
	}
	if RenameOKRect != image.Rect(200, 360, 600, 390) {
		t.Fatalf("RenameOKRect = %v", RenameOKRect)
	}
}

func TestTooltipShippedLabels(t *testing.T) {
	tdbPath := testdata.EN("Data", "DV.tdb")
	fontPath := testdata.EN("Data", "dv10pt.dvf")
	if _, err := os.Stat(tdbPath); err != nil {
		t.Skip("original data not present")
	}
	labels, err := assets.LoadTextTable(tdbPath)
	if err != nil {
		t.Fatal(err)
	}
	r := &Renderer{labels: labels}
	mineView := View{
		Panel: PanelBuild,
		BuildItems: []BuildItem{
			{Object: assets.ODBObject{Slot: 0x32, Name: "Mine"}, Status: StatusAvailable},
		},
	}
	wantMine, _ := labels.Text(315)
	if got := r.TooltipAt(mineView, BuildOriginX+10, BuildOriginY+10); got != wantMine || got == "" {
		t.Fatalf("mine tooltip = %q, want DV.tdb[315] %q", got, wantMine)
	}
	wantWar, _ := labels.Text(176)
	dipView := View{
		Panel:        PanelDiplomacy,
		Faction:      0,
		DiplomacyTab: 1,
		Diplomacy:    &Diplomacy{Relation: [3]uint8{0, 3, 3}, MissionPlayer: NoMission},
	}
	if got := r.TooltipAt(dipView, DetailX+0x96+5, DetailY+0xC3+5); got != wantWar {
		t.Fatalf("diplomacy war tooltip = %q, want %q", got, wantWar)
	}
	fnt, err := assets.LoadFont(fontPath)
	if err != nil {
		t.Fatal(err)
	}
	fr := &FontRenderer{font: fnt, Fixed: -1}
	w, h := fr.Measure(wantMine)
	if w <= 0 || h <= 0 || LogicalWidth-(w+5) >= LogicalWidth || LogicalHeight-h < 0 {
		t.Fatalf("tooltip layout box invalid: %dx%d", w, h)
	}
}
