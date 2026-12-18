package sim

import (
	"math"
	"testing"
)

// TestSetSpeed pins the original: period = percent*95/100 ms with integer
// division (F5/F6/F7 = 95/47/23 ms), counted in scheduler ticks per second.
func TestSetSpeed(t *testing.T) {
	for _, c := range []struct{ percent, ms int }{{Speed100, 95}, {Speed50, 47}, {Speed25, 23}} {
		w, _ := testWorld(8, nil)
		if w.SpeedMS() != 95 {
			t.Fatalf("default period %d ms, want 95", w.SpeedMS())
		}
		w.SetSpeed(c.percent)
		if w.SpeedMS() != c.ms {
			t.Fatalf("speed %d: period %d ms, want %d", c.percent, w.SpeedMS(), c.ms)
		}
		want := int64(10000 / c.ms) // ticks in ten seconds
		for i := 0; i < 10000; i++ {
			w.Update(0.001)
		}
		if got := w.Tick(); got < want-1 || got > want {
			t.Errorf("speed %d: %d ticks in 10 s, want %d", c.percent, got, want)
		}
	}
}

// TestSpeedChangeKeepsClockMonotone: the animation clock (the port's
// GetTickCount) must advance with real time through a speed change.
func TestSpeedChangeKeepsClockMonotone(t *testing.T) {
	w, _ := testWorld(8, nil)
	prev, total := w.Clock(), 0.0
	for i := 0; i < 600; i++ {
		switch i {
		case 100:
			w.SetSpeed(Speed25)
		case 300:
			w.SetSpeed(Speed50)
		case 450:
			w.SetSpeed(Speed100)
		}
		w.Update(0.01)
		total += 0.01
		if c := w.Clock(); c < prev {
			t.Fatalf("clock went back at step %d: %v < %v", i, c, prev)
		} else {
			prev = c
		}
	}
	if math.Abs(prev-total) > 0.011 {
		t.Errorf("clock %.3f s after %.3f s of updates", prev, total)
	}
}

// TestClockStepPeriod: on a 15.625 ms host clock the tick is the smallest
// multiple of the step above the nominal period (109.375 / 62.5 / 31.25 ms,
// measured in TestGameSpeedVM), while SpeedMS stays nominal for the display
// durations.
func TestClockStepPeriod(t *testing.T) {
	for _, c := range []struct {
		percent int
		nominal int
		real    float64
	}{{Speed100, 95, 109.375}, {Speed50, 47, 62.5}, {Speed25, 23, 31.25}} {
		w, _ := testWorld(8, nil)
		w.SetClockStep(ClockStepMS)
		w.SetSpeed(c.percent)
		if w.SpeedMS() != c.nominal {
			t.Errorf("speed %d: nominal %d ms, want %d", c.percent, w.SpeedMS(), c.nominal)
		}
		if got := w.RealPeriodMS(); got != c.real {
			t.Errorf("speed %d: real period %v ms, want %v", c.percent, got, c.real)
		}
		for i := 0; i < 10000; i++ {
			w.Update(0.001)
		}
		want := int64(10000 / c.real)
		if got := w.Tick(); got < want-1 || got > want {
			t.Errorf("speed %d: %d ticks in 10 s, want %d", c.percent, got, want)
		}
	}
	// the default world, before any call, keeps the ideal clock
	w, _ := testWorld(8, nil)
	if got := w.RealPeriodMS(); got != 95 {
		t.Errorf("ideal clock period %v ms, want 95", got)
	}
	// 15.625 is also the default of a 100% game started at the clock step
	w.SetClockStep(ClockStepMS)
	if got := w.RealPeriodMS(); got != 109.375 {
		t.Errorf("default period on the 15.625 ms clock %v ms, want 109.375", got)
	}
}
