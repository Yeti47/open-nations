package main

import (
	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// Market sale / purchase panels 11 / 12.

// atPeace is relation 3 between the local faction and faction f.
func (g *game) atPeace(f int) bool {
	return g.save != nil && g.save.Relations.Relation(int32(g.player), int32(f)) == 3
}

// marketView is the open market panel's state, nil for other panels.
func (g *game) marketView() *ui.MarketView {
	switch g.panel {
	case ui.PanelSell:
		return &g.sellView
	case ui.PanelBuy:
		return &g.buyView
	}
	return nil
}

// resourcePrice is the layer-6 .odb +0xD4.
func (g *game) resourcePrice(r int) int32 {
	if g.odb == nil {
		return 0
	}
	o, _ := g.odb.At(ui.ResourceLayer, r)
	return o.Upkeep
}

// buildMarket: an active Marketplace in state 2 of the local faction or
// of one at peace with it builds the event, then the panel's draw runs
// (MarketView.Sync).
func (g *game) buildMarket(e assets.Entity, buy bool) panelOutcome {
	if !e.Active || e.Kind != 1 || e.BuildingState != assets.BuildingFinished || g.odb == nil {
		return panelInfo
	}
	obj, ok := g.odb.At(e.Layer, e.Slot)
	if !ok || obj.Layer != g.player && !g.atPeace(obj.Layer) {
		return panelInfo
	}
	c, p, ok := g.entityCity(e)
	if !ok {
		return panelInfo
	}
	ev := ui.NewMarket(buy, e, c, p.ID)
	g.market = &ev
	v := &g.sellView
	if buy {
		v = &g.buyView
	}
	v.Sync(ev, g.resourcePrice)
	return panelBuilt
}

// marketAt is the enabled market widget under the mouse, or nil.
func (g *game) marketAt(x, y int) *ui.MarketWidget {
	v := g.marketView()
	if v == nil || g.market == nil {
		return nil
	}
	if w, ok := ui.MarketAt(g.market.Widgets(*v, g.player), x, y); ok {
		return &w
	}
	return nil
}

// pressMarket is a left-down on a market widget: a knob starts its drag
// (0x201), a button waits for its release.
func (g *game) pressMarket(w ui.MarketWidget) {
	if w.Kind == ui.MarketKnob {
		g.marketView().StartDrag(w.ID, g.layout.PanelInputX(g.mouseX))
		return
	}
	g.pressedMarket = &w
}

// marketBuilding is the first selected building the trade events act on.
func (g *game) marketBuilding() (uint16, bool) {
	if len(g.selection) == 0 || g.sim == nil {
		return 0, false
	}
	return g.selection[0].ID, true
}

// dragMarket moves a dragged knob; a changed value runs the slider
// callback: event 0x45 with the event copy's row.
func (g *game) dragMarket() {
	v := g.marketView()
	if v == nil || v.Drag < 0 || g.market == nil {
		return
	}
	row, values, changed := v.DragTo(g.market, g.layout.PanelInputX(g.mouseX))
	if b, ok := g.marketBuilding(); changed && ok {
		g.issue(sim.Command{Op: sim.CmdTradeRow, IDs: []uint16{b}, Args: append([]int32{int32(row)}, values[:]...)})
	}
}

// releaseMarket ends a drag and runs a pressed button released on
// itself: a resource selects its row, start/stop flip the buttons
// and post 0x58 / 0x59.
func (g *game) releaseMarket() {
	v := g.marketView()
	if v != nil {
		v.EndDrag()
	}
	w := g.pressedMarket
	g.pressedMarket = nil
	if w == nil || v == nil || g.market == nil {
		return
	}
	at := g.marketAt(g.layout.PanelInputX(g.mouseX), g.mouseY)
	if at == nil || at.Kind != w.Kind || at.ID != w.ID {
		return
	}
	switch w.Kind {
	case ui.MarketResource:
		v.SelectRow(*g.market, w.ID, g.resourcePrice)
	case ui.MarketStart, ui.MarketStop:
		on := w.Kind == ui.MarketStart
		v.Trading = on
		if b, ok := g.marketBuilding(); ok {
			op := sim.CmdTradeSellFlag
			if g.market.Buy {
				op = sim.CmdTradeBuyFlag
			}
			g.issue(sim.Command{Op: op, IDs: []uint16{b}, Args: []int32{int32(v.Row), boolArg(on)}})
		}
	}
}
