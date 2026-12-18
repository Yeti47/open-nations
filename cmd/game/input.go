package main

import (
	"fmt"
	"image"
	"log"
	"math"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

var factionNames = [...]string{"Amazons", "Pimons", "Sajiki"}

// resolveFaction maps the original's 0/1/2 indices to data directories.
// Automatic selection uses the saved local human player's faction
// (Savegame.LocalFaction) and can be overridden with -faction.
func resolveFaction(s *assets.Savegame, requested string) (int, string, error) {
	if requested != "" {
		for i, name := range factionNames {
			if strings.EqualFold(requested, name) {
				return i, name, nil
			}
		}
		return 0, "", fmt.Errorf("unknown faction %q", requested)
	}
	if s != nil && s.LocalFaction >= 0 && int(s.LocalFaction) < len(factionNames) {
		return int(s.LocalFaction), factionNames[s.LocalFaction], nil
	}
	counts := [3]int{}
	if s != nil {
		for _, e := range s.Entities {
			if e.HasArt && e.Kind <= 1 && e.Layer >= 0 && e.Layer < len(counts) {
				counts[e.Layer]++
			}
		}
	}
	best := 0
	for i := 1; i < len(counts); i++ {
		if counts[i] > counts[best] {
			best = i
		}
	}
	return best, factionNames[best], nil
}

// canBuild is the GEBAEUDEBAUEN test: the side panel's city-name list of the
// local faction (+0x4C + 12·faction, the count kept by events 0x1C) is not
// empty. The command
// strip picks it up on its next rebuild, as the original does.
func (g *game) canBuild() bool {
	return g.cityList != nil && len(g.cityList.Rows) > 0
}

// originalZoom uses the original's S=16..64 range as a renderer scale S/64.
func originalZoom(v float64) float64 {
	return clamp(math.Round(v*64)/64, 0.25, 1)
}

// wheelZoom is the map viewport's WM_MOUSEWHEEL branch (case 0x20A): the
// wheel delta (120 per notch) is divided by 0x1E, truncating toward zero,
// and added to the scale S (16..64). A result outside the range is ignored,
// not clamped (is not called).
func wheelZoom(zoom, notches float64) float64 {
	d := int(notches*120) / 0x1E
	if d == 0 {
		return zoom
	}
	s := int(math.Round(zoom*64)) + d
	if s < 16 || s > 64 {
		return zoom
	}
	return float64(s) / 64
}

func (g *game) view() ui.View {
	v := ui.View{Layout: g.layout, Minimap: g.minimap, MinimapCamX: g.camX, MinimapCamY: g.camY,
		MinimapZoom: g.zoom, MinimapToggles: g.minimapOpts.Toggles(),
		Save: g.save, Menu: g.menu, Panel: g.panel, Selection: g.selection,
		Objects: g.odb, ObjectSprites: g.objectSprites, BuildItems: g.buildItems,
		ListRow: g.listRow, BuildStock: g.buildStock, HasBuildStock: g.hasBuildStock,
		CityStats: g.cityStats, Depot: g.depot, Residents: g.residents, Motivation: g.motivation, Training: g.training, Production: g.production, Overview: g.overview, UnitInfo: g.unitInfo, GroupInfo: g.groupInfo, BuildingInfo: g.buildingInfo,
		InfoCurrent: g.objectInfoCurrent(), InfoMaximum: g.objectInfoMaximum(), InfoHasValues: g.objectInfoHasValues(),
		Diplomacy: g.diplomacy, DiplomacyTab: g.diplomacyTab,
		Market: g.market, MarketView: g.marketView(), TradeRoute: &g.tradeRoute,
		Research: g.research, History: g.history, ListHover: g.listHover, ListHoverList: g.listIndex,
		CityList: g.cityList, CityHover: g.cityHover,
		Faction: g.player,
		// The original has no status line: the port's notices (command
		// routing, placement traces) are debug output, drawn only with -debug.
		Notice:       g.debugNotice(),
		Messages:     g.messages.Lines(),
		ChatLine:     g.netChatLine(),
		EndText:      g.endText,
		Rename:       g.rename,
		HoverCommand: g.hoverCommand, HoverBuildItem: g.hoverBuild}
	if g.mouseIn && g.mouseX >= g.layout.MapWidth() {
		v.Tooltip = g.uiRenderer.TooltipAt(v, g.layout.PanelInputX(g.mouseX), g.mouseY)
	}
	return v
}

func (g *game) refreshMenu() {
	// The original gates the building/trader buttons on second-object
	// +0x1FD of the selected entity.
	active := len(g.selection) == 1 && g.selection[0].DisplayActive
	g.menu = ui.MenuEntries(g.player, g.canBuild(), g.selection, g.odb, active, g.atPeace)
}

func (g *game) setSelection(selection []assets.Entity) {
	g.selection = append(g.selection[:0], selection...)
	g.switchActiveCity() // event 0x28's active-city switch
	g.lastGroup = 0
	g.patrolMode, g.patrolAdded = false, 0
	g.listRow = 0
	g.notice = ""
	if len(g.selection) == 0 {
		g.panel = ui.PanelNone
		g.lastClickValid = false
	} else if len(g.selection) > 1 {
		g.panel = ui.PanelGroupInfo // The original command 0, +0x244 != 1: the original
		g.buildGroupInfo()
	} else {
		switch g.selection[0].Kind {
		case 0:
			g.panel = ui.PanelUnitInfo
			g.buildUnitInfo()
		case 1:
			g.panel = ui.PanelBuildingInfo
			g.buildBuildingInfo()
		default:
			g.panel = ui.PanelObjectInfo
		}
	}
	g.refreshMenu()
}

// selectionBucket classifies e into the original's six priority-ordered
// selection containers and returns its capacity (12 for units, 1 otherwise):
//
//	0: — local player's non-Criminal units
//	1: — foreign or Criminal units
//	2: — non-tree kind-2 objects (resources, animals)
//	3: — local player's buildings
//	4: — foreign buildings
//	5: — trees (kind 2, class 8)
func (g *game) selectionBucket(e assets.Entity) (bucket, limit int, ok bool) {
	layer, class := e.Layer, 0
	if g.odb != nil {
		obj, found := g.odb.At(e.Layer, e.Slot)
		if !found {
			return 0, 0, false
		}
		layer, class = obj.Layer, obj.Class
	}
	own := layer == g.player
	switch e.Kind {
	case 0:
		if own && g.odb.Role(e.Slot) != sim.SlotCriminal {
			return 0, 12, true
		}
		return 1, 12, true
	case 1:
		if own {
			return 3, 1, true
		}
		return 4, 1, true
	case 2:
		if class == 8 {
			return 5, 1, true
		}
		return 2, 1, true
	default:
		return 0, 0, false
	}
}

func (g *game) isCommandableUnit(e assets.Entity) bool {
	b, _, ok := g.selectionBucket(e)
	return ok && b == 0
}

func addToBucket(b []assets.Entity, e assets.Entity, limit int, toggle bool) []assets.Entity {
	for i := range b {
		if b[i].ID == e.ID {
			if toggle {
				return append(b[:i], b[i+1:]...)
			}
			return b
		}
	}
	if len(b) < limit {
		return append(b, e)
	}
	return b
}

func mergeSelection(selection []assets.Entity, e assets.Entity, toggle bool) []assets.Entity {
	if toggle {
		for i := range selection {
			if selection[i].ID == e.ID {
				return append(selection[:i], selection[i+1:]...)
			}
		}
	}
	selection = append(selection, e)
	out := make([]assets.Entity, 0, len(selection))
	units, special := 0, 0
	for _, candidate := range selection {
		if candidate.Kind == 0 {
			if units >= 12 {
				continue
			}
			units++
		} else {
			if special >= 1 {
				continue
			}
			special++
		}
		out = append(out, candidate)
	}
	return out
}

func shiftOrCtrl() (bool, bool) {
	shift := ebiten.IsKeyPressed(ebiten.KeyShiftLeft) || ebiten.IsKeyPressed(ebiten.KeyShiftRight)
	ctrl := ebiten.IsKeyPressed(ebiten.KeyControlLeft) || ebiten.IsKeyPressed(ebiten.KeyControlRight)
	return shift, ctrl
}

func (g *game) mapHits(x0, y0, x1, y1 int) []gfx.EntityHit {
	rect := ui.PickRectangle(x0, y0, x1, y1)
	return g.renderer.EntityHits(g.save, g.props, g.camX, g.camY, g.zoom,
		g.layout.MapWidth(), g.layout.Height(), rect)
}

func toroidalDelta(a, b, n int) int {
	if n <= 0 {
		return a - b
	}
	d := (a - b) % n
	if d > n/2 {
		d -= n
	} else if d < -n/2 {
		d += n
	}
	return d
}

// selectSameType selects the same type on a double click: gathers visible matching local
// non-Criminal units (Kind == 0, same .odb +0xA8 slot) within the original's
// radius-5 toroidal disc (dx² + dy² < 25) around e, capped at 12, preserving
// bucket 0 on Shift/Ctrl and toggling already-selected units on Ctrl.
func (g *game) selectSameType(e assets.Entity, preserve, ctrl bool) {
	var selection []assets.Entity
	if preserve && len(g.selection) > 0 {
		if b, _, ok := g.selectionBucket(g.selection[0]); ok && b == 0 {
			selection = append(selection, g.selection...)
		}
	}
	selection = addToBucket(selection, e, 12, ctrl)
	hits := g.mapHits(0, 0, g.layout.MapWidth()-1, g.layout.Height()-1)
	n := 0
	if g.save != nil {
		n = g.save.N
	}
	for _, hit := range hits {
		if hit.ID == e.ID {
			continue
		}
		if len(selection) >= 12 {
			break
		}
		candidate, ok := g.save.EntityByID(hit.ID)
		if !ok || !g.isCommandableUnit(candidate) || candidate.Slot != e.Slot {
			continue
		}
		dx := toroidalDelta(candidate.X, e.X, n)
		dy := toroidalDelta(candidate.Y, e.Y, n)
		if dx*dx+dy*dy >= 25 {
			continue
		}
		selection = addToBucket(selection, candidate, 12, ctrl)
	}
	g.setSelection(selection)
	if len(g.selection) != 0 {
		g.audio.effect(selectSound)
	}
}

func (g *game) handleMapLeftRelease(now time.Time) {
	click := ui.ClickDrag(g.dragX0, g.dragY0, g.dragX1, g.dragY1)
	hits := g.mapHits(g.dragX0, g.dragY0, g.dragX1, g.dragY1)
	shift, ctrl := shiftOrCtrl()
	preserve := shift || ctrl

	if click && g.lastClickValid && now.Sub(g.lastLeftUp) <= 500*time.Millisecond {
		for i := len(hits) - 1; i >= 0; i-- {
			e, ok := g.save.EntityByID(hits[i].ID)
			if !ok {
				continue
			}
			if e.ID == g.lastClickID && g.isCommandableUnit(e) {
				g.selectSameType(e, preserve, ctrl)
				g.lastClickID, g.lastClickValid = 0, false
				g.lastLeftUp = now
				return
			}
			break
		}
	}

	var buckets [6][]assets.Entity
	if preserve && len(g.selection) != 0 {
		if curBucket, _, ok := g.selectionBucket(g.selection[0]); ok {
			buckets[curBucket] = append([]assets.Entity(nil), g.selection...)
		}
	}
	var unitAdded [2]bool
	var clickedOwn uint16
	for i := len(hits) - 1; i >= 0; i-- {
		e, ok := g.save.EntityByID(hits[i].ID)
		if !ok {
			continue
		}
		b, limit, ok := g.selectionBucket(e)
		if !ok {
			continue
		}
		if click && b < 2 {
			// The original lines 375/381: a click picks at most one unit
			// in each of the two unit containers (own / other).
			if unitAdded[b] {
				continue
			}
			unitAdded[b] = true
			if b == 0 {
				clickedOwn = e.ID
			}
		}
		buckets[b] = addToBucket(buckets[b], e, limit, ctrl)
	}
	var selection []assets.Entity
	winner := -1
	for b := range buckets {
		if len(buckets[b]) != 0 {
			selection = buckets[b]
			winner = b
			break
		}
	}

	g.setSelection(selection)
	if len(g.selection) != 0 {
		g.audio.effect(selectSound)
	}
	if click && winner == 0 && clickedOwn != 0 {
		g.lastClickID, g.lastClickValid = clickedOwn, true
	} else {
		g.lastClickID, g.lastClickValid = 0, false
	}
	g.lastLeftUp = now
}

type rightTarget struct {
	entity assets.Entity
	own    bool
	rank   int
}

func (g *game) rightClickTarget(hits []gfx.EntityHit) (rightTarget, bool) {
	best := rightTarget{rank: 100}
	for _, hit := range hits {
		e, ok := g.save.EntityByID(hit.ID)
		if !ok {
			continue
		}
		obj, ok := g.odb.At(e.Layer, e.Slot)
		if !ok {
			continue
		}
		own := obj.Layer == g.player
		rank := -1
		switch {
		case e.Kind == 0 && !own:
			rank = 0
		case e.Kind == 0 && own:
			rank = 1
		case e.Kind == 2 && !own && obj.Class != 8:
			rank = 2
		case e.Kind == 1 && !own:
			rank = 3
		case e.Kind == 1 && own:
			rank = 4
		case e.Kind == 2 && !own && obj.Class == 8:
			rank = 5
		}
		if rank >= 0 && rank < best.rank {
			best = rightTarget{entity: e, own: own, rank: rank}
		}
	}
	return best, best.rank != 100
}

func (g *game) handleMapRightRelease() {
	if !ui.CommandDrag(g.rightX0, g.rightY0, g.dragX1, g.dragY1) {
		return
	}
	hasUnits := false
	for _, e := range g.selection {
		if g.isCommandableUnit(e) {
			hasUnits = true
			break
		}
	}
	if !hasUnits {
		return
	}
	hits := g.mapHits(g.dragX1, g.dragY1, g.dragX1, g.dragY1)
	if target, ok := g.rightClickTarget(hits); ok {
		g.audio.effect(targetOrderSound) // The original plays it as it posts 0x15
		// The original (sim.OrderTarget): gather, attack, build, deliver,
		// hunt or approach.
		if g.sim != nil {
			n := g.issue(sim.Command{Op: sim.CmdTarget, IDs: g.selectionIDs(), Args: []int32{int32(target.entity.ID)}})
			g.notice = fmt.Sprintf("command 0x15 -> entity %d (own=%t): %d unit(s) ordered", target.entity.ID, target.own, n)
			log.Printf("ui: command 0x15 entity=%d own=%t units=%d", target.entity.ID, target.own, n)
			return
		}
		// Without a simulation (mission .dvm fallback) the order is a move
		// toward the target's cell.
		if n := g.orderMove(target.entity.X, target.entity.Y); n > 0 {
			g.notice = fmt.Sprintf("command 0x15 -> entity %d (own=%t): %d unit(s) approaching", target.entity.ID, target.own, n)
			log.Printf("ui: command 0x15 entity=%d own=%t units=%d (approach)", target.entity.ID, target.own, n)
		} else {
			g.notice = fmt.Sprintf("command 0x15 -> entity %d (own=%t): no path", target.entity.ID, target.own)
			log.Printf("ui: command 0x15 entity=%d own=%t no path", target.entity.ID, target.own)
		}
		return
	}
	x, y, ok := ui.ScreenCell(g.save, g.dragX1, g.dragY1, g.camX, g.camY, g.zoom,
		g.layout.MapWidth(), g.layout.Height())
	if ok {
		g.audio.effect(moveOrderSound) // The original plays it as it posts 0x14
		if n := g.orderMove(x, y); n > 0 {
			g.notice = fmt.Sprintf("command 0x14 -> tile (%d,%d): %d unit(s) moving", x, y, n)
			log.Printf("ui: command 0x14 tile=(%d,%d) units=%d", x, y, n)
		} else {
			g.notice = fmt.Sprintf("command 0x14 -> tile (%d,%d): no path", x, y)
			log.Printf("ui: command 0x14 tile=(%d,%d) no path", x, y)
		}
	}
}

func (g *game) routeCommand(command ui.Command) {
	kind := uint8(0)
	if len(g.selection) != 0 {
		kind = g.selection[0].Kind
	}
	route := ui.RouteCommand(command, kind)
	if command == ui.CommandInformation && len(g.selection) > 1 {
		route.Panel, route.EventType = ui.PanelGroupInfo, 0x10
	}
	log.Printf("ui: menu command=%d panel=%d event=%#x", command, route.Panel, route.EventType)
	if route.RulesPending {
		g.notice = fmt.Sprintf("panel %d / event %#x routed; game rules are M5", route.Panel, route.EventType)
		return
	}
	if _, ok := panelCommand(route.Panel); ok {
		// A command click opens a new panel instance; the selection
		// globals persist.
		g.research, g.history = nil, nil
		g.panelPosted = nil // the new instance draws its first event
		g.sellView.NewPanel()
		g.buyView.NewPanel()
		switch g.rebuildPanel(route.Panel) {
		case panelNoCity:
			g.notice = "city panel: no founded city with a finished Town hall"
			return
		case panelUnchanged:
			return
		case panelInfo:
			route.Panel = g.infoPanel()
		}
	}
	g.panel = route.Panel
	if g.panel == ui.PanelBuild {
		g.refreshBuildItems()
	}
	g.buildInfo()
	g.listRow = 0
	g.notice = ""
}

// buildPagerAt is the list pager button under (x, y): -1 for PFEILRECHTS
// (an up arrow at x+101, row--), +1 for PFEILLINKS (a down arrow at x+20,
// row++), 0 for none. The original creates each button only when it can
// step, so a missing one is not hit.
func (g *game) buildPagerAt(x, y int) int {
	grid, count, ok := g.listGrid()
	if !ok {
		return 0
	}
	h := g.layout.PanelHeight()
	up := image.Rect(ui.DetailX+101, h-15, ui.DetailX+165, h-2)
	if grid.Up(g.listRow) && image.Pt(x, y).In(up) {
		return -1
	}
	down := image.Rect(ui.DetailX+20, h-14, ui.DetailX+84, h-1)
	if grid.Down(g.listRow, count) && image.Pt(x, y).In(down) {
		return 1
	}
	return 0
}

func (g *game) activateBuildItem(index int) {
	if index < 0 || index >= len(g.buildItems) {
		return
	}
	item := g.buildItems[index]
	if !ui.BuildEntryEnabled(item.Status) {
		g.notice = fmt.Sprintf("%s is research/unique locked", item.Object.Name)
		return
	}
	// The original starts the original placement (placement.go).
	g.startPlacement(item.Object.Slot)
	g.notice = fmt.Sprintf("%s: place with the left button, cancel with the right", item.Object.Name)
	log.Printf("ui: build slot=%d placement mode", item.Object.Slot)
}

func (g *game) activateRoot(root int) {
	switch root {
	case 1:
		g.routeCommand(ui.CommandBuildings)
	case 2:
		for _, entry := range g.menu {
			if entry.Command == ui.CommandTraining {
				g.routeCommand(ui.CommandTraining)
				return
			}
		}
		g.notice = "Select a training building first"
	case 3:
		g.openPause = true
	}
}

func (g *game) jumpToCell(cx, cy int) {
	g.camX = float64(cy-cx) * gfx.TileStepX
	g.camY = float64(cx+cy) * gfx.TileStepY
}

// updateMinimapGrab ports the grabbed minimap's mouse move and hover leave
// (0x200 / 0x401): past 500 ms or 3 px the camera pans relative to the grab
// point; leaving the minimap restores the camera saved at the press.
func (g *game) updateMinimapGrab(x, y int, now time.Time) {
	if !g.minimapGrab.Active || g.save == nil {
		return
	}
	if _, _, in := ui.MinimapCellAt(g.save, x, y); !in {
		if r, c, ok := g.minimapGrab.Leave(); ok {
			g.jumpToCell(r, c)
		}
		return
	}
	if r, c, ok := g.minimapGrab.Drag(x, y, g.save.N, ui.MinimapSize, now); ok {
		g.jumpToCell(r, c)
	}
}

// releaseMinimapGrab is 0x202: a click-sized press centres on the pressed cell.
func (g *game) releaseMinimapGrab(x, y int, now time.Time) {
	if !g.minimapGrab.Release(x, y, now) {
		return
	}
	if cx, cy, ok := ui.MinimapCellAt(g.save, x, y); ok {
		g.jumpToCell(cx, cy)
	}
}

func (g *game) refreshMinimap() {
	if g.minimapBase == nil || g.save == nil {
		return
	}
	img := ui.RenderMinimap(g.minimapBase, g.save, g.odb, g.minimapOpts)
	if g.minimap == nil {
		g.minimap = ebiten.NewImageFromImage(img)
		return
	}
	g.minimap.WritePixels(img.Pix)
}

func (g *game) updateMouse(now time.Time) {
	x, y := g.layout.PanelInputX(g.mouseX), g.mouseY
	onMap := g.mouseIn && g.mouseX < g.layout.MapWidth()
	onPanel := g.mouseIn && !onMap
	g.hoverCommand, g.hoverBuild = -1, -1
	if onPanel {
		g.hoverCommand = ui.CommandAt(g.menu, ui.CommandStripX, ui.CommandStripY, x, y)
		if g.panel == ui.PanelBuild {
			g.hoverBuild = g.layout.BuildAt(g.buildItems, g.listRow, x, y)
		}
	}
	g.listHover = -1
	g.cityHover = -1
	if onPanel {
		if h := g.cityHitAt(x, y); h.Kind == ui.CityHitRow {
			g.cityHover = h.Row
		}
	}
	g.pickList(x, y)
	l, list, hasList := g.listPanel()
	if onPanel && hasList {
		g.listHover = l.RowAt(list.Rows, list.Offset, x, y)
	}
	if g.leftDown {
		g.dragX1, g.dragY1 = g.mouseX, g.mouseY
	}
	g.updatePlacement()

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		g.pressedCommand, g.pressedBuild, g.pressedPager, g.pressedRoot, g.pressedMMToggle = -1, -1, -1, -1, -1
		g.pressedList, g.pressedScroll = -1, 0
		g.pressedTrainItem, g.pressedTrainOrder, g.pressedResident = -1, -1, -1
		g.pressedUnitBtn, g.pressedBuildingBtn = nil, nil
		g.pressedGroup = 0
		g.pressedCity, g.pressedBubble, g.pressedCityScroll = 0, nil, 0
		if onMap {
			g.leftDown = true
			g.dragX0, g.dragY0 = g.mouseX, g.mouseY
			g.dragX1, g.dragY1 = g.mouseX, g.mouseY
		} else if onPanel {
			if _, _, ok := ui.MinimapCellAt(g.save, x, y); ok {
				// grab only; a click-sized press jumps on release.
				if g.pressedMMRight { // a press while the right button is armed only disarms it
					g.pressedMMRight = false
				} else {
					r, c := gfx.WorldToCell(g.camX, g.camY)
					g.minimapGrab.Start(x, y, r, c, now)
				}
			} else if image.Pt(x, y).In(ui.ZoomKnobRect(g.zoom)) {
				g.zoomSlider.Start(g.zoom, x)
			} else if t := ui.MinimapToggleAt(x, y); t >= 0 {
				g.pressedMMToggle = t
			} else {
				switch {
				case g.hoverCommand >= 0:
					g.pressedCommand = g.hoverCommand
				case g.pagedPanel() && g.buildPagerAt(x, y) != 0:
					g.pressedPager = g.buildPagerAt(x, y)
				case g.hoverBuild >= 0:
					g.pressedBuild = g.hoverBuild
				case g.trainItemAt(x, y) >= 0:
					g.pressedTrainItem = g.trainItemAt(x, y)
				case g.trainOrderAt(x, y) >= 0:
					g.pressedTrainOrder = g.trainOrderAt(x, y)
				case g.residentAt(x, y) >= 0:
					g.pressedResident = g.residentAt(x, y)
				case g.groupIconAt(x, y) >= 0:
					g.pressedGroup = g.groupIconAt(x, y) + 1
				case g.cityHitAt(x, y).Kind == ui.CityHitBubble:
					arg := g.cityHitAt(x, y).Arg
					g.pressedBubble = &arg
				case g.cityHitAt(x, y).Kind == ui.CityHitRow:
					g.pressedCity = g.cityHitAt(x, y).Row + 1
				case g.cityScrollAt(x, y) != 0:
					g.pressedCityScroll = g.cityScrollAt(x, y)
				case g.unitButtonAt(x, y) != nil:
					g.pressedUnitBtn = g.unitButtonAt(x, y)
				case g.buildingButtonAt(x, y) != nil:
					g.pressedBuildingBtn = g.buildingButtonAt(x, y)
				case g.researchButtonAt(x, y) != 0:
					g.pressedResearch = g.researchButtonAt(x, y)
				case g.diplomacyAt(x, y) != nil:
					g.pressedDiplomacy = g.diplomacyAt(x, y)
				case g.tradeRouteAt(x, y) != nil:
					g.pressedRoute = g.tradeRouteAt(x, y)
				case g.pressCityStats(x, y):
				case g.depotAt(x, y) != nil:
					g.pressDepot(*g.depotAt(x, y))
				case g.marketAt(x, y) != nil:
					g.pressMarket(*g.marketAt(x, y))
				case g.listHover >= 0:
					g.pressedList, g.pressedListIndex = g.listHover, g.listIndex
				case hasList && g.uiRenderer.ScrollAt(l, len(list.Rows), list.Offset, x, y) != 0:
					g.pressedScroll = g.uiRenderer.ScrollAt(l, len(list.Rows), list.Offset, x, y)
				case image.Pt(x, y).In(ui.OptionsButtonRect):
					g.pressedRoot = 3
				}
				if g.pressedCommand >= 0 || g.pressedRoot >= 0 || g.pressedBuild >= 0 ||
					g.pressedUnitBtn != nil || g.pressedBuildingBtn != nil || g.pressedList >= 0 {
					g.audio.effect(buttonSound)
				}
			}
		}
	}
	g.updateMinimapGrab(x, y, now)
	if z, ok := g.zoomSlider.DragTo(x); ok {
		g.zoom = z
	}
	g.dragMarket()
	g.dragCityStats()
	g.dragDepot()
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
		g.releaseMinimapGrab(x, y, now)
		g.zoomSlider.End()
		g.releaseMarket()
		g.statsSlider.End()
		g.releaseDepot()
		if g.leftDown {
			g.dragX1, g.dragY1 = g.mouseX, g.mouseY
			if onMap {
				switch {
				case g.patrolMode:
					_, ctrl := shiftOrCtrl()
					g.releasePatrolWaypoint(g.dragX1, g.dragY1, ctrl) // +0x30 set
				case g.place != nil:
					g.releasePlacement() // +0x70 set
				default:
					g.handleMapLeftRelease(now)
				}
			}
		}
		g.leftDown = false
		if g.pressedMMToggle >= 0 && g.pressedMMToggle == ui.MinimapToggleAt(x, y) {
			g.minimapOpts.Toggle(g.pressedMMToggle)
			g.minimapDirty = true
		}
		g.pressedMMToggle = -1
		if g.pressedCommand >= 0 && g.pressedCommand == g.hoverCommand {
			if command, ok := ui.Activate(g.menu, g.pressedCommand); ok {
				g.routeCommand(command)
			}
		}
		if g.pressedBuild >= 0 && g.pressedBuild == g.hoverBuild {
			g.activateBuildItem(g.pressedBuild)
		}
		if g.pressedPager != 0 && g.pressedPager == g.buildPagerAt(x, y) {
			g.stepList(g.pressedPager)
		}
		if g.pressedRoot >= 0 {
			g.activateRoot(g.pressedRoot)
		}
		if g.pressedList >= 0 && g.pressedList == g.listHover && g.pressedListIndex == g.listIndex {
			g.selectListRow(g.pressedList)
		}
		if g.pressedResearch != 0 && g.pressedResearch == g.researchButtonAt(x, y) {
			g.pressResearchButton(g.pressedResearch)
		}
		g.pressedResearch = 0
		if w := g.pressedDiplomacy; w != nil {
			if at := g.diplomacyAt(x, y); at != nil && at.Kind == w.Kind && at.ID == w.ID {
				g.pressDiplomacy(*at)
			}
			g.pressedDiplomacy = nil
		}
		if w := g.pressedRoute; w != nil {
			if at := g.tradeRouteAt(x, y); at != nil && at.Kind == w.Kind && at.ID == w.ID {
				g.pressTradeRoute(*at)
			}
			g.pressedRoute = nil
		}
		if g.pressedTrainItem >= 0 && g.pressedTrainItem == g.trainItemAt(x, y) {
			g.orderTraining(g.pressedTrainItem)
		}
		if g.pressedTrainOrder >= 0 && g.pressedTrainOrder == g.trainOrderAt(x, y) {
			g.cancelTraining(g.pressedTrainOrder)
		}
		if g.pressedResident >= 0 && g.pressedResident == g.residentAt(x, y) {
			if _, ok := g.cityIcons(); ok {
				g.clickCityResident(g.pressedResident, false)
			} else {
				g.sendOutResident(g.pressedResident)
			}
		}
		if g.pressedGroup != 0 && g.pressedGroup-1 == g.groupIconAt(x, y) {
			g.groupKeepOnly(g.groupInfo.Members[g.pressedGroup-1].ID)
		}
		g.pressedGroup = 0
		g.releaseCityList(x, y)
		if b := g.pressedUnitBtn; b != nil {
			if at := g.unitButtonAt(x, y); at != nil && at.Kind == b.Kind {
				g.pressUnitButton(*at)
			}
			g.pressedUnitBtn = nil
		}
		if b := g.pressedBuildingBtn; b != nil {
			if at := g.buildingButtonAt(x, y); at != nil && at.Kind == b.Kind {
				g.pressBuildingButton(*at)
			}
			g.pressedBuildingBtn = nil
		}
		g.pressedTrainItem, g.pressedTrainOrder, g.pressedResident = -1, -1, -1
		g.pressedUnitBtn, g.pressedBuildingBtn = nil, nil
		if g.pressedScroll != 0 && hasList &&
			g.pressedScroll == g.uiRenderer.ScrollAt(l, len(list.Rows), list.Offset, x, y) {
			// scroll by one row.
			list.Offset = l.ClampOffset(len(list.Rows), list.Offset+g.pressedScroll)
		}
		g.pressedCommand, g.pressedBuild, g.pressedPager, g.pressedRoot = -1, -1, -1, -1
		g.pressedList, g.pressedScroll = -1, 0
	}

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) && g.mouseIn {
		if onMap {
			g.rightDown = true
			g.leftDown = false // The original cancels an active left drag.
			g.rightX0, g.rightY0 = g.mouseX, g.mouseY
			g.dragX1, g.dragY1 = g.mouseX, g.mouseY
		} else if _, _, ok := ui.MinimapCellAt(g.save, x, y); ok {
			if g.minimapGrab.Active {
				g.minimapGrab.Cancel() // 0x204 cancels a drag, camera stays
			} else {
				g.pressedMMRight = true
			}
		} else if _, ok := g.cityIcons(); ok {
			g.pressedResRight = g.residentAt(x, y)
		} else {
			g.pressedResRight = -1
		}
		g.pressedGroupRight = 0
		if !onMap {
			g.pressedGroupRight = g.groupIconAt(x, y) + 1
		}
	}
	if g.rightDown {
		g.dragX1, g.dragY1 = g.mouseX, g.mouseY
	}
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonRight) {
		fromMap := g.rightDown
		if onPanel && !fromMap {
			// The original 0x205: the row's +0x84 callback.
			if h := g.cityHitAt(x, y); h.Kind == ui.CityHitRow {
				g.jumpToCity(h.Row)
			}
		}
		if g.rightDown {
			g.dragX1, g.dragY1 = g.mouseX, g.mouseY
			if g.patrolMode {
				g.patrolMode, g.patrolAdded = false, 0 //  clears +0x30/+0x34 and falls through
			}
			if g.place != nil {
				g.cancelPlacement() // +0x70 set
			} else if onMap {
				g.handleMapRightRelease()
			}
			g.rightDown = false
		}
		if g.pressedMMRight {
			if cx, cy, ok := ui.MinimapCellAt(g.save, x, y); ok {
				for _, e := range g.selection {
					if g.isCommandableUnit(e) {
						g.orderMove(cx, cy)
						g.audio.effect(moveOrderSound) // The original
						break
					}
				}
			}
			g.pressedMMRight = false
		}
		if _, ok := g.cityIcons(); ok && g.pressedResRight >= 0 && g.pressedResRight == g.residentAt(x, y) {
			g.clickCityResident(g.pressedResRight, true)
		}
		g.pressedResRight = -1
		if g.pressedGroupRight != 0 && g.pressedGroupRight-1 == g.groupIconAt(x, y) {
			g.groupDrop(g.groupInfo.Members[g.pressedGroupRight-1].ID)
		}
		g.pressedGroupRight = 0
	}
}

