package sim

import (
	"slices"
	"sort"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func entityIDs(s *assets.Savegame) []int {
	ids := make([]int, 0, len(s.Entities))
	for _, e := range s.Entities {
		ids = append(ids, int(e.ID))
	}
	sort.Ints(ids)
	return ids
}

// replayWorld restores before and runs the ring to after's tick.
func replayWorld(t *testing.T, beforeName, afterName string) (*World, *assets.Savegame, *assets.Savegame) {
	before, tables, odb := researchFixture(t, beforeName)
	after, _, _ := researchFixture(t, afterName)
	w := NewWorld(before, testTiles(t))
	w.SetResearchTables(tables, odb)
	for w.GameTicks() < after.Ticks {
		w.sched.Step()
	}
	return w, before, after
}

// TestStaffingBirthReplay replays SAVEGAME.071 (tick 7138) to 070 (7281):
// the Dwellings 573 staffing task runs at tick 7149 with 2 of 3 workers and
// creates Transporter 581 (the lowest free id), raising residents to 10.
func TestStaffingBirthReplay(t *testing.T) {
	w, before, after := replayWorld(t, "SAVEGAME.071", "SAVEGAME.070")
	got, want := entityIDs(before), entityIDs(after)
	if len(got) != len(want) {
		t.Fatalf("%d entities, want %d", len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("entity ids differ at %d: %d vs %d", i, got[i], want[i])
		}
	}
	ne, _ := before.EntityByID(581)
	we, _ := after.EntityByID(581)
	if ne.Kind != we.Kind || ne.Layer != we.Layer || ne.Slot != we.Slot || ne.Owner != we.Owner ||
		ne.CityID != we.CityID || ne.HP != we.HP || ne.Unit.Workplace != we.Unit.Workplace {
		t.Fatalf("new resident %+v, want %+v", ne, we)
	}
	if !ne.HasArt {
		t.Fatal("new resident never left the building")
	}
	bp, _ := before.PlayerByID(0)
	ap, _ := after.PlayerByID(0)
	bc, ac := bp.Cities[0], ap.Cities[0]
	if bc.Residents != ac.Residents || len(bc.BuildingSlots[SlotTransporter]) != len(ac.BuildingSlots[SlotTransporter]) {
		t.Fatalf("city residents %d transporters %v, want %d %v", bc.Residents,
			bc.BuildingSlots[SlotTransporter], ac.Residents, ac.BuildingSlots[SlotTransporter])
	}
	// +0x48 counts the birth; the original recomputes the wishes from
	// the requirements +0x4BC.
	if bc.Population != ac.Population || !slices.Equal(bc.Wishes, ac.Wishes) ||
		!slices.Equal(bc.Requirements, ac.Requirements) {
		t.Fatalf("population %d wishes %v requirements %v, want %d %v %v", bc.Population,
			bc.Wishes, bc.Requirements, ac.Population, ac.Wishes, ac.Requirements)
	}
	b, _ := before.EntityByID(573)
	a, _ := after.EntityByID(573)
	if b.Workers != a.Workers {
		t.Fatalf("Dwellings 573 workers %d, want %d", b.Workers, a.Workers)
	}
	for _, st := range after.Scheduler.Tasks {
		if st.Type != assets.TaskStaffing {
			continue
		}
		found := false
		for _, q := range w.sched.buckets[st.Bucket] {
			if q.ID == st.ID {
				found = true
			}
		}
		if !found {
			t.Errorf("staffing task %d (building %d) not in bucket %d", st.ID, st.Entity, st.Bucket)
		}
	}
}

// TestNoSpuriousBirths: windows without births in the original stay without
// them in the port.
func TestNoSpuriousBirths(t *testing.T) {
	for _, pair := range [][2]string{{"SAVEGAME.078", "SAVEGAME.077"}, {"SAVEGAME.074", "SAVEGAME.073"}} {
		_, before, after := replayWorld(t, pair[0], pair[1])
		if len(before.Entities) != len(after.Entities) {
			t.Errorf("%s -> %s: %d entities, want %d", pair[0], pair[1], len(before.Entities), len(after.Entities))
		}
	}
}

// TestCriminalRatio covers the original's slot choice.
func TestCriminalRatio(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, _ := s.PlayerByID(0)
	c := p.Cities[0]
	c.Residents = 36 // AI city: every 36th resident is a Criminal
	before := len(c.BuildingSlots[SlotCriminal])
	w.createResident(p, c, 573, SlotTransporter)
	if len(c.BuildingSlots[SlotCriminal]) != before+1 || c.Residents != 37 {
		t.Fatalf("criminals %d residents %d", len(c.BuildingSlots[SlotCriminal]), c.Residents)
	}
}
