package ui

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestWrapLinesFUN004261B0(t *testing.T) {
	r := smallMetrics(NewFontRenderer(testFont())) // A = 3 px, space = 4 px, line height 10
	cases := []struct {
		text  string
		width int
		want  []string
	}{
		// "A A " (14) overflows 10: the second word moves to the next line,
		// keeping the first line's trailing space.
		{"A A A", 10, []string{"A ", "A A"}},
		// A line's only word is kept even when it overflows.
		{"AAA", 2, []string{"AAA"}},
		// '\n' ends a line and is replaced by a space.
		{"A\nA", 100, []string{"A ", "A"}},
		{"", 100, nil},
	}
	for _, tc := range cases {
		lines, step := r.WrapLines(tc.text, tc.width)
		if !reflect.DeepEqual(lines, tc.want) {
			t.Errorf("WrapLines(%q, %d) = %q, want %q", tc.text, tc.width, lines, tc.want)
		}
		if tc.want != nil && step != 10 {
			t.Errorf("WrapLines(%q) step = %d, want 10", tc.text, step)
		}
	}
}

func TestCityPanelRoutes(t *testing.T) {
	for _, tc := range []struct {
		cmd   Command
		panel PanelID
		event byte
	}{
		{CommandResources, PanelResources, 0x22},
		{CommandResidents, PanelResidents, 0x23},
		{CommandMotivation, PanelMotivation, 0x32},
	} {
		got := RouteCommand(tc.cmd, 0)
		if got.Panel != tc.panel || got.EventType != tc.event || got.RulesPending {
			t.Errorf("RouteCommand(%d) = %+v", tc.cmd, got)
		}
	}
}

func TestDepotCellFUN0041B920(t *testing.T) {
	for _, tc := range []struct{ group, x, y int }{
		{0, 5, 65}, {1, 5, 95}, {2, 5, 125}, {3, 65, 65}, {7, 125, 95}, {8, 125, 125},
	} {
		if x, y := depotCell(tc.group); x != tc.x || y != tc.y {
			t.Errorf("depotCell(%d) = (%d,%d), want (%d,%d)", tc.group, x, y, tc.x, tc.y)
		}
	}
}

type fakeObjects map[[2]int]assets.ODBObject

func (f fakeObjects) At(layer, slot int) (assets.ODBObject, bool) {
	o, ok := f[[2]int{layer, slot}]
	return o, ok
}

func TestNewMotivationFUN00456C10(t *testing.T) {
	objects := fakeObjects{
		{0, 51}: {Kind: 1}, {1, 51}: {Kind: 1, MinResidents: 25}, // needs 25
		{0, 58}: {Kind: 1}, {1, 58}: {Kind: 1, MinResidents: 15}, // needs 15
		{6, 6}: {Kind: 2},
	}
	c := &assets.CityState{Residents: 17, FoodProduction: 1.5, Wishes: []uint32{51, 58, 6}}
	c.Motivation = [5]int32{0, 100, 33, 100, 77}
	ev := NewMotivation(c, objects, 1)
	want := [8]uint8{58, 6, 0xFF, 0xFF, 51, 0xFF, 0xFF, 0xFF}
	if ev.Wishes != want {
		t.Fatalf("wishes = %v, want %v", ev.Wishes, want)
	}
	if ev.FoodConsumption != float32(3.4000000506639481) || ev.FoodProduction != 1.5 {
		t.Fatalf("food = %v / %v", ev.FoodConsumption, ev.FoodProduction)
	}
	// Five fulfillable wishes: the fifth lands in the first "needs
	// residents" byte (+0x27), the first group's fill is skipped, and the
	// empty second group's 0xFF fill then erases the fifth.
	c.Wishes = []uint32{1, 2, 3, 4, 5}
	ev = NewMotivation(c, objects, 1)
	if want := [8]uint8{1, 2, 3, 4, 0xFF, 0xFF, 0xFF, 0xFF}; ev.Wishes != want {
		t.Fatalf("overflow wishes = %v, want %v", ev.Wishes, want)
	}
	// A later fifth fulfillable wish overwrites the second group's first
	// entry (51) at +0x27, and the second group's fill starts after it.
	c.Wishes = []uint32{1, 2, 3, 4, 51, 5}
	ev = NewMotivation(c, objects, 1)
	if want := [8]uint8{1, 2, 3, 4, 5, 0xFF, 0xFF, 0xFF}; ev.Wishes != want {
		t.Fatalf("overflow wishes = %v, want %v", ev.Wishes, want)
	}
}

