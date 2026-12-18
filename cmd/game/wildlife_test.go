package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestAnimalPropsFollow: the restored animal behaviours 0x24 move their
// animals on the sim, and syncSim moves the animals' props with them.
func TestAnimalPropsFollow(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.029")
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
	props, err := engine.LoadSavePropsFog(dir, sg, false)
	if err != nil {
		t.Fatal(err)
	}
	sprites, err := engine.NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := &game{save: sg, odb: odb, props: props, sim: sim.NewWorld(sg, testTiles(t)),
		objectSprites: sprites, player: 0, panel: ui.PanelNone}
	g.sim.SetResearchTables(nil, odb)
	g.initSim()

	start := map[uint16][2]int{}
	for i := range g.props {
		if p := &g.props[i]; p.HasEntity && p.EntityKind == 2 && g.sim.Unit(p.EntityID) != nil {
			start[p.EntityID] = [2]int{p.TX, p.TY}
		}
	}
	if len(start) == 0 {
		t.Fatal("no animal props are movers")
	}
	for i := 0; i < 600; i++ {
		g.sim.Update(sim.TickSeconds)
		g.syncSim()
	}
	moved := 0
	for i := range g.props {
		p := &g.props[i]
		s, ok := start[p.EntityID]
		if !ok || p.EntityKind != 2 {
			continue
		}
		if u := g.sim.Unit(p.EntityID); u != nil && (p.TX != u.X || p.TY != u.Y) {
			t.Errorf("animal %d prop (%d,%d), sim (%d,%d)", p.EntityID, p.TX, p.TY, u.X, u.Y)
		}
		if s != [2]int{p.TX, p.TY} {
			moved++
		}
	}
	if moved*2 < len(start) {
		t.Errorf("%d of %d animals moved in 600 ticks", moved, len(start))
	}
	t.Logf("%d of %d animals moved", moved, len(start))
}

// TestMaggotPileLoops: when a ripe pile's one-shot (set 1, ST0) ends,
// the original returns it to its base set and loops FLEISCH\MS0 at the
// record's 7 fps; a pile that is not playing keeps its static frame.
func TestMaggotPileLoops(t *testing.T) {
	dir := testdata.EN("Data")
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Skip(err)
	}
	sprites, err := engine.NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	save := &assets.Savegame{N: 2, Cells: make([]assets.Cell, 4)}
	g := &game{save: save, odb: odb, objectSprites: sprites, sim: sim.NewWorld(save, testTiles(t))}
	e := assets.Entity{ID: 1, Kind: 2, Layer: 6, Slot: 25}
	e.Anim = assets.Anim{Group: sim.AnimWorkAlt, Base: 0, Playing: true}
	frames := map[int]bool{}
	var p engine.SpriteAt
	for i := 0; i < 40; i++ {
		g.sim.Update(sim.TickSeconds) // the one-shot started at clock 0
		g.applyWildSprite(&p, e)
		if !strings.Contains(p.Name, `FLEISCH1\MS0`) {
			if g.sim.Clock() > 2 {
				t.Fatalf("at %.2fs still %q", g.sim.Clock(), p.Name)
			}
			continue
		}
		frames[p.Frame] = true
	}
	if len(frames) < 3 {
		t.Fatalf("base set frames %v, want a loop", frames)
	}
	e.Anim = assets.Anim{}
	e.Frame = 2
	g.applyWildSprite(&p, e)
	g.sim.Update(0.5)
	if g.applyWildSprite(&p, e); p.Frame != 2 {
		t.Fatalf("idle pile frame %d, want its static 2", p.Frame)
	}
}
