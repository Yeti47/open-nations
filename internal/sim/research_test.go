package sim

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func researchFixture(t *testing.T, name string) (*assets.Savegame, map[int32]*assets.InfoTable, *assets.ODB) {
	t.Helper()
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	s, err := assets.LoadSavegameODB(filepath.Join(ref, "Savegames", name), odb)
	if err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	tables := map[int32]*assets.InfoTable{}
	for id, faction := range []string{"Amazons", "Pimons", "Sajiki"} {
		if it, err := assets.LoadInfoTable(filepath.Join(ref, "Data", faction, "DV.idb")); err == nil {
			tables[int32(id)] = it
		}
	}
	return s, tables, odb
}

// replay runs the restored ring from before's tick to after's and compares
// every city's research state and the running tasks' due ticks.
func replay(t *testing.T, beforeName, afterName string, players ...int32) {
	before, tables, odb := researchFixture(t, beforeName)
	after, _, _ := researchFixture(t, afterName)
	w := NewWorld(before, testTiles(t))
	w.SetResearchTables(tables, odb)
	for w.GameTicks() < after.Ticks {
		w.sched.Step()
	}
	for _, pa := range after.Players {
		if len(players) != 0 && !contains(players, pa.ID) {
			continue
		}
		pb, _ := before.PlayerByID(int(pa.ID))
		if pb.Gold != pa.Gold {
			t.Errorf("player %d gold %d, want %d", pa.ID, pb.Gold, pa.Gold)
		}
		for ci, ca := range pa.Cities {
			cb := pb.Cities[ci]
			if cb.ActiveResearch != ca.ActiveResearch || cb.ResearchAccrued != ca.ResearchAccrued ||
				cb.ResearchMoney != ca.ResearchMoney {
				t.Errorf("player %d city %d: active %d accrued %v money %d, want %d %v %d", pa.ID, ca.ID,
					cb.ActiveResearch, cb.ResearchAccrued, cb.ResearchMoney,
					ca.ActiveResearch, ca.ResearchAccrued, ca.ResearchMoney)
			}
			if (cb.ResearchTaskID == -1) != (ca.ResearchTaskID == -1) {
				t.Errorf("player %d city %d: task %d, want %d", pa.ID, ca.ID, cb.ResearchTaskID, ca.ResearchTaskID)
			}
		}
		for i := range pa.Research {
			if pb.Research[i] != pa.Research[i] {
				t.Errorf("player %d research %d = %+v, want %+v", pa.ID, i, pb.Research[i], pa.Research[i])
			}
		}
		if st, ok := after.Scheduler.TaskFor(assets.TaskResearch, pa.ID); ok {
			due, found := 0, false
			if rt := w.research[cityKey{pa.ID, st.City}]; rt != nil {
				due, found = w.sched.Due(rt.task)
			}
			if !found || due != after.Scheduler.Delay(st) {
				t.Errorf("player %d research task due %d (%v), want %d", pa.ID, due, found, after.Scheduler.Delay(st))
			}
		}
	}
}

// TestResearchReplay replays SAVEGAME.074 (tick 2580) to SAVEGAME.073's tick
// 2776 in the same game: seven 0x2E steps across one income tick take
// research 0 from 0.9 to 2.4 and leave +0x74 = 0.9.
func TestResearchReplay(t *testing.T) { replay(t, "SAVEGAME.074", "SAVEGAME.073") }

// TestResearchReplayAI replays SAVEGAME.071 (tick 7138) to SAVEGAME.070
// (7281): the AI player 1 finishes research 3 and starts research 4, which
// reaches 2.25. Player 0 is not compared: its research slider was moved
// from 31% to 37% between the two saves.
func TestResearchReplayAI(t *testing.T) { replay(t, "SAVEGAME.071", "SAVEGAME.070", 1) }

func contains(ids []int32, id int32) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// TestResearchStartStop covers the original on SAVEGAME.000.
func TestResearchStartStop(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.000")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, c, ok := w.ResearchCity(0)
	if !ok || c.ActiveResearch != -1 {
		t.Fatalf("no idle active city")
	}
	next := s.Scheduler.NextTaskID
	w.StartResearch(p, c, 9)
	rt := w.research[cityKey{0, c.ID}]
	if c.ActiveResearch != 9 || p.Research[9].Flag != 1 || rt == nil || c.ResearchTaskID != int32(next) {
		t.Fatalf("start: active %d flag %d task %d", c.ActiveResearch, p.Research[9].Flag, c.ResearchTaskID)
	}
	if d, ok := w.sched.Due(rt.task); !ok || d != researchPeriod+1 {
		t.Fatalf("start: due %d,%v", d, ok)
	}
	// Starting the running id again pauses it: task dead, +0x58 kept.
	w.StartResearch(p, c, 9)
	if !rt.task.Dead || c.ResearchTaskID != -1 || c.ActiveResearch != 9 || p.Research[9].Flag != 1 {
		t.Fatalf("restart: dead %v task %d active %d", rt.task.Dead, c.ResearchTaskID, c.ActiveResearch)
	}
	w.StartResearch(p, c, 10)
	w.StopResearch(p, c)
	if c.ActiveResearch != -1 || p.Research[10].Flag != 0 || p.Research[9].Flag != 1 || c.ResearchTaskID != -1 {
		t.Fatalf("stop: active %d flags %d/%d", c.ActiveResearch, p.Research[9].Flag, p.Research[10].Flag)
	}
}

// TestResearchStepCompletes covers the clamp and exact-cost completion.
func TestResearchStepCompletes(t *testing.T) {
	s, tables, _ := researchFixture(t, "SAVEGAME.000")
	p, _ := s.PlayerByID(0)
	c, _ := p.ActiveCity()
	info := tables[0]
	rec, _ := info.At(9)
	c.ActiveResearch = 9
	c.ResearchMoney = 400 // a = 10 per step
	p.Gold = 1000
	p.Research[9].Progress = float32(rec.Cost) - 3
	if !ResearchStep(s, info, p, c) || p.Research[9].Progress != float32(rec.Cost) {
		t.Fatalf("progress %v, want %d and completion", p.Research[9].Progress, rec.Cost)
	}
	if c.ResearchAccrued != 10 {
		t.Fatalf("accrued %v, want the full 10", c.ResearchAccrued)
	}
	p.Gold = c.ResearchMoney // gold must exceed +0x49C
	if ResearchStep(s, info, p, c) {
		t.Fatal("step ran without enough gold")
	}
}
