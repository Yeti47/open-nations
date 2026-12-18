package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestSavegameBodiesAndScheduler checks the exact body walk, the scheduler
// block and the active-city resolution on every shipped save.
func TestSavegameBodiesAndScheduler(t *testing.T) {
	dir := saveDir(t)
	odb, err := LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "SAVEGAME.*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			s, err := LoadSavegameODB(path, odb)
			if err != nil {
				t.Fatal(err)
			}
			if s.bodyErr != nil {
				t.Fatalf("body walk: %v", s.bodyErr)
			}
			// one relation per faction pair, states 0..3.
			if r := s.Relations; r.Head != 3 || len(r.Pairs) != 3 {
				t.Fatalf("relations %+v", r)
			}
			for _, p := range s.Relations.Pairs {
				if p.A < 0 || p.A > 2 || p.B < 0 || p.B > 2 || p.A == p.B || p.State < 0 || p.State > 3 {
					t.Fatalf("relation %+v", p)
				}
			}
			// and the ring slot both advance once per tick from 0.
			if int32(s.Ticks%SchedulerSlots) != s.Scheduler.Slot {
				t.Fatalf("ticks %d mod 600 != slot %d", s.Ticks, s.Scheduler.Slot)
			}
			upkeep := map[int32]int32{} // city id -> sum of finished .odb +0xD4
			for _, e := range s.Entities {
				if !e.BodyDecoded {
					t.Fatalf("entity %d not body-decoded", e.ID)
				}
				if e.Kind != 1 {
					if e.BuildingState != -1 {
						t.Fatalf("entity %d kind %d has building state %d", e.ID, e.Kind, e.BuildingState)
					}
					continue
				}
				if e.BuildingState < BuildingInactive || e.BuildingState > BuildingFinished {
					t.Fatalf("building %d state %d", e.ID, e.BuildingState)
				}
				if e.Finished() {
					obj, _ := odb.At(e.Layer, e.Slot)
					upkeep[e.CityID] += obj.Upkeep
				}
			}
			for pi := range s.Players {
				p := &s.Players[pi]
				// Every live player has its income task, unless all its
				// cities were destroyed: SAVEGAME.044/046/002 keep player
				// 0's block with an unfounded city and none of its tasks.
				founded := len(p.Cities) == 0
				for _, c := range p.Cities {
					founded = founded || c.Founded
				}
				inc, ok := s.Scheduler.TaskFor(TaskIncome, p.ID)
				if !ok && !founded {
					continue
				}
				if !ok {
					t.Fatalf("player %d has no 0x2C income task", p.ID)
				}
				if d := s.Scheduler.Delay(inc); d < 1 || d > 299 {
					t.Fatalf("player %d income delay %d", p.ID, d)
				}
				if len(p.Cities) > 0 {
					if _, ok := p.ActiveCity(); !ok {
						t.Fatalf("player %d active city %d unresolved", p.ID, p.ActiveCityID)
					}
				}
				for ci := range p.Cities {
					c := p.Cities[ci]
					// crowding +0x4AC = 100 / (+0x4D0 + 1), where +0x4D0
					// counts the +0x4C4 wish set. It only runs for the
					// local human player; AI cities keep 100 even with
					// wishes (SAVEGAME.053/054/064/065). The wish set
					// changes between runs (on population changes), so the
					// saved value may count fewer wishes: SAVEGAME.032
					// Hunthill gained wish 8 after its last run (100), 031
					// has the next run (50).
					if !p.AI && !crowdingFromFewerWishes(c.Motivation[2], len(c.Wishes)) {
						t.Fatalf("city %q crowding %d with %d wishes", c.Name, c.Motivation[2], len(c.Wishes))
					}
					for _, w := range c.Wishes {
						if w >= 62 {
							t.Fatalf("city %q wish slot %d", c.Name, w)
						}
					}
					// The original keep +0x4A0 equal to the upkeep of
					// the city's finished buildings.
					if c.StandingCharges != upkeep[c.ID] {
						t.Fatalf("city %q +0x4A0 = %d, finished upkeep %d", c.Name, c.StandingCharges, upkeep[c.ID])
					}
					for slot, ids := range c.BuildingSlots {
						for _, id := range ids {
							// Buildings are filed under their own .odb slot;
							// units can be filed under a role slot (12
							// Criminal, 27 for a Transporter in 079).
							e, ok := s.EntityByID(uint16(id))
							if !ok || e.CityID != c.ID || (e.Kind == 1 && e.Slot != slot) {
								t.Fatalf("city %q slot %d lists entity %d (%+v)", c.Name, slot, id, e)
							}
						}
					}
				}
			}
		})
	}
}

// TestSavegameIncomeSchedule pins the SAVEGAME.078 -> 077 pair: the income
// task fires at tick 300 and is re-queued 299 ticks later at 599.
func TestSavegameIncomeSchedule(t *testing.T) {
	dir := saveDir(t)
	for _, tc := range []struct {
		name         string
		ticks, delay int
	}{{"SAVEGAME.078", 17, 283}, {"SAVEGAME.077", 532, 67}} {
		s, err := LoadSavegame(filepath.Join(dir, tc.name))
		if err != nil {
			t.Fatal(err)
		}
		inc, ok := s.Scheduler.TaskFor(TaskIncome, 0)
		if !ok || int(s.Ticks) != tc.ticks || s.Scheduler.Delay(inc) != tc.delay {
			t.Fatalf("%s: ticks=%d income=%+v delay=%d", tc.name, s.Ticks, inc, s.Scheduler.Delay(inc))
		}
	}
}

// crowdingFromFewerWishes reports whether crowding is 100/(k+1) for some
// k <= wishes.
func crowdingFromFewerWishes(crowding int32, wishes int) bool {
	for k := 0; k <= wishes; k++ {
		if crowding == int32(100/(k+1)) {
			return true
		}
	}
	return false
}
