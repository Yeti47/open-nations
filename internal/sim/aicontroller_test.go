package sim

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// No shipped save contains the base helper. Insert two synthetic records:
// one continues running until its controller dies, the other is already dead.
func TestAIHelperStubSaveRestore(t *testing.T) {
	seed := attackedWorld(t, "SAVEGAME.031")
	s, err := seed.syncedSave(false)
	if err != nil {
		t.Fatal(err)
	}
	controller := seed.controllers[0].task
	stubID := int32(s.Scheduler.NextTaskID)
	deadID := stubID + 2
	s.Scheduler.NextTaskID += 3
	slot := int(s.Scheduler.Slot)
	for i := range s.Scheduler.Tasks {
		st := &s.Scheduler.Tasks[i]
		if st.ID == controller.ID {
			st.Bucket = (slot + 1) % assets.SchedulerSlots
			ctl := seed.controllers[0]
			ctl.helpers = append(ctl.helpers, stubID, deadID)
			controller.Save(st.Record)
			break
		}
	}
	var payload recWriter
	payload.i32(controller.ID)
	record := &assets.TaskRecord{
		ID: stubID, Type: assets.TaskAIHelperStub, Order: true, Success: true, Payload: payload,
		Child: &assets.TaskRecord{ID: stubID + 1, Type: assets.TaskAutosave},
	}
	s.Scheduler.Tasks = append(s.Scheduler.Tasks,
		assets.SchedTask{ID: stubID, Type: record.Type, Bucket: slot, Record: record},
		assets.SchedTask{ID: deadID, Type: record.Type, Bucket: slot,
			Record: &assets.TaskRecord{ID: deadID, Type: record.Type, Dead: true, Payload: payload}},
	)
	raw, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "helper.sav")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	odb, err := assets.LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.DecodeErr(); err != nil {
		t.Fatal(err)
	}
	w := NewWorld(loaded, testTiles(t))
	stub, ctl := w.sched.byID(stubID), w.controllers[0]
	if stub == nil || ctl == nil || !slices.Contains(ctl.helpers, deadID) || !slices.Contains(ctl.helpers, stubID) {
		t.Fatal("helper tasks or controller links were not restored")
	}
	checkRecord := func(want *assets.TaskRecord) {
		t.Helper()
		saved, err := w.syncedSave(false)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range saved.Scheduler.Tasks {
			if st.ID == stubID {
				if got := st.Record.Marshal(); !bytes.Equal(got, want.Marshal()) {
					t.Fatalf("helper record = %x, want %x", got, want.Marshal())
				}
				return
			}
		}
		t.Fatal("helper missing from live save")
	}
	checkRecord(record)
	w.sched.Step()
	if due, ok := w.sched.Due(stub); !ok || due != 50 {
		t.Fatalf("helper due in %d ticks (queued=%v), want 50", due, ok)
	}
	if w.sched.byID(deadID) != nil || slices.Contains(ctl.helpers, deadID) {
		t.Fatal("dead helper was not removed from the ring and controller list")
	}
	checkRecord(record)
	w.playerOut(ctl.player)
	checkRecord(record) // the dead controller is still queued until its next tick
	w.sched.Step()
	var nullController recWriter
	nullController.i32(-1)
	wantDead := *record
	wantDead.Dead, wantDead.Payload = true, nullController
	checkRecord(&wantDead)
	for range 49 {
		w.sched.Step()
	}
	if w.sched.byID(stubID) != nil {
		t.Fatal("helper survived controller teardown and its next scheduled run")
	}
}

