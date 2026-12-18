package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func marketGame(t *testing.T, name string, player int) (*game, *assets.Savegame) {
	t.Helper()
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", name)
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
	g := &game{save: sg, odb: odb, sim: w, player: player, panel: ui.PanelNone,
		researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1, pressedResident: -1,
		diplomacyTab: -1, sellView: ui.NewMarketView(), buyView: ui.NewMarketView()}
	return g, sg
}

// click presses and releases the market widget w.
func (g *game) clickMarket(t *testing.T, w ui.MarketWidget) {
	t.Helper()
	g.mouseX, g.mouseY = w.Rect.Min.X+3, w.Rect.Min.Y+3
	at := g.marketAt(g.mouseX, g.mouseY)
	if at == nil || at.Kind != w.Kind || at.ID != w.ID {
		t.Fatalf("widget %+v not under the mouse (%+v)", w, at)
	}
	g.pressMarket(*at)
	g.releaseMarket()
}

func findMarket(ws []ui.MarketWidget, kind ui.MarketWidgetKind, id int) (ui.MarketWidget, bool) {
	for _, w := range ws {
		if w.Kind == kind && w.ID == id {
			return w, true
		}
	}
	return ui.MarketWidget{}, false
}

// TestMarketPanel029 opens the human player's sale panel on Marketplace
// 233 of 029: row 1 (wood) is selected, start posts 0x58 (sell flag), a
// knob drag posts 0x45 with the panel's event copy (whose stale flag of
// 0 overwrites the start until the next 0x2F rebuild, as in the
// original), and a resource button selects its row.
func TestMarketPanel029(t *testing.T) {
	g, sg := marketGame(t, "SAVEGAME.029", 2)
	b, ok := sg.EntityByID(233)
	if !ok || b.BuildingState != assets.BuildingFinished {
		t.Fatal("029: finished Marketplace 233 expected")
	}
	g.setSelection([]assets.Entity{b})
	g.routeCommand(ui.CommandSell)
	if g.panel != ui.PanelSell || g.market == nil || g.market.Building != 233 || g.market.Buy {
		t.Fatalf("panel %d event %+v", g.panel, g.market)
	}
	p, _ := sg.PlayerByID(2)
	c, _ := p.CityByID(b.CityID)
	v := &g.sellView
	if v.Row != 1 || !v.Open || v.Range[0] != c.StorageCap || v.Range[1] != 2*g.resourcePrice(1) {
		t.Fatalf("view %+v (cap %d, wood price %d)", *v, c.StorageCap, g.resourcePrice(1))
	}
	ws := g.market.Widgets(*v, g.player)
	start, ok := findMarket(ws, ui.MarketStart, 0)
	if !ok || start.Disabled {
		t.Fatalf("start %+v", start)
	}
	g.clickMarket(t, start)
	if c.TradeSettings[1][5] != 1 || !v.Trading {
		t.Fatalf("sell flag %d, trading %v", c.TradeSettings[1][5], v.Trading)
	}
	knob, _ := findMarket(g.market.Widgets(*v, g.player), ui.MarketKnob, 0)
	g.mouseX = knob.Rect.Min.X + 3
	g.pressMarket(knob)
	g.mouseX += 200 // past the end: clamped to the travel
	g.dragMarket()
	g.releaseMarket()
	if c.TradeSettings[1][3] != c.StorageCap || v.Label[0] != c.StorageCap {
		t.Fatalf("reserve %d label %d, want the cap %d", c.TradeSettings[1][3], v.Label[0], c.StorageCap)
	}
	if c.TradeSettings[1][5] != 0 {
		t.Fatal("0x45 did not write the event copy's flag back")
	}
	g.refreshPanel(int32(g.player))
	if v.Trading || v.Label[0] != c.StorageCap {
		t.Fatalf("after 0x2F: trading %v label %d", v.Trading, v.Label[0])
	}
	stone, _ := findMarket(g.market.Widgets(*v, g.player), ui.MarketResource, 3)
	g.clickMarket(t, stone)
	if v.Row != 3 || v.Label != [2]int32{c.TradeSettings[3][3], c.TradeSettings[3][4]} {
		t.Fatalf("row %d labels %v", v.Row, v.Label)
	}
	// Reopening keeps the row global.
	g.routeCommand(ui.CommandBuy)
	g.routeCommand(ui.CommandSell)
	if v.Row != 3 || g.buyView.Row != 1 || g.panel != ui.PanelSell || g.market.Buy {
		t.Fatalf("rows sale %d purchase %d", v.Row, g.buyView.Row)
	}
}

// TestForeignMarket: another faction's Marketplace offers sale and
// purchase only at peace (029: player 2 has no peace; 034: players 0
// and 1 are at peace); at peace its panel has no start/stop and disabled
// knobs.
func TestForeignMarket(t *testing.T) {
	for _, tc := range []struct {
		save   string
		player int
		market uint16
		peace  bool
	}{{"SAVEGAME.029", 2, 1488, false}, {"SAVEGAME.034", 0, 1465, true}} {
		g, sg := marketGame(t, tc.save, tc.player)
		b, ok := sg.EntityByID(tc.market)
		if !ok {
			t.Fatalf("%s: Marketplace %d expected", tc.save, tc.market)
		}
		obj, _ := g.odb.At(b.Layer, b.Slot)
		if g.atPeace(obj.Layer) != tc.peace {
			t.Fatalf("%s: peace with %d is %v", tc.save, obj.Layer, !tc.peace)
		}
		b.DisplayActive = true
		g.setSelection([]assets.Entity{b})
		g.refreshMenu()
		n := 0
		for _, e := range g.menu {
			if e.Command == ui.CommandSell || e.Command == ui.CommandBuy {
				n++
				if e.Enabled != tc.peace {
					t.Fatalf("%s: menu %+v", tc.save, e)
				}
			}
		}
		if n != 2 {
			t.Fatalf("%s: %d market commands", tc.save, n)
		}
		g.routeCommand(ui.CommandBuy)
		if (g.panel == ui.PanelBuy) != tc.peace {
			t.Fatalf("%s: panel %d", tc.save, g.panel)
		}
		if !tc.peace {
			continue
		}
		if g.market.Faction != obj.Layer {
			t.Fatalf("%s: event faction %d", tc.save, g.market.Faction)
		}
		for _, w := range g.market.Widgets(g.buyView, g.player) {
			if w.Kind == ui.MarketStart || w.Kind == ui.MarketStop || w.Kind == ui.MarketKnob && !w.Disabled {
				t.Fatalf("%s: foreign widget %+v", tc.save, w)
			}
		}
	}
}
