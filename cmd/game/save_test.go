package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func loadHeadlessGame(t *testing.T, dir, savePath string, odb *assets.ODB, glob *assets.GlobalTiles,
	sprites *engine.ObjectSprites, wdb *assets.WDB, tdb *assets.TextTable, tables map[int32]*assets.InfoTable) *game {
	t.Helper()
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	props, err := engine.LoadSavePropsFog(dir, sg, true)
	if err != nil {
		t.Fatal(err)
	}
	g := &game{
		save: sg, odb: odb, props: props, sim: sim.NewWorld(sg, glob),
		objectSprites: sprites, player: int(sg.LocalFaction), panel: ui.PanelNone,
		zoom: 1, researchSel: -1, historySel: -1, diplomacyTab: -1,
		pressedTrainItem: -1, pressedTrainOrder: -1, pressedResident: -1,
	}
	g.camX, g.camY = gfx.TileCenter(sg.CameraX, sg.CameraY)
	g.sim.SetResearchTables(tables, odb)
	g.sim.SetWeapons(wdb)
	g.sim.SetTexts(tdb)
	g.sim.OnEntityPlaced = g.entityPlaced
	g.sim.OnEntityHidden = g.entityHidden
	g.sim.OnPanelRefresh = g.refreshPanel
	g.initSim()
	return g
}

// TestGameSaveReloadContinue plays SAVEGAME.000 in cmd/game (unit move
// order + simulation ticks + prop sync), saves via saveTo (World.Marshal),
// reloads from the written file into a fresh game instance, verifies
// reload stability and state continuity, continues playing until the unit
// arrives, and saves a second time cleanly.
func TestGameSaveReloadContinue(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	sprites, err := engine.NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	wdb, err := assets.LoadWDB(filepath.Join(dir, "dv.wdb"))
	if err != nil {
		t.Fatal(err)
	}
	tdb, err := assets.LoadTextTable(filepath.Join(dir, "DV.tdb"))
	if err != nil {
		t.Fatal(err)
	}
	tables := map[int32]*assets.InfoTable{}
	for i, fn := range factionNames {
		if it, err := assets.LoadInfoTable(filepath.Join(dir, fn, "DV.idb")); err == nil {
			tables[int32(i)] = it
		}
	}

	g := loadHeadlessGame(t, dir, savePath, odb, glob, sprites, wdb, tdb, tables)
	g.sim.Seed(1)

	// Pan camera to a known tile and verify saveTo preserves it.
	const wantCamX, wantCamY = 65, 102
	g.camX, g.camY = gfx.TileCenter(wantCamX, wantCamY)

	// Pick a local unit outside a building and order it 6 tiles away so it is
	// mid-walk when saved.
	var mover uint16
	var goal sim.Point
	n := g.save.N
	for _, id := range g.sim.Units() {
		e, ok := g.save.EntityByID(id)
		if !ok || e.Kind != 0 || e.Layer != g.player || e.Unit.Target != -1 {
			continue
		}
		for _, d := range [4][2]int{{6, 0}, {-6, 0}, {0, 6}, {0, -6}} {
			tx, ty := ((e.X+d[0])%n+n)%n, ((e.Y+d[1])%n+n)%n
			g.selection = []assets.Entity{e}
			if g.orderMove(tx, ty) > 0 {
				if u := g.sim.Unit(id); u != nil && u.Moving && (u.Goal.X != e.X || u.Goal.Y != e.Y) {
					mover, goal = id, u.Goal
					break
				}
			}
		}
		if mover != 0 {
			break
		}
	}
	if mover == 0 {
		t.Fatal("no local unit could start a multi-tile walk")
	}

	// Step 15 ticks so the walk and ring tasks are actively underway.
	for i := 0; i < 15; i++ {
		g.sim.Update(sim.TickSeconds)
		g.syncSim()
	}
	midTicks := g.sim.Clock()
	uMid := g.sim.Unit(mover)
	if uMid == nil || !uMid.Moving {
		t.Fatalf("mover %d stopped before save (at %v, goal %v)", mover, uMid, goal)
	}

	// Save to disk.
	out1 := filepath.Join(t.TempDir(), "SAVEGAME.OUT1")
	if err := g.saveTo(out1); err != nil {
		t.Fatalf("saveTo #1: %v", err)
	}
	saved1, err := os.ReadFile(out1)
	if err != nil {
		t.Fatal(err)
	}

	// Reload into a brand-new game instance.
	g2 := loadHeadlessGame(t, dir, out1, odb, glob, sprites, wdb, tdb, tables)
	g2.sim.Seed(1)
	if g2.save.CameraX != wantCamX || g2.save.CameraY != wantCamY {
		t.Errorf("reloaded camera (%d,%d), want (%d,%d)", g2.save.CameraX, g2.save.CameraY, wantCamX, wantCamY)
	}
	if g2.save.Ticks != g.save.Ticks+15 {
		t.Logf("saved ticks %d (loaded base %d)", g2.save.Ticks, g.save.Ticks)
	}
	_ = midTicks
	uReload := g2.sim.Unit(mover)
	if uReload == nil || !uReload.Moving || uReload.Goal != goal {
		t.Fatalf("reloaded mover %+v, want moving toward %v", uReload, goal)
	}

	// Immediate re-marshal after reload must be byte-identical.
	again, err := g2.sim.Marshal()
	if err != nil {
		t.Fatalf("Marshal after reload: %v", err)
	}
	if !bytes.Equal(saved1, again) {
		t.Errorf("reloaded save marshals differently (%d vs %d bytes)", len(again), len(saved1))
	}

	// Continue playing for 400 ticks; the mover finishes its walk and its prop follows.
	for i := 0; i < 400; i++ {
		g2.sim.Update(sim.TickSeconds)
		g2.syncSim()
	}
	uEnd := g2.sim.Unit(mover)
	if uEnd == nil || uEnd.X != goal.X || uEnd.Y != goal.Y {
		t.Errorf("mover after continue: %+v, want at %v", uEnd, goal)
	}
	foundProp := false
	for i := range g2.props {
		if p := &g2.props[i]; p.HasEntity && p.EntityID == mover {
			foundProp = true
			if p.TX != goal.X || p.TY != goal.Y {
				t.Errorf("mover prop at (%d,%d), want %v", p.TX, p.TY, goal)
			}
			break
		}
	}
	if !foundProp {
		t.Errorf("mover %d prop missing after reload and continue", mover)
	}

	// Save a second time after continued play and verify clean reload.
	out2 := filepath.Join(t.TempDir(), "SAVEGAME.OUT2")
	if err := g2.saveTo(out2); err != nil {
		t.Fatalf("saveTo #2 after continue: %v", err)
	}
	g3 := loadHeadlessGame(t, dir, out2, odb, glob, sprites, wdb, tdb, tables)
	if g3.save.Ticks != g2.save.Ticks+400 {
		t.Errorf("second reload ticks %d, want %d", g3.save.Ticks, g2.save.Ticks+400)
	}
}