// TestAIControllerRestores: every saved controller 0x30 is restored with
// its running wave (the first helper of type 0x35, the loader's +0x38),
// every wave with its controller, and every live Scout errand 0x28 with
// its unit.
func TestAIControllerRestores(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.0*"))
	if len(files) == 0 {
		t.Skip("original saves not present")
	}
	checked := 0
	for _, f := range files {
		w := attackedWorld(t, filepath.Base(f))
		var ctls, waves, scouts int
		for _, st := range w.save.Scheduler.Tasks {
			switch st.Type {
			case TaskAIController:
				ctls++
				c := w.controllers[st.AIController.Player]
				if c == nil || c.task.ID != st.ID || c.state != st.AIController.State {
					t.Fatalf("%s: controller %d not restored", f, st.ID)
				}
				var first *aiWave
				for _, id := range st.AIController.Helpers {
					if wv := w.waves[id]; wv != nil {
						first = wv
						break
					}
				}
				if c.wave != first {
					t.Errorf("%s: controller %d wave %v, want the first wave helper", f, st.ID, c.wave)
				}
			case TaskAIWave:
				waves++
				wv := w.waves[st.ID]
				if wv == nil || wv.ctl == nil || wv.ctl.task.ID != st.AIWave.Controller ||
					len(wv.units) != len(st.AIWave.Units) || (st.AIWave.City != -1) != (wv.city != nil) {
					t.Fatalf("%s: wave %d not restored", f, st.ID)
				}
			case TaskScout:
				if st.Dead || st.Record == nil {
					continue
				}
				if e := w.entity(uint16(i32(st.Record, 0))); e != nil && e.Unit.Task == st.ID {
					scouts++
					if top := w.currentTask(e.ID); top == nil || top.ID != st.ID {
						t.Errorf("%s: Scout %d's errand %d not its task", f, e.ID, st.ID)
					}
				}
			}
		}
		if len(w.controllers) != ctls || len(w.waves) != waves || len(w.scouts) != scouts {
			t.Errorf("%s: %d/%d controllers, %d/%d waves, %d/%d scouts", f,
				len(w.controllers), ctls, len(w.waves), waves, len(w.scouts), scouts)
		}
		if ctls != 0 {
			checked++
		}
	}
	if checked < 20 {
		t.Errorf("only %d saves with controllers", checked)
	}
}

