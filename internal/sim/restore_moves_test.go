package sim

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestRestoreTopLevelUnitTasks: every live top-level move 0x06, step aside
// 0x0F and approach 0x07 in the shipped saves is a unit's +0x30 and is
// restored as such (they used to be dropped on load), and the saved +0x08
// player-order flag carries over.
func TestRestoreTopLevelUnitTasks(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(files) == 0 {
		t.Skip("original saves not present")
	}
	seen := map[int32]int{}
	orders := 0
	for _, f := range files {
		w := attackedWorld(t, filepath.Base(f))
		for _, st := range w.save.Scheduler.Tasks {
			r := st.Record
			if st.Dead || r == nil || len(r.Payload) < 4 {
				continue
			}
			unit := uint16(i32(r, 0))
			e := w.entity(unit)
			if r.Order {
				if cur := w.currentTask(unit); cur != nil && cur.ID == st.ID {
					if !cur.Order {
						t.Errorf("%s: task %d (%#x) lost its +0x08", filepath.Base(f), st.ID, st.Type)
					}
					orders++
				}
			}
			if st.Type != 0x06 && st.Type != 0x07 && st.Type != TaskSidestep {
				continue
			}
			if e == nil || e.Unit.Task != st.ID {
				t.Errorf("%s: %#x %d is not its unit's +0x30", filepath.Base(f), st.Type, st.ID)
				continue
			}
			cur := w.currentTask(unit)
			if cur == nil || cur.ID != st.ID || w.topType(unit) != st.Type {
				t.Errorf("%s: unit %d top %v type %#x, want %#x %d", filepath.Base(f), unit, cur, w.topType(unit), st.Type, st.ID)
				continue
			}
			if st.Type == 0x06 {
				u := w.units[unit]
				if u == nil || !u.Moving || u.Driven {
					t.Errorf("%s: unit %d move not running on the unit loop", filepath.Base(f), unit)
				}
			}
			seen[st.Type]++
		}
	}
	if seen[0x06] == 0 || seen[0x07] == 0 || seen[TaskSidestep] == 0 {
		t.Fatalf("restored %v", seen)
	}
	if orders == 0 {
		t.Fatal("no restored task carries +0x08")
	}
}

// TestRestoredTopMoveEnds044: SAVEGAME.044's six AI Hunters walk on their
// own moves; each clears +0x30 when its move ends.
func TestRestoredTopMoveEnds044(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.044")
	var units []uint16
	for id := range w.topMoves {
		units = append(units, id)
	}
	if len(units) != 6 {
		t.Fatalf("%d top moves, want 6", len(units))
	}
	for i := 0; i < 2000 && len(w.topMoves) > 0; i++ {
		w.Update(TickSeconds)
	}
	for _, id := range units {
		if w.topMoves[id] != nil {
			t.Errorf("unit %d still on its move", id)
			continue
		}
		if e := w.entity(id); e != nil && e.Unit.Task != -1 && w.currentTask(id) == nil {
			t.Errorf("unit %d +0x30 = %d after its move", id, e.Unit.Task)
		}
	}
}

// TestRestoredSidestepRuns001: the two pushed Transporters of SAVEGAME.001
// run their saved 0x0F to its end.
func TestRestoredSidestepRuns001(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.001")
	if len(w.sidesteps) != 2 {
		t.Fatalf("%d sidesteps, want 2", len(w.sidesteps))
	}
	for i := 0; i < 300 && len(w.sidesteps) > 0; i++ {
		w.Update(TickSeconds)
	}
	if len(w.sidesteps) != 0 {
		t.Fatalf("sidesteps still running: %d", len(w.sidesteps))
	}
}
