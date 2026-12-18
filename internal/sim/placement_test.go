package sim

import (
	"slices"
	"testing"
)

// TestPlaceBuildingMatchesSite094: event 0x17's execute on
// SAVEGAME.095's human city places a Big storage (slot 55) whose site,
// construction queue and dispatcher posts have the shape of
// SAVEGAME.094's untouched site 1274 (another session: one
// Master-builder request, the six inputs as list-1 jobs, queue order
// (0x37, 6, 6, 1) with +0x44 = 1).
func TestPlaceBuildingMatchesSite094(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.095")
	ref, _ := foundingWorld(t, "SAVEGAME.094")
	p, _ := s.PlayerByID(0)
	c, ok := p.ActiveCity()
	if !ok {
		t.Fatal("095: player 0 has no active city")
	}
	th := w.entity(uint16(c.BuildingSlots[slotTownHall][0]))
	const slot = 55
	at, ok := w.spiralSearch(Point{th.X, th.Y}, 12, func(x, y int) bool { return !w.PlacementBlocked(0, slot, x, y) })
	if !ok {
		t.Fatal("no free cell near the Town hall")
	}
	before := c.Constructing
	id, ok := w.PlaceBuilding(0, slot, at.X, at.Y)
	if !ok {
		t.Fatalf("PlaceBuilding(%d, %d) refused", at.X, at.Y)
	}
	got, want := w.entity(id), ref.entity(1274)
	if got.Kind != want.Kind || got.Sub != want.Sub || got.W != want.W || got.H != want.H ||
		got.HP != want.HP || got.Threat != want.Threat || got.BuildingState != want.BuildingState ||
		!slices.Equal(got.Wanted, want.Wanted) {
		t.Errorf("site = %+v\nwant  %+v", *got, *want)
	}
	if c.Constructing != before+1 || !slices.Contains(c.BuildingSlots[slot], uint32(id)) {
		t.Errorf("city: constructing %d (was %d), slot list %v", c.Constructing, before, c.BuildingSlots[slot])
	}
	q, wq := w.sites[id], ref.sites[1274]
	if q == nil || len(q.orders) != 1 || !q.init {
		t.Fatalf("queue = %+v", q)
	}
	o, wo := q.orders[0], wq.orders[0]
	if o.object != wo.object || o.total != wo.total || o.remaining != wo.remaining ||
		o.count != wo.count || !slices.Equal(o.inputs, wo.inputs) {
		t.Errorf("order = %+v, want %+v", *o, *wo)
	}
	d := w.cityDispatcher(p, c)
	if !slices.Contains(d.requests, [2]int32{slotBuilder, int32(id)}) {
		t.Errorf("requests %v lack the Master builder for %d", d.requests, id)
	}
	n := 0
	for _, j := range d.jobs[1] {
		if j == uint32(id) {
			n++
		}
	}
	if n != len(want.Wanted) {
		t.Errorf("%d list-1 jobs for the site, want %d", n, len(want.Wanted))
	}
	// The site's own footprint now blocks a second placement there.
	if _, ok := w.PlaceBuilding(0, slot, at.X, at.Y); ok {
		t.Error("second site on the same cell accepted")
	}
}

// TestPlacementRules: the original needs the active city's territory
// (0x800) except for the Town hall, which needs none (0x1000); the 0x17
// execute refuses an unfounded active city and research-locked or unique
// objects.
func TestPlacementRules(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.095")
	p, _ := s.PlayerByID(0)
	c, _ := p.ActiveCity()
	th := w.entity(uint16(c.BuildingSlots[slotTownHall][0]))
	// An explored cell beyond the border: a storage needs its city's
	// region.
	free, ok := w.spiralSearch(Point{th.X, th.Y}, 40, func(x, y int) bool {
		return w.territoryAt(x, y) == nil &&
			w.placementFlags(x+1, y+1, 4, 4, -1, PlacementMask(55)&^maskRegion|placeHidden) == 0
	})
	if !ok {
		t.Skip("no free unclaimed cell")
	}
	if !w.PlacementBlocked(0, 55, free.X, free.Y) {
		t.Error("storage outside the territory not blocked")
	}
	o, _ := w.object(0, 55)
	if w.placementFlags(free.X+1, free.Y+1, o.Rows+2, o.Cols+2, int64(c.ID), PlacementMask(55)|placeHidden) != maskRegion {
		t.Error("the block is not the region bit 0x800")
	}
	if c.ID == -1 || w.region(uint32(c.ID)) == nil {
		t.Fatal("active city has no region")
	}
	if w.PlacementBlocked(0, slotTownHall, th.X, th.Y) == false {
		t.Error("Town hall on the existing Town hall not blocked")
	}
	for slot := 0; slot < 62; slot++ {
		st := w.BuildStatus(p, c, slot)
		if st != BuildResearch && st != BuildUnique && st != BuildNotOffered {
			continue
		}
		if _, ok := w.PlaceBuilding(0, slot, free.X, free.Y); ok {
			t.Errorf("slot %d with status %d placed", slot, st)
		}
	}
	c.Founded = false
	if _, ok := w.PlaceBuilding(0, 55, free.X, free.Y); ok {
		t.Error("placed for an unfounded city")
	}
}

// TestSetActiveCity: event 0x0D selects the player's city by id; an
// unknown id leaves the player without an active city.
func TestSetActiveCity(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.031")
	p, _ := s.PlayerByID(0)
	if len(p.Cities) < 2 {
		t.Skip("031: player 0 has one city")
	}
	w.SetActiveCity(0, p.Cities[1].ID)
	if p.ActiveCityID != p.Cities[1].ID {
		t.Errorf("active = %d, want %d", p.ActiveCityID, p.Cities[1].ID)
	}
	w.SetActiveCity(0, 999)
	if p.ActiveCityID != -1 {
		t.Errorf("active = %d after an unknown id, want -1", p.ActiveCityID)
	}
}

// TestPlacedSiteIsBuilt: the dispatcher serves the new site's request
// and deliveries, so a Master builder works it until it is finished.
func TestPlacedSiteIsBuilt(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.095")
	p, _ := s.PlayerByID(0)
	c, _ := p.ActiveCity()
	th := w.entity(uint16(c.BuildingSlots[slotTownHall][0]))
	at, _ := w.spiralSearch(Point{th.X, th.Y}, 12, func(x, y int) bool { return !w.PlacementBlocked(0, 55, x, y) })
	id, ok := w.PlaceBuilding(0, 55, at.X, at.Y)
	if !ok {
		t.Fatal("PlaceBuilding refused")
	}
	hp := w.entity(id).HP
	for i := 0; i < 3000 && w.entity(id).HP == hp; i++ {
		advance(w, 1)
	}
	if w.entity(id).HP == hp {
		t.Fatal("no construction work in 3000 ticks")
	}
	n := 0
	for ; n < 20000 && w.entity(id).BuildingState == 1; n++ {
		advance(w, 1)
	}
	if w.entity(id).BuildingState != 2 {
		t.Errorf("site %d not finished after 20000 more ticks (hp %d)", id, w.entity(id).HP)
	}
	t.Logf("finished after %d more ticks", n)
}