// TestAIControllerReplays: the hands-off series 031 → 027 → 026 → 025 →
// 024 (one game minute apart; player 0's controller 104 in state 1, player
// 1's 105 in state 2, both against the local Sajiki's Hunthill). On every
// seed: each running wave's last run +0x2C lands on the saved tick, the
// live Scout errands match the save and wave 69050 keeps its saved units;
// on at least four of the five seeds 027 → 026 launches controller 104's
// wave on Hunthill with three units (Hunter 1432 joins only when city 1's
// wood demand has released it, which is transport timing: seed luck).
func TestAIControllerReplays(t *testing.T) {
	type wave struct {
		id    int32
		units int
	}
	for _, c := range []struct {
		from, to string
		last     map[int32]int32 // controller → +0x2C, exact
		waves    []wave          // waves restored in from, saved count in to
		scouts   int
	}{
		{"SAVEGAME.031", "SAVEGAME.027", map[int32]int32{104: 29145, 105: 30230}, []wave{{69050, 10}}, 4},
		{"SAVEGAME.027", "SAVEGAME.026", map[int32]int32{105: 30980}, []wave{{69050, 14}}, 5},
		{"SAVEGAME.026", "SAVEGAME.025", map[int32]int32{104: 31739, 105: 31730}, []wave{{69050, 17}, {74254, 6}}, 5},
		{"SAVEGAME.025", "SAVEGAME.024", map[int32]int32{104: 32239, 105: 32230}, []wave{{69050, 18}, {74254, 7}}, 6},
	} {
		want, _, _ := researchFixture(t, c.to)
		launched := 0
		for seed := uint32(1); seed <= 5; seed++ {
			w := attackedWorld(t, c.from)
			w.Seed(seed)
			start := map[int32][]uint16{}
			for id, wv := range w.waves {
				start[id] = slices.Clone(wv.units)
			}
			for w.sched.Ticks < want.Ticks {
				w.Update(TickSeconds)
			}
			for _, ctl := range w.controllers {
				if l, ok := c.last[ctl.task.ID]; ok && ctl.lastWave != l {
					t.Errorf("%s seed %d: controller %d last wave run %d, want %d", c.from, seed, ctl.task.ID, ctl.lastWave, l)
				}
			}
			if len(w.scouts) != c.scouts {
				t.Errorf("%s seed %d: %d Scout errands, want %d", c.from, seed, len(w.scouts), c.scouts)
			}
			for _, sw := range c.waves {
				wv := w.waves[sw.id]
				if wv == nil {
					t.Errorf("%s seed %d: wave %d ended", c.from, seed, sw.id)
					continue
				}
				died := 0
				for _, id := range start[sw.id] {
					e := w.entity(id)
					if e == nil || !e.Active {
						died++ // kill outcomes are seed luck
					} else if !slices.Contains(wv.units, id) {
						t.Errorf("%s seed %d: wave %d lost unit %d", c.from, seed, sw.id, id)
					}
				}
				// 025 → 024: the saved 69050 also takes Hunter 1434. The
				// military frees it at 32133 (slot 29 trainable), but the
				// port's city 1 is one wood short again at 32233 and
				// reclaims it before controller 105's run at 32251; one unit
				// of slack.
				if d := sw.units - len(wv.units) - died; len(wv.units) > sw.units || d > 1 {
					t.Errorf("%s seed %d: wave %d has %d units, saved %d", c.from, seed, sw.id, len(wv.units), sw.units)
				}
			}
			if c.from == "SAVEGAME.027" {
				ctl := w.controllers[0]
				nw := ctl.wave
				if nw == nil || nw.city == nil || nw.city.ID != 2 || nw.target != [3]int{114, 208, 1} ||
					nw.radius != aiWaveRadius {
					t.Fatalf("seed %d: controller 104 launched no wave on Hunthill: %+v", seed, nw)
				}
				if len(nw.units) == 3 {
					launched++
				} else {
					t.Logf("seed %d: wave on Hunthill with units %v", seed, nw.units)
				}
				for _, id := range nw.units {
					if e := w.entity(id); e.Unit.Mode != TaskAIWave {
						t.Errorf("seed %d: wave unit %d +0x48 = %#x", seed, id, e.Unit.Mode)
					}
				}
				if !slices.Contains(ctl.helpers, nw.task.ID) {
					t.Errorf("seed %d: the wave is not a helper of its controller", seed)
				}
			}
		}
		if c.from == "SAVEGAME.027" && launched < 4 {
			t.Errorf("controller 104's wave had three units on %d of 5 seeds, want at least 4", launched)
		}
	}
}

// TestAIWaveEndsOnPeace: a target owner at peace with the controller's
// player ends the wave (returns 0); its destructor the original releases
// every unit (+0x48 = 0), sends the active ones home, unreferences the
// target city and clears the controller's +0x38.
func TestAIWaveEndsOnPeace(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	wv := w.waves[69050]
	if wv == nil {
		t.Fatal("wave 69050 not restored")
	}
	ctl, city, units := wv.ctl, wv.city, slices.Clone(wv.units)
	refs := city.CityFlag
	for i := range w.save.Relations.Pairs {
		p := &w.save.Relations.Pairs[i]
		if p.A == 1 && p.B == 2 || p.A == 2 && p.B == 1 {
			p.State = relationAlliance
		}
	}
	dropFlyingHits(w)
	for i := 0; i < 600 && w.waves[69050] != nil; i++ {
		w.Update(TickSeconds)
	}
	if w.waves[69050] != nil {
		t.Fatal("the wave did not end")
	}
	if ctl.wave != nil || slices.Contains(ctl.helpers, 69050) || city.CityFlag != refs-1 {
		t.Errorf("controller wave %v, helpers %v, city refs %d (was %d)", ctl.wave, ctl.helpers, city.CityFlag, refs)
	}
	home := 0
	for _, id := range units {
		e := w.entity(id)
		if e == nil {
			continue
		}
		if e.Unit.Mode == TaskAIWave {
			t.Errorf("unit %d still marked 0x35", id)
		}
		if w.topMoves[id] != nil {
			home++
		}
	}
	if home == 0 {
		t.Error("no wave unit walks home")
	}
}

