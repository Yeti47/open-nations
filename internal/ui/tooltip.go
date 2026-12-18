package ui

import (
	"fmt"
	"image"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	resourceIconSize = 15
	iconButtonSize   = 45
)

var (
	// OptionsButtonRect matches the original's OPTIONEN button at (PanelX+11, 162).
	OptionsButtonRect = image.Rect(PanelX+11, 162, PanelX+41, 192)
	minimapToggleTip  = [4]struct {
		id       uint32
		fallback string
	}{
		{41, "Buildings"},
		{60, "Units"},
		{61, "Raw materials"},
		{62, "Urban areas"},
	}
)

// TooltipAt resolves the immediate hover tooltip for screen point (x, y),
// covering disabled controls as the original does.
func (r *Renderer) TooltipAt(v View, x, y int) string {
	pt := image.Pt(x, y)
	if t := MinimapToggleAt(x, y); t >= 0 {
		m := minimapToggleTip[t]
		return r.label(m.id, m.fallback)
	}
	if pt.In(r.spriteRect("OPTIONEN", OptionsButtonRect.Min.X, OptionsButtonRect.Min.Y,
		OptionsButtonRect.Dx(), OptionsButtonRect.Dy())) {
		return r.label(63, "Options")
	}
	if tip := r.cityListTooltip(v.CityList, pt); tip != "" {
		return tip
	}
	if idx := CommandAt(v.Menu, CommandStripX, CommandStripY, x, y); idx >= 0 {
		return r.commandTooltip(v.Menu[idx].Command, len(v.Selection) > 0)
	}
	switch v.Panel {
	case PanelBuild:
		return r.buildTooltip(v, pt)
	case PanelObjectInfo:
		return r.objectInfoTooltip(v, pt)
	case PanelUnitInfo:
		return r.unitInfoTooltip(v, pt)
	case PanelGroupInfo:
		return r.groupInfoTooltip(v, pt)
	case PanelBuildingInfo:
		return r.buildingInfoTooltip(v, pt)
	case PanelTraining:
		return r.trainingTooltip(v, pt)
	case PanelResearch:
		return r.researchTooltip(pt)
	case PanelSell, PanelBuy:
		return r.marketTooltip(v, pt)
	case PanelTrade:
		return r.tradeRouteTooltip(v, pt)
	case PanelDiplomacy:
		return r.diplomacyTooltip(v, pt)
	case PanelResidents:
		return r.residentsTooltip(v, pt)
	case PanelMotivation:
		return r.motivationTooltip(v, pt)
	case PanelResources:
		return r.depotTooltip(v, pt)
	case PanelProduction:
		return r.productionTooltip(v, pt)
	case PanelBuildingOverview:
		return r.overviewTooltip(v, pt)
	}
	return ""
}

func (r *Renderer) drawTooltip(dst *ebiten.Image, text string, l Layout) {
	if text == "" || r == nil || r.title == nil {
		return
	}
	w, h := r.title.Measure(text)
	if w <= 0 || h <= 0 {
		return
	}
	// bottom-right corner with 5 px padding and a black shadow offset by
	// (+2, +2).
	x := l.Width() - (w + 5)
	y := l.Height() - h
	r.title.Draw(dst, text, x+2, y+2, color.RGBA{A: 0xFF})
	r.title.Draw(dst, text, x, y, white)
}

func (r *Renderer) spriteRect(name string, x, y, fallbackW, fallbackH int) image.Rectangle {
	w, h := fallbackW, fallbackH
	if r != nil && r.sprites != nil && name != "" {
		if img := r.sprites.Image(name, 0); img != nil {
			b := img.Bounds()
			if b.Dx() > 0 && b.Dy() > 0 {
				w, h = b.Dx(), b.Dy()
			}
		}
	}
	return image.Rect(x, y, x+w, y+h)
}

func (r *Renderer) resourceRect(resource, x, y int) image.Rectangle {
	name := ""
	if r != nil && r.interfaceOD != nil {
		if s, ok := r.interfaceOD.Name(ResourceLayer, uint32(resource)); ok {
			name = s
		}
	}
	return r.spriteRect(name, x, y, resourceIconSize, resourceIconSize)
}

func objectName(objects ObjectLookup, layer, slot int) string {
	if objects == nil {
		return ""
	}
	if obj, ok := objects.At(layer, slot); ok {
		return obj.Name
	}
	return ""
}

