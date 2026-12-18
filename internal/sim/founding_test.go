package sim

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func foundingWorld(t *testing.T, name string) (*World, *assets.Savegame) {
	t.Helper()
	s, tables, odb := researchFixture(t, name)
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	if tdb, err := assets.LoadTextTable(testdata.EN("Data", "DV.tdb")); err == nil {
		w.SetTexts(tdb)
	}
	return w, s
}

// TestFoundingMatches048: the original on SAVEGAME.049's state with
// founder 1404 at the city cell SAVEGAME.048 holds (121, 76, 0) recreates
// 048's city 3, its Town-hall site and the whole territory map with the
// new region's border marks (event 0x55). Ids differ: the saves are one
// session, the port allocates after a load.
func TestFoundingMatches048(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.049")
	want, _, _ := researchFixture(t, "SAVEGAME.048")
	c := w.foundCity(1404, [3]int{121, 76, 0})
	if c == nil {
		t.Fatal("no city founded")
	}
	wp, _ := want.PlayerByID(2)
	wc, ok := wp.CityByID(3)
	if !ok {
		t.Fatal("048: city 3 missing")
	}
	got, exp := *c, *wc
	got.BuildingSlots[slotTownHall], exp.BuildingSlots[slotTownHall] = nil, nil
	got.TaskRefs, exp.TaskRefs = [7]int32{}, [7]int32{}
	if fmt.Sprint(got) != fmt.Sprint(exp) {
		t.Errorf("city\n got %+v\nwant %+v", got, exp)
	}
	r := c.TaskRefs
	if r[0] != -1 || r[2] != -1 || !(r[3] < r[1] && r[1] < r[5] && r[5] < r[4] && r[4] < r[6]) {
		t.Errorf("task refs %v: want food < motivation < 0x32 < 0x33 < 0x34, no dispatcher, no idle task", r)
	}
	p, _ := s.PlayerByID(2)
	if fmt.Sprint(p.UsedNames) != fmt.Sprint(wp.UsedNames) || p.Field14 != wp.Field14 ||
		p.ActiveCityID != wp.ActiveCityID || s.NextCityID != want.NextCityID {
		t.Errorf("player names %v +0x14 %d active %d next %d, want %v %d %d %d", p.UsedNames, p.Field14,
			p.ActiveCityID, s.NextCityID, wp.UsedNames, wp.Field14, wp.ActiveCityID, want.NextCityID)
	}
	site := w.entity(uint16(c.BuildingSlots[slotTownHall][0]))
	ws, _ := want.EntityByID(1431)
	if site.X != ws.X || site.Y != ws.Y || site.Z != ws.Z || site.W != ws.W || site.H != ws.H ||
		site.HP != ws.HP || site.BuildingState != ws.BuildingState || site.Threat != ws.Threat ||
		site.Layer != ws.Layer || site.Slot != ws.Slot || site.CityID != ws.CityID {
		t.Errorf("site %+v\nwant %+v", *site, ws)
	}
	if !bytes.Equal(s.Territory.Map, want.Territory.Map) {
		t.Error("territory map differs from 048")
	}
	rg, wr := w.region(3), (&World{save: want}).region(3)
	if rg == nil || wr == nil || fmt.Sprint(*rg) != fmt.Sprint(*wr) {
		t.Errorf("region 3 %+v, saved %+v", rg, wr)
	}
	n := s.N
	for _, b := range wr.Border {
		i := int(b[1])*2*n + int(b[0])*2
		if s.Cells[i].Fog&0xFF != want.Cells[i].Fog&0xFF {
			t.Errorf("border cell (%d, %d) byte +2 %#x, saved %#x", b[0]*2, b[1]*2, s.Cells[i].Fog&0xFF, want.Cells[i].Fog&0xFF)
			break
		}
	}
	u := w.entity(1404)
	f := w.founds[1404]
	if u.CityID != 3 || u.Unit.Workplace != -1 || f == nil || u.Unit.Task != f.task.ID {
		t.Errorf("founder city %d workplace %d task %d, want city 3, none, its 0x0E", u.CityID, u.Unit.Workplace, u.Unit.Task)
	}
}

// TestExpeditionRetargets049: SAVEGAME.049's expedition 28390 (founder
// 1404, target (119, 72)) re-targets through cluster list 4 (radius 20)
// once its target is invalid: the first five centres hold no site, (128,
// 72) yields (121, 76), the cell of the city 048 holds. The founder's
// walk is killed.
func TestExpeditionRetargets049(t *testing.T) {
	w, _ := foundingWorld(t, "SAVEGAME.049")
	e := w.expeditions[28390]
	if e == nil || e.unit != 1404 || e.target != [3]int{119, 72, 0} {
		t.Fatalf("049: expedition %+v", e)
	}
	if !w.siteOK(119, 72, e.player) {
		t.Fatal("049: the saved target is not a valid site")
	}
	e.target = [3]int{45, 63, 0} // Hunthill's own cell: in its territory
	if r := e.run(); r != expeditionPeriod {
		t.Fatalf("run returned %d", r)
	}
	if e.target != [3]int{121, 76, 0} {
		t.Errorf("new target %v, want (121, 76, 0)", e.target)
	}
	if u := w.entity(1404); u.Unit.Task != -1 {
		t.Errorf("founder still has task %d", u.Unit.Task)
	}
}

