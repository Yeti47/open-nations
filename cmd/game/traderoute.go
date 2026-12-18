package main

import (
	"log"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// Trade route panel 13.

// cityNames is the UI's city-name list of faction f (+0x48).
func (g *game) cityNames(f int) []ui.ListRow { return ui.CityNames(g.save, f) }

// buildTradeRoute is the jump-table case the original for the first
// selected unit, then the panel's draw (TradeRouteView.Sync).
func (g *game) buildTradeRoute(e assets.Entity) panelOutcome {
	if g.sim == nil || g.odb == nil {
		return panelInfo
	}
	obj, ok := g.odb.At(e.Layer, e.Slot)
	if !ok {
		return panelInfo
	}
	r := g.sim.TraderRoute(e.ID)
	ev := ui.NewTradeRoute(obj.Layer, r.Running, r.Home, r.Target, r.TargetOwner, g.sim.MarketCities(e.Owner))
	if postPanelEvent(g, ev) {
		g.tradeRoute.Sync(ev, g.cityNames, g.player)
	}
	return panelBuilt
}

// tradeRouteAt is the enabled panel-13 button under the mouse, or nil.
func (g *game) tradeRouteAt(x, y int) *ui.TradeRouteWidget {
	if g.panel != ui.PanelTrade {
		return nil
	}
	if w, ok := ui.TradeRouteAt(g.tradeRoute.Widgets(), x, y); ok {
		return &w
	}
	return nil
}

// routeUnit is the first selected unit events 0x46 / 0x47 act on.
func (g *game) routeUnit() (uint16, bool) {
	if len(g.selection) == 0 || g.sim == nil {
		return 0, false
	}
	return g.selection[0].ID, true
}

// postRoute is event 0x46 (faction global, home, target), NoCity for 0xFF.
func (g *game) postRoute(home, target int) {
	u, ok := g.routeUnit()
	if !ok {
		return
	}
	id := func(c int) int32 {
		if c == ui.NoCity {
			return sim.NoRouteCity
		}
		return int32(c)
	}
	v := &g.tradeRoute
	done := g.issue(sim.Command{Op: sim.CmdRouteTrader, IDs: []uint16{u}, Args: []int32{int32(v.Faction), id(home), id(target)}}) != 0
	log.Printf("ui: event 0x46 Trader %d faction %d home %d target %d: %v", u, v.Faction, home, target, done)
}

// pressTradeRoute runs a panel-13 button: start (0x46 with
// both cities), stop (0x47) or a tab.
func (g *game) pressTradeRoute(w ui.TradeRouteWidget) {
	v := &g.tradeRoute
	switch w.Kind {
	case ui.RouteStart:
		if v.Start() {
			g.postRoute(v.Home, v.Target)
		}
	case ui.RouteStop:
		v.Stop()
		if u, ok := g.routeUnit(); ok {
			g.issue(sim.Command{Op: sim.CmdStopTrader, IDs: []uint16{u}})
			log.Printf("ui: event 0x47 Trader %d", u)
		}
	case ui.RouteTab:
		v.SelectFaction(w.ID, g.cityNames)
	}
}

// selectRouteCity is the list callbacks: a new home (list 0) or target
// (list 1) posts 0x46 with the other 0xFF.
func (g *game) selectRouteCity(list int, id int32) {
	v := &g.tradeRoute
	if list == 0 {
		if v.SelectHome(id) {
			g.postRoute(v.Home, ui.NoCity)
		}
		return
	}
	if v.SelectTarget(id) {
		g.postRoute(ui.NoCity, v.Target)
	}
}
