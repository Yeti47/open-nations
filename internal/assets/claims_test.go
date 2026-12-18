package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestResourceClaimsMatchTasks: a resource object's claim count +0x54 is
// exactly what the saved tasks hold on it: every gather task 0x16 (nested
// chains included, e.g. under a Hunter's 0x2B) its +0x30 at its object
// +0x24, plus one per graze 0x2A in stage 2 at its plant (claims at stage
// 3 → 2 and gives it back in stage 2 or the destructor). Gather records:
// unit, parent, object, stage, resource, +0x30; graze records: animal,
// parent, stage, plant.
func TestResourceClaimsMatchTasks(t *testing.T) {
	ref := testdata.EN()
	odb, err := LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	claimed, grazing := 0, 0
	for _, path := range paths {
		s, err := LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		want := map[uint32]int32{}
		for _, st := range s.Scheduler.Tasks {
			for r := st.Record; r != nil; r = r.Child {
				switch r.Type {
				case 0x16:
					want[r.U32(8)] += int32(r.U32(20))
				case 0x2A:
					if r.U32(8) == 2 {
						want[r.U32(12)]++
						grazing++
					}
				}
			}
		}
		for _, e := range s.Entities {
			if e.Kind != 2 || !e.BodyDecoded {
				continue
			}
			if e.Resource.Reserved != 0 {
				claimed++
			}
			if got := e.Resource.Reserved; got != want[uint32(e.ID)] {
				t.Errorf("%s object %d: +0x54 = %d, tasks hold %d", filepath.Base(path), e.ID, got, want[uint32(e.ID)])
			}
		}
	}
	if claimed == 0 || grazing == 0 {
		t.Fatalf("checked %d claimed objects, %d grazers", claimed, grazing)
	}
}
