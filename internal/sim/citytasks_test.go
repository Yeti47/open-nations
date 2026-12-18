package sim

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestMotivationMatchesSaves recomputes the original from every save's own
// inputs: it must give the saved crime/food/crowd/overall and +0x78.
func TestMotivationMatchesSaves(t *testing.T) {
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	cities := 0
	for _, path := range paths {
		s, err := assets.LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		for pi := range s.Players {
			p := &s.Players[pi]
			for ci := range p.Cities {
				c := p.Cities[ci]
				// SAVEGAME.026 Hunthill: a resident died in the AI attack
				// after the last run (3 Criminals: saved 10 % needs 28..30
				// residents, the save has 27).
				stale := filepath.Base(path) == "SAVEGAME.026" && c.Name == "Hunthill"
				if stale || foodRanSinceMotivation(s, p.ID, c.ID) || c.Motivation[2] != int32(100/(len(c.Wishes)+1)) {
					// ... or the wish set changed since the last run
					// (SAVEGAME.032 Hunthill, confirmed by 031). The saved
					// metrics are the original's cache from its last run; a
					// food tick since then changed the food stock
					// (SAVEGAME.057: food ran 6 ticks before the save,
					// motivation 38).
					continue
				}
				want, wantSpent := c.Motivation, c.MotivationSpent
				UpdateMotivation(s, p, c)
				if c.Motivation != want || c.MotivationSpent != wantSpent {
					t.Errorf("%s %s: motivation %v spent %d, saved %v %d", filepath.Base(path), c.Name,
						c.Motivation, c.MotivationSpent, want, wantSpent)
				}
				cities++
			}
		}
	}
	if cities == 0 {
		t.Fatal("no cities checked")
	}
}

// TestCityTasksReplay replays SAVEGAME.078 (tick 17) to SAVEGAME.077 (tick
// 532): ten motivation runs take the counter from 1 to 11 and one food tick
// leaves 4 residents' 0.8 food in the carry; both tasks are due when 077
// says. Food deliveries are not simulated, so stocks are not compared.
func TestCityTasksReplay(t *testing.T) {
	before, tables, odb := researchFixture(t, "SAVEGAME.078")
	after, _, _ := researchFixture(t, "SAVEGAME.077")
	w := NewWorld(before, testTiles(t))
	w.SetResearchTables(tables, odb)
	for w.GameTicks() < after.Ticks {
		w.sched.Step()
	}
	for _, st := range after.Scheduler.Tasks {
		switch st.Type {
		case assets.TaskFood:
			var ft *foodTask
			for _, f := range w.foodTasks {
				if f.owner.ID == st.Player && f.city.ID == st.City {
					ft = f
				}
			}
			if ft == nil {
				t.Fatalf("no food task for player %d", st.Player)
			}
			if want := math.Float32frombits(st.Value); ft.carry != want {
				t.Errorf("player %d food carry %v, want %v", st.Player, ft.carry, want)
			}
		case assets.TaskMotivation:
			var mt *motivationTask
			for _, m := range w.motivationTasks {
				if m.owner.ID == st.Player && m.city.ID == st.City {
					mt = m
				}
			}
			if mt == nil || mt.counter != int32(st.Value) {
				t.Errorf("player %d motivation counter %v, want %d", st.Player, mt, st.Value)
			}
		default:
			continue
		}
		found := false
		for b := range w.sched.buckets {
			for _, q := range w.sched.buckets[b] {
				if q.Type == st.Type && b == st.Bucket {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("type %d task of player %d not in bucket %d", st.Type, st.Player, st.Bucket)
		}
	}
}

// TestFoodTick covers on SAVEGAME.000's Joyshire (17 residents).
func TestFoodTick(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.000")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, _ := s.PlayerByID(0)
	c, _ := p.ActiveCity()
	c.FoodProduced, c.FoodProducedPrev = 3, 2
	c.Resources[4], c.Resources[6], c.Resources[7] = 12, 5, 5
	ft := &foodTask{city: c, owner: p, carry: 0.5}
	if w.runFood(ft) != foodPeriod {
		t.Fatal("period")
	}
	// 17 * 0.2 + 0.5 = 3.9: eat 3, carry 0.9.
	if c.FoodProducedPrev != 3 || c.FoodProduced != 0 || c.FoodProduction != 2.5 {
		t.Fatalf("production %d/%d %v", c.FoodProduced, c.FoodProducedPrev, c.FoodProduction)
	}
	if c.Resources[4] != 9 || math.Abs(float64(ft.carry)-0.9) > 1e-6 {
		t.Fatalf("food %d carry %v", c.Resources[4], ft.carry)
	}
	// 17 residents are below the 30 the luxury goods need.
	if c.Resources[6] != 5 || ft.luxury != [3]float32{} {
		t.Fatalf("luxury consumed below threshold: %d %v", c.Resources[6], ft.luxury)
	}
	c.Residents = 40 // own good needs 30, foreign ones 45 and 75
	ft.carry = 0
	w.runFood(ft)
	// carry 8.0 before eating: own luxury += 8 * 0.0625 = 0.5.
	if ft.luxury[0] != 0.5 || ft.luxury[1] != 0 || c.Resources[4] != 1 || ft.carry != 0 {
		t.Fatalf("luxury %v food %d carry %v", ft.luxury, c.Resources[4], ft.carry)
	}
	w.runFood(ft)
	if ft.luxury[0] != 0 || c.Resources[6] != 4 || c.Resources[4] != 0 {
		t.Fatalf("second tick luxury %v stock %d food %d", ft.luxury, c.Resources[6], c.Resources[4])
	}
}

// TestDecay covers the original's condition loss and house average.
func TestDecay(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.000")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, _ := s.PlayerByID(0)
	c, _ := p.ActiveCity()
	w.Decay(p, c)
	if c.Motivation[3] != 100 {
		t.Fatalf("healthy city house condition %d", c.Motivation[3])
	}
	hall := w.entity(uint16(c.BuildingSlots[assets.SlotTownHall][0]))
	hp := hall.HP
	c.Motivation[4] = 20
	w.Decay(p, c)
	if hall.HP != hp-4 || c.Motivation[3] >= 100 {
		t.Fatalf("decay: hp %d (was %d), condition %d", hall.HP, hp, c.Motivation[3])
	}
	c.Motivation[4] = 40
	w.Decay(p, c)
	if hall.HP != hp-6 {
		t.Fatalf("overall 40 must lose 2: hp %d", hall.HP)
	}
}

// foodRanSinceMotivation reports whether the city's food task (every 299
// ticks) last ran more recently than its motivation task (every 50).
func foodRanSinceMotivation(s *assets.Savegame, player, city int32) bool {
	since := map[int32]int{}
	for _, st := range s.Scheduler.Tasks {
		if st.Player != player || st.City != city {
			continue
		}
		switch st.Type {
		case assets.TaskFood:
			since[st.Type] = foodPeriod - s.Scheduler.Delay(st)
		case assets.TaskMotivation:
			since[st.Type] = motivationPeriod - s.Scheduler.Delay(st)
		}
	}
	f, okF := since[assets.TaskFood]
	m, okM := since[assets.TaskMotivation]
	return okF && okM && f < m
}