func (r *Renderer) commandTooltip(cmd Command, hasSelection bool) string {
	switch cmd {
	case CommandInformation:
		return r.label(2, "Information")
	case CommandCityStats:
		return r.label(10, "Finances")
	case CommandResearch:
		return r.label(17, "Research")
	case CommandHistory:
		return r.label(24, "History")
	case CommandTraining:
		return r.label(0, "Training")
	case CommandResources:
		return r.label(61, "Raw materials")
	case CommandResidents:
		if hasSelection {
			return r.label(38, "In the building")
		}
		return r.label(39, "Townspeople")
	case CommandMotivation:
		return r.label(27, "Needs")
	case CommandBuildings:
		return r.label(1, "Buildings")
	case CommandSell:
		return r.label(46, "Sale")
	case CommandBuy:
		return r.label(49, "Purchase")
	case CommandTrade:
		return r.label(50, "Trade route")
	case CommandDiplomacy:
		return r.label(64, "Diplomacy")
	case CommandProduction:
		return r.label(58, "Production")
	case CommandBuildingInfo:
		return r.label(41, "Buildings")
	}
	return ""
}

func (r *Renderer) buildTooltip(v View, pt image.Point) string {
	for i := 0; i < 3; i++ {
		rc := r.spriteRect(r.bubble(i+1), DetailX+25+i*50, DetailY+35, resourceIconSize, resourceIconSize)
		if pt.In(rc) {
			return objectName(v.Objects, ResourceLayer, i+1)
		}
	}
	idx := v.Layout.BuildAt(v.BuildItems, v.ListRow, pt.X, pt.Y)
	if idx < 0 {
		return ""
	}
	start, _ := v.Layout.BuildGrid().Window(v.ListRow, len(v.BuildItems))
	local := idx - start
	bx := BuildOriginX + (local%BuildColumns)*BuildStrideX
	by := BuildOriginY + (local/BuildColumns)*BuildStrideY
	item := v.BuildItems[idx]

	costLine := 0
	for res := 0; res < 5; res++ {
		if item.Object.Costs[res] == 0 {
			continue
		}
		cy := by + costLine*15
		if pt.In(r.spriteRect(r.bubble(res), bx+50, cy, resourceIconSize, resourceIconSize)) {
			return objectName(v.Objects, ResourceLayer, res)
		}
		costLine++
	}
	if pt.In(image.Rect(bx, by, bx+iconButtonSize, by+iconButtonSize)) {
		switch item.Status {
		case StatusResearch:
			return r.label(131, "Not researched yet!")
		case StatusAlreadyBuilt:
			return r.label(132, "Only once per city!")
		default:
			if item.Object.BehavesAs() == 0x32 {
				return r.label(315, item.Object.Name)
			}
			return item.Object.Name
		}
	}
	return ""
}

func (r *Renderer) objectInfoTooltip(v View, pt image.Point) string {
	if len(v.Selection) == 0 || v.Objects == nil || !v.InfoHasValues {
		return ""
	}
	e := v.Selection[0]
	obj, ok := v.Objects.At(e.Layer, e.Slot)
	if !ok || obj.Production == 0 || obj.ProductionID <= 0 {
		return ""
	}
	if pt.In(r.resourceRect(int(obj.ProductionID), DetailX+65, DetailY+130)) {
		return objectName(v.Objects, ResourceLayer, int(obj.ProductionID))
	}
	return ""
}

func (r *Renderer) unitInfoTooltip(v View, pt image.Point) string {
	if v.UnitInfo == nil {
		return ""
	}
	if len(v.Selection) > 0 && v.Objects != nil {
		e := v.Selection[0]
		if obj, ok := v.Objects.At(e.Layer, e.Slot); ok {
			for _, btn := range v.UnitInfo.Buttons(obj, v.Faction) {
				if !pt.In(btn.Rect) {
					continue
				}
				switch btn.Kind {
				case UnitMoveHome:
					return r.label(3, "Back to home")
				case UnitPatrol:
					return r.label(5, "Patrol (+STRG for waypoints)")
				case UnitFound:
					if v.UnitInfo.Flags&UnitMaxCities != 0 {
						return r.label(172, "Maximum number of cities is reached!")
					}
					return r.label(6, "Establish city")
				case UnitDropCargo:
					return r.label(140, "Dispose of raw material")
				}
			}
		}
	}
	if v.UnitInfo.Cargo >= 0 {
		if pt.In(r.resourceRect(int(v.UnitInfo.Cargo), DetailX+100, DetailY+200)) {
			return objectName(v.Objects, ResourceLayer, int(v.UnitInfo.Cargo))
		}
	}
	return ""
}

