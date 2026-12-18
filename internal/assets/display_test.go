package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestDisplayRecordFields checks the display-record fields behind the
// building layers on every save: +0x1FD (record +0x24) is set exactly
// for finished buildings (+0xB0 == 2), and the ambience interval +0x208
// (record +0x3A) is the original's rand() % 25000 + 5000 on every object.
func TestDisplayRecordFields(t *testing.T) {
	ref := testdata.EN()
	odb, err := LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	objects, buildings := 0, 0
	for _, path := range paths {
		s, err := LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range s.Entities {
			if !e.BodyDecoded || e.Kind > 2 {
				continue
			}
			objects++
			if e.AmbientMS < 5000 || e.AmbientMS >= 30000 {
				t.Errorf("%s object %d: ambience interval %d", filepath.Base(path), e.ID, e.AmbientMS)
			}
			if e.Kind != 1 {
				continue
			}
			buildings++
			if e.DisplayActive != (e.BuildingState == BuildingFinished) {
				t.Errorf("%s building %d: +0x1FD %v in state %d", filepath.Base(path), e.ID, e.DisplayActive, e.BuildingState)
			}
		}
	}
	if objects == 0 || buildings == 0 {
		t.Fatalf("checked %d objects, %d buildings", objects, buildings)
	}
}
