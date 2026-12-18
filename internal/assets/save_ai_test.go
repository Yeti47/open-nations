package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestAIRecords decodes every saved AI controller 0x30, planner 0x32,
// military 0x34 and attack wave 0x35. All 81 saves: 139 controllers, 173
// planners and militaries (one per 0x33), 31 waves (the census counts the
// older 76-save set).
func TestAIRecords(t *testing.T) {
	ref := testdata.EN()
	odb, err := LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	var counts [4]int
	for _, path := range paths {
		s, err := LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(path)
		ctl := map[int32]AIControllerState{}
		types := map[int32]int32{}
		for _, st := range s.Scheduler.Tasks {
			types[st.ID] = st.Type
			if st.Type == TaskAIController {
				ctl[st.ID] = st.AIController
			}
		}
		aiCity := func(kind string, id, player, city int32) {
			p, ok := s.PlayerByID(int(player))
			if !ok || !p.AI {
				t.Errorf("%s: %s %d player %d not an AI player", name, kind, id, player)
				return
			}
			if _, ok := p.CityByID(city); !ok {
				t.Errorf("%s: %s %d city %d missing", name, kind, id, city)
			}
		}
		helperOf := func(kind string, id, c int32) {
			a, ok := ctl[c]
			if !ok {
				t.Errorf("%s: %s %d controller %d not saved", name, kind, id, c)
				return
			}
			for _, h := range a.Helpers {
				if h == id {
					return
				}
			}
			t.Errorf("%s: %s %d not in controller %d's helpers", name, kind, id, c)
		}
		for _, st := range s.Scheduler.Tasks {
			switch st.Type {
			case TaskAIController:
				counts[0]++
				a := st.AIController
				p, ok := s.PlayerByID(int(a.Player))
				if !ok || !p.AI {
					t.Errorf("%s: 0x30 %d player %d not an AI player", name, st.ID, a.Player)
				}
				if a.State < 0 || a.State > 5 {
					t.Errorf("%s: 0x30 %d state %d", name, st.ID, a.State)
				}
				// 10 in state 0, else 15; faction 0 x1.5, faction 1 x2.
				base := int32(15)
				if a.State == 0 {
					base = 10
				}
				switch p.ID { // player +0x10, the faction (= player id)
				case 0:
					base = base * 15 / 10
				case 1:
					base *= 2
				}
				if a.Cooldown != base {
					t.Errorf("%s: 0x30 %d cooldown %d, want %d (state %d, faction %d)",
						name, st.ID, a.Cooldown, base, a.State, p.ID)
				}
				waves := 0
				for _, h := range a.Helpers {
					if types[h] == TaskAIWave {
						waves++
					}
				}
				if waves > 1 {
					t.Errorf("%s: 0x30 %d has %d waves", name, st.ID, waves)
				}
			case TaskAIPlanner:
				counts[1]++
				a := st.AIPlanner
				aiCity("0x32", st.ID, a.Player, a.City)
				helperOf("0x32", st.ID, a.Controller)
				// The writer saves +0x234 twice; the loader puts the copy
				// into +0x13C.
				if a.Wanted != a.Block13C {
					t.Errorf("%s: 0x32 %d +0x234 and +0x13C differ", name, st.ID)
				}
				if a.Phase < 0 || a.Phase > 1 || a.Period != 2 {
					t.Errorf("%s: 0x32 %d phase %d period %d", name, st.ID, a.Phase, a.Period)
				}
				for i, e := range a.Build {
					if e.Slot < 37 || e.Slot >= AISlots || e.Mode > 1 ||
						(i > 0 && a.Build[i-1].Prio > e.Prio) {
						t.Errorf("%s: 0x32 %d build entry %d %+v", name, st.ID, i, e)
					}
				}
				for i, e := range a.Train {
					if e.Slot < 9 || e.Slot >= 37 || (i > 0 && a.Train[i-1].Prio > e.Prio) {
						t.Errorf("%s: 0x32 %d training entry %d %+v", name, st.ID, i, e)
					}
				}
				for _, id := range a.Pool {
					if e, ok := s.EntityByID(uint16(id)); !ok || e.Slot != 9 {
						t.Errorf("%s: 0x32 %d pool holds %d (slot %d)", name, st.ID, id, e.Slot)
					}
				}
			case TaskAIMilitary:
				counts[2]++
				a := st.AIMilitary
				aiCity("0x34", st.ID, a.Player, a.City)
				helperOf("0x34", st.ID, a.Controller)
				if a.Phase < 0 || a.Phase > 1 || a.Period != 2 {
					t.Errorf("%s: 0x34 %d phase %d period %d", name, st.ID, a.Phase, a.Period)
				}
			case TaskAIWave:
				counts[3]++
				a := st.AIWave
				helperOf("0x35", st.ID, a.Controller)
				if a.Radius != 40 || a.Mode < 0 || a.Mode > 1 || len(a.Units) == 0 {
					t.Errorf("%s: 0x35 %d %+v", name, st.ID, a)
				}
				for _, id := range a.Units {
					if _, ok := s.EntityByID(uint16(id)); !ok {
						t.Errorf("%s: 0x35 %d unit %d missing", name, st.ID, id)
					}
				}
			}
		}
	}
	t.Logf("records: 0x30 %d, 0x32 %d, 0x34 %d, 0x35 %d", counts[0], counts[1], counts[2], counts[3])
	if counts != [4]int{139, 173, 173, 31} {
		t.Errorf("records %v, want [139 173 173 31]", counts)
	}
}
