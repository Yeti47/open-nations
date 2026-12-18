package assets

import "testing"

func TestSavegameAtWraps(t *testing.T) {
	s := &Savegame{N: 4, Cells: make([]Cell, 16)}
	s.Cells[0] = Cell{Packed: 111}
	s.Cells[3*4+3] = Cell{Packed: 222}
	for _, tc := range []struct{ x, y int }{
		{4, 0}, {0, 4}, {-4, 0}, {0, -4}, {8, 8}, {-1, -1}, {3, 3},
	} {
		got := s.At(tc.x, tc.y)
		want := s.At(((tc.x%4)+4)%4, ((tc.y%4)+4)%4)
		if got != want {
			t.Fatalf("At(%d,%d) = %+v, want %+v", tc.x, tc.y, got, want)
		}
	}
	if p := s.At(-1, -1).Packed; p != 222 {
		t.Fatalf("At(-1,-1) = %d, want the (3,3) cell 222", p)
	}
}
