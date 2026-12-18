package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestRealSpriteClickSelectsBuilding exercises the same EntityHits path as a
// mouse release, including camera placement and the >192 source-alpha rule.
func TestRealSpriteClickSelectsBuilding(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	props, err := engine.LoadSavePropsFog(dir, sg, true)
	if err != nil {
		t.Fatal(err)
	}
	var prop *engine.SpriteAt
	for i := range props {
		if props[i].TX == 91 && props[i].TY == 125 && props[i].HasEntity {
			prop = &props[i]
			break
		}
	}
	if prop == nil {
		t.Fatal("visible Rathaus prop not found")
	}
	px, py := -1, -1
	for y := 0; y < prop.H && px < 0; y++ {
		for x := 0; x < prop.W; x++ {
			if prop.Pix[(y*prop.W+x)*4+3] > 192 {
				px, py = x, y
				break
			}
		}
	}
	if px < 0 {
		t.Fatal("Rathaus has no selectable pixels")
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	camX, camY := gfx.TileCenter(prop.TX, prop.TY)
	g := &game{renderer: gfx.NewRenderer(glob), save: sg, odb: odb, props: props,
		player: 0, panel: ui.PanelNone}
	// Resolve the owning faction from the entity's object record.
	e, ok := sg.EntityByID(prop.EntityID)
	if !ok {
		t.Fatal("Rathaus entity missing")
	}
	g.player = e.Layer
	g.initCityList()
	// The original puts the sprite's hotspot on the anchor, one lattice row
	// below the cell's vertex and lifted by (height-FlatHeight).
	if !prop.HasHot {
		t.Fatal("Rathaus has no dv.od hotspot")
	}
	lift := int(sg.At(prop.TX, prop.TY).Height) - gfx.FlatHeight
	g.dragX0 = ui.MapWidth/2 - prop.HotX + px
	g.dragY0 = ui.LogicalHeight/2 + gfx.TileStepY - lift - prop.HotY + py
	g.dragX1, g.dragY1 = g.dragX0, g.dragY0
	g.camX, g.camY = camX, camY
	g.zoom = 1
	hits := g.mapHits(g.dragX0, g.dragY0, g.dragX1, g.dragY1)
	t.Logf("click=(%d,%d) sprite=%dx%d pixel=(%d,%d) hits=%v", g.dragX0, g.dragY0, prop.W, prop.H, px, py, hits)
	g.handleMapLeftRelease(time.Now())
	if len(g.selection) != 1 || g.selection[0].ID != prop.EntityID {
		t.Fatalf("alpha click selection = %+v, want entity %d", g.selection, prop.EntityID)
	}
	if g.panel != ui.PanelBuildingInfo {
		t.Fatalf("building click opened panel %d", g.panel)
	}
	if len(g.menu) == 0 || g.menu[0].Command != ui.CommandBuildings {
		t.Fatalf("building selection menu = %+v", g.menu)
	}
}
