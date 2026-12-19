package sim

import (
	"bytes"
	"reflect"
	"testing"
)

// destroyAndSettle destroys building id through its zero-HP handler and runs the world
// until every collapse has finished.
func destroyAndSettle(t *testing.T, w *World, id uint16) {
	t.Helper()
	w.destroyBuilding(id)
	for i := 0; i < 2000 && len(w.collapses) != 0; i++ {
		w.Update(TickSeconds)
	}
	if n := len(w.collapses); n != 0 {
		t.Fatalf("%d collapses still running", n)
	}
}

// TestCityDestroyedMatches044: SAVEGAME.045 → 044 shows AI player 0 losing
// its only city 0 (Town hall 1320). Destroying the Town hall on 045 must
// leave the city as 044 has it: listed but unfounded, no residents, no
// slot list entries, no finished buildings, no used names, and the 12
// units 044 still saves with city 0 inactive; the player is out, so its
// income stops (gold stays 1660 from 044 through 002).
func TestCityDestroyedMatches044(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.045")
	p, ok := w.save.PlayerByID(0)
	if !ok {
		t.Fatal("no player 0")
	}
	c, ok := p.CityByID(0)
	if !ok || !c.Founded {
		t.Fatal("city 0 not founded on 045")
	}
	hall := w.entity(1320)
	if hall == nil || hall.Slot != slotTownHall || !hall.Active {
		t.Fatalf("Town hall 1320 missing: %+v", hall)
	}
	destroyAndSettle(t, w, 1320)

	if c2, ok := p.CityByID(0); !ok || c2 != c {
		t.Fatal("city 0 left the player's list (044 keeps it)")
	}
	if c.Founded || c.Residents != 0 || c.Population != 0 || c.Finished != 0 || c.Constructing != 0 {
		t.Errorf("founded %v residents %d population %d finished %d sites %d, want false 0 0 0 0",
			c.Founded, c.Residents, c.Population, c.Finished, c.Constructing)
	}
	for slot, l := range c.BuildingSlots {
		if len(l) != 0 {
			t.Errorf("slot %d still lists %v", slot, l)
		}
	}
	if len(p.UsedNames) != 0 || !p.Out {
		t.Errorf("used names %v out %v, want [] true", p.UsedNames, p.Out)
	}
	for _, ref := range c.TaskRefs[:4] {
		if ref != -1 {
			t.Errorf("city task refs %v, want the city tasks cleared", c.TaskRefs)
			break
		}
	}
	for _, id := range []uint16{1321, 1322, 1323, 1324, 1347, 1370, 1399, 1414, 1416, 1422, 1423, 1426} {
		u := w.entity(id)
		if u == nil || u.Active || u.CityID != 0 {
			t.Errorf("unit %d: %+v, want inactive in city 0", id, u)
		}
	}
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Owner == 0 && e.Kind <= 1 && e.Active {
			t.Errorf("entity %d (kind %d slot %d) of player 0 still active", e.ID, e.Kind, e.Slot)
		}
	}
	// The destroyed events 0x55 take city 0's region away; no other
	// territory changes between 045 and 044.
	after, _, _ := researchFixture(t, "SAVEGAME.044")
	want := after.Territory
	got := w.save.Territory
	if len(got.Regions) != len(want.Regions) {
		t.Fatalf("%d territory regions, want %d", len(got.Regions), len(want.Regions))
	}
	for i := range want.Regions {
		g, e := got.Regions[i], want.Regions[i]
		if g.ID != e.ID || g.Faction != e.Faction || g.Drawn != e.Drawn ||
			!reflect.DeepEqual(g.Discs, e.Discs) || len(g.Border) != len(e.Border) {
			t.Errorf("region %d: id %d faction %d drawn %v discs %v border %d, want %d %d %v %v %d", i,
				g.ID, g.Faction, g.Drawn, g.Discs, len(g.Border), e.ID, e.Faction, e.Drawn, e.Discs, len(e.Border))
		}
	}
	if diff := 0; !bytes.Equal(got.Map, want.Map) {
		for i := range want.Map {
			if i < len(got.Map) && got.Map[i] != want.Map[i] {
				diff++
			}
		}
		t.Errorf("territory map differs from 044 in %d half-cells", diff)
	}
	gold := p.Gold
	for i := 0; i < 700; i++ {
		w.Update(TickSeconds)
	}
	if p.Gold != gold {
		t.Errorf("gold %d → %d after the player is out (income killed)", gold, p.Gold)
	}
}

