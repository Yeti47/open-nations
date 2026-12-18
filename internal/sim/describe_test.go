package sim

import "testing"

// TestDescribe029 describes every unit of SAVEGAME.029 (the Maggotist
// game): Transporters carrying, gathering, walking, inside buildings and
// idle all produce their describer's text.
func TestDescribe029(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.029")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	counts := map[int]int{}
	for _, e := range s.Entities {
		if e.Kind != 0 || !e.Active {
			continue
		}
		a := w.Describe(e.ID)
		counts[a.Text]++
		if counts[a.Text] <= 2 {
			t.Logf("unit %d slot %d: %+v", e.ID, e.Slot, a)
		}
		if a.Text == TextCarries || a.Text == TextFetches {
			if len(a.Args) != 2 || !a.Args[0].Resource || a.Args[1].Resource {
				t.Errorf("unit %d: %+v", e.ID, a)
			}
		}
	}
	t.Logf("texts: %v", counts)
	for _, want := range []int{TextNoTask, TextInBuilding, TextCarries} {
		if counts[want] == 0 {
			t.Errorf("no unit with text %d", want)
		}
	}
}
