package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestCityDeposit covers the original: food counts into +0x60, the stock is
// capped at +0x54, and raw material converts 1:2 into food per +0x6C.
func TestCityDeposit(t *testing.T) {
	c := &assets.CityState{StorageCap: 25}
	c.Resources[4] = 20
	CityDeposit(c, 4, 7)
	if c.Resources[4] != 25 || c.FoodProduced != 7 {
		t.Fatalf("food %d delivered %d", c.Resources[4], c.FoodProduced)
	}
	c = &assets.CityState{StorageCap: 25, TransformPer: 2}
	c.Resources[4] = 10
	CityDeposit(c, 0, 5) // acc 5 -> k = 2 raw -> 4 food, 3 raw stored, acc 1
	if c.Resources[4] != 14 || c.FoodProduced != 4 || c.Resources[0] != 3 || c.TransformAcc != 1 {
		t.Fatalf("food %d delivered %d raw %d acc %v", c.Resources[4], c.FoodProduced, c.Resources[0], c.TransformAcc)
	}
	CityWithdraw(c, 0, 9)
	if c.Resources[0] != 0 || CityRoom(c, 4, 20) != 11 {
		t.Fatalf("withdraw/room: raw %d room %d", c.Resources[0], CityRoom(c, 4, 20))
	}
}

func TestMapDistance(t *testing.T) {
	for _, tc := range []struct{ x1, y1, x2, y2, want int }{
		{0, 0, 3, 1, 3}, {0, 0, 4, 4, 6}, {1, 1, 126, 1, 3}, {5, 5, 5, 5, 0},
	} {
		if got := mapDistance(128, tc.x1, tc.y1, tc.x2, tc.y2); got != tc.want {
			t.Errorf("mapDistance(%v) = %d, want %d", tc, got, tc.want)
		}
	}
}

// TestTransferToConstructionSite carries one wanted material on
// SAVEGAME.078: School 559 (under construction, six materials wanted) takes
// it from the Town hall, the nearest storage, into its own stock.
func TestTransferToConstructionSite(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.078")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	school := w.entity(559)
	if school == nil || school.BuildingState != assets.BuildingConstructing || len(school.Wanted) != 6 {
		t.Fatalf("School 559 = %+v", school)
	}
	hall := w.nearestStorage(school)
	_, c, _ := w.ownerCity(school)
	if hall < 0 || uint32(hall) != c.BuildingSlots[assets.SlotTownHall][0] {
		t.Fatalf("nearest storage %d", hall)
	}
	r := int32(school.Wanted[0])
	var carrier uint16
	for _, id := range c.BuildingSlots[SlotTransporter] {
		carrier = uint16(id)
		break
	}
	u := w.entity(carrier)
	u.Cargo, u.Load = -1, 0
	stock := c.Resources[r]
	j := &carryJob{unit: carrier, dest: int32(school.ID), source: hall, ref: int32(school.ID), cargo: r, collect: noResource}
	w.Transfer(j, uint16(hall))
	if u.Cargo != r || u.Load != 1 || c.Resources[r] != stock-1 {
		t.Fatalf("at the Town hall: cargo %d load %d stock %d (was %d)", u.Cargo, u.Load, c.Resources[r], stock)
	}
	before := school.Stock[r]
	w.Transfer(j, 559)
	if u.Load != 0 || school.Stock[r] != before+1 || j.cargo != noResource {
		t.Fatalf("at the School: load %d stock %d (was %d)", u.Load, school.Stock[r], before)
	}
}