func (r *Renderer) buildingInfoTooltip(v View, pt image.Point) string {
	if v.BuildingInfo == nil || len(v.Selection) == 0 || v.Objects == nil {
		return ""
	}
	e := v.Selection[0]
	obj, ok := v.Objects.At(e.Layer, e.Slot)
	if !ok {
		return ""
	}
	for _, btn := range v.BuildingInfo.Buttons(obj, v.Faction) {
		if !pt.In(btn.Rect) {
			continue
		}
		switch btn.Kind {
		case BuildingDemolish:
			return r.label(8, "Pull down")
		case BuildingRepair:
			return r.label(4, "Restore")
		case BuildingDeactivate:
			if obj.BehavesAs() == slotEmbassy {
				return r.label(312, "Break off diplomatic relations")
			}
			return r.label(311, "Shut down operations")
		case BuildingRename:
			return r.label(180, "Choose a new name for the city!")
		case BuildingPauseResume:
			if v.BuildingInfo.Paused {
				return r.label(192, "Continue construction work")
			}
			return r.label(191, "Discontinue construction work")
		}
	}
	if obj.Layer != v.Faction {
		return ""
	}
	if v.BuildingInfo.Constructing {
		for i, m := range v.BuildingInfo.Materials {
			if i >= 3 {
				break
			}
			x := 32 + i*60
			if pt.In(r.resourceRect(int(m.Resource), DetailX+x-30, DetailY+195)) {
				return objectName(v.Objects, ResourceLayer, int(m.Resource))
			}
		}
		return ""
	}
	if obj.ResidentSlot != -1 {
		resRect := image.Rect(DetailX+130, DetailY+190, DetailX+130+iconButtonSize, DetailY+190+iconButtonSize)
		if pt.In(resRect) {
			return objectName(v.Objects, obj.Layer, int(obj.ResidentSlot))
		}
	}
	return ""
}

func (r *Renderer) trainingTooltip(v View, pt image.Point) string {
	if v.Training == nil {
		return ""
	}
	ev := *v.Training
	if btn, ok := ev.TrainingQueueAt(pt.X, pt.Y); ok {
		return objectName(v.Objects, v.Faction, int(btn.Slot))
	}
	costs := func(slot int) [9]uint32 {
		if v.Objects == nil {
			return [9]uint32{}
		}
		o, _ := v.Objects.At(v.Faction, slot)
		return o.Costs
	}
	if _, _, head := ev.trainingLayout(costs); head == headMaterial && ev.Queue[0] != noOrder {
		var hit string
		rx := 50
		for res, need := range costs(int(ev.Queue[0])) {
			for k := 0; k < int(need); k++ {
				if pt.In(r.spriteRect(r.bubble(res), DetailX+rx, DetailY+60, resourceIconSize, resourceIconSize)) {
					hit = objectName(v.Objects, ResourceLayer, res)
				}
				rx += 12
			}
		}
		if hit != "" {
			return hit
		}
	}

	items := ev.visibleItems(v)
	grid := v.Layout.TrainingGrid()
	start, end := grid.Window(v.ListRow, len(items))
	for i := start; i < end; i++ {
		p := trainingItemPos(i - start)
		ix, iy := DetailX+p.X, DetailY+p.Y
		e := items[i]
		if e.Status == TrainStatusOK || e.Status == TrainStatusNoResources || e.Status == TrainStatusNoGold {
			if pt.In(r.spriteRect("GOLD", ix+40, iy, resourceIconSize, resourceIconSize)) {
				return r.label(141, "Costs")
			}
			if v.Objects != nil {
				o, _ := v.Objects.At(v.Faction, int(e.Slot))
				cy := iy
				for res, need := range o.Costs {
					if need == 0 {
						continue
					}
					cy += 15
					if pt.In(r.spriteRect(r.bubble(res), ix+40, cy, resourceIconSize, resourceIconSize)) {
						return objectName(v.Objects, ResourceLayer, res)
					}
				}
			}
		}
		if pt.In(image.Rect(ix, iy, ix+trainingIcon, iy+trainingIcon)) {
			switch e.Status {
			case TrainStatusNoResearch:
				return r.label(131, "Not researched yet!")
			case TrainStatusMaxCities:
				return r.label(202, "")
			default:
				return objectName(v.Objects, v.Faction, int(e.Slot))
			}
		}
	}
	return ""
}

func (r *Renderer) researchTooltip(pt image.Point) string {
	switch {
	case pt.In(ResearchStartRect):
		return r.label(19, "Start research")
	case pt.In(ResearchStopRect):
		return r.label(20, "Discontinue research")
	}
	return ""
}

