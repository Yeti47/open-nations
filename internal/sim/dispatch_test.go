package sim

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestJobListRotation: starts with list 0 eight times, list 1 four times,
// list 2 twice and list 3 once, counting each in +0x5C4 + 4k.
func TestJobListRotation(t *testing.T) {
	var c assets.CityState
	var got []int
	for i := 0; i < 16; i++ {
		got = append(got, nextJobList(&c))
	}
	want := []int{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 3, 0}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rotation %v, want %v", got, want)
		}
	}
	if c.JobRotation != [4]int32{1, 0, 0, 1} {
		t.Fatalf("counters %v", c.JobRotation)
	}
}

// TestNearestIdle: the original takes the strictly nearest Transporter and
// stops scanning at a distance below 3; the chosen one leaves the list.
func TestNearestIdle(t *testing.T) {
	s := &assets.Savegame{N: 64}
	for i, p := range [][2]int{{10, 10}, {2, 1}, {1, 1}, {0, 0}} {
		e := assets.Entity{ID: uint16(i + 1), X: p[0], Y: p[1], Slot: SlotTransporter}
		e.Unit.Active = true
		s.Entities = append(s.Entities, e)
	}
	w := NewWorld(s, testTiles(t))
	idle := []uint16{1, 2, 3, 4}
	// From (0,0): unit 2 is at distance 2 (< 3), so the scan stops there
	// although unit 4 stands on the cell.
	if id, ok := w.nearestIdle(&idle, Point{0, 0}); !ok || id != 2 {
		t.Fatalf("got %d %v, want 2", id, ok)
	}
	if len(idle) != 3 || idle[0] != 1 || idle[1] != 3 || idle[2] != 4 {
		t.Fatalf("list %v", idle)
	}
	// Ties keep the first: units 3 and 4 are both 1 away from (1,0).
	if id, _ := w.nearestIdle(&idle, Point{1, 0}); id != 3 {
		t.Fatalf("got %d, want 3", id)
	}
}

// TestDispatcherRealSaves runs every shipped save for one ring revolution
// with the dispatchers restored: no panic, job lists only hold buildings
// and resource objects, and city +0x04 tracks the live dispatcher.
func TestDispatcherRealSaves(t *testing.T) {
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("no reference saves")
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		s, err := assets.LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(nil, odb)
		for i := 0; i < assets.SchedulerSlots; i++ {
			w.Update(TickSeconds)
		}
		for k, d := range w.dispatchers {
			if d.city.TaskRefs[0] != d.task.ID {
				t.Errorf("%s: city %v +0x04 = %d, dispatcher %d", filepath.Base(path), k, d.city.TaskRefs[0], d.task.ID)
			}
			for list, l := range d.jobs {
				for _, id := range l {
					if e := w.entity(uint16(id)); e == nil || (e.Kind != 1 && e.Kind != 2) {
						t.Errorf("%s: list %d holds %d", filepath.Base(path), list, id)
					}
				}
			}
		}
	}
}
