package main

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// clickRoute presses and releases the panel-13 button w.
func (g *game) clickRoute(t *testing.T, kind ui.TradeRouteWidgetKind, id int) {
	t.Helper()
	for _, w := range g.tradeRoute.Widgets() {
		if w.Kind != kind || w.ID != id {
			continue
		}
		g.mouseX, g.mouseY = w.Rect.Min.X+3, w.Rect.Min.Y+3
		at := g.tradeRouteAt(g.mouseX, g.mouseY)
		if at == nil || at.Kind != kind || at.ID != id {
			t.Fatalf("widget %+v not clickable (%+v)", w, at)
		}
		g.pressTradeRoute(*at)
		return
	}
	t.Fatalf("no widget %d/%d in %+v", kind, id, g.tradeRoute.Widgets())
}

// clickRouteCity clicks the row of city id in list 0 (home) or 1 (target).
func (g *game) clickRouteCity(t *testing.T, list int, id int32) {
	t.Helper()
	boxes := [2]ui.ListBox{ui.RouteHomeList, ui.RouteTargetList}
	l := g.panelLists()[list]
	for k, row := range l.state.Rows {
		if row.ID == id {
			rc := boxes[list].RowRect(k - l.state.Offset)
			g.pickList(rc.Min.X+2, rc.Min.Y+2)
			if g.listIndex != list {
				t.Fatalf("row of list %d picks list %d", list, g.listIndex)
			}
			g.selectListRow(k)
			return
		}
	}
	t.Fatalf("city %d not in list %d: %+v", id, list, l.state.Rows)
}

// TestTradeRoutePanel029: the human player 2's Trader 1 of 029 has no
// task. With player 0 put at peace, panel 13 lists city 2 as home and
// tabs for players 0 and 2; choosing home and target posts 0x46 with one
// city each (a paused 0x20 that takes them), start posts both (a running
// 0x20), and stop posts 0x47 (paused again); every 0x2F rebuild reads the
// route back.
func TestTradeRoutePanel029(t *testing.T) {
	g, sg := marketGame(t, "SAVEGAME.029", 2)
	for i := range sg.Relations.Pairs {
		if p := &sg.Relations.Pairs[i]; p.A == 0 && p.B == 2 || p.A == 2 && p.B == 0 {
			p.State = 3
		}
	}
	trader, ok := sg.EntityByID(1)
	if !ok || trader.Slot != 0x1C || trader.Owner != 2 {
		t.Fatalf("entity 1 is not player 2's Trader: %+v", trader)
	}
	g.selection = []assets.Entity{trader}
	g.routeCommand(ui.CommandTrade)
	if g.panel != ui.PanelTrade {
		t.Fatalf("panel %d", g.panel)
	}
	v := &g.tradeRoute
	cities := g.sim.MarketCities(2)
	if len(cities[0]) == 0 || len(cities[2]) != 1 || cities[2][0] != 2 {
		t.Fatalf("market cities %v", cities)
	}
	if v.Home != ui.NoCity || v.Target != ui.NoCity || v.Faction != 2 || v.StartEnabled || v.StopEnabled {
		t.Fatalf("fresh panel %+v", v)
	}
	if len(v.HomeList.Rows) != 1 || v.HomeList.Rows[0].ID != 2 || v.HomeList.Rows[0].Text == "" {
		t.Fatalf("home list %+v", v.HomeList.Rows)
	}
	tabs := 0
	for _, w := range v.Widgets() {
		if w.Kind == ui.RouteTab {
			tabs++
			if w.ID == 1 || w.Checked != (w.ID == 2) {
				t.Fatalf("tab %+v", w)
			}
		}
	}
	if tabs != 2 {
		t.Fatalf("%d tabs", tabs)
	}

	g.clickRouteCity(t, 0, 2)
	if r := g.sim.TraderRoute(1); r.Running || r.Home != 2 || r.Target != sim.NoRouteCity {
		t.Fatalf("after home: %+v", r)
	}
	g.clickRoute(t, ui.RouteTab, 0)
	if v.Faction != 0 || len(v.TargetList.Rows) != len(cities[0]) {
		t.Fatalf("tab 0: faction %d, rows %+v", v.Faction, v.TargetList.Rows)
	}
	target := cities[0][0]
	g.clickRouteCity(t, 1, target)
	if !v.StartEnabled || v.StopEnabled {
		t.Fatalf("valid route: start %v stop %v", v.StartEnabled, v.StopEnabled)
	}
	g.refreshPanel(2)
	if v.Faction != 0 || v.Home != 2 || v.Target != int(target) || !v.StartEnabled || v.Event.Running {
		t.Fatalf("rebuilt paused route %+v", v)
	}
	if v.TargetList.Selected != target || v.HomeList.Selected != 2 {
		t.Fatalf("list selections %d / %d", v.HomeList.Selected, v.TargetList.Selected)
	}

	g.clickRoute(t, ui.RouteStart, 0)
	if r := g.sim.TraderRoute(1); !r.Running || r.Home != 2 || r.Target != target || r.TargetOwner != 0 {
		t.Fatalf("after start: %+v", r)
	}
	g.refreshPanel(2)
	if v.StartEnabled || !v.StopEnabled {
		t.Fatalf("running route: start %v stop %v", v.StartEnabled, v.StopEnabled)
	}
	g.clickRoute(t, ui.RouteStop, 0)
	if g.sim.TraderRoute(1).Running {
		t.Fatal("stop did not pause the route")
	}
	g.refreshPanel(2)
	if !v.StartEnabled || v.StopEnabled {
		t.Fatalf("stopped route: start %v stop %v", v.StartEnabled, v.StopEnabled)
	}
}

// TestTradeRouteTabKeptUntilEventChanges: a tab only changes the faction
// global. The original redraws only a changed event, so an unchanged 0x2F
// refresh keeps the tab and its list scroll; the next changed event (here
// the home city's 0x46) is drawn and takes the event's faction again.
func TestTradeRouteTabKeptUntilEventChanges(t *testing.T) {
	g, sg := marketGame(t, "SAVEGAME.029", 2)
	for i := range sg.Relations.Pairs {
		if p := &sg.Relations.Pairs[i]; p.A == 0 && p.B == 2 || p.A == 2 && p.B == 0 {
			p.State = 3
		}
	}
	trader, _ := sg.EntityByID(1)
	g.selection = []assets.Entity{trader}
	g.routeCommand(ui.CommandTrade)
	g.clickRoute(t, ui.RouteTab, 0)
	if g.tradeRoute.Faction != 0 {
		t.Fatal("tab not taken")
	}
	g.tradeRoute.TargetList.Offset = 1
	g.refreshPanel(2)
	if g.tradeRoute.Faction != 0 || g.tradeRoute.TargetList.Offset != 1 {
		t.Fatalf("unchanged refresh redrew: faction %d offset %d", g.tradeRoute.Faction, g.tradeRoute.TargetList.Offset)
	}
	g.clickRouteCity(t, 0, 2)
	g.refreshPanel(2)
	if g.tradeRoute.Faction != 2 {
		t.Fatalf("faction %d after the changed event, want the unit's 2", g.tradeRoute.Faction)
	}
}
