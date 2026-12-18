package sim

import (
	"bytes"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestTerritoryFillReproducesSaves refills every saved region from its
// discs (regions in order, on an unclaimed map) and compares the owner
// map and the border lists with the save.
func TestTerritoryFillReproducesSaves(t *testing.T) {
	paths, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	maps, borders, total := 0, 0, 0
	for _, path := range paths {
		s, err := assets.LoadSavegame(path)
		if err != nil || len(s.Territory.Map) == 0 {
			continue
		}
		total++
		saved := s.Territory
		w := &World{save: s}
		cp := assets.Territory{Map: bytes.Repeat([]byte{assets.MapUnclaimed}, len(saved.Map))}
		for _, r := range saved.Regions {
			r.Border = nil
			cp.Regions = append(cp.Regions, r)
		}
		s.Territory = cp
		for i := range s.Territory.Regions {
			w.fillRegion(&s.Territory.Regions[i], false)
		}
		name := filepath.Base(path)
		if !bytes.Equal(s.Territory.Map, saved.Map) {
			diff := 0
			for i := range saved.Map {
				if saved.Map[i] != s.Territory.Map[i] {
					diff++
				}
			}
			t.Errorf("%s: %d map bytes differ", name, diff)
		} else {
			maps++
		}
		for i, r := range s.Territory.Regions {
			if fmt.Sprint(r.Border) != fmt.Sprint(saved.Regions[i].Border) {
				t.Errorf("%s: region %d border %d cells, saved %d", name, r.ID, len(r.Border), len(saved.Regions[i].Border))
			} else {
				borders++
			}
		}
	}
	t.Logf("%d of %d maps, %d borders reproduced", maps, total, borders)
}
