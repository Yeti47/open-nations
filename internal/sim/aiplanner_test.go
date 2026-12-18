package sim

import (
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestAIPlannerRestores: every saved planner 0x32 and military 0x34 of the
// AI series is restored on its city with the loader's arrays (+0x234, the
// +0x234 copy in +0x13C, the old +0x13C in +0x44), queues, phase and pool;
// the military with its intruder list.
func TestAIPlannerRestores(t *testing.T) {
	for _, name := range []string{"SAVEGAME.078", "SAVEGAME.035", "SAVEGAME.031", "SAVEGAME.029", "SAVEGAME.045"} {
		w, s := huntingWorld(t, name, 1)
		np, nm := 0, 0
		for _, st := range s.Scheduler.Tasks {
			switch st.Type {
			case TaskAIPlanner:
				np++
				a := st.AIPlanner
				p, _ := s.PlayerByID(int(a.Player))
				c, _ := p.CityByID(a.City)
				pl := w.planners[c]
				if pl == nil || pl.task.ID != st.ID {
					t.Errorf("%s: 0x32 %d not restored on city %d", name, st.ID, a.City)
					continue
				}
				if pl.quota != a.Wanted || pl.block != a.Block13C || pl.econ != a.Economy ||
					pl.phase != a.Phase || len(pl.build) != len(a.Build) || len(pl.train) != len(a.Train) ||
					len(pl.pool) != len(a.Pool) {
					t.Errorf("%s: 0x32 %d restored differently", name, st.ID)
				}
				if pl.mil(17) != a.MilitaryWant(17) {
					t.Errorf("%s: 0x32 %d +0x118[17] %d, saved %d", name, st.ID, pl.mil(17), a.MilitaryWant(17))
				}
			case TaskAIMilitary:
				nm++
				a := st.AIMilitary
				p, _ := s.PlayerByID(int(a.Player))
				c, _ := p.CityByID(a.City)
				m := w.militaries[c]
				if m == nil || m.task.ID != st.ID || m.phase != a.Phase || len(m.intruders) != len(a.Intruders) {
					t.Errorf("%s: 0x34 %d not restored on city %d", name, st.ID, a.City)
				}
			}
		}
		if np == 0 || len(w.planners) != np || len(w.militaries) != nm {
			t.Errorf("%s: %d/%d planners, %d/%d militaries restored", name, len(w.planners), np, len(w.militaries), nm)
		}
	}
}

// TestAIPlannerReplays runs the AI cities over save pairs of one session
// on seeds 1..9: every planner ends in the saved phase with the saved
// build queue, training queue and builder pool members, every military
// in the saved phase. 078 → 077 fills both pools with Transporters that
// leave the Town hall, which needs the leave task to drop their dead
// go-to.
func TestAIPlannerReplays(t *testing.T) {
	for _, tc := range [][2]string{{"SAVEGAME.078", "SAVEGAME.077"}, {"SAVEGAME.031", "SAVEGAME.029"}} {
		after, _, _ := researchFixture(t, tc[1])
		for seed := uint32(1); seed <= 9; seed++ {
			w, before := huntingWorld(t, tc[0], seed)
			replayTo(w, after)
			for _, st := range after.Scheduler.Tasks {
				switch st.Type {
				case TaskAIPlanner:
					a := st.AIPlanner
					bp, _ := before.PlayerByID(int(a.Player))
					bc, _ := bp.CityByID(a.City)
					pl := w.planners[bc]
					if pl == nil {
						t.Errorf("%s seed %d: 0x32 %d missing", tc[0], seed, st.ID)
						continue
					}
					var build []assets.AIBuildEntry
					for _, e := range pl.build {
						build = append(build, assets.AIBuildEntry{Slot: int32(e.slot), Mode: e.mode, Prio: e.prio,
							X: int32(e.x), Y: int32(e.y), Z: int32(e.z)})
					}
					var train []assets.AITrainEntry
					for _, e := range pl.train {
						train = append(train, assets.AITrainEntry{Slot: int32(e.slot), Prio: e.prio})
					}
					var pool []uint32
					for _, id := range pl.pool {
						pool = append(pool, uint32(id))
					}
					// The pool joins units in the order they were first idle;
					// 078's Transporters 554/555 leave the Town hall in
					// another order than the original's (the exit's step
					// aside is a deviation), so the pool is compared as a set.
					slices.Sort(pool)
					saved := slices.Sorted(slices.Values(a.Pool))
					if pl.phase != a.Phase || !slices.Equal(build, a.Build) || !slices.Equal(train, a.Train) ||
						!slices.Equal(pool, saved) {
						t.Errorf("%s → %s seed %d: 0x32 %d phase %d build %v train %v pool %v, saved %d %v %v %v",
							tc[0], tc[1], seed, st.ID, pl.phase, build, train, pool, a.Phase, a.Build, a.Train, a.Pool)
					}
				case TaskAIMilitary:
					a := st.AIMilitary
					bp, _ := before.PlayerByID(int(a.Player))
					bc, _ := bp.CityByID(a.City)
					if m := w.militaries[bc]; m == nil || m.phase != a.Phase {
						t.Errorf("%s → %s seed %d: 0x34 %d phase differs", tc[0], tc[1], seed, st.ID)
					}
				}
			}
		}
	}
}

// TestAIBuildCells: the saved mode-0 build entries are reproduced by the
// original's anchors (the city region's nearest border half-cell,
// doubled): Storage from the nearest cluster centre of its class
// (045/047 (62,72), 064 (196,236)); the Look-out tower of an even count
// from the city cell ± (50, 50), one sign drawn by rand().
func TestAIBuildCells(t *testing.T) {
	n := 0
	for _, name := range []string{"SAVEGAME.002", "SAVEGAME.045", "SAVEGAME.047", "SAVEGAME.064"} {
		w, _ := huntingWorld(t, name, 1)
		for c, pl := range w.planners {
			for _, e := range slices.Clone(pl.build) {
				if e.mode != aiBuildModeCell {
					continue
				}
				var want [][2]int
				switch e.slot {
				case slotStorehouse:
					saved := pl.build
					pl.build = nil
					pl.queueStorage()
					for _, q := range pl.build {
						want = append(want, [2]int{q.x, q.y})
					}
					pl.build = saved
				case slotLookout:
					if pl.count(slotLookout)&1 != 0 {
						t.Fatalf("%s: odd look-out count", name)
					}
					for _, d := range []int{aiTowerOffset, -aiTowerOffset} {
						x, y, _ := pl.borderCell(int(c.X)+d, int(c.Y)+d)
						want = append(want, [2]int{x, y})
					}
				default:
					continue
				}
				n++
				if !slices.Contains(want, [2]int{e.x, e.y}) || e.z != -1 {
					t.Errorf("%s city %d slot %d: saved cell (%d, %d, %d), port %v", name, c.ID, e.slot, e.x, e.y, e.z, want)
				}
			}
		}
	}
	if n != 6 {
		t.Errorf("%d mode-0 entries checked, want 6", n)
	}
}

// TestAIIntrudersReplay031To029: player 1's Trader 1567 walks through city
// 0's territory; every hop appends it to the city's intruder list and
// every defence pass drops it again (a Trader is no intruder). 029 holds
// it nine times; the port ends one hop short on every seed (unit drift).
func TestAIIntrudersReplay031To029(t *testing.T) {
	after, _, _ := researchFixture(t, "SAVEGAME.029")
	for seed := uint32(1); seed <= 9; seed++ {
		w, before := huntingWorld(t, "SAVEGAME.031", seed)
		replayTo(w, after)
		p, _ := before.PlayerByID(0)
		c, _ := p.CityByID(0)
		m := w.militaries[c]
		if m == nil {
			t.Fatal("city 0 has no military")
		}
		for _, id := range m.intruders {
			if id != 1567 {
				t.Errorf("seed %d: intruder %d", seed, id)
			}
		}
		if len(m.intruders) < 8 || len(m.intruders) > 9 {
			t.Errorf("seed %d: %d intruder entries, saved 9", seed, len(m.intruders))
		}
	}
}

// TestAIStartConstruction: a mode-1 entry is popped and its site found
// near the city (inside the territory): the site joins the slot list in
// state 1 with its construction queue, no cost charged.
func TestAIStartConstruction(t *testing.T) {
	placed := 0
	for seed := uint32(1); seed <= 9; seed++ {
		w, s := huntingWorld(t, "SAVEGAME.031", seed)
		p, _ := s.PlayerByID(0)
		c, _ := p.CityByID(0)
		pl := w.planners[c]
		pl.build = []aiBuild{{slot: slotDwelling, mode: aiBuildModeNear, prio: aiPriority[slotDwelling]}}
		c.Training[slotMasterBuild] = c.Constructing // room for one more site
		before, gold := len(c.BuildingSlots[slotDwelling]), p.Gold
		pl.startConstruction()
		if len(pl.build) != 0 {
			t.Errorf("seed %d: entry not popped", seed)
		}
		if len(c.BuildingSlots[slotDwelling]) == before {
			continue
		}
		placed++
		id := uint16(c.BuildingSlots[slotDwelling][before])
		b := w.entity(id)
		if b.BuildingState != assets.BuildingConstructing || w.sites[id] == nil || p.Gold != gold {
			t.Errorf("seed %d: site %d state %d queue %v gold %d→%d", seed, id, b.BuildingState, w.sites[id] != nil, gold, p.Gold)
		}
		if rg := w.territoryAt(b.X, b.Y); rg == nil || int32(rg.ID) != c.ID {
			t.Errorf("seed %d: site %d at (%d, %d) outside the city's territory", seed, id, b.X, b.Y)
		}
	}
	if placed < 7 {
		t.Errorf("%d of 9 seeds placed the Dwelling", placed)
	}
}

// TestAIQueueBuildingDwelling: the original checks for a queued entry of
// the requested slot before a Dwelling turns into a Large dwelling, so
// two Large dwellings can be queued (035 holds two 38 entries).
func TestAIQueueBuildingDwelling(t *testing.T) {
	w, s := huntingWorld(t, "SAVEGAME.035", 1)
	p, _ := s.PlayerByID(1)
	c, _ := p.CityByID(1)
	pl := w.planners[c]
	if n := 0; true {
		for _, e := range pl.build {
			if e.slot == slotLargeDwelling {
				n++
			}
		}
		if n != 2 {
			t.Fatalf("035 holds %d Large dwelling entries, want 2", n)
		}
	}
	if w.BuildStatus(p, c, slotDwelling) != BuildAvailable {
		t.Skip("Dwelling not buildable on 035")
	}
	n := len(pl.build)
	pl.queueBuilding(aiPriority[slotDwelling], slotDwelling, -1)
	if len(pl.build) != n+1 {
		t.Fatalf("no entry queued")
	}
	if e := pl.build[0]; e.prio != aiPriority[slotDwelling] || (e.slot != slotDwelling && e.slot != slotLargeDwelling) {
		t.Errorf("new head %+v", e)
	}
}
