package main

import (
	"testing"
	"time"
)

// TestGoldCounterSteps follows the original's gold counter: from the constructor's -1 the
// first 0x3F (load) jumps to within 5000, then steps by 1000/100/50/10/5/1
// as the distance shrinks; the chest opens while counting and closes on
// arrival.
func TestGoldCounterSteps(t *testing.T) {
	c := newGoldCounter()
	t0 := time.Unix(0, 0)
	c.step(t0)
	if c.text != "" || c.state != 0 || c.chest.frame(t0) != 0 {
		t.Fatalf("no event: text %q state %d", c.text, c.state)
	}
	c.setTarget(12345)
	var seen []int
	for i := 0; i < 100 && c.shown != c.target; i++ {
		c.step(t0)
		seen = append(seen, c.shown)
	}
	// d 5000 -> 1000 by 100 (40), -> 100 by 50 (18), -> 50 by 10 (5),
	// -> 10 by 5 (8), -> 0 by 1 (10), after the jump to target-5000.
	if len(seen) != 82 || seen[0] != 7345 || seen[1] != 7445 || seen[40] != 11345 ||
		seen[41] != 11395 || seen[58] != 12245 || seen[63] != 12295 || seen[71] != 12335 || seen[81] != 12345 {
		t.Fatalf("steps (%d) %v", len(seen), seen)
	}
	if c.text != "12345" || c.state != 1 {
		t.Fatalf("text %q state %d", c.text, c.state)
	}
	// Opening: 5 frames per second from 0, held at 6.
	for ms, f := range map[int]int{0: 0, 199: 0, 200: 1, 1000: 5, 1200: 6, 5000: 6} {
		if got := c.chest.frame(t0.Add(time.Duration(ms) * time.Millisecond)); got != f {
			t.Errorf("open at %d ms = %d, want %d", ms, got, f)
		}
	}
	t1 := t0.Add(10 * time.Second)
	c.step(t1) // arrived: close (once, reversed)
	if c.state != 2 {
		t.Fatalf("state %d after arrival", c.state)
	}
	for ms, f := range map[int]int{0: 6, 200: 5, 1200: 0, 4000: 0} {
		if got := c.chest.frame(t1.Add(time.Duration(ms) * time.Millisecond)); got != f {
			t.Errorf("close at %d ms = %d, want %d", ms, got, f)
		}
	}
	// A spend counts down.
	c.setTarget(12340)
	c.step(t1)
	if c.shown != 12344 || c.state != 1 {
		t.Fatalf("down step = %d", c.shown)
	}
}
