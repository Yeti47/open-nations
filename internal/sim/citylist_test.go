package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func collectCityList(w *World) *[]CityListEvent {
	var evs []CityListEvent
	w.OnCityList = func(e CityListEvent) { evs = append(evs, e) }
	return &evs
}

// TestCityListFoundingAndRename: the original posts event 0x1C to every
// non-AI player's queue, and the rename posts it again.
func TestCityListFoundingAndRename(t *testing.T) {
	w, _ := foundingWorld(t, "SAVEGAME.049")
	evs := collectCityList(w)
	c := w.foundCity(1404, [3]int{121, 76, 0})
	if c == nil {
		t.Fatal("no city founded")
	}
	// 049: only player 1 is human; the founder belongs to player 2.
	if len(*evs) != 1 {
		t.Fatalf("founding posted %+v, want one event", *evs)
	}
	if e := (*evs)[0]; e.Kind != CityListAnnounce || e.Player != 1 || e.Faction != 2 || e.City != c.ID || e.Name != c.Name || e.Name == "" {
		t.Errorf("founding event %+v, want 0x1C for player 1, faction 2, city %d %q", e, c.ID, c.Name)
	}

	w2 := NewWorld(mustFixture(t, "SAVEGAME.000"), testTiles(t))
	evs = collectCityList(w2)
	var th uint16
	var owner int32
	for _, e := range w2.save.Entities {
		if e.Active && e.Kind == 1 && e.Slot == slotTownHall && e.BuildingState != assets.BuildingConstructing {
			th, owner = e.ID, e.Owner
			break
		}
	}
	if th == 0 || !w2.RenameCity(th, owner, "Renamed") {
		t.Fatal("rename failed")
	}
	if len(*evs) != 1 || (*evs)[0].Kind != CityListAnnounce || (*evs)[0].Name != "Renamed" || (*evs)[0].Faction != owner {
		t.Errorf("rename posted %+v, want one 0x1C named Renamed", *evs)
	}
}

func mustFixture(t *testing.T, name string) *assets.Savegame {
	t.Helper()
	s, _, _ := researchFixture(t, name)
	return s
}

// TestCityListDestroyed: the original posts 0x4C to every queue and, when
// the destroyed city was the owner's active one, 0x41 for the first listed
// city to the owner's own queue.
func TestCityListDestroyed(t *testing.T) {
	// 045: AI player 0 loses its only city; human player 1 hears 0x4C.
	w := attackedWorld(t, "SAVEGAME.045")
	evs := collectCityList(w)
	destroyAndSettle(t, w, 1320)
	var got []CityListEvent
	for _, e := range *evs {
		if e.Kind != CityListStatus { // the settling ticks run the motivation tasks
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0].Kind != CityListRemove || got[0].City != 0 || got[0].Faction != 0 || got[0].Player != 1 {
		t.Fatalf("destroy posted %+v, want one 0x4C (city 0, faction 0) for player 1", got)
	}

	// 003 with player 0 made human: its second city's Town hall falls while
	// that city is active, so 0x41 selects the first listed city.
	w = attackedWorld(t, "SAVEGAME.003")
	p, _ := w.save.PlayerByID(0)
	if len(p.Cities) < 2 {
		t.Skip("player 0 has fewer than two cities")
	}
	p.AI = false
	victim := p.Cities[1]
	p.ActiveCityID = victim.ID
	hall := victim.BuildingSlots[slotTownHall]
	if len(hall) == 0 {
		t.Skip("city has no Town hall")
	}
	evs = collectCityList(w)
	destroyAndSettle(t, w, uint16(hall[0]))
	var removed, selected []CityListEvent
	for _, e := range *evs {
		switch e.Kind {
		case CityListRemove:
			removed = append(removed, e)
		case CityListSelect:
			selected = append(selected, e)
		}
	}
	if len(removed) == 0 || removed[0].City != victim.ID || removed[0].Faction != 0 {
		t.Errorf("0x4C events %+v, want city %d", removed, victim.ID)
	}
	if len(selected) != 1 || selected[0].Player != 0 || selected[0].City != p.Cities[0].ID {
		t.Errorf("0x41 events %+v, want player 0 selecting city %d", selected, p.Cities[0].ID)
	}
}

// TestCityListStatus: the original posts 0x5E to a human city's owner with
// the original's flags from the freshly computed metrics.
func TestCityListStatus(t *testing.T) {
	w := NewWorld(mustFixture(t, "SAVEGAME.000"), testTiles(t))
	p, _ := w.save.PlayerByID(0)
	c := p.Cities[0]
	evs := collectCityList(w)
	w.updateMotivation(p, c)
	if len(*evs) != 1 {
		t.Fatalf("0x5E events %+v, want one", *evs)
	}
	e := (*evs)[0]
	if e.Kind != CityListStatus || e.Player != 0 || e.City != c.ID {
		t.Fatalf("event %+v", e)
	}
	if e.Status.Food != (c.Motivation[1] < 100) || e.Status.Wish != (c.Motivation[2] < 100) ||
		e.Status.Crime != uint8(c.Motivation[0]) {
		t.Errorf("status %+v from metrics %v", e.Status, c.Motivation)
	}
	wantLab := uint16(0xFFFF)
	if labs := c.BuildingSlots[assets.SlotLaboratory]; len(labs) != 0 {
		wantLab = uint16(labs[0])
	}
	if e.Status.Lab != wantLab {
		t.Errorf("status Laboratory %d, want %d", e.Status.Lab, wantLab)
	}

	// The research flag needs a finished Laboratory and no running research
	// (or a 0 slider); the Laboratory's id is the first listed.
	lab := w.entity(wantLab)
	if wantLab == 0xFFFF || lab == nil || lab.BuildingState != assets.BuildingFinished {
		th := w.entity(uint16(c.BuildingSlots[slotTownHall][0]))
		if th == nil || th.BuildingState != assets.BuildingFinished {
			t.Skip("no finished building to stand in as the Laboratory")
		}
		c.BuildingSlots[assets.SlotLaboratory] = []uint32{uint32(th.ID)}
		lab = th
	}
	for _, tc := range []struct {
		active, rate int32
		want         bool
	}{{-1, 50, true}, {7, 0, true}, {7, 50, false}} {
		c.ActiveResearch, c.ResearchRate = tc.active, tc.rate
		if st := w.cityStatus(c); st.Research != tc.want || st.Lab != lab.ID {
			t.Errorf("active %d rate %d: %+v, want research %v lab %d", tc.active, tc.rate, st, tc.want, lab.ID)
		}
	}

	// A city without residents is in the reset branch: nothing is posted.
	*evs = (*evs)[:0]
	c.Residents = 0
	w.updateMotivation(p, c)
	if len(*evs) != 0 {
		t.Errorf("reset branch posted %+v", *evs)
	}
}
