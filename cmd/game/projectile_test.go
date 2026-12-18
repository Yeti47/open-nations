package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestProjectileImpactOverlays(t *testing.T) {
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
	cell := sim.Point{X: 1, Y: 1}
	for slot, want := range []int32{17, 18, -1, 17, 17, 18, 17, 18, -1, 17, -1} {
		o, ok := odb.At(projectileLayer, slot)
		if !ok || o.ImpactSlot != want {
			t.Fatalf("projectile %d impact slot = %d, want %d", slot, o.ImpactSlot, want)
		}
	}
	start := g.sim.Clock()
	g.startImpact(sim.Projectile{Slot: 0, To: cell}, start)
	g.startImpact(sim.Projectile{Slot: 1, To: cell}, start)
	g.startImpact(sim.Projectile{Slot: 10, To: cell}, start) // bow: no effect
	g.fog = true
	g.startImpact(sim.Projectile{Slot: 0, To: cell}, start) // hidden: no effect
	g.fog = false
	if len(g.impacts) != 2 {
		t.Fatalf("impact count = %d, want 2", len(g.impacts))
	}
	first := g.projectileOverlays()
	if len(first) != 2 {
		t.Fatalf("overlay count = %d, want 2", len(first))
	}
	duration := 0.0
	for i, p := range first {
		name := []string{"EXPLOSION1", "EXPLOSION2"}[i]
		if !strings.Contains(p.Name, name) || p.TX != cell.X || p.TY != cell.Y || p.Frame != 0 || len(p.Frames) < 2 {
			t.Fatalf("unexpected %s overlay: %q at (%d,%d), frame %d of %d", name, p.Name, p.TX, p.TY, p.Frame, len(p.Frames))
		}
		wantDuration := float64(len(p.Frames)*95) / 1000 // both sprites are 10 fps
		if g.impacts[i].duration != wantDuration {
			t.Errorf("%s duration = %v, want %v", name, g.impacts[i].duration, wantDuration)
		}
		duration = max(duration, wantDuration)
	}
	save.Cells[3].Height = 16 // effects stay at their captured impact height
	g.sim.Update(duration + 0.01)
	last := g.projectileOverlays()
	if len(last) != 2 {
		t.Fatalf("final overlay count = %d, want 2", len(last))
	}
	for _, p := range last {
		if p.Frame != len(p.Frames)-1 || p.FracZ != -16 {
			t.Errorf("final overlay frame=%d/%d, z offset=%v", p.Frame, len(p.Frames), p.FracZ)
		}
	}
	if got := g.projectileOverlays(); len(got) != 0 {
		t.Fatalf("expired effects: got %d overlays, want 0", len(got))
	}
}

// TestDeathEffectOverlay: the death effects AZDIE/PIDIE/SADIE and expl3
// (layer 7 slots 11..13, 0x13) draw through the effect path, and a unit
// the view did not draw (+0xC8 clear) makes none.
func TestDeathEffectOverlay(t *testing.T) {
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
	g.deathEffect(1, 13) // no renderer: not drawn
	if len(g.impacts) != 0 {
		t.Fatal("undrawn unit made a death effect")
	}
	for i, slot := range []int{11, 12, 13, 0x13} {
		g.startEffect(slot, sim.Point{X: 1, Y: 0}, g.sim.Clock())
		if len(g.impacts) != i+1 {
			t.Fatalf("slot %d made no effect", slot)
		}
		name := []string{"AZDIE", "PIDIE", "SADIE", "EXPLOSION3"}[i]
		if s := g.impacts[i].sprite; !strings.Contains(s.Name, name) || len(s.Frames) < 2 {
			t.Fatalf("slot %d: %q with %d frames", slot, s.Name, len(s.Frames))
		}
	}
}