// TestAIControllerThresholds: the state's strength ratios, faction 0 ×
// 10/13 and faction 1 × 2/3 stored as float32.
func TestAIControllerThresholds(t *testing.T) {
	for _, c := range []struct {
		state, player int32
		a, b          float32
	}{
		{0, 2, 1.5, 1.0},
		{1, 2, 0.75, 0.3},
		{4, 2, 0, 0},
		{2, 2, 1.0, 0.5},
		// The 0.3 is a float32 constant, the product is stored as float32.
		{1, 0, float32(0.75 * (10.0 / 13)), float32(float64(float32(0.3)) * (10.0 / 13))},
		{2, 1, float32(1.0 * (2.0 / 3)), float32(0.5 * (2.0 / 3))},
	} {
		ctl := &aiController{state: c.state, player: &assets.PlayerState{ID: c.player}}
		if a, b := ctl.thresholds(); a != c.a || b != c.b {
			t.Errorf("state %d player %d: (%v, %v), want (%v, %v)", c.state, c.player, a, b, c.a, c.b)
		}
	}
}

// TestAIExpansionQuota: the original asks the smallest city's planner for
// a City founder (+0x25C) only when its residents exceed the floor and the
// player has fewer cities than the state's maximum.
func TestAIExpansionQuota(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.031")
	ctl := w.controllers[0]
	ct := firstCity(ctl.player)
	pl := w.planners[ct]
	if pl == nil {
		t.Fatal("no planner")
	}
	n := len(ctl.player.Cities)
	pl.quota[aiQuotaFounder] = 0
	ctl.expand(&aiCityRun{minR: 25, minCity: ct}, 30, n+1)
	if pl.quota[aiQuotaFounder] != 0 {
		t.Error("founder wanted below the floor")
	}
	ctl.expand(&aiCityRun{minR: 25, minCity: ct}, 20, n)
	if pl.quota[aiQuotaFounder] != 0 {
		t.Error("founder wanted at the city maximum")
	}
	ctl.expand(&aiCityRun{minR: 25, minCity: ct}, 20, n+1)
	if pl.quota[aiQuotaFounder] != 1 {
		t.Error("founder not wanted")
	}
}

// TestScoutErrandWalks: a restored Scout keeps its 0x28 and walks on.
func TestScoutErrandWalks(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.031")
	if len(w.scouts) == 0 {
		t.Fatal("no Scout errands restored")
	}
	start := map[uint16]Point{}
	for id := range w.scouts {
		e := w.entity(id)
		start[id] = Point{e.X, e.Y}
	}
	for i := 0; i < 300; i++ {
		w.Update(TickSeconds)
	}
	moved := 0
	for id, p := range start {
		if w.scouts[id] == nil {
			t.Errorf("Scout %d lost its errand", id)
			continue
		}
		if e := w.entity(id); e.X != p.X || e.Y != p.Y {
			moved++
		}
	}
	if moved == 0 {
		t.Error("no Scout moved")
	}
}

