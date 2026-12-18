package sim

import (
	"slices"
	"testing"
)

// TestUnitDriftCleanPairs replays the hands-off VM pairs 031 → 029 (170
// ticks) and 029 → 028 (186 ticks, both 2026-12-02, no input) and counts
// the human player's units whose cell or building differs from the later
// save. Before the original's pathfinder, move timing and push were ported
// it was 17 and 10 of 47. The world has the weapon table: without it every
// saved attack failed at once, the AI wave's Hunters stood idle on the
// roads and got pushed aside, and nobody fled (earlier bounds 12 and 6
// were measured that way). What remains on 029 → 028 (20, 30, 35, 195,
// 1520, 1623, 1531 one hop short, the seed-sensitive 1634) follows from
// two causes: the wave's target set is ordered by address in the original
// (Long-bow 12 shoots civilian 30, which flees; the port's 12 picks 206),
// and transport timing (one dispatcher pass gives 35/1623 carries from
// Storehouse 1393 and 1520 a gather in the original, so a carrier stood
// queued at Town hall 1338). The bounds catch regressions.
//
// rand() is not saved (the original seeds it from time()), and planting
// (0x21) picks its cells with it, so a single seed's count moves by ±2
// whenever a ported routine draws one more number. The bound applies to
// the median over seeds 1..9.
func TestUnitDriftCleanPairs(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		max           int
	}{
		{"SAVEGAME.031", "SAVEGAME.029", 11},
		{"SAVEGAME.029", "SAVEGAME.028", 7},
	} {
		var diffs []int
		for seed := uint32(1); seed <= 9; seed++ {
			units, diff := driftCount(t, tc.before, tc.after, seed)
			if units != 47 {
				t.Fatalf("%s → %s: %d units, want 47", tc.before, tc.after, units)
			}
			diffs = append(diffs, diff)
		}
		sorted := slices.Sorted(slices.Values(diffs))
		if m := sorted[len(sorted)/2]; m > tc.max {
			t.Errorf("%s → %s: median %d of 47 units differ (seeds 1..9: %v), want at most %d",
				tc.before, tc.after, m, diffs, tc.max)
		}
	}
}

// driftCount replays before to after's tick with rand() seeded and
// returns the human player's units and how many differ.
func driftCount(t *testing.T, before, after string, seed uint32) (units, diff int) {
	want, _, _ := researchFixture(t, after)
	w := attackedWorld(t, before)
	w.Seed(seed)
	for w.sched.Ticks < want.Ticks {
		w.Update(TickSeconds)
	}
	for _, we := range want.Entities {
		if we.Kind != 0 || !we.BodyDecoded || we.Owner != 2 {
			continue
		}
		units++
		e := w.entity(we.ID)
		if e == nil || e.X != we.X || e.Y != we.Y || e.Unit.Target != we.Unit.Target {
			diff++
		}
	}
	return units, diff
}