func scrollInput(current, desired int) int {
	if desired == 0 {
		return 0
	}
	if current*desired > 0 && absInt(current) > absInt(desired) {
		return current
	}
	return desired
}

// edgeScrollDirections applies the two-pixel map border. The right interface
// and an active drag are not scroll regions.
func edgeScrollDirections(mouseIn bool, x, y int, dragging bool) (int, int) {
	return edgeScrollInLayout(mouseIn, x, y, dragging, ui.Layout{})
}

func edgeScrollInLayout(mouseIn bool, x, y int, dragging bool, l ui.Layout) (int, int) {
	if !mouseIn || dragging || x < 0 || x >= l.MapWidth() || y < 0 || y >= l.Height() {
		return 0, 0
	}
	dx, dy := 0, 0
	if x < 2 {
		dx = -4
	} else if x >= l.MapWidth()-2 {
		dx = 4
	}
	if y < 2 {
		dy = -4
	} else if y >= l.Height()-2 {
		dy = 4
	}
	return dx, dy
}

func (g *game) updateCamera(dt float64) {
	// Debug autopan retains its explicit screen-pixel speed; normal input uses
	// the original 25 ms velocity/acceleration path below.
	if g.autopan || g.autodiag {
		mx, my := 0.0, 0.0
		if g.autopan {
			mx++
		}
		if g.autodiag {
			mx++
			my++
		}
		g.camX += mx * g.speed * dt / g.zoom
		g.camY += my * g.speed * dt / g.zoom
		return
	}

	edgeX, edgeY := g.edgeScroll()
	dx, dy := 0, 0
	if ebiten.IsKeyPressed(ebiten.KeyLeft) || ebiten.IsKeyPressed(ebiten.KeyA) {
		dx = -4
	} else if ebiten.IsKeyPressed(ebiten.KeyRight) || ebiten.IsKeyPressed(ebiten.KeyD) {
		dx = 4
	} else {
		dx = edgeX
	}
	if ebiten.IsKeyPressed(ebiten.KeyUp) || ebiten.IsKeyPressed(ebiten.KeyW) {
		dy = -4
	} else if ebiten.IsKeyPressed(ebiten.KeyDown) || ebiten.IsKeyPressed(ebiten.KeyS) {
		dy = 4
	} else {
		dy = edgeY
	}
	g.scrollVX = scrollInput(g.scrollVX, dx)
	g.scrollVY = scrollInput(g.scrollVY, dy)

	// Deviation: velocity and acceleration still change on the original 25 ms
	// clock, but each tick's travel is spread over the frames inside it
	// instead of landing whole on one frame. At 60 Hz the original cadence
	// gives 0/1/1 ticks per frame (a stall every third frame), which shows as
	// jitter, most visibly on the fast horizontal axis. Total distance per
	// tick is unchanged.
	const tick = 0.025
	var accX, accY float64
	for rem := dt; rem > 0; {
		step := math.Min(rem, tick-g.scrollTimer)
		f := step / tick
		accX += float64(g.scrollVX) * f
		accY += float64(g.scrollVY) * f
		g.scrollTimer += step
		rem -= step
		if g.scrollTimer >= tick-1e-9 {
			g.scrollTimer = 0
			g.scrollVX = accelerate(g.scrollVX)
			g.scrollVY = accelerate(g.scrollVY)
		}
	}
	if g.leftDown || g.rightDown || (accX == 0 && accY == 0) {
		return
	}
	dwx, dwy := scrollWorldDelta(accX, accY, int(math.Round(g.zoom*64)))
	g.camX += dwx
	g.camY += dwy
}

