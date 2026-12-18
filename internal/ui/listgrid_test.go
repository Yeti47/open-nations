package ui

import "testing"

// TestListGrid pins the original's row model: the entry clamp, the window,
// and which pager buttons it creates (up down).
func TestListGrid(t *testing.T) {
	g := ListGrid{Cols: 2, Per: 6}
	for _, c := range []struct {
		row, count, clamp int
		up, down          bool
		start, end        int
	}{
		{0, 10, 0, false, true, 0, 6},
		{1, 10, 1, true, true, 2, 8},
		{2, 10, 2, true, false, 4, 10},
		{3, 10, 3, true, false, 6, 10}, // clamp (10-0-6+2)/2 = 3
		{5, 10, 3, true, false, 10, 10},
		{0, 7, 0, false, true, 0, 6}, // ceil(1/2) = 1 step
		{1, 7, 1, true, false, 2, 7},
		{0, 6, 0, false, false, 0, 6},
		{0, 3, -1, false, false, 0, 3}, // (3-1-6+2)/2 = -1 (C division)
		{-1, 3, -1, false, false, 0, 3},
		{-1, 12, -1, false, true, 0, 4}, // a stale negative row shows one row less
	} {
		if got := g.Clamp(c.row, c.count); got != c.clamp {
			t.Errorf("Clamp(%d, %d) = %d, want %d", c.row, c.count, got, c.clamp)
		}
		if got := g.Up(c.row); got != c.up {
			t.Errorf("Up(%d) = %v", c.row, got)
		}
		if got := g.Down(c.row, c.count); got != c.down {
			t.Errorf("Down(%d, %d) = %v", c.row, c.count, got)
		}
		if s, e := g.Window(c.row, c.count); s != c.start || e != c.end {
			t.Errorf("Window(%d, %d) = [%d,%d), want [%d,%d)", c.row, c.count, s, e, c.start, c.end)
		}
	}
	if got := g.Step(0, -1, 10); got != 0 {
		t.Errorf("up without the up button moved to %d", got)
	}
	if got := g.Step(2, +1, 10); got != 2 {
		t.Errorf("down without the down button moved to %d", got)
	}
	if got := g.Step(2, -1, 10); got != 1 {
		t.Errorf("up from 2 = %d", got)
	}
}
