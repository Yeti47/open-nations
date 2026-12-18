package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestTerritoryDecodes reads the original's block in every save: the map
// is (N/2)² bytes, every claimed byte names a saved region, every region
// is a saved city with its owner's faction and width N/2, and its discs
// and border cells lie on the half-resolution map.
func TestTerritoryDecodes(t *testing.T) {
	paths, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	regions := 0
	for _, path := range paths {
		s, err := LoadSavegame(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		if s.bodyErr != nil {
			t.Errorf("%s: body walk: %v", name, s.bodyErr)
			continue
		}
		tr := s.Territory
		half := s.N / 2
		if len(tr.Map) != half*half {
			t.Errorf("%s: map %d bytes, want %d", name, len(tr.Map), half*half)
			continue
		}
		ids := map[uint32]bool{}
		for _, r := range tr.Regions {
			regions++
			ids[r.ID] = true
			if int(r.Width) != half {
				t.Errorf("%s: region %d width %d, want %d", name, r.ID, r.Width, half)
			}
			c, p := s.cityByID(int32(r.ID))
			if c == nil {
				t.Errorf("%s: region %d is no saved city", name, r.ID)
				continue
			}
			if uint32(p.ID) != r.Faction {
				t.Errorf("%s: region %d faction %d, owner %d", name, r.ID, r.Faction, p.ID)
			}
			for _, d := range r.Discs {
				if d[0] < 0 || d[1] < 0 || int(d[0]) >= half || int(d[1]) >= half || d[2] <= 0 {
					t.Errorf("%s: region %d disc %v", name, r.ID, d)
				}
			}
			for _, b := range r.Border {
				if b[0] < 0 || b[1] < 0 || int(b[0]) >= half || int(b[1]) >= half ||
					tr.Map[int(b[1])*half+int(b[0])] != byte(r.ID) {
					t.Errorf("%s: region %d border cell %v not its own", name, r.ID, b)
				}
			}
		}
		for i, v := range tr.Map {
			if v != MapUnclaimed && !ids[uint32(v)] {
				t.Errorf("%s: map byte %d = %d names no region", name, i, v)
				break
			}
		}
	}
	if regions == 0 {
		t.Error("no territory regions decoded")
	}
}

func (s *Savegame) cityByID(id int32) (*CityState, *PlayerState) {
	for i := range s.Players {
		p := &s.Players[i]
		for j := range p.Cities {
			if p.Cities[j].ID == id {
				return p.Cities[j], p
			}
		}
	}
	return nil, nil
}
