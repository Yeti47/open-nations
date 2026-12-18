package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestCityListGame exercises the side panel's city listbox on SAVEGAME.000
// (human player 0, one city) with a second city added: the game-start
// posting, the row's left release (event 0x0D), its right release (event
// 0x1D: camera jump), the active-city switch of event 0x28 and the bubble
// click.
func TestCityListGame(t *testing.T) {
	ref := testdata.EN()
	path := filepath.Join(ref, "Savegames", "SAVEGAME.000")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	w := sim.NewWorld(sg, testTiles(t))
	g := &game{save: sg, odb: odb, sim: w, player: 0, panel: ui.PanelNone, zoom: 1,
		researchSel: -1, historySel: -1, pressedTrainItem: -1, pressedTrainOrder: -1,
		pressedResident: -1, diplomacyTab: -1}
	w.OnCityList = g.onCityList
	g.initCityList()

	p, _ := sg.PlayerByID(0)
	c0 := p.Cities[0]
	if len(g.cityList.Rows) != 1 || g.cityList.Rows[0].ID != c0.ID || g.cityList.Rows[0].Name != c0.Name ||
		g.cityList.Selected != p.ActiveCityID {
		t.Fatalf("start list %+v selected %d, want city %d %q active", g.cityList.Rows, g.cityList.Selected, c0.ID, c0.Name)
	}

	// Events of another faction or for another player's queue are not shown.
	g.onCityList(sim.CityListEvent{Kind: sim.CityListAnnounce, Player: 0, Faction: 1, City: 50, Name: "Foreign"})
	g.onCityList(sim.CityListEvent{Kind: sim.CityListAnnounce, Player: 1, Faction: 0, City: 51, Name: "Other queue"})
	if len(g.cityList.Rows) != 1 {
		t.Fatalf("foreign events changed the list: %+v", g.cityList.Rows)
	}

	// A second city: founding posts 0x1C, the list selects it.
	c2 := *c0
	c2.ID, c2.Name, c2.X, c2.Y = 7, "Second", c0.X+9, c0.Y+5
	p.Cities = append(p.Cities, &c2)
	w.AnnounceCity(p, &c2)
	if len(g.cityList.Rows) != 2 || g.cityList.Selected != 7 {
		t.Fatalf("after founding: %+v selected %d", g.cityList.Rows, g.cityList.Selected)
	}

	// Left release on row 0: event 0x0D makes it the active city.
	g.clickCityRow(0)
	if p.ActiveCityID != c0.ID || g.cityList.Selected != c0.ID {
		t.Errorf("row 0 click: active %d selected %d, want %d", p.ActiveCityID, g.cityList.Selected, c0.ID)
	}

	// Right release on row 1: event 0x1D jumps the camera to the city's
	// footprint corner (centre minus half the Town hall's size), selects it
	// and makes it active.
	th, ok := odb.At(0, assets.SlotTownHall)
	if !ok {
		t.Fatal("no Town hall object")
	}
	g.jumpToCity(1)
	wx, wy := int(c2.X)-th.Cols/2, int(c2.Y)-th.Rows/2
	if g.camX != float64(wy-wx)*gfx.TileStepX || g.camY != float64(wx+wy)*gfx.TileStepY {
		t.Errorf("camera (%v, %v), want cell (%d, %d)", g.camX, g.camY, wx, wy)
	}
	if p.ActiveCityID != 7 || g.cityList.Selected != 7 {
		t.Errorf("jump: active %d selected %d, want 7", p.ActiveCityID, g.cityList.Selected)
	}

	// Event 0x28: selecting one own building of another city switches the
	// active city and selects it in the list.
	var hall assets.Entity
	for _, e := range sg.Entities {
		if e.Kind == 1 && e.Layer == 0 && e.CityID == c0.ID && e.HasArt {
			hall = e
			break
		}
	}
	if hall.ID == 0 {
		t.Fatal("no building of city 0")
	}
	g.setSelection([]assets.Entity{hall})
	if p.ActiveCityID != c0.ID || g.cityList.Selected != c0.ID {
		t.Errorf("selection switch: active %d selected %d, want %d", p.ActiveCityID, g.cityList.Selected, c0.ID)
	}
	// A foreign building does not switch.
	p.ActiveCityID = 7
	foreign := hall
	foreign.Layer = 1
	g.setSelection([]assets.Entity{foreign})
	if p.ActiveCityID != 7 {
		t.Errorf("a foreign building switched the active city to %d", p.ActiveCityID)
	}

	// Bubble click with no object (0xFFFF): clears the selection, makes the
	// bubble's city active and opens the needs panel (command 7).
	g.clickCityBubble(uint32(c0.ID)<<16 | 0xFFFF)
	if len(g.selection) != 0 || p.ActiveCityID != c0.ID || g.panel != ui.PanelMotivation {
		t.Errorf("bubble click: %d selected, active %d, panel %d, want 0, %d, %d",
			len(g.selection), p.ActiveCityID, g.panel, c0.ID, ui.PanelMotivation)
	}
	// With a Laboratory: it is selected alone and the research panel opens.
	g.clickCityBubble(uint32(c0.ID)<<16 | uint32(hall.ID))
	if len(g.selection) != 1 || g.selection[0].ID != hall.ID {
		t.Errorf("laboratory bubble: selection %+v", g.selection)
	}

	// Removal (0x4C) keeps the selection; the rows shrink.
	w.OnCityList(sim.CityListEvent{Kind: sim.CityListRemove, Player: 0, Faction: 0, City: 7})
	if len(g.cityList.Rows) != 1 {
		t.Errorf("after 0x4C: %+v", g.cityList.Rows)
	}
}