// TestCityDestroyedMovesToRefuge048: on SAVEGAME.048 AI player 2 has city 1
// and city 3, whose Town hall is still a site; a listed site makes city 3
// the refuge (+0x29C). Destroying city 1's Town hall moves its units to
// city 3 (counters, slot lists, unemployed queue then hiring), collapses
// its buildings, keeps the player in, and sets the active city to the
// first listed city, which is city 1 itself.
func TestCityDestroyedMovesToRefuge048(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.048")
	p, ok := w.save.PlayerByID(2)
	if !ok {
		t.Fatal("no player 2")
	}
	c1, ok1 := p.CityByID(1)
	c3, ok3 := p.CityByID(3)
	if !ok1 || !ok3 || len(c3.BuildingSlots[slotTownHall]) == 0 || p.Cities[0] != c1 {
		t.Fatal("048 no longer has player 2's cities 1 and 3 with city 3's Town hall listed")
	}
	var units []uint16
	for slot, l := range c1.BuildingSlots {
		if obj, ok := w.object(2, slot); ok && obj.Kind == 0 {
			for _, id := range l {
				units = append(units, uint16(id))
			}
		}
	}
	if len(units) == 0 {
		t.Fatal("city 1 has no units")
	}
	res3 := c3.Residents
	names := len(p.UsedNames)
	p.ActiveCityID = c1.ID // 048's is city 3; make step 8 apply

	w.destroyCity(p, c1)

	if c1.Founded || len(p.UsedNames) != names-1 || p.Out {
		t.Errorf("city 1 founded %v names %v out %v", c1.Founded, p.UsedNames, p.Out)
	}
	if c3.Residents != res3+int32(len(units)) {
		t.Errorf("city 3 residents %d, want %d + %d moved", c3.Residents, res3, len(units))
	}
	for _, id := range units {
		u := w.entity(id)
		if u == nil || u.CityID != 3 {
			t.Errorf("unit %d not in city 3: %+v", id, u)
			continue
		}
		listed := false
		for _, v := range c3.BuildingSlots[u.Slot] {
			listed = listed || v == uint32(id)
		}
		if !listed {
			t.Errorf("unit %d missing from city 3's slot %d list", id, u.Slot)
		}
	}
	for slot, l := range c1.BuildingSlots {
		if len(l) != 0 {
			t.Errorf("city 1 slot %d still lists %v", slot, l)
		}
	}
	if p.ActiveCityID != c1.ID {
		t.Errorf("active city %d, want the first listed city 1", p.ActiveCityID)
	}
	// City 3 is a bare site: no Dwellings hire, so every moved unit
	// waits in its unemployed queue.
	if len(c3.BuildingSlots[slotDwelling])+len(c3.BuildingSlots[slotLargeDwelling]) == 0 {
		queued := map[uint32]bool{}
		for _, id := range c3.ResidentList {
			queued[id] = true
		}
		for _, id := range units {
			if !queued[uint32(id)] {
				t.Errorf("unit %d not in city 3's unemployed queue", id)
			}
		}
	}
	if len(c1.ResidentList) != 0 {
		t.Errorf("city 1's unemployed queue not emptied: %v", c1.ResidentList)
	}
}

// TestCityDistance checks the original's toroidal max + min/2.
func TestCityDistance(t *testing.T) {
	for _, c := range []struct{ n, x0, y0, x1, y1, want int }{
		{256, 10, 10, 10, 10, 0},
		{256, 10, 10, 20, 14, 12},   // 10 + 4/2
		{256, 250, 5, 4, 5, 10},     // wraps: |dx| = 10
		{256, 0, 0, 128, 0, 128},    // half the map either way
		{256, -3, 260, 5, 2, 9},     // inputs wrapped first: dx 8, dy 2
		{128, 100, 120, 20, 10, 57}, // dx 48, dy 18 → 48 + 9 = 57
	} {
		if got := cityDistance(c.n, c.x0, c.y0, c.x1, c.y1); got != c.want {
			t.Errorf("cityDistance(%d, %d,%d → %d,%d) = %d, want %d", c.n, c.x0, c.y0, c.x1, c.y1, got, c.want)
		}
	}
}
