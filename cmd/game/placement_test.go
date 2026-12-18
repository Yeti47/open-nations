package main

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestPlacementMode095: a Big storage entry (slot 55) of the human city
// in 095 enters the original's mode; a blocked cell (the Town hall) keeps
// it, a clear cell's left release posts 0x17 and ends it with a site at
// the cursor cell; a right release ends it without a site.
func TestPlacementMode095(t *testing.T) {
	g, sg := marketGame(t, "SAVEGAME.095", 0)
	sprites, err := engine.NewObjectSprites(testdata.EN("Data"))
	if err != nil {
		t.Skipf("object sprites: %v", err)
	}
	g.objectSprites = sprites
	p, _ := sg.PlayerByID(0)
	c, _ := p.ActiveCity()
	th, _ := sg.EntityByID(uint16(c.BuildingSlots[0x28][0]))
	g.camX = float64(th.Y-th.X) * gfx.TileStepX
	g.camY = float64(th.X+th.Y) * gfx.TileStepY
	g.zoom, g.mouseIn = 1, true

	// find a screen point whose cell passes (or fails) the hover check.
	find := func(clear bool) (int, int, int, int) {
		for sy := 100; sy < 700; sy += 7 {
			for sx := 100; sx < ui.MapWidth-100; sx += 7 {
				x, y, ok := ui.ScreenCell(sg, sx, sy, g.camX, g.camY, g.zoom, ui.MapWidth, ui.LogicalHeight)
				if !ok {
					continue
				}
				if r, _, ok := g.sim.TerritoryCity(x, y); !ok || r != c.ID {
					continue
				}
				if g.sim.PlacementBlocked(0, 55, x, y) != clear {
					return sx, sy, x, y
				}
			}
		}
		t.Fatalf("no %v cell on screen", clear)
		return 0, 0, 0, 0
	}

	g.startPlacement(55)
	if g.place == nil {
		t.Fatal("no placement mode")
	}
	g.mouseX, g.mouseY, _, _ = find(false)
	g.releasePlacement()
	if g.place == nil {
		t.Fatal("a blocked release ended the mode")
	}
	if _, ok := g.placementGhost(); !ok || !g.place.blocked {
		t.Error("blocked cell shows no red ghost")
	}

	var x, y int
	g.mouseX, g.mouseY, x, y = find(true)
	g.updatePlacement()
	ghost, ok := g.placementGhost()
	if !ok || g.place.blocked || ghost.TX != x || ghost.TY != y {
		t.Fatalf("ghost %v at (%d,%d), want a clear one at (%d,%d)", ok, ghost.TX, ghost.TY, x, y)
	}
	g.releasePlacement()
	if g.place != nil {
		t.Error("placement mode still on after 0x17")
	}
	id := sg.Cells[y*sg.N+x].Entity
	e, ok := sg.EntityByID(id)
	if !ok || e.Kind != 1 || e.Slot != 55 || e.BuildingState != assets.BuildingConstructing {
		t.Fatalf("cell (%d,%d) holds %+v, want a slot-55 site", x, y, e)
	}

	g.startPlacement(55)
	g.cancelPlacement()
	if g.place != nil {
		t.Error("right release kept the mode")
	}
}

// TestPlacementGhostCompositesLayers checks the original: the placement
// ghost composites all set-1 layers at frame 0 (not MS0 alone, which has
// cutouts for doors/work/ambience and is empty for Sajiki Bank) and adjusts
// HotX/HotY when layers extend past MS0's bounds.
func TestPlacementGhostCompositesLayers(t *testing.T) {
	dir := testdata.EN("Data")
	sprites, err := engine.NewObjectSprites(dir)
	if err != nil {
		t.Skipf("object sprites: %v", err)
	}
	nonZeroAlpha := func(pix []byte) int {
		n := 0
		for i := 3; i < len(pix); i += 4 {
			if pix[i] > 0 {
				n++
			}
		}
		return n
	}
	cases := []struct {
		faction int
		slot    int
		name    string
	}{
		{0, 41, "AZ Lager"},
		{0, 46, "AZ Labor (RA0 extends above MS0)"},
		{0, 60, "AZ Spaehturm (RA0 fills center)"},
		{2, 49, "SA Bank (MS0 empty)"},
	}
	for _, tc := range cases {
		base, ok := sprites.BuildingSprite(tc.faction, tc.slot, 1, 0, false)
		if !ok {
			t.Fatalf("%s: base BuildingSprite missing", tc.name)
		}
		full, ok := sprites.BuildingSprite(tc.faction, tc.slot, 1, 0, true)
		if !ok {
			t.Fatalf("%s: layered BuildingSprite missing", tc.name)
		}
		g := &game{player: tc.faction, objectSprites: sprites}
		g.startPlacement(tc.slot)
		if g.place == nil {
			t.Fatalf("%s: startPlacement failed", tc.name)
		}
		ghost := g.place.ghost
		if len(ghost.Layers) != 0 {
			t.Errorf("%s: ghost still has %d uncomposited layers", tc.name, len(ghost.Layers))
		}
		baseN := nonZeroAlpha(base.Pix)
		ghostN := nonZeroAlpha(ghost.Pix)
		if ghostN <= baseN {
			t.Errorf("%s: ghost non-zero alpha pixels = %d, want > MS0 alone (%d)", tc.name, ghostN, baseN)
		}
		if ghost.W < full.W || ghost.H < full.H {
			t.Errorf("%s: ghost size %dx%d smaller than MS0 %dx%d", tc.name, ghost.W, ghost.H, full.W, full.H)
		}
		// Base MS0's top-left in the ghost is (-minX, -minY), so HotX - minX == ghost.HotX
		// where minX = min(0, min_l DX).
		minX, minY := 0, 0
		for _, l := range full.Layers {
			if l.DX < minX {
				minX = l.DX
			}
			if l.DY < minY {
				minY = l.DY
			}
		}
		if ghost.HotX != full.HotX-minX || ghost.HotY != full.HotY-minY {
			t.Errorf("%s: ghost hot=(%d,%d), want (%d,%d)", tc.name, ghost.HotX, ghost.HotY, full.HotX-minX, full.HotY-minY)
		}
	}
}
