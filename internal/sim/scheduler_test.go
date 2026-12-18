package sim

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestSchedulerRingSemantics(t *testing.T) {
	s := NewScheduler(598, 1000)
	var order []string
	mk := func(name string, ret int) *Task {
		return &Task{Run: func() int { order = append(order, name); return ret }}
	}
	a, b := mk("a", 0), mk("b", 5)
	// Both land in bucket 598+2-600 = 0 (one wrap); a first in list order.
	s.Schedule(a, 2)
	s.Schedule(b, 2)
	if d, ok := s.Due(a); !ok || d != 3 {
		t.Fatalf("due(a) = %d,%v, want 3", d, ok)
	}
	for i := 0; i < 3; i++ {
		s.Step()
	}
	// The run loop pops the tail first (LIFO within a bucket).
	if len(order) != 2 || order[0] != "b" || order[1] != "a" {
		t.Fatalf("run order %v, want [b a]", order)
	}
	if s.Slot != 1 || s.Ticks != 1003 {
		t.Fatalf("slot %d ticks %d, want 1 1003", s.Slot, s.Ticks)
	}
	// a returned 0 and is gone; b re-queued 5 ticks after its bucket.
	if _, ok := s.Due(a); ok {
		t.Fatal("finished task still queued")
	}
	if d, ok := s.Due(b); !ok || d != 5 {
		t.Fatalf("due(b) = %d,%v, want 5", d, ok)
	}

	// A parked task (+0x04 != 0) is not run and polls every +0x04 ticks.
	s2 := NewScheduler(0, 0)
	runs := 0
	p := &Task{Override: 3, Run: func() int { runs++; return 10 }}
	s2.Schedule(p, 1)
	for i := 0; i < 7; i++ {
		s2.Step()
	}
	if runs != 0 {
		t.Fatalf("parked task ran %d times", runs)
	}
	p.Override = 0
	for i := 0; i < 3; i++ {
		s2.Step()
	}
	if runs != 1 {
		t.Fatalf("unparked task ran %d times, want 1", runs)
	}
	// A dead task is deleted when popped.
	d := &Task{Dead: true, Run: func() int { t.Fatal("dead task ran"); return 1 }}
	s2.Schedule(d, 0) // the bucket the next Step drains
	s2.Step()
	if _, ok := s2.Due(d); ok {
		t.Fatal("dead task still queued")
	}
}

func TestAddGoldClamps(t *testing.T) {
	p := &assets.PlayerState{Gold: 5}
	AddGold(p, -9)
	if p.Gold != 0 {
		t.Fatalf("gold %d, want 0", p.Gold)
	}
	AddGold(p, 21)
	if p.Gold != 21 {
		t.Fatalf("gold %d, want 21", p.Gold)
	}
}

// TestIncomeTickDifferential replays SAVEGAME.078 (tick 17, gold 300) with
// the restored scheduler to tick 532 and compares with SAVEGAME.077, saved
// later in the same game: one income tick at tick 300 gives both cities
// 4*7 - 7 = +21, the city-less player 2 stays at 300, and the next income
// run is due 67 ticks after 532 (tick 599).
func TestIncomeTickDifferential(t *testing.T) {
	dir := testdata.EN("Savegames")
	before, err := assets.LoadSavegame(filepath.Join(dir, "SAVEGAME.078"))
	if err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	after, err := assets.LoadSavegame(filepath.Join(dir, "SAVEGAME.077"))
	if err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	w := NewWorld(before, testTiles(t))
	if w.GameTicks() != 17 {
		t.Fatalf("restored ticks %d, want 17", w.GameTicks())
	}
	for w.GameTicks() < after.Ticks {
		w.sched.Step()
	}
	for _, pa := range after.Players {
		pb, ok := before.PlayerByID(int(pa.ID))
		if !ok {
			t.Fatalf("player %d missing", pa.ID)
		}
		if pb.Gold != pa.Gold {
			t.Errorf("player %d gold %d, want %d", pa.ID, pb.Gold, pa.Gold)
		}
		inc, ok := after.Scheduler.TaskFor(assets.TaskIncome, pa.ID)
		if !ok {
			t.Fatalf("077 player %d has no income task", pa.ID)
		}
		if d, ok := w.TaskDue(assets.TaskIncome, pa.ID); !ok || d != after.Scheduler.Delay(inc) {
			t.Errorf("player %d income due %d,%v, want %d", pa.ID, d, ok, after.Scheduler.Delay(inc))
		}
	}
	// The tick left the original's caches on the cities.
	p0, _ := before.PlayerByID(0)
	if c := p0.Cities[0]; c.Income != 28 || c.StandingCharges != 7 {
		t.Errorf("Joyshire caches income=%d charges=%d, want 28/7", c.Income, c.StandingCharges)
	}
}

// TestIdleTransportersRealSaves checks the original's rule stays within the
// city's Transporter list on every shipped save and pins SAVEGAME.000.
func TestIdleTransportersRealSaves(t *testing.T) {
	dir := testdata.EN("Savegames")
	paths, _ := filepath.Glob(filepath.Join(dir, "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	for _, path := range paths {
		s, err := assets.LoadSavegame(path)
		if err != nil {
			t.Fatal(err)
		}
		for pi := range s.Players {
			p := &s.Players[pi]
			for ci := range p.Cities {
				c := p.Cities[ci]
				n := IdleTransporters(s, p, c)
				if n < 0 || n > len(c.BuildingSlots[SlotTransporter]) {
					t.Fatalf("%s %s: %d idle of %d", path, c.Name, n, len(c.BuildingSlots[SlotTransporter]))
				}
				if filepath.Base(path) == "SAVEGAME.000" && (n != 6 || len(c.BuildingSlots[SlotTransporter]) != 9) {
					t.Fatalf("Joyshire idle %d of %d, want 6 of 9", n, len(c.BuildingSlots[SlotTransporter]))
				}
			}
		}
	}
}