// TestExpeditionFounds049: replaying SAVEGAME.049 to 048's tick, the
// expedition founds player 2's second city with founder 1404 on one of its
// 50-tick runs (15196 + 50k) and lets the founder go. The original founded
// at 15396 at (121, 76): an animal (unported movement) entered the old
// site's box first, so the port founds earlier at the old target.
func TestExpeditionFounds049(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.049")
	want, _, _ := researchFixture(t, "SAVEGAME.048")
	p, _ := s.PlayerByID(2)
	at := int64(-1)
	for w.sched.Ticks < want.Ticks && at == -1 {
		w.Update(TickSeconds)
		if len(p.Cities) == 2 {
			at = int64(w.sched.Ticks)
		}
	}
	if at == -1 {
		t.Fatal("no city founded")
	}
	if (at-15196)%expeditionPeriod != 0 {
		t.Errorf("founded at tick %d, not on a run", at)
	}
	c := p.Cities[1]
	if u := w.entity(1404); u.CityID != c.ID || w.founds[1404] == nil {
		t.Errorf("founder 1404 city %d, want %d with a 0x0E", u.CityID, c.ID)
	}
	if e := w.expeditions[28390]; e == nil || e.unit != -1 {
		t.Errorf("expedition %+v kept its founder", e)
	}
}

// TestPlayerFoundsCity000: event 0x13 on a human founder outside its
// building founds a city at (x, y, 1) with the idle dispatch (type 3)
// and no AI tasks; a site over a building is refused.
func TestPlayerFoundsCity000(t *testing.T) {
	w, s := foundingWorld(t, "SAVEGAME.000")
	u := w.entity(1808)
	if u == nil || u.Slot != slotFounder || u.Unit.Target != 1807 {
		t.Fatal("000: founder 1808 in Town hall 1807 expected")
	}
	w.sendOut(1808, 1807)
	leaveFully(t, w, 1808)
	if w.FoundCity(1808, 91, 125) {
		t.Fatal("founded on top of Joyshire's Town hall")
	}
	p, _ := s.PlayerByID(0)
	x, y := -1, -1
	w.spiralSearch(Point{91, 125}, 30, func(cx, cy int) bool {
		if mapDistance(s.N, cx, cy, 91, 125) > 20 && w.FoundCity(1808, cx, cy) {
			x, y = cx, cy
			return true
		}
		return false
	})
	if x == -1 {
		t.Fatal("no valid site within 15 rings")
	}
	c := p.Cities[len(p.Cities)-1]
	if c.Z != 1 || c.X != int32(x) || c.Y != int32(y) || c.ResearchRate != 0 || c.TaskRefs[2] == -1 ||
		c.TaskRefs[4] != -1 || p.ActiveCityID != c.ID || c.Name == "" {
		t.Errorf("city %+v", *c)
	}
	if w.region(uint32(c.ID)) == nil || w.territoryAt(x, y) == nil {
		t.Error("no territory for the new city")
	}
}

// TestNewAICityStartsEconomy049: a city founded in the session keeps its
// AI tasks off the ring until the Town hall finishes, then the economy
// 0x33 runs its first phase 16 ticks later.
func TestNewAICityStartsEconomy049(t *testing.T) {
	w, _ := foundingWorld(t, "SAVEGAME.049")
	c := w.foundCity(1404, [3]int{121, 76, 0})
	w.expeditions[28390].unit = -1 // The original releases its founder
	var e *aiEconomy
	for _, a := range w.aiEconomies {
		if a.city == c {
			e = a
		}
	}
	if e == nil || e.task.ID != c.TaskRefs[4] {
		t.Fatal("no 0x33 for the new city")
	}
	site := uint16(c.BuildingSlots[slotTownHall][0])
	done := -1
	for i := 0; i < 3000 && done == -1; i++ {
		w.Update(TickSeconds)
		if e.phase != 0 {
			t.Fatalf("0x33 ran at tick %d before the Town hall finished", w.sched.Ticks)
		}
		if w.entity(site).BuildingState == assets.BuildingFinished {
			done = int(w.sched.Ticks)
		}
	}
	if done == -1 {
		t.Fatal("Town hall never finished")
	}
	for int(w.sched.Ticks) < done+aiEconomyFirst-1 {
		w.Update(TickSeconds)
	}
	if e.phase != 0 {
		t.Fatalf("0x33 ran before tick %d", done+aiEconomyFirst)
	}
	w.Update(TickSeconds)
	if e.phase != 1 {
		t.Errorf("0x33 phase %d at tick %d, want its first run", e.phase, w.sched.Ticks)
	}
}
