package sim

import "testing"

// TestGatherAnimation029: running SAVEGAME.029's gatherers, stage 5 plays
// the work set (event 0x19, set 2) and the take stops it (0x27) and turns
// the carrier to the CA set (state 4); delivering inside a building and
// leaving resets it to MG.
func TestGatherAnimation029(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.029")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	played, carried, reset := map[uint16]bool{}, map[uint16]bool{}, map[uint16]bool{}
	for i := 0; i < 2000; i++ {
		w.Update(TickSeconds)
		for id, g := range w.gathers {
			e := w.entity(id)
			if e == nil {
				continue
			}
			if e.Anim.Playing && e.Anim.Group == AnimWork {
				played[id] = true
				if g.stage != gatherTake && g.stage != gatherWorking {
					t.Fatalf("unit %d plays WO at stage %d", id, g.stage)
				}
			}
			if e.Anim.Base == AnimCarry && e.Load != 0 {
				carried[id] = true
			}
			if carried[id] && e.Anim.Base == AnimWalk && e.Load == 0 {
				reset[id] = true
			}
		}
	}
	t.Logf("played %d, carried %d, reset %d", len(played), len(carried), len(reset))
	if len(played) == 0 || len(carried) == 0 || len(reset) == 0 {
		t.Fatal("expected work, carry and reset")
	}
	for _, e := range s.Entities {
		if e.Kind == 0 && e.Unit.Target == -1 && e.Active && e.HasArt && (e.Anim.Base == AnimCarry) != (e.Load != 0) {
			t.Errorf("unit %d outside: base %d load %d", e.ID, e.Anim.Base, e.Load)
		}
	}
}
