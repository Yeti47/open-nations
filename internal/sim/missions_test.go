package sim

import (
	"os"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// saveMission loads the .mdb record a save names (campaign file, id).
func saveMission(t *testing.T, s *assets.Savegame) *assets.Mission {
	t.Helper()
	if int(s.Campaign) >= len(assets.CampaignFiles) {
		t.Fatalf("campaign %d", s.Campaign)
	}
	m, err := assets.LoadMDB(testdata.EN("Data", assets.CampaignFiles[s.Campaign]))
	if err != nil {
		t.Skipf("mdb not present: %v", err)
	}
	r, ok := m.ByID(s.Mission)
	if !ok {
		t.Fatalf("campaign %d has no mission %d", s.Campaign, s.Mission)
	}
	return r
}

// missionPlayer is the player whose saved 0x2D runs the checks.
func missionPlayer(s *assets.Savegame) (*assets.PlayerState, bool) {
	for _, st := range s.Scheduler.Tasks {
		if st.Type == assets.TaskPlayer2D && !st.Dead {
			return s.PlayerByID(int(st.Player))
		}
	}
	return nil, false
}

// TestMissionNotDecidedInSaves: no save is already won or lost by its own
// mission record (the end screen would have ended the game), every save
// with a mission check names a human player, and the Infinite sequence
// shows the decode: on 044 player 0 is out (type 13 true), player 2 not.
func TestMissionNotDecidedInSaves(t *testing.T) {
	ents, err := os.ReadDir(testdata.EN("Savegames"))
	if err != nil {
		t.Skip("no saves")
	}
	checked := 0
	for _, de := range ents {
		if !strings.HasPrefix(de.Name(), "SAVEGAME.") {
			continue
		}
		s, _, _ := researchFixture(t, de.Name())
		p, ok := missionPlayer(s)
		if !ok {
			continue
		}
		if p.AI {
			t.Errorf("%s: 0x2D for AI player %d", de.Name(), p.ID)
		}
		w := NewWorld(s, testTiles(t))
		w.SetMission(saveMission(t, s))
		var ends []int
		w.OnMissionEnd = func(_ int32, r int) { ends = append(ends, r) }
		w.runMissionCheck(p)
		if len(ends) != 0 {
			t.Errorf("%s (campaign %d mission %d): decided %v at load", de.Name(), s.Campaign, s.Mission, ends)
		}
		checked++
		if de.Name() == "SAVEGAME.044" {
			c := w.mission.Conditions
			if c[0].Type != 13 || !w.missionTest(p, c[0]) || w.missionTest(p, c[1]) {
				t.Errorf("044: Infinite #1 tests %v: want player 0 out, player 2 in", c[:2])
			}
		}
	}
	if checked < 50 {
		t.Errorf("only %d saves checked", checked)
	}
}

// TestMissionEnds: on 044 (Infinite #1: players 0 and 2 out) the check
// posts a win once player 2 is out too and ends; the local player being
// out posts a loss; a held loss test posts a loss and keeps running.
func TestMissionEnds(t *testing.T) {
	s, _, _ := researchFixture(t, "SAVEGAME.044")
	p, ok := missionPlayer(s)
	if !ok {
		t.Fatal("044 has no 0x2D")
	}
	w := NewWorld(s, testTiles(t))
	w.SetMission(saveMission(t, s))
	var ends []int
	w.OnMissionEnd = func(id int32, r int) {
		if id != p.ID {
			t.Errorf("event 0x3C for player %d", id)
		}
		ends = append(ends, r)
	}
	if d := w.runMissionCheck(p); d != missionPeriod || len(ends) != 0 {
		t.Fatalf("044: delay %d ends %v, want %d and none", d, ends, missionPeriod)
	}
	o, _ := w.save.PlayerByID(2)
	o.Out = true
	if d := w.runMissionCheck(p); d != 0 || len(ends) != 1 || ends[0] != MissionWon {
		t.Errorf("both out: delay %d ends %v, want 0 and won", d, ends)
	}
	ends = nil
	p.Out = true
	if d := w.runMissionCheck(p); d != 0 || len(ends) != 1 || ends[0] != MissionLost {
		t.Errorf("player out: delay %d ends %v, want 0 and lost", d, ends)
	}
	ends = nil
	p.Out, o.Out = false, false
	m := *w.mission
	m.Conditions[2] = assets.MissionCondition{Type: 16, Lose: true, A: 0} // gold >= 0
	w.SetMission(&m)
	if d := w.runMissionCheck(p); d != missionPeriod || len(ends) != 1 || ends[0] != MissionLost {
		t.Errorf("held loss test: delay %d ends %v, want %d and one loss", d, ends, missionPeriod)
	}
}

// TestMissionConditionDecode pins slot decoding against the objective
// text of Amazons #0 (two look-out towers in the second city).
func TestMissionConditionDecode(t *testing.T) {
	m, err := assets.LoadMDB(testdata.EN("Data", "Amazons.mdb"))
	if err != nil {
		t.Skip("no mdb")
	}
	r, _ := m.ByID(0)
	if got := r.Conditions[0]; got != (assets.MissionCondition{Type: 2, A: 60, B: 2, C: 2}) || r.Conditions[1].Type != 0 {
		t.Errorf("Amazons #0 conditions %+v", r.Conditions[:2])
	}
	r, _ = m.ByID(8)
	if got := r.Conditions[1]; got != (assets.MissionCondition{Type: 15, Lose: true, A: 20, B: 0, C: 1}) {
		t.Errorf("Amazons #8 loss slot %+v", got)
	}
}

// TestObjectLimit pins the full-table branch: no free id posts event 0x3C
// with result 2 to every player and suspends the scheduler.
func TestObjectLimit(t *testing.T) {
	w, s := testWorld(8, nil)
	s.Players = []assets.PlayerState{{ID: 0}, {ID: 1}}
	var got []int32
	w.OnMissionEnd = func(player int32, result int) {
		if result != MissionObjectLimit {
			t.Errorf("result = %d, want %d", result, MissionObjectLimit)
		}
		got = append(got, player)
	}
	w.freeIDs = []uint16{7}
	if id, ok := w.allocID(); !ok || id != 7 || len(got) != 0 {
		t.Fatalf("last free id: (%d,%v), events %v", id, ok, got)
	}
	if _, ok := w.allocID(); ok {
		t.Fatal("allocID succeeded with an empty table")
	}
	if len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("event 0x3C went to %v, want both players", got)
	}
	tick := w.tick
	advance(w, 5)
	if w.tick != tick {
		t.Errorf("scheduler ran %d ticks after the abort", w.tick-tick)
	}
}