func (r *Renderer) marketTooltip(v View, pt image.Point) string {
	if v.Market == nil || v.MarketView == nil {
		return ""
	}
	for _, w := range v.Market.Widgets(*v.MarketView, v.Faction) {
		if !pt.In(w.Rect) {
			continue
		}
		switch w.Kind {
		case MarketStart:
			if v.Market.Buy {
				return r.label(228, "Begin purchasing")
			}
			return r.label(226, "Begin sales")
		case MarketStop:
			if v.Market.Buy {
				return r.label(229, "Stop purchasing")
			}
			return r.label(227, "Stop sales")
		case MarketResource:
			return objectName(v.Objects, ResourceLayer, w.ID)
		}
	}
	return ""
}

func (r *Renderer) tradeRouteTooltip(v View, pt image.Point) string {
	if v.TradeRoute == nil {
		return ""
	}
	for _, w := range v.TradeRoute.Widgets() {
		if !pt.In(w.Rect) {
			continue
		}
		switch w.Kind {
		case RouteStart:
			return r.label(51, "Start trade route")
		case RouteStop:
			return r.label(52, "Stop trade route")
		case RouteTab:
			return r.label(uint32(53+w.ID), "")
		}
	}
	return ""
}

func (r *Renderer) diplomacyTooltip(v View, pt image.Point) string {
	if v.Diplomacy == nil {
		return ""
	}
	if w, ok := DiplomacyAt(v.Diplomacy.Widgets(v.Faction, v.DiplomacyTab), pt.X, pt.Y); ok {
		switch w.Kind {
		case DiplomacyTab:
			return r.label(uint32(236+w.ID), "")
		case DiplomacyRecall:
			return r.label(254, "Order back diplomat")
		case DiplomacySend:
			return r.label(uint32(176+w.ID-1), "")
		}
	}
	if tab := v.DiplomacyTab; tab >= 0 && tab < 3 {
		rel := v.Diplomacy.Relation[tab]
		if rel >= 1 && rel <= 3 && pt.In(panelRect(0x96, 0x50, diplomacyButton)) {
			return r.label(uint32(239+int(rel)), "")
		}
	}
	return ""
}

func (r *Renderer) residentsTooltip(v View, pt image.Point) string {
	if v.Residents == nil {
		return ""
	}
	idx := v.Layout.ResidentsItemAt(*v.Residents, v.ListRow, pt.X, pt.Y)
	if idx < 0 {
		return ""
	}
	items := v.Residents.Visible()
	if idx >= len(items) {
		return ""
	}
	slot := int(items[idx].Slot)
	name := objectName(v.Objects, v.Faction, slot)
	if v.Residents.Building == 0 {
		return fmt.Sprintf(r.label(250, "Go to %s"), name)
	}
	if slot == 13 {
		return r.label(312, fmt.Sprintf("Send %s out of building", name))
	}
	return fmt.Sprintf(r.label(249, "Send %s out of building"), name)
}

func (r *Renderer) motivationTooltip(v View, pt image.Point) string {
	if v.Motivation == nil {
		return ""
	}
	wx := 5
	for i := 0; i < 8; i++ {
		slot := v.Motivation.Wishes[(i+4)%8]
		if slot == noWish {
			continue
		}
		building := false
		if v.Objects != nil {
			if o, ok := v.Objects.At(0, int(slot)); ok && o.Kind == 1 {
				building = true
			}
		}
		if building {
			if pt.In(image.Rect(DetailX+wx, DetailY+206, DetailX+wx+iconButtonSize, DetailY+206+iconButtonSize)) {
				return objectName(v.Objects, v.Faction, int(slot))
			}
		} else {
			if pt.In(r.resourceRect(int(slot), DetailX+wx+7, DetailY+213)) {
				return objectName(v.Objects, ResourceLayer, int(slot))
			}
		}
		wx += 45
	}
	return ""
}

func (r *Renderer) depotTooltip(v View, pt image.Point) string {
	if v.Depot == nil {
		return ""
	}
	for i := 0; i < ResourceCount; i++ {
		group := 0
		if v.Objects != nil {
			if o, ok := v.Objects.At(ResourceLayer, i); ok {
				group = o.Group
			}
		}
		cx, cy := depotCell(group)
		if pt.In(r.resourceRect(i, DetailX+cx, DetailY+cy)) {
			return objectName(v.Objects, ResourceLayer, i)
		}
	}
	if pt.In(r.resourceRect(0, DetailX+35, DetailY+200)) {
		return objectName(v.Objects, ResourceLayer, 0)
	}
	if pt.In(r.resourceRect(4, DetailX+95, DetailY+200)) {
		return objectName(v.Objects, ResourceLayer, 4)
	}
	return ""
}
