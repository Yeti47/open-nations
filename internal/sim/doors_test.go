package sim

import "testing"

// TestDoorFrameClock checks the frame clock for the door modes: opening counts
// 0..n-1 at fps and holds, closing counts back down to 0 and holds.
func TestDoorFrameClock(t *testing.T) {
	w := &World{doors: map[uint16]doorState{}}
	if f := w.DoorFrame(1, 5, 7); f != 0 {
		t.Fatalf("untouched door at frame %d", f)
	}
	w.doors[1] = doorState{doorOpening, 0}
	for _, c := range []struct {
		t    float64
		want int
	}{{0, 0}, {0.15, 1}, {0.3, 2}, {0.58, 4}, {5, 4}} {
		w.acc = c.t
		if f := w.DoorFrame(1, 5, 7); f != c.want {
			t.Errorf("opening at %.2fs: frame %d, want %d", c.t, f, c.want)
		}
	}
	w.doors[1] = doorState{doorClosing, 0}
	for _, c := range []struct {
		t    float64
		want int
	}{{0, 4}, {0.15, 3}, {0.58, 0}, {5, 0}} {
		w.acc = c.t
		if f := w.DoorFrame(1, 5, 7); f != c.want {
			t.Errorf("closing at %.2fs: frame %d, want %d", c.t, f, c.want)
		}
	}
}

// TestDoorOpensForDelivery071: a carrier that becomes the head of a
// building's entry queue opens its door (event 0x2B) and closes it again
// when it goes inside (event 5); a unit coming out opens and closes it the
// same way.
func TestDoorOpensForDelivery071(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	opened, closed := map[uint16]bool{}, map[uint16]bool{}
	for i := 0; i < 3000; i++ {
		w.Update(TickSeconds)
		for id, d := range w.doors {
			if d.mode == doorOpening {
				opened[id] = true
			} else if opened[id] {
				closed[id] = true
			}
			if b := w.entity(id); b == nil || b.Kind != 1 {
				t.Fatalf("door state on non-building %d", id)
			}
		}
	}
	if len(opened) == 0 || len(closed) == 0 {
		t.Fatalf("doors opened %v closed %v", opened, closed)
	}
	t.Logf("opened %v closed %v", opened, closed)
}