// scrollWorldDelta converts accumulated scroll units into world pixels. It is
// the linear form (fixed-point 64ths of a tile at scale S): x moves
// 2*TileStepX per 64 units and y 2*TileStepY, divided by S/64.
func scrollWorldDelta(accX, accY float64, scale int) (dx, dy float64) {
	if scale <= 0 {
		scale = 64
	}
	k := 64 / float64(scale)
	return accX * k * 2 * gfx.TileStepX / 64, accY * k * 2 * gfx.TileStepY / 64
}

// integrateScrollCamera folds the original's whole-tile step and the retained
// 1/64 remainder into one continuous world-pixel camera delta. The original
// render that remainder every frame as a sub-tile offset, not just as carry
// for the next whole tile. Without it a diagonal pan quantises x and y
// independently and visibly alternates between the two axes.
func integrateScrollCamera(accX, accY, fracX, fracY, scale int) (dx, dy float64, nextFx, nextFy int) {
	dtx, dty, fx, fy := integrateScroll(accX, accY, fracX, fracY, scale)
	nextFx, nextFy = fx&63, fy&63
	// The whole-tile part moves 2*TileStep per 64 fixed-point units in each
	// screen axis; the retained remainder covers the rest of that same step.
	const fixedOne = 64 // fixed-point units per camera-tile step
	dx = float64((dty-dtx)*gfx.TileStepX) +
		float64(nextFx-fracX)*float64(2*gfx.TileStepX)/fixedOne
	dy = float64((dty+dtx)*gfx.TileStepY) +
		float64(nextFy-fracY)*float64(2*gfx.TileStepY)/fixedOne
	return dx, dy, nextFx, nextFy
}