func TestMotivationLabelsFUN0041AE60(t *testing.T) {
	for _, tc := range []struct {
		overall, food                   int32
		line, growth, houses, foodLabel int
		color                           uint32
	}{
		{100, 100, 29, 209, 212, 215, 0x00FF00},
		{83, 100, 30, 209, 212, 215, 0x0000FF},
		{60, 99, 31, 211, 212, 216, 0x0000FF},
		{40, 0, 32, 210, 214, 216, 0x0000FF},
		{10, 50, 34, 210, 213, 216, 0x0000FF},
	} {
		ev := Motivation{}
		ev.Metrics[4], ev.Metrics[1] = tc.overall, tc.food
		line, growth, houses, food := motivationLabels(ev)
		if line != tc.line || growth != tc.growth || houses != tc.houses || food != tc.foodLabel {
			t.Errorf("overall %d food %d: labels %d/%d/%d/%d", tc.overall, tc.food, line, growth, houses, food)
		}
		if got := motivationColor(tc.overall); got != tc.color {
			t.Errorf("overall %d colour %#x, want %#x", tc.overall, got, tc.color)
		}
	}
}

// TestCityPanelsRealSave pins the Joyshire figures of SAVEGAME.000.
func TestCityPanelsRealSave(t *testing.T) {
	dir := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(dir, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	s, err := assets.LoadSavegameODB(filepath.Join(dir, "Savegames", "SAVEGAME.000"), odb)
	if err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	p, _ := s.PlayerByID(0)
	c, ok := s.PanelCity(p)
	if !ok {
		t.Fatal("no panel city")
	}
	d := NewDepot(c)
	if d.StorageCap != 25 || d.TransformRate != 0 || d.Stock[1] != 12 || d.Stock[4] != 12 {
		t.Fatalf("depot = %+v", d)
	}
	r := NewResidents(c, odb.Objects(), 0, 6)
	sum := 0
	for _, e := range r.Visible() {
		sum += int(e.Count)
	}
	if r.Residents != 17 || sum != 17 || len(r.Visible()) != 8 || r.Idle != 6 {
		t.Fatalf("residents %d, listed %d in %d entries, idle %d", r.Residents, sum, len(r.Visible()), r.Idle)
	}
	m := NewMotivation(c, odb, 0)
	if m.Metrics != [5]int32{0, 100, 50, 100, 83} || m.Wishes[0] != 58 || m.Wishes[1] != 0xFF {
		t.Fatalf("motivation = %+v", m)
	}
}

func TestDepotWidgetsAndPickResident(t *testing.T) {
	d := Depot{TransformRate: 50}
	ws := d.Widgets()
	if w, ok := DepotAt(ws, DetailX+depotSliderX+sliderX0+sliderTravel*50/100+5, DetailY+depotSliderY+sliderY0+5); !ok || w.Kind != DepotKnob {
		t.Fatalf("DepotAt knob = (%+v, %v)", w, ok)
	}
	if w, ok := DepotAt(ws, DetailX+depotConvertX+5, DetailY+depotConvertY+5); !ok || w.Kind != DepotConvert {
		t.Fatalf("DepotAt convert = (%+v, %v)", w, ok)
	}

	c := &assets.CityState{ID: 1, Founded: true}
	c.BuildingSlots[9] = []uint32{10, 20}
	s := &assets.Savegame{
		Players:  []assets.PlayerState{{ID: 0, ActiveCityID: 1, Cities: []*assets.CityState{c}}},
		Entities: []assets.Entity{{ID: 10, X: 4, Y: 5}, {ID: 20, X: 6, Y: 7}},
	}
	cycle := map[int]int{}
	// Left-click reuses index 0.
	if e, ok := PickCityResident(s, 0, cycle, 9, false); !ok || e.ID != 10 || cycle[9] != 0 {
		t.Fatalf("left pick = (%+v, %v) cycle=%d", e, ok, cycle[9])
	}
	// Right-click advances 0 -> 1 -> 0.
	if e, ok := PickCityResident(s, 0, cycle, 9, true); !ok || e.ID != 20 || cycle[9] != 1 {
		t.Fatalf("right pick 1 = (%+v, %v) cycle=%d", e, ok, cycle[9])
	}
	if e, ok := PickCityResident(s, 0, cycle, 9, true); !ok || e.ID != 10 || cycle[9] != 0 {
		t.Fatalf("right pick 2 = (%+v, %v) cycle=%d", e, ok, cycle[9])
	}
}
