package assets

import "testing"

func TestSaveFocusAndCenter(t *testing.T) {
	const n = 64
	s := &Savegame{N: n, Cells: make([]Cell, n*n)}
	// No seen cells: focus falls back to the whole world.
	if x, y, w, h := s.Focus(); x != 0 || y != 0 || w != n || h != n {
		t.Fatalf("empty focus = (%d,%d,%d,%d), want whole map", x, y, w, h)
	}

	// Visible block (10..19, 20..29); explored-only block to its right.
	for yy := 20; yy <= 29; yy++ {
		for xx := 10; xx <= 19; xx++ {
			s.Cells[yy*n+xx].Fog = 0x0102
		}
	}
	for yy := 20; yy <= 29; yy++ {
		for xx := 20; xx <= 24; xx++ {
			s.Cells[yy*n+xx].Fog = 0x0002
		}
	}
	x, y, w, h := s.Focus()
	if x != 10 || y != 20 || w != 10 || h != 10 {
		t.Fatalf("focus = (%d,%d,%d,%d), want (10,20,10,10)", x, y, w, h)
	}
	cx, cy := s.CenterWindow(8, 8)
	if cx != 11 || cy != 21 {
		t.Fatalf("center = (%d,%d), want (11,21)", cx, cy)
	}
	if !s.FogInWindow(cx, cy, 8, 8) {
		t.Fatal("centred window has no seen cells")
	}
	if s.FogInWindow(0, 0, 8, 8) {
		t.Fatal("empty corner reported as seen")
	}
	// FocusWindow adds the margin, honours min/max, and stays centred.
	if x, y, c, r := s.FocusWindow(2, 4, 32); x != 8 || y != 18 || c != 14 || r != 14 {
		t.Fatalf("FocusWindow margin = (%d,%d,%d,%d), want (8,18,14,14)", x, y, c, r)
	}
	if _, _, c, r := s.FocusWindow(2, 20, 32); c != 20 || r != 20 {
		t.Fatalf("FocusWindow min = %dx%d, want 20x20", c, r)
	}
	if _, _, c, r := s.FocusWindow(2, 4, 8); c != 8 || r != 8 {
		t.Fatalf("FocusWindow max = %dx%d, want 8x8", c, r)
	}
	// The whole map is still returned when no fog is set.
	empty := &Savegame{N: n, Cells: make([]Cell, n*n)}
	if cx, cy := empty.CenterWindow(8, 8); cx != n/2-4 || cy != n/2-4 {
		t.Fatalf("empty center = (%d,%d)", cx, cy)
	}
}
