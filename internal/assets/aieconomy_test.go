package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestAIEconomyRecords decodes every saved 0x33: 173 tasks, each naming an
// AI player's city, phase 0..2, and lists holding Miners (0x1B),
// Woodcutters (0x13), Transporters (9) and Hunters (0x11) only. The first
// four global 0x0C lists are cluster cells (x, y, 0); the fifth is
// something else.
func TestAIEconomyRecords(t *testing.T) {
	ref := testdata.EN()
	odb, err := LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	slots := [4]int{0x1B, 0x13, 9, 0x11}
	n := 0
	for _, path := range paths {
		s, err := LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		for _, st := range s.Scheduler.Tasks {
			if st.Type != TaskAIEconomy {
				continue
			}
			n++
			a := st.AIEconomy
			p, ok := s.PlayerByID(int(a.Player))
			if !ok || !p.AI {
				t.Errorf("%s: 0x33 %d player %d not an AI player", name, st.ID, a.Player)
				continue
			}
			if _, ok := p.CityByID(a.City); !ok || a.Phase < 0 || a.Phase > 2 {
				t.Errorf("%s: 0x33 %d city %d phase %d", name, st.ID, a.City, a.Phase)
			}
			for li, l := range a.Lists {
				for _, id := range l {
					if e, ok := s.EntityByID(uint16(id)); !ok || e.Slot != slots[li] {
						t.Errorf("%s: 0x33 %d list %d holds %d (slot %d)", name, st.ID, li, id, e.Slot)
					}
				}
			}
		}
		for i, l := range s.Clusters[:4] {
			for _, c := range l {
				if c[0] < 0 || c[1] < 0 || c[2] != 0 {
					t.Errorf("%s: cluster list %d entry %v", name, i, c)
				}
			}
		}
	}
	if n != 173 {
		t.Fatalf("%d saved 0x33 tasks, want 173", n)
	}
}
