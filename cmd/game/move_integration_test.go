package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestMoveOrderUpdatesProps exercises the cmd/game wiring: a selected unit gets
// a move order, the sim advances one tile, and the rendered prop/save entity
// follow without a running Ebiten loop.
func TestMoveOrderUpdatesProps(t *testing.T) {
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
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	sprites, err := engine.NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := &game{save: sg, odb: odb, props: props, sim: sim.NewWorld(sg, glob),
		objectSprites: sprites, player: 0, panel: ui.PanelNone}
	g.initSim()

	for _, id := range g.sim.Units() {
		e, ok := sg.EntityByID(id)
		if !ok || e.Layer != g.player {
			continue
		}
		propAt := -1
		for i := range g.props {
			if g.props[i].HasEntity && g.props[i].EntityID == id && g.props[i].EntityKind == 0 {
				propAt = i
				break
			}
		}
		if propAt < 0 {
			continue
		}
		u := g.sim.Unit(id)
		n := sg.N
		for _, step := range [8][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {-1, -1}, {1, -1}, {-1, 1}} {
			tx, ty := ((u.X+step[0])%n+n)%n, ((u.Y+step[1])%n+n)%n
			g.selection = []assets.Entity{e}
			if g.orderMove(tx, ty) == 0 {
				continue
			}
			goal := u.Goal
			g.sim.Update(1.0) // enough ticks to turn and hop
			g.syncSim()
			if g.props[propAt].TX != goal.X || g.props[propAt].TY != goal.Y {
				t.Fatalf("prop = (%d,%d), want (%d,%d)",
					g.props[propAt].TX, g.props[propAt].TY, goal.X, goal.Y)
			}
			if u.X != goal.X || u.Y != goal.Y {
				t.Fatalf("sim unit = (%d,%d), want (%d,%d)", u.X, u.Y, goal.X, goal.Y)
			}
			if e2, ok := sg.EntityByID(id); !ok || e2.X != goal.X || e2.Y != goal.Y {
				t.Fatalf("save entity = %+v, want (%d,%d)", e2, goal.X, goal.Y)
			}
			return
		}
	}
	t.Skip("no local unit with a free adjacent cell")
}
