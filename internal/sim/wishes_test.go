package sim

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestWishesMatchSaves: the original recomputed from each city's
// requirements +0x4BC, residents and luxury stock reproduces the saved
// wish set +0x4C4 of every city in every save.
func TestWishesMatchSaves(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.0*"))
	if len(files) == 0 {
		t.Skip("no reference saves")
	}
	n := 0
	for _, f := range files {
		s, tables, odb := researchFixture(t, filepath.Base(f))
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		for i := range s.Players {
			p := &s.Players[i]
			for j := range p.Cities {
				c := p.Cities[j]
				saved := slices.Clone(c.Wishes)
				w.recomputeWishes(p, c)
				if !slices.Equal(saved, c.Wishes) {
					t.Errorf("%s player %d city %d: wishes %v, saved %v",
						filepath.Base(f), p.ID, c.ID, c.Wishes, saved)
				}
				n++
			}
		}
	}
	if n < 200 {
		t.Fatalf("only %d cities checked", n)
	}
}

// TestCityCountersMatchSaves: city +0x50 counts the buildings under
// construction (state 1) and +0x4C every building the original finished
// (state 2, or 0: deactivated or waiting for its resident).
func TestCityCountersMatchSaves(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.0*"))
	for _, f := range files {
		s, _, _ := researchFixture(t, filepath.Base(f))
		for _, p := range s.Players {
			for _, c := range p.Cities {
				var cons, fin int32
				for _, e := range s.Entities {
					if e.Kind != 1 || e.Owner != p.ID || e.CityID != c.ID {
						continue
					}
					if e.BuildingState == assets.BuildingConstructing {
						cons++
					} else {
						fin++
					}
				}
				if c.Constructing != cons || c.Finished != fin {
					t.Errorf("%s player %d city %d: +0x50 %d +0x4C %d, buildings %d / %d",
						filepath.Base(f), p.ID, c.ID, c.Constructing, c.Finished, cons, fin)
				}
			}
		}
	}
}

// TestFulfilWish: the original multiplies the slot's requirement by 2.2
// (truncated), files it again in threshold order and drops the wish; a
// unique building (.odb +0xB8 & 2) drops its requirement for good.
func TestFulfilWish(t *testing.T) {
	c := &assets.CityState{
		Requirements: []assets.WishRequirement{req(58, 15, 15), req(51, 25, 25), req(54, 31, 31), req(59, 35, 35), req(57, 45, 45)},
		Wishes:       []uint32{51, 58},
	}
	fulfilWish(c, assets.ODBObject{Slot: 58})
	want := []assets.WishRequirement{req(51, 25, 25), req(54, 31, 31), req(58, 33, 33), req(59, 35, 35), req(57, 45, 45)}
	if !slices.Equal(c.Requirements, want) || !slices.Equal(c.Wishes, []uint32{51}) {
		t.Fatalf("requirements %v wishes %v, want %v [51]", c.Requirements, c.Wishes, want)
	}
	fulfilWish(c, assets.ODBObject{Slot: 54, Flags: 2})
	if len(c.Requirements) != 4 || slices.ContainsFunc(c.Requirements, func(r assets.WishRequirement) bool { return r.Slot == 54 }) {
		t.Fatalf("unique building kept its requirement: %v", c.Requirements)
	}
}

func req(slot, residents, min int32) assets.WishRequirement {
	return assets.WishRequirement{Slot: slot, Residents: residents, MinResidents: min}
}

// TestUnfulfilWish: the original restarts the requirement from the .odb
// base and grows it ×2.2 once per further building of the slot, then files
// it in its sorted place.
func TestUnfulfilWish(t *testing.T) {
	obj := assets.ODBObject{Slot: 5, WishResidents: 10, MinResidents: 3}
	c := &assets.CityState{Requirements: []assets.WishRequirement{
		{Slot: 5, Residents: 48, MinResidents: 14}, {Slot: 7, Residents: 20, MinResidents: 1},
	}}
	c.BuildingSlots[5] = []uint32{100, 101}
	unfulfilWish(c, obj, len(c.Slot(obj.Slot)))
	want := []assets.WishRequirement{{Slot: 7, Residents: 20, MinResidents: 1}, {Slot: 5, Residents: 22, MinResidents: 6}}
	if len(c.Requirements) != 2 || c.Requirements[0] != want[0] || c.Requirements[1] != want[1] {
		t.Fatalf("requirements %+v", c.Requirements)
	}
	c.BuildingSlots[5] = []uint32{100}
	unfulfilWish(c, obj, len(c.Slot(obj.Slot)))
	if c.Requirements[0] != (assets.WishRequirement{Slot: 5, Residents: 10, MinResidents: 3}) || c.Requirements[1].Slot != 7 {
		t.Fatalf("single building: %+v", c.Requirements[0])
	}
}
