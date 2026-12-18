package sim

import (
	"slices"
	"testing"
)

// aiCityCheck names a city of after whose fields must replay exactly.
type aiCityCheck struct {
	player, city int32
	food, slider bool // Resources[4] and +0x60; the research slider +0x40
}

// TestAIEconomyReplays runs the AI cities' 0x33 over save pairs of one
// session on seeds 1..9: the food the phase-0 fallback books without a
// unit (+2 to the stock and +0x60) and the research slider of the
// original match the saves where the port's economy is otherwise exact;
// every task ends in the saved phase with the saved unit lists. (071 →
// 070 is left out: its phase 1 claims a newborn Transporter whose id and
// birth tick the port does not share.)
func TestAIEconomyReplays(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		cities        []aiCityCheck
	}{
		{"SAVEGAME.078", "SAVEGAME.077", []aiCityCheck{{0, 0, true, true}, {1, 1, true, true}}},
		{"SAVEGAME.031", "SAVEGAME.029", []aiCityCheck{{0, 0, true, true}, {1, 1, false, true}}},
		// City 4's slider is not checked: right after the load player 1's
		// planner reads the loaded +0x13C (the controller quotas, the
		// quirk) as military wants and orders a Saboteur (300 gold) the
		// continuous session that wrote 028 never did, so the slider's
		// gold band differs (aiplanner_test.go).
		{"SAVEGAME.029", "SAVEGAME.028", []aiCityCheck{{0, 0, false, true}, {1, 4, true, false}}},
		{"SAVEGAME.049", "SAVEGAME.048", nil},
	} {
		after, _, _ := researchFixture(t, tc.after)
		for seed := uint32(1); seed <= 9; seed++ {
			w, before := huntingWorld(t, tc.before, seed)
			if len(w.aiEconomies) == 0 {
				t.Fatalf("%s: no 0x33 restored", tc.before)
			}
			replayTo(w, after)
			for _, cc := range tc.cities {
				ap, _ := after.PlayerByID(int(cc.player))
				ac, _ := ap.CityByID(cc.city)
				bp, _ := before.PlayerByID(int(cc.player))
				bc, _ := bp.CityByID(cc.city)
				if cc.food && (bc.Resources[resFood] != ac.Resources[resFood] || bc.FoodProduced != ac.FoodProduced) {
					t.Errorf("%s → %s seed %d city %d: food %d/+0x60 %d, saved %d/%d", tc.before, tc.after, seed,
						cc.city, bc.Resources[resFood], bc.FoodProduced, ac.Resources[resFood], ac.FoodProduced)
				}
				if cc.slider && bc.ResearchRate != ac.ResearchRate {
					t.Errorf("%s → %s seed %d city %d: research slider %d, saved %d", tc.before, tc.after, seed,
						cc.city, bc.ResearchRate, ac.ResearchRate)
				}
			}
			for _, st := range after.Scheduler.Tasks {
				if st.Type != TaskAIEconomy {
					continue
				}
				i := slices.IndexFunc(w.aiEconomies, func(e *aiEconomy) bool { return e.task.ID == st.ID })
				if i < 0 {
					t.Errorf("%s: 0x33 %d missing", tc.before, st.ID)
					continue
				}
				e := w.aiEconomies[i]
				same := e.phase == st.AIEconomy.Phase
				for k, l := range st.AIEconomy.Lists {
					var want []uint16
					for _, id := range l {
						want = append(want, uint16(id))
					}
					same = same && slices.Equal(want, e.lists[k])
				}
				if !same {
					t.Errorf("%s → %s seed %d: 0x33 %d phase %d lists %v, saved %d %v", tc.before, tc.after, seed,
						st.ID, e.phase, e.lists, st.AIEconomy.Phase, st.AIEconomy.Lists)
				}
			}
		}
	}
}

// TestAIFoodFallback: phase 0 with empty Hunter and Transporter lists
// finds nothing (returns at once) and books +2 food and +2 +0x60, capped
// at the storage cap; claimed units are marked +0x48 = 0x33 by phase 1.
func TestAIFoodFallback(t *testing.T) {
	w, _ := huntingWorld(t, "SAVEGAME.078", 1)
	e := w.aiEconomies[0]
	c := e.city
	e.phase = 0
	food, fp := c.Resources[resFood], c.FoodProduced
	e.run()
	if c.Resources[resFood] != min(food+2, c.StorageCap) || c.FoodProduced != fp+2 || e.phase != 1 {
		t.Fatalf("food %d→%d, +0x60 %d→%d, phase %d", food, c.Resources[resFood], fp, c.FoodProduced, e.phase)
	}
	c.Resources[resFood] = c.StorageCap - 1
	e.phase = 0
	e.run()
	if c.Resources[resFood] != c.StorageCap-1 {
		t.Fatal("refilled within 5 of the cap")
	}
	e.phase = 1
	e.run()
	for _, l := range e.lists {
		for _, id := range l {
			if u := w.entity(id); u.Unit.Mode != aiUnitMark {
				t.Errorf("listed unit %d has +0x48 = %#x", id, u.Unit.Mode)
			}
		}
	}
}
