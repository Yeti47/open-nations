package ui

import "testing"

func TestCommandAt(t *testing.T) {
	entries := make([]MenuEntry, 2)
	for _, tc := range []struct {
		x, y, want int
	}{
		{12, 300, 0}, {39, 329, 0}, // 30x30 first button.
		{42, 300, 1}, // second anchor is 12+28.
		{69, 329, 1}, {70, 300, -1},
		{11, 300, -1}, {12, 299, -1}, {12, 330, -1},
	} {
		if got := CommandAt(entries, 12, 300, tc.x, tc.y); got != tc.want {
			t.Errorf("CommandAt(%d,%d) = %d, want %d", tc.x, tc.y, got, tc.want)
		}
	}
}

func TestActivate(t *testing.T) {
	entries := []MenuEntry{
		{Label: "Buildings", Command: CommandBuildings, Enabled: true},
		{Label: "Research", Command: CommandResearch, Enabled: false},
	}
	if cmd, ok := Activate(entries, 0); !ok || cmd != CommandBuildings {
		t.Fatalf("enabled button = (%d,%v)", cmd, ok)
	}
	if _, ok := Activate(entries, 1); ok {
		t.Fatal("disabled button activated")
	}
	for _, button := range []int{-1, 2} {
		if _, ok := Activate(entries, button); ok {
			t.Fatalf("out-of-range button %d activated", button)
		}
	}
}