// integrateScroll is the original's 64ths-of-a-tile conversion. Returned
// fractions are the unmasked fixed-point values; callers retain fx&63/fy&63.
func integrateScroll(accX, accY, fracX, fracY, scale int) (dtx, dty, fx, fy int) {
	if scale <= 0 {
		scale = 64
	}
	fx = int(float64(accX)*64/float64(scale) + float64(fracX))
	fy = int(float64(accY)*64/float64(scale) + float64(fracY))
	return fy>>6 - fx>>6, fy>>6 + fx>>6, fx, fy
}

func accelerate(v int) int {
	if v > 0 && v < 32 {
		v += 4
		if v > 32 {
			v = 32
		}
	} else if v < 0 && v > -32 {
		v -= 4
		if v < -32 {
			v = -32
		}
	}
	return v
}

// centreOnSelection is Home's keyup: the camera cell becomes the first
// selected entity's cell (entity +0x78/+0x7C); an empty selection does
// nothing.
func (g *game) centreOnSelection() {
	if len(g.selection) == 0 {
		return
	}
	e := g.selection[0]
	g.camX, g.camY = gfx.TileCenter(e.X, e.Y)
}

func (g *game) updateInput(now time.Time, dt float64) {
	g.transform = g.layout.Transform(screenSize())
	g.mouseX, g.mouseY, g.mouseIn = g.transform.LogicalPoint(ebiten.CursorPosition())
	if g.endText != "" {
		if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter) {
			g.endOK()
		} else if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) && g.mouseIn && g.uiRenderer != nil {
			if image.Pt(g.mouseX, g.mouseY).In(g.uiRenderer.EndBoxRect(g.endText, g.layout)) {
				g.endOK()
			}
		}
		return
	}
	if g.rename != nil {
		g.updateRenameInput()
		return
	}
	if g.net != nil && g.net.chatOpen {
		// The original with: characters go to the chat line and every
		// key-up binding is off; the mouse still works.
		g.netChatInput()
		g.updateMouse(now)
		return
	}
	g.runesBuf = ebiten.AppendInputChars(g.runesBuf[:0])
	if g.net == nil {
		g.typeCheats(g.runesBuf) // single player only
	}
	if g.endText != "" {
		return
	}
	g.updateMouse(now)
	g.handleGroupKeys()

	// Esc (keyup 0x1B): the pause menu, or the resume of a Pause-key
	// freeze. The original has no placement or patrol branch: a placement
	// ends by its right release only.
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		if g.keyPaused {
			g.resumeFromEsc() // The original
		} else {
			g.openPause = true
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		g.jumpToMessage()
	}
	// F5/F6/F7: game speed 100/50/25 % (keydown 0x74..0x76 ->; single
	// player only).
	for _, sp := range []struct {
		key     ebiten.Key
		percent int
	}{{ebiten.KeyF5, sim.Speed100}, {ebiten.KeyF6, sim.Speed50}, {ebiten.KeyF7, sim.Speed25}} {
		// A network game keeps the normal speed (no player
		// fast-forwards the others).
		if inpututil.IsKeyJustPressed(sp.key) && g.sim != nil && g.net == nil {
			g.issue(sim.Command{Op: sim.CmdSpeed, Args: []int32{int32(sp.percent)}})
		}
	}
	if g.net != nil {
		g.netKeys() // F1-F4 chat, Pause through the server
	} else {
		// F12 (keydown 0x7B): quick save, skipped in a network game. Pause
		// (keyup 0x13) freezes the game.
		if inpututil.IsKeyJustPressed(ebiten.KeyF12) {
			g.requestQuickSave(now)
		}
		if keyPauseReleased() {
			g.togglePause(now)
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyHome) {
		g.centreOnSelection()
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyPageUp) {
		g.zoom = 0.25
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyPageDown) {
		g.zoom = 1
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEqual) || inpututil.IsKeyJustPressed(ebiten.KeyKPAdd) {
		g.zoom = originalZoom(g.zoom + 1.0/64)
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyMinus) || inpututil.IsKeyJustPressed(ebiten.KeyKPSubtract) {
		g.zoom = originalZoom(g.zoom - 1.0/64)
	}
	if _, dy := ebiten.Wheel(); dy != 0 {
		// The original (the side panel's mouse slot, reached through every
		// child's root-base forward): a wheel message inside = (W-188,
		// 335)..(W, H) presses the up button for a positive delta, else the
		// down button; one row per message, whatever its size.
		if g.mouseIn && g.pagedPanel() && g.layout.PanelInputX(g.mouseX) >= ui.DetailX && g.mouseY >= ui.DetailY {
			if dy > 0 {
				g.stepList(-1)
			} else {
				g.stepList(1)
			}
		} else if g.mouseIn && g.mouseX < g.layout.MapWidth() {
			g.zoom = wheelZoom(g.zoom, dy)
		}
	}
	g.updateDragPan()
	g.updateCamera(dt)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// pagedPanel reports the the original list panels: build, residents and
// training.
func (g *game) pagedPanel() bool {
	return g.panel == ui.PanelBuild || (g.panel == ui.PanelResidents && g.residents != nil) ||
		(g.panel == ui.PanelTraining && g.training != nil) ||
		(g.panel == ui.PanelBuildingOverview && g.overview != nil)
}

// residentAt is the panel-9 item under the mouse (city or building view),
// or -1.
func (g *game) residentAt(x, y int) int {
	if g.panel == ui.PanelBuildingOverview && g.overview != nil {
		return g.layout.OverviewItemAt(*g.overview, g.listRow, x, y)
	}
	if g.panel != ui.PanelResidents || g.residents == nil {
		return -1
	}
	return g.layout.ResidentsItemAt(*g.residents, g.listRow, x, y)
}

// trainItemAt is the enabled training item under the mouse, or -1.
func (g *game) trainItemAt(x, y int) int {
	return g.layout.TrainingItemAt(g.trainingItems(), g.listRow, x, y)
}

// trainOrderAt is the queued training order under the mouse, or -1.
func (g *game) trainOrderAt(x, y int) int {
	if g.panel != ui.PanelTraining || g.training == nil {
		return -1
	}
	if b, ok := g.training.TrainingQueueAt(x, y); ok {
		return b.Index
	}
	return -1
}

// listGrid is the open list panel's the original grid and its visible item
// count.
//
// [deviation] The row is clamped only after a pager step (with the visible
// count of the last layout, as the original's click path does); the
// original also clamps on every the original refresh, with the raw entry
// count of the event, which the port's panels do not carry.
func (g *game) listGrid() (ui.ListGrid, int, bool) {
	switch {
	case g.panel == ui.PanelBuild:
		return g.layout.BuildGrid(), len(g.buildItems), true
	case g.panel == ui.PanelResidents && g.residents != nil:
		return g.layout.ResidentsGrid(*g.residents), len(g.residents.Visible()), true
	case g.panel == ui.PanelTraining && g.training != nil:
		return g.layout.TrainingGrid(), len(g.trainingItems()), true
	case g.panel == ui.PanelBuildingOverview && g.overview != nil:
		return g.layout.OverviewGrid(), len(g.overview.Visible()), true
	}
	return ui.ListGrid{}, 0, false
}

// stepList presses a pager button (dir -1 up, +1 down) when the
// original created it.
func (g *game) stepList(dir int) {
	if grid, count, ok := g.listGrid(); ok {
		g.listRow = grid.Step(g.listRow, dir, count)
	}
}

func (g *game) debugNotice() string {
	if !g.debug {
		return ""
	}
	return g.notice
}
