package sim

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// testCity builds a city with the list counts the original reads. Overall
// motivation +0x4B4 starts at 100 (no motivation payment).
func testCity(residents int32, listed, criminals, banks int) *assets.CityState {
	c := &assets.CityState{Residents: residents, ResidentList: make([]uint32, listed)}
	c.BuildingSlots[SlotCriminal] = make([]uint32, criminals)
	c.BuildingSlots[SlotBank] = make([]uint32, banks)
	c.Motivation[4] = 100
	return c
}

func TestCityFinanceIncome(t *testing.T) {
	cases := []struct {
		name         string
		c            *assets.CityState
		bankFinished bool
		want         Finance
	}{
		{"residents only", testCity(17, 0, 0, 0), false, Finance{Income: 119, GoldDelta: 119}},
		{"criminals and +0x4E8 pay nothing", testCity(10, 2, 3, 0), false, Finance{Income: 35, GoldDelta: 35}},
		{"finished bank x1.5 truncates", testCity(3, 0, 0, 1), true, Finance{Income: 31, GoldDelta: 31}},
		{"bank flag needs a slot-49 entity", testCity(3, 0, 0, 0), true, Finance{Income: 21, GoldDelta: 21}},
		{"non-positive income charges nothing", func() *assets.CityState {
			c := testCity(1, 0, 2, 0)
			c.MotivationRate, c.ResearchRate = 50, 50
			return c
		}(), false, Finance{Income: -7, GoldDelta: -7}},
		{"displayed rates truncate", func() *assets.CityState {
			c := testCity(17, 0, 0, 0)
			c.MotivationRate, c.ResearchRate, c.StandingCharges = 33, 40, 57
			return c
		}(), false, Finance{Income: 119, MotivationMoney: 39, ResearchMoney: 47, StandingCharges: 57, GoldDelta: 62}},
	}
	for _, tc := range cases {
		if got := CityFinance(tc.c, 300, tc.bankFinished); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
	if b := (Finance{Income: 119, MotivationMoney: 39, ResearchMoney: 47, StandingCharges: 57}).Balance(); b != -24 {
		t.Errorf("balance = %d, want -24", b)
	}
}

func TestCityFinanceGoldDelta(t *testing.T) {
	city := func(motivation, spent int32, accrued float32, charges int32) *assets.CityState {
		c := testCity(17, 0, 0, 0) // income 119
		c.MotivationRate, c.ResearchRate, c.ActiveResearch = 50, 50, 3
		c.Motivation[4], c.MotivationSpent = motivation, spent
		c.ResearchAccrued, c.StandingCharges = accrued, charges
		return c
	}
	cases := []struct {
		name string
		c    *assets.CityState
		gold int32
		want int32
	}{
		{"motivation < 100 pays 59", city(80, 0, 0, 0), 300, 60},
		{"+0x78 set pays at full motivation", city(100, 1, 0, 0), 300, 60},
		{"full motivation, +0x78 clear: nothing paid", city(100, 0, 0, 0), 300, 119},
		{"payment must be below gold", city(80, 0, 0, 0), 59, 119},
		{"research paid via 4.0 * +0x74, charges subtracted", city(100, 0, 2.5, 10), 300, 99},
		{"__ftol truncates toward zero", city(100, 0, 0.3, 0), 300, 117},
	}
	for _, tc := range cases {
		got := CityFinance(tc.c, tc.gold, false)
		if got.GoldDelta != tc.want {
			t.Errorf("%s: GoldDelta = %d, want %d", tc.name, got.GoldDelta, tc.want)
		}
		// Displayed values are always the uncapped percentages.
		if got.MotivationMoney != 59 || got.ResearchMoney != 59 {
			t.Errorf("%s: displayed = %d/%d, want 59/59", tc.name, got.MotivationMoney, got.ResearchMoney)
		}
	}
	neg := testCity(1, 0, 2, 0) // income -7
	neg.ResearchAccrued = 0.1
	if got := CityFinance(neg, 300, false).GoldDelta; got != -7 {
		t.Errorf("negative truncation: GoldDelta = %d, want -7 (-7.4 toward zero)", got)
	}
}

func TestCityFinanceRealSave(t *testing.T) {
	dir := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(dir, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	s, err := assets.LoadSavegameODB(filepath.Join(dir, "Savegames", "SAVEGAME.000"), odb)
	if err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	p, ok := s.PlayerByID(0)
	if !ok || len(p.Cities) == 0 {
		t.Fatal("SAVEGAME.000: player 0 city missing")
	}
	// Joyshire: 17 residents, no criminals, rates 0/0, standing charges 57.
	// The saved +0x494 is a stale 0: only the panel and the income tick
	// recompute it.
	c := p.Cities[0]
	got := CityFinance(c, p.Gold, false)
	want := Finance{Income: 119, StandingCharges: 57,
		GoldDelta: int32(float64(119-57) - float64(c.ResearchAccrued)*4)}
	if got != want || got.Balance() != 62 {
		t.Fatalf("Joyshire finance = %+v (balance %d), want %+v (balance 62)", got, got.Balance(), want)
	}
}

func TestCityRatesAndDepotTransform(t *testing.T) {
	c0 := &assets.CityState{ID: 1, StorageCap: 30}
	c0.Resources[0], c0.Resources[4] = 20, 22
	c1 := &assets.CityState{ID: 2, StorageCap: 50}
	c1.Resources[0], c1.Resources[4] = 10, 0
	s := &assets.Savegame{
		Players: []assets.PlayerState{{
			ID:           0,
			ActiveCityID: 1,
			Cities:       []*assets.CityState{c0, c1},
		}},
		Entities: []assets.Entity{{ID: 99, Owner: 0, CityID: 2, Kind: 1}},
	}
	w := NewWorld(s, testTiles(t))

	w.SetCityMotivationRate(0, 40)
	w.SetCityResearchRate(0, 35)
	if c0.MotivationRate != 40 || c0.ResearchRate != 35 {
		t.Fatalf("city rates = %d/%d, want 40/35", c0.MotivationRate, c0.ResearchRate)
	}

	// Active city transform rate (0 -> 0/0, 50 -> 2.0/1.0) and UMWANDELN capped by storage room.
	w.SetTransformRate(0, 0, false, 50)
	if c0.TransformRate != 50 || c0.TransformPer != 2 || c0.TransformAcc != 1 {
		t.Fatalf("active depot = %d / %v / %v, want 50 / 2 / 1", c0.TransformRate, c0.TransformPer, c0.TransformAcc)
	}
	// want = 50*20/100 = 10, room = (30-22)/2 = 4 -> conv = 4.
	if conv := w.TransformRawToFood(0, 0, false); conv != 4 || c0.Resources[0] != 16 || c0.Resources[4] != 30 || c0.FoodProduced != 8 {
		t.Fatalf("active transform: conv=%d raw=%d food=%d produced=%d", conv, c0.Resources[0], c0.Resources[4], c0.FoodProduced)
	}
	w.SetTransformRate(0, 0, false, 0)
	if c0.TransformRate != 0 || c0.TransformPer != 0 || c0.TransformAcc != 0 {
		t.Fatalf("zero rate did not clear TransformPer/Acc: %+v", c0)
	}

	// Selected building uses that building's own city (ID 2), not active city.
	w.SetTransformRate(0, 99, true, 50)
	if conv := w.TransformRawToFood(0, 99, true); conv != 5 || c1.Resources[0] != 5 || c1.Resources[4] != 10 || c1.FoodProduced != 10 {
		t.Fatalf("selected transform: conv=%d raw=%d food=%d produced=%d", conv, c1.Resources[0], c1.Resources[4], c1.FoodProduced)
	}
}
