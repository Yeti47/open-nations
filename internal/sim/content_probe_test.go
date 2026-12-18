package sim

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func startAmazonContentProbe(t *testing.T, a missionTestAssets, mission uint32) *World {
	t.Helper()
	mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, "Amazons.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	ms, ok := mdb.ByID(mission)
	if !ok {
		t.Fatalf("missing Amazons mission %d", mission)
	}
	dvm, err := assets.LoadDVM(filepath.Join(a.dataDir, ms.MapFile))
	if err != nil {
		t.Fatal(err)
	}
	w, err := StartMission(MissionOptions{Mission: *ms, Tiles: a.tiles, DVM: dvm,
		ODB: a.odb, IDB: a.idb, Weapons: a.weapons, Texts: a.texts})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// TestMineArmsAndTrainingProbe isolates the queue and transfer endpoints of the
// original recipes. The mission supplies the buildings; walking and dispatcher
// timing are outside this check.
func TestMineArmsAndTrainingProbe(t *testing.T) {
	a := loadMissionTestAssets(t)
	w := startAmazonContentProbe(t, a, 5)
	p, _ := w.save.PlayerByID(0)
	if p == nil {
		t.Fatal("missing Amazon player")
	}
	c, _ := p.CityByID(0)
	if c == nil {
		t.Fatal("missing Amazon city 0")
	}
	building := func(slot int) *assets.Entity {
		t.Helper()
		if len(c.BuildingSlots[slot]) == 0 {
			t.Fatalf("missing building slot %d", slot)
		}
		b := w.entity(uint16(c.BuildingSlots[slot][0]))
		if b == nil || !b.Finished() {
			t.Fatalf("building slot %d not finished", slot)
		}
		return b
	}
	mine, arms, barracks := building(50), building(61), building(39)
	const wood, iron, weapons, swordFighter = 1, 3, 5, 31
	produce := func(b *assets.Entity, product int) {
		t.Helper()
		q := w.productions[b.ID]
		if q == nil || len(q.orders) != 1 || q.orders[0].object != int32(product) {
			t.Fatalf("building %d lacks production order for %d", b.Slot, product)
		}
		stock := b.Stock[product]
		if q.run() != 30 || q.left != 10 || b.Stock[wood] != 0 || b.Stock[product] != stock {
			t.Fatalf("building %d did not start a ten-run batch: left=%d stock=%v inputs=%v", b.Slot, q.left, b.Stock, q.orders[0].inputs)
		}
		for range 9 {
			q.run()
		}
		if b.Stock[product] != stock || q.left != 1 {
			t.Fatalf("building %d finished a batch early", b.Slot)
		}
		q.run()
		if b.Stock[product] != stock+1 || len(b.Pickup) != 1 || b.Pickup[0] != uint32(product) {
			t.Fatalf("building %d did not post exactly one product pickup", b.Slot)
		}
	}
	// Create the transport endpoint and the trainee before using entity pointers
	// across any operation that could grow the entity slice.
	trainee, ok := w.spawnDVMIndoorUnit(p, c, barracks, mustProbeObject(t, a.odb, 0, 39), SlotTransporter, false)
	if !ok {
		t.Fatal("could not add Barracks trainee")
	}
	carrier := spawnTestUnit(t, w, 0, SlotTransporter, Point{150, 150}).ID
	mine, arms, barracks = building(50), building(61), building(39)
	if q := w.productions[mine.ID]; q == nil || q.run() != 30 || q.left != 0 {
		t.Fatal("Mine should wait for its wood delivery")
	}
	mine.Stock[wood] = 2
	produce(mine, iron)
	moveProduct := func(from, to *assets.Entity, product int) {
		t.Helper()
		job := &carryJob{unit: carrier, dest: int32(from.ID), source: -1, cargo: noResource, collect: noResource}
		w.Transfer(job, from.ID)
		if from.Stock[product] != 0 || len(from.Pickup) != 0 || w.entity(carrier).Load != 1 {
			t.Fatalf("product %d was not collected", product)
		}
		w.Transfer(job, to.ID)
		if w.entity(carrier).Load != 0 {
			t.Fatalf("product %d was not delivered", product)
		}
	}
	moveProduct(mine, arms, iron)
	arms.Stock[wood] = 2
	produce(arms, weapons)
	if arms.Stock[iron] != 0 {
		t.Fatal("arms batch did not consume the iron")
	}
	moveProduct(arms, barracks, weapons)
	sword := mustProbeObject(t, a.odb, 0, swordFighter)
	technology, _ := a.idb[0].At(uint32(sword.ResearchID))
	p.Research[sword.ResearchID].Progress = float32(technology.Cost)
	p.Gold = 1000
	c.Resources[weapons] = 0
	// The original order accepts city-stock shortage; the batch can run
	// because its actual input has already been delivered to the Barracks.
	if got := w.OrderTraining(barracks.ID, swordFighter); got != TrainNoResources {
		t.Fatalf("training availability = %d, want city stock shortage", got)
	}
	training := w.trainings[barracks.ID]
	if training == nil || training.run() != 30 || barracks.Stock[weapons] != 0 {
		t.Fatal("Barracks did not consume its own delivered weapon")
	}
	for range 30 {
		training.run()
	}
	if unit := w.entity(trainee); unit == nil || unit.Slot != swordFighter || unit.HP != 150 || w.leaving[trainee] == nil {
		t.Fatalf("Barracks trainee was not converted to the sword fighter: %+v", unit)
	}
}

func mustProbeObject(t *testing.T, odb *assets.ODB, layer, slot int) assets.ODBObject {
	t.Helper()
	obj, ok := odb.At(layer, slot)
	if !ok {
		t.Fatalf("missing object (%d,%d)", layer, slot)
	}
	return obj
}

func TestBankAndLibraryContentProbe(t *testing.T) {
	a := loadMissionTestAssets(t)
	s := &assets.Savegame{}
	c := &assets.CityState{Residents: 3, ActiveResearch: 29}
	p := &assets.PlayerState{Gold: 100}
	for i, slot := range []int{SlotBank, assets.SlotLibrary, assets.SlotLaboratory} {
		id := uint16(i + 1)
		s.AddEntity(assets.Entity{ID: id, Kind: 1, Slot: slot, BodyDecoded: true, BuildingState: assets.BuildingFinished})
		c.BuildingSlots[slot] = []uint32{uint32(id)}
	}
	for _, tc := range []struct {
		state, gross int32
		investment   float32
	}{
		{assets.BuildingConstructing, 21, 1},
		{assets.BuildingFinished, 31, 1.5},
		{assets.BuildingInactive, 21, 1},
	} {
		s.Entities[0].BuildingState = tc.state
		s.Entities[1].BuildingState = tc.state
		if f := UpdateFinance(s, p, c); f.Income != tc.gross {
			t.Errorf("Bank state %d: gross %d, want %d", tc.state, f.Income, tc.gross)
		}
		c.ResearchMoney, c.ResearchAccrued = 40, 0
		p.Research[29].Progress = 0
		if ResearchStep(s, a.idb[0], p, c) || p.Research[29].Progress != tc.investment || c.ResearchAccrued != tc.investment {
			t.Errorf("Library state %d: progress %g, accrual %g, want %g", tc.state, p.Research[29].Progress, c.ResearchAccrued, tc.investment)
		}
	}
	// Complete research 29 with no Library and check its construction gate.
	// The original clamps progress to the exact cost; the original sees it.
	library := mustProbeObject(t, a.odb, 0, assets.SlotLibrary)
	p.Research[29].Progress = 149.5
	if ResearchDone(a.idb[0], p, library.ResearchID) {
		t.Fatal("Library unlocked below its research cost")
	}
	if !ResearchStep(s, a.idb[0], p, c) || p.Research[29].Progress != 150 || !ResearchDone(a.idb[0], p, library.ResearchID) {
		t.Fatal("Library did not unlock at the clamped research cost of 150")
	}
	// Only the first entry is examined, even when another Bank or Library
	// in the slot list is finished. A Library cannot replace a Laboratory.
	for i, slot := range []int{SlotBank, assets.SlotLibrary} {
		id := uint16(i + 4)
		s.AddEntity(assets.Entity{ID: id, Kind: 1, Slot: slot, BodyDecoded: true, BuildingState: assets.BuildingFinished})
		c.BuildingSlots[slot] = append(c.BuildingSlots[slot], uint32(id))
	}
	if f := UpdateFinance(s, p, c); f.Income != 21 {
		t.Errorf("Bank behind an inactive first entry: gross %d, want 21", f.Income)
	}
	c.ResearchMoney, c.ResearchAccrued = 40, 0
	p.Research[29].Progress = 0
	if ResearchStep(s, a.idb[0], p, c) || c.ResearchAccrued != 1 {
		t.Errorf("Library behind an inactive first entry: accrual %g, want 1", c.ResearchAccrued)
	}
	s.Entities[1].BuildingState = assets.BuildingFinished
	s.Entities[2].BuildingState = assets.BuildingInactive
	if ResearchStep(s, a.idb[0], p, c) || c.ResearchAccrued != 1 {
		t.Error("research advanced with a finished Library but an inactive Laboratory")
	}
}

func TestLateCampaignWeaponsProbe(t *testing.T) {
	a := loadMissionTestAssets(t)
	w := startAmazonContentProbe(t, a, 6)
	for _, tc := range []struct {
		at               Point
		unit, projectile int
	}{{Point{10, 15}, 35, 3}, {Point{6, 17}, 36, 2}} {
		unit := w.entity(w.save.At(tc.at.X, tc.at.Y).Entity)
		if unit == nil || unit.Layer != 0 || unit.Slot != tc.unit || w.weaponOf(unit) == nil || int(w.weaponOf(unit).Projectile) != tc.projectile {
			t.Fatalf("mission 6 at %v: missing unit slot %d or projectile slot %d", tc.at, tc.unit, tc.projectile)
		}
	}
	// Exercise right-click and the shot/hit chain on level ground, away
	// from mission AI and terrain. The original keys the building-only
	// restriction on the Saboteur slot, not the .wdb bomb class.
	for _, tc := range []struct{ layer, slot, projectile int }{{0, 35, 3}, {0, 36, 2}, {1, 36, -1}, {2, 36, -1}} {
		w, _ := testWorld(32, nil)
		w.SetResearchTables(a.idb, a.odb)
		w.SetWeapons(a.weapons)
		w.Seed(1)
		target := spawnTestUnit(t, w, (tc.layer+1)%3, 35, Point{10, 10}).ID
		attacker, ok := w.spawnDVMOutdoorUnit(&assets.PlayerState{ID: int32(tc.layer)}, nil, 9, 10, tc.slot)
		if !ok {
			t.Fatal("could not spawn attacker")
		}
		if got := w.OrderTarget([]uint16{attacker}, int32(tc.layer), target, false); got != 1 || w.attacks[attacker] == nil {
			t.Fatalf("unit (%d,%d) did not receive an attack order against an enemy unit", tc.layer, tc.slot)
		}
		hp := w.entity(target).HP
		seenProjectile := false
		for i := 0; i < 300 && w.entity(target).HP == hp; i++ {
			advance(w, 1)
			for _, projectile := range w.projectiles {
				if projectile.Slot != int32(tc.projectile) {
					t.Fatalf("unit (%d,%d) launched projectile %d, want %d", tc.layer, tc.slot, projectile.Slot, tc.projectile)
				}
				seenProjectile = true
			}
		}
		if w.entity(target).HP >= hp || seenProjectile != (tc.projectile >= 0) || w.entity(attacker).Active != (tc.projectile >= 0) {
			t.Fatalf("unit (%d,%d): target HP %d → %d, projectile %v, attacker active %v", tc.layer, tc.slot, hp, w.entity(target).HP, seenProjectile, w.entity(attacker).Active)
		}
	}
}