// TestPlannerLoadArtefact025To024: the loader puts the saved +0x13C block
// (military wants) into the planner's economy targets +0x44, and the
// economy rewrites only its own slots there (Woodcutter, Miner, Hunter,
// Trader), so a reloaded city 1 wants three slot-21 units (+0x44[21] = the
// military want of slot 30) and School 1336 orders them at 70 gold each,
// which the continuous session never did (no order in 024 7). Clearing the
// stale targets replays player 1's gold exactly.
func TestPlannerLoadArtefact025To024(t *testing.T) {
	want, _, _ := researchFixture(t, "SAVEGAME.024")
	for seed := uint32(1); seed <= 5; seed++ {
		for _, clear := range []bool{false, true} {
			w := attackedWorld(t, "SAVEGAME.025")
			w.Seed(seed)
			var p1 *assets.PlayerState
			var city1 *assets.CityState
			for c, pl := range w.planners {
				if pl.owner.ID != 1 {
					continue
				}
				p1 = pl.owner
				if c.ID == 1 {
					city1 = c
				}
				if c.ID == 1 && pl.econ[21] != 3 {
					t.Fatalf("city 1 +0x44[21] = %d after the load, want 3", pl.econ[21])
				}
				if clear {
					for s := 0; s < 53; s++ {
						if s != slotWoodcutter && s != slotMiner && s != slotHunter && s != slotTrader {
							pl.econ[s] = 0
						}
					}
				}
			}
			// City +0x39C[21] counts queued slot-21 orders (only the School
			// trains them); count its increases.
			ordered, before := 0, city1.Training[21]
			for w.sched.Ticks < want.Ticks {
				w.Update(TickSeconds)
				if n := city1.Training[21]; n > before {
					ordered += int(n - before)
				}
				before = city1.Training[21]
			}
			var saved int32
			for _, p := range want.Players {
				if p.ID == 1 {
					saved = p.Gold
				}
			}
			switch {
			case clear && (p1.Gold != saved || ordered != 0):
				t.Errorf("seed %d cleared: gold %d (saved %d), %d School orders", seed, p1.Gold, saved, ordered)
			case !clear && (ordered == 0 || p1.Gold != saved-70*int32(ordered)):
				t.Errorf("seed %d as loaded: gold %d, %d slot-21 orders, saved %d", seed, p1.Gold, ordered, saved)
			}
		}
	}
}

// TestAIControllerState2KnownCities verifies controller +0x3C: state 2 only
// targets human cities recorded in ascending city-id order by AI hops/open-map
// creation, and city destruction erases the destroyed city from active AI
// controllers.
func TestAIControllerState2KnownCities(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.034")
	ctl := w.controllers[1]
	if ctl == nil || ctl.state != 2 {
		t.Fatalf("player 1 controller: %+v, want state 2", ctl)
	}
	if len(ctl.knownCities) != 0 {
		t.Fatalf("knownCities after load = %v, want empty", ctl.knownCities)
	}
	// Find an active unit belonging to player 1 and step it onto city 2
	// (local human's Hunthill) via hop.
	var scout *Unit
	for _, u := range w.units {
		if e := w.entity(u.ID); e != nil && e.Active && e.Owner == 1 {
			scout = u
			break
		}
	}
	if scout == nil {
		t.Fatal("no active player 1 unit")
	}
	human, ok := w.save.PlayerByID(int(w.save.LocalFaction))
	if !ok || len(human.Cities) == 0 {
		t.Fatal("no human city")
	}
	hc := human.Cities[0]
	w.hop(scout, Point{int(hc.X), int(hc.Y)}, 1, 0)
	if !slices.Contains(ctl.knownCities, hc.ID) {
		t.Fatalf("knownCities after hop onto human city %d = %v", hc.ID, ctl.knownCities)
	}
	// Force wave launch eligibility and run state 2.
	ctl.wave = nil
	ctl.lastWave = -1000
	ctl.state2()
	if ctl.wave == nil || ctl.wave.city != hc {
		t.Fatalf("state2 launched wave %+v, want target city %d", ctl.wave, hc.ID)
	}
	// Destroying the city removes its id from knownCities and kills the
	// defeated player's controller if any.
	w.destroyCity(human, hc)
	if slices.Contains(ctl.knownCities, hc.ID) {
		t.Fatalf("knownCities after destroyCity = %v, want %d removed", ctl.knownCities, hc.ID)
	}
}
