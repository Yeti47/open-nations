package main

import (
	"image"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

func TestOriginalCheatInput(t *testing.T) {
	other := &assets.CityState{ID: 0, StorageCap: 80}
	city := &assets.CityState{ID: 1, StorageCap: 80, TransformPer: 4}
	s := &assets.Savegame{N: 16, Cells: make([]assets.Cell, 16*16), Players: []assets.PlayerState{
		{ID: 0, Gold: 20, ActiveCityID: 1, Cities: []*assets.CityState{other, city}},
		{ID: 1, Gold: 60},
	}}
	s.Cells[0].Height = gfx.FlatHeight
	g := &game{save: s, sim: sim.NewWorld(s, nil), fog: true,
		renderer: gfx.NewRenderer(&assets.GlobalTiles{}), minimapOpts: ui.DefaultMinimapOptions(true)}
	g.renderer.SetFog(true)
	g.typeCheats([]rune("prefix-caSh"))
	if s.Players[0].Gold != 20 {
		t.Fatal("partial code changed gold")
	}
	g.typeCheats([]rune("cOw"))
	if s.Players[0].Gold != 5020 || s.Players[1].Gold != 60 {
		t.Fatal("CASHCOW did not add 5000 to the local player only")
	}

	// The names and ordering come from the original table.
	for slot, code := range []string{"RAIN", "LUMBERJACK", "STONEMASON", "IRONMAN", "IAMHUNGRY", "WARTIME", "CHOCO", "JUICE", "LOLLY"} {
		city.Resources[slot] = 40
		g.typeCheats([]rune(code))
		want := int32(80)
		if slot == 0 {
			want = 78 // 12 raw units convert to 24 food before the stock is credited.
		}
		if city.Resources[slot] != want || other.Resources[slot] != 0 {
			t.Errorf("%s: active-city slot %d = %d, want %d; other city %d", code, slot, city.Resources[slot], want, other.Resources[slot])
		}
		if slot == 0 && (city.Resources[4] != 24 || city.FoodProduced != 24 || city.TransformAcc != 2) {
			t.Errorf("RAIN conversion: stock %v, food produced %d, remainder %g", city.Resources, city.FoodProduced, city.TransformAcc)
		}
	}
	if city.FoodProduced != 74 {
		t.Errorf("IAMHUNGRY should add 50 to food delivery accounting; got %d", city.FoodProduced)
	}
	g.rename = &ui.RenameDialog{}
	g.typeCheats([]rune("CASHCOW"))
	if s.Players[0].Gold != 5020 {
		t.Fatal("text-entry dialog activated a cheat")
	}
	g.rename = nil

	props := []engine.SpriteAt{{W: 1, H: 1, Pix: []byte{255, 255, 255, 255}, HasEntity: true, EntityID: 7, HasHot: true}}
	pick := func() int {
		return len(g.renderer.EntityHits(s, props, 0, 0, 1, 100, 100, image.Rect(40, 40, 90, 90)))
	}
	fog := s.Cells[0].Fog
	if pick() != 0 {
		t.Fatal("unexplored prop was pickable before MAGICEYE")
	}
	g.typeCheats([]rune("magicEYE"))
	if g.fog || g.minimapOpts.Fog || !g.minimapDirty || pick() != 1 || s.Cells[0].Fog != fog {
		t.Fatal("MAGICEYE did not reveal the view without changing saved exploration")
	}
	g.typeCheats([]rune("MAGICEYE"))
	if !g.fog || !g.minimapOpts.Fog || pick() != 0 || s.Cells[0].Fog != fog {
		t.Fatal("second MAGICEYE did not restore fog")
	}

	s.Campaign = 4
	g.typeCheats([]rune("WINNER"))
	if g.endText != "" {
		t.Fatal("WINNER ended Never-ending mode")
	}
	s.Campaign, s.Mission = 0, 2
	g.typeCheats([]rune("winner"))
	if g.endText == "" || g.endResult != sim.MissionWon {
		t.Fatal("WINNER did not open the standard win dialog")
	}
	g.endOK()
	if g.next == nil || g.next.unlock != 3 {
		t.Fatal("acknowledging a cheat win did not advance campaign progress")
	}
}
