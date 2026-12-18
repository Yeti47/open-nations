package sim

import (
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// transporterJobDiff counts the Transporters of after whose +0x78 differs
// in the replayed world.
func transporterJobDiff(t *testing.T, beforeName, afterName string, seed uint32) (diff, total int) {
	t.Helper()
	after, _, _ := researchFixture(t, afterName)
	w, before := huntingWorld(t, beforeName, seed)
	replayTo(w, after)
	for _, ae := range after.Entities {
		if ae.Kind != 0 || ae.Slot != SlotTransporter || !ae.Active {
			continue
		}
		pe, ok := before.EntityByID(ae.ID)
		if !ok {
			continue
		}
		total++
		if pe.Unit.Job != ae.Unit.Job {
			diff++
		}
	}
	return diff, total
}

// TestIdleDispatchCounters replays the idle-Transporter task 0x03 over
// save pairs of one session. 036 → 035 (two runs, no stroll target
// finished yet): the 16 Transporters idle once count up to 3; one counter
// differs on every seed (the original's in-memory list +0x4D4 is not
// saved). 049 → 048 → 047: every counter, wanderers (-1) included, on
// every seed.
func TestIdleDispatchCounters(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		max           int
	}{
		{"SAVEGAME.036", "SAVEGAME.035", 1},
		{"SAVEGAME.049", "SAVEGAME.048", 0},
		{"SAVEGAME.048", "SAVEGAME.047", 0},
	} {
		for seed := uint32(1); seed <= 9; seed++ {
			diff, total := transporterJobDiff(t, tc.before, tc.after, seed)
			if total == 0 || diff > tc.max {
				t.Errorf("%s → %s seed %d: %d of %d Transporter +0x78 differ, want at most %d",
					tc.before, tc.after, seed, diff, total, tc.max)
			}
		}
	}
}

// TestIdleDispatchSendsStroller (049, human player 1, city 2): a Transporter idle for a second run is
// sent on an approach (0x07, not a player order) to one of the city's
// stroll targets and marked +0x78 = -1; a non-Transporter is dropped from
// +0x4D4 and a unit with +0x78 == -1 is left alone.
func TestIdleDispatchSendsStroller(t *testing.T) {
	for seed := uint32(1); seed <= 9; seed++ {
		w, s := huntingWorld(t, "SAVEGAME.049", seed)
		var st assets.SchedTask
		for _, x := range s.Scheduler.Tasks {
			if x.Type == TaskIdleDispatch {
				st = x
			}
		}
		p, _ := s.PlayerByID(int(st.Player))
		c, _ := p.CityByID(st.City)
		key := cityKey{p.ID, c.ID}
		var free []uint16 // Transporters outside with no task
		for _, id := range c.BuildingSlots[SlotTransporter] {
			if u := w.entity(uint16(id)); u != nil && u.Unit.Task == -1 && u.Unit.Target == -1 {
				free = append(free, u.ID)
			}
		}
		if len(free) == 0 {
			t.Fatal("049: no free Transporter")
		}
		idle := free[0]
		// A settled wanderer (+0x78 == -1): any other Transporter, made
		// task-free for the run.
		var settled uint16
		for _, id := range c.BuildingSlots[SlotTransporter] {
			if uint16(id) != idle {
				settled = uint16(id)
				break
			}
		}
		su := w.entity(settled)
		su.Unit.Task, su.Unit.Target, su.Unit.Job = -1, -1, -1
		w.entity(idle).Unit.Job = 1
		var builder uint16 // any non-Transporter unit
		for _, e := range s.Entities {
			if e.Kind == 0 && e.Owner == p.ID && e.Slot != SlotTransporter && e.Active {
				builder = e.ID
				break
			}
		}
		w.avail[key] = []uint16{builder, idle}
		w.avail[key] = append(w.avail[key], settled)
		targets := append(append(append(w.strollTargets(c, slotDwelling), w.strollTargets(c, slotLargeDwell)...),
			w.strollTargets(c, slotWarriors)...), w.strollTargets(c, slotTheater)...)
		if len(targets) == 0 {
			t.Fatal("049: no stroll targets")
		}
		if d := w.runIdleDispatch(p, c); d != idlePeriod {
			t.Fatalf("run returned %d", d)
		}
		if slices.Contains(w.avail[key], builder) {
			t.Fatal("non-Transporter kept in +0x4D4")
		}
		if w.entity(settled).Unit.Task != -1 {
			t.Fatal("a unit with +0x78 == -1 was sent")
		}
		u := w.entity(idle)
		ao := w.approaches[idle]
		if ao == nil {
			// The drawn list was empty: the counter keeps growing.
			if u.Unit.Job != 2 || u.Unit.Task != -1 {
				t.Fatalf("seed %d: unsent unit job %d task %d", seed, u.Unit.Job, u.Unit.Task)
			}
			continue
		}
		if u.Unit.Job != -1 || u.Unit.Task != ao.task.ID || ao.task.Order || !slices.Contains(targets, ao.target) {
			t.Fatalf("seed %d: job %d task %d order %v target %d", seed, u.Unit.Job, u.Unit.Task, ao.task.Order, ao.target)
		}
		if w.topType(idle) != 0x07 {
			t.Fatalf("seed %d: top task %#x", seed, w.topType(idle))
		}
		return
	}
	t.Fatal("no seed sent the Transporter")
}
