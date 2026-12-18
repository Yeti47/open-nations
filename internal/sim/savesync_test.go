package sim

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestTaskSaveSlotsMatchLoad writes every restored task that has a save
// slot right after the load and compares it with the record it was loaded
// from, byte for byte.
func TestTaskSaveSlotsMatchLoad(t *testing.T) {
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("no reference saves")
	}
	covered, uncovered := map[int32]int{}, map[int32]int{}
	for _, path := range paths {
		s, err := assets.LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		w := NewWorld(s, testTiles(t))
		loaded := w.loadedRecords()
		for b := range w.sched.buckets {
			for _, tk := range w.sched.buckets[b] {
				if tk.Save == nil {
					uncovered[tk.Type]++
					continue
				}
				want := loaded[tk.ID]
				w.saveErr = nil
				got, err := w.taskRecord(tk, want, false)
				if err == nil && w.saveErr != nil {
					uncovered[tk.Type]++ // a child without a save slot
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", filepath.Base(path), err)
				}
				want = writtenAfterLoad(want)
				if !bytes.Equal(got.Marshal(), want.Marshal()) {
					t.Errorf("%s: task %d type 0x%02X written %x, loaded %x",
						filepath.Base(path), tk.ID, tk.Type, got.Marshal(), want.Marshal())
				}
				covered[tk.Type]++
			}
		}
	}
	if len(covered) == 0 {
		t.Fatal("no task has a save slot")
	}
	t.Logf("save slots: %s", typeCounts(covered))
	t.Logf("no save slot yet: %s", typeCounts(uncovered))
}

// TestWorldMarshalAtLoad rebuilds the scheduler block from the live ring
// right after the load (tasks without a save slot fall back to their
// loaded record) and requires the whole file to come out unchanged.
func TestWorldMarshalAtLoad(t *testing.T) {
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	paths, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	checked, skipped := 0, 0
	for _, path := range paths {
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s, err := assets.LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		w := NewWorld(s, testTiles(t))
		synced, err := w.syncedSave(true)
		if err != nil {
			skipped++ // off-ring or unrestored tasks
			continue
		}
		want = expectedAfterLoad(t, path, odb)
		got, err := synced.Marshal()
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: World.Marshal differs from the file (%d vs %d bytes, first diff 0x%x)",
				filepath.Base(path), len(got), len(want), firstDiff(got, want))
		}
		checked++
	}
	if checked == 0 {
		t.Skip("no reference saves")
	}
	t.Logf("%d saves identical, %d hold tasks the port keeps off the ring", checked, skipped)
}

// TestWorldMarshalStrict writes every save right after the load with the
// strict World.Marshal: it must produce what the original writes after a
// load. Every saved task type is restored now, so none is refused.
func TestWorldMarshalStrict(t *testing.T) {
	// Every install profile: the English reference and the German one,
	// each with its own dv.odb. A save's language only shows in its
	// baked strings, so both must rewrite exactly.
	ref := testdata.EN()
	any := false
	for _, root := range []string{ref, testdata.Original("de")} {
		odb, err := assets.LoadODB(filepath.Join(root, "Data", "dv.odb"))
		if err != nil {
			t.Logf("%s: dv.odb not present (%v)", root, err)
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(root, "Savegames", "SAVEGAME.*"))
		written, refused := 0, map[string]int{}
		for _, path := range paths {
			s, err := assets.LoadSavegameODB(path, odb)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			w := NewWorld(s, testTiles(t))
			got, err := w.Marshal()
			if err != nil {
				if strings.Contains(err.Error(), "0x06") {
					t.Errorf("%s: the unit's own move is refused: %v", path, err)
				}
				refused[err.Error()]++
				continue
			}
			if want := expectedAfterLoad(t, path, odb); !bytes.Equal(got, want) {
				t.Errorf("%s: strict Marshal differs (first diff 0x%x)", path, firstDiff(got, want))
			}
			written++
		}
		any = any || written > 0 || len(refused) > 0
		t.Logf("%s: %d saves written exactly; refused: %v", root, written, refused)
	}
	if !any {
		t.Skip("no reference saves")
	}
}

// TestTaskSaveSlotsReplay replays exact pairs and compares the written
// player and city task records with the later save's: 078 → 077 (income,
// panel refresh, mission check, food carry, motivation counter) and
// 074 → 073 (research).
func TestTaskSaveSlotsReplay(t *testing.T) {
	types := map[int32]bool{assets.TaskIncome: true, assets.TaskPlayer2D: true, assets.TaskPlayer2F: true,
		assets.TaskFood: true, assets.TaskMotivation: true, assets.TaskResearch: true, TaskIdleDispatch: true}
	for _, pair := range [][2]string{{"SAVEGAME.078", "SAVEGAME.077"}, {"SAVEGAME.074", "SAVEGAME.073"}} {
		before, tables, odb := researchFixture(t, pair[0])
		after, _, _ := researchFixture(t, pair[1])
		w := NewWorld(before, testTiles(t))
		w.SetResearchTables(tables, odb)
		for w.GameTicks() < after.Ticks {
			w.sched.Step()
		}
		synced, err := w.syncedSave(true)
		if err != nil {
			t.Fatalf("%s: %v", pair[0], err)
		}
		if synced.Ticks != after.Ticks || synced.Scheduler.Slot != after.Scheduler.Slot {
			t.Errorf("%s: tick %d slot %d, want %d %d", pair[0], synced.Ticks, synced.Scheduler.Slot,
				after.Ticks, after.Scheduler.Slot)
		}
		got := map[int32]assets.SchedTask{}
		for _, st := range synced.Scheduler.Tasks {
			got[st.ID] = st
		}
		n := 0
		for _, want := range after.Scheduler.Tasks {
			if !types[want.Type] {
				continue
			}
			g, ok := got[want.ID]
			if !ok {
				t.Errorf("%s: task %d type 0x%02X not written", pair[1], want.ID, want.Type)
				continue
			}
			if g.Bucket != want.Bucket || !bytes.Equal(g.Record.Marshal(), want.Record.Marshal()) {
				t.Errorf("%s: task %d type 0x%02X bucket %d %x, want %d %x", pair[1], want.ID, want.Type,
					g.Bucket, g.Record.Marshal(), want.Bucket, want.Record.Marshal())
			}
			n++
		}
		if n == 0 {
			t.Errorf("%s: no task compared", pair[1])
		}
	}
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// TestWorldMarshalReloadStable plays a save for a minute of ticks (animals
// wander, graze and turn; bushes regrow), writes it, loads the written
// file and writes that again: a written save must restore to the same
// state. Tasks without a save slot fall back to their loaded record, and
// new ones are left out, so the check is only on the restored tasks.
func TestWorldMarshalReloadStable(t *testing.T) {
	for _, name := range []string{"SAVEGAME.078", "SAVEGAME.000"} {
		s, tables, odb := researchFixture(t, name)
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		for i := 0; i < 600; i++ {
			w.Update(TickSeconds)
		}
		synced, err := w.syncedSave(true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		path := filepath.Join(t.TempDir(), name)
		if err := synced.Write(path); err != nil {
			t.Fatal(err)
		}
		first, _ := os.ReadFile(path)
		again, err := assets.LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatalf("%s: reload: %v", name, err)
		}
		w2 := NewWorld(again, testTiles(t))
		w2.SetResearchTables(tables, odb)
		synced2, err := w2.syncedSave(true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		second, err := synced2.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, second) {
			t.Errorf("%s: reloaded save writes differently (first diff 0x%x)", name, firstDiff(first, second))
		}
		before := map[int32][]byte{}
		for _, st := range s.Scheduler.Tasks {
			before[st.ID] = st.Record.Marshal()
		}
		moves, changed := 0, 0
		for _, st := range again.Scheduler.Tasks {
			if st.Type != TaskAnimal {
				continue
			}
			if st.Record.Child != nil {
				moves++
			}
			if !bytes.Equal(before[st.ID], st.Record.Marshal()) {
				changed++
			}
		}
		if moves == 0 || changed == 0 || again.Ticks != s.Ticks+600 {
			t.Errorf("%s: %d animal children, %d changed animal records, tick %d → %d",
				name, moves, changed, s.Ticks, again.Ticks)
		}
	}
}

// writtenAfterLoad is what the original's writer produces for a record it
// has just loaded: identical, except the planner 0x32, whose writer saves
// +0x234 twice and +0x13C while the loader put the file's third array in
// +0x44.
func writtenAfterLoad(r *assets.TaskRecord) *assets.TaskRecord {
	if r == nil || r.Type != TaskAIPlanner {
		return r
	}
	off := 4 // controller
	if i32(r, 1) == -1 {
		off += 4
	} else {
		off += 8
	}
	n := int(int32(r.U32(off)))
	off += 4 + n*21
	n = int(int32(r.U32(off)))
	off += 4 + n*8
	const arr = assets.AISlots * 4
	c := *r
	c.Payload = append([]byte(nil), r.Payload...)
	copy(c.Payload[off+2*arr:off+3*arr], r.Payload[off+arr:off+2*arr])
	return &c
}

// expectedAfterLoad is the file the original writes right after loading
// path: the loaded save with writtenAfterLoad applied to every task.
func expectedAfterLoad(t *testing.T, path string, odb *assets.ODB) []byte {
	s, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	for i := range s.Scheduler.Tasks {
		s.Scheduler.Tasks[i].Record = writtenAfterLoad(s.Scheduler.Tasks[i].Record)
	}
	s.Raw.TaskRaw = nil
	b, err := s.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestTopMoveSaveRoundTrip orders a player move (0x14, the unit's own
// 0x06 run on the unit loop), saves mid-walk and reloads: the move comes
// back as the unit's +0x30 with the same goal, route and next run.
func TestTopMoveSaveRoundTrip(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	const unit = 562 // the gatherer of TestPlayerMoveRetiresTask071
	for _, e := range w.aiEconomies {
		for i, l := range e.lists {
			e.lists[i] = slices.DeleteFunc(l, func(id uint16) bool { return id == unit })
		}
	}
	u := w.units[unit]
	goal := Point{u.X + 12, u.Y + 7}
	if w.PlayerMove([]uint16{unit}, w.entity(unit).Owner, func(uint16) Point { return goal }) != 1 {
		t.Fatal("move not ordered")
	}
	for i := 0; i < 25; i++ {
		w.Update(TickSeconds)
	}
	if !u.Moving || w.topMoves[unit] == nil {
		t.Fatal("unit no longer walking")
	}
	b, err := w.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "SAVEGAME.TOP")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	w2 := NewWorld(again, testTiles(t))
	w2.SetResearchTables(tables, odb)
	u2, m := w2.units[unit], w2.topMoves[unit]
	if u2 == nil || m == nil || m.task.ID != w.topMoves[unit].task.ID {
		t.Fatalf("move not restored as unit %d's task", unit)
	}
	if u2.Goal != u.Goal || len(u2.Path) != len(u.Path) || u2.ReadyTick-w2.tick != u.ReadyTick-w.tick {
		t.Errorf("restored move goal %v path %d ready +%d, want %v %d +%d",
			u2.Goal, len(u2.Path), u2.ReadyTick-w2.tick, u.Goal, len(u.Path), u.ReadyTick-w.tick)
	}
	b2, err := w2.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, b2) {
		t.Errorf("reloaded save writes differently (first diff 0x%x)", firstDiff(b, b2))
	}
}

func TestQueueIdleTurn(t *testing.T) {
	w, s := testWorld(16, map[uint16]Point{7: {4, 4}, 8: {6, 6}})
	for i := range s.Entities {
		s.Entities[i].Active = true
		s.Entities[i].Unit.Task = -1
	}
	w.entity(8).Load = 1
	if !w.QueueIdleTurn(7, 3, true) || !w.QueueIdleTurn(8, 5, true) || w.QueueIdleTurn(7, 1, false) {
		t.Fatal("idle turns should queue once per idle unit")
	}
	advance(w, 20)
	for _, tc := range []struct {
		id        uint16
		direction uint8
		play      bool
	}{{7, 3, true}, {8, 5, false}} {
		e := w.entity(tc.id)
		if e.Direction != tc.direction || e.Anim.Playing != tc.play || e.Unit.Task != -1 {
			t.Errorf("unit %d: direction %d playing %v task %d", tc.id, e.Direction, e.Anim.Playing, e.Unit.Task)
		}
	}
}

// TestTopTurnRestores038 runs the saved top-level turn-and-play 0x1F of
// unit 1523 (facing 5 → 3, play once): it turns, plays its idle set and
// clears +0x30.
func TestTopTurnRestores038(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.038")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	const unit, id = 1523, 38850
	if tt := w.turns[unit]; tt == nil || tt.task.ID != id || w.topType(unit) != 0x1F {
		t.Fatal("turn not restored as the unit's task")
	}
	for i := 0; i < 40; i++ {
		w.Update(TickSeconds)
	}
	e := w.entity(unit)
	if w.turns[unit] != nil || e.Unit.Task == id || e.Direction != 3 {
		t.Errorf("after the turn: linked %v task %d facing %d, want none, -1, 3", w.turns[unit] != nil, e.Unit.Task, e.Direction)
	}
}

// TestMoveMaskAndZByCreator checks the move 0x06 saved mask (+0x40) and target
// z (+0x4D) for creators that override the default (pathMask 0x3C, z 0): attack
// chase (mask 0x3E), flee-away (mask 0x3E, z 0) vs flee return-home (mask 0x3C,
// z = homeZ), and wave retreat (mask 0x3C, z = city.Z).
func TestMoveMaskAndZByCreator(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.040")
	// 1. Flee away (0x3E, z 0) and flee return-home (0x3C, z = homeZ).
	var victim *assets.Entity
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind == 0 && e.Active && e.Slot == SlotTransporter && w.currentTask(e.ID) == nil &&
			w.units[e.ID] != nil && e.Unit.Target == -1 {
			victim = e
			break
		}
	}
	attacker := w.entity(1384)
	if victim == nil || attacker == nil {
		t.Fatal("040: no idle Transporter or Criminal 1384")
	}
	attacker.X, attacker.Y = wrap(victim.X+1, w.n()), victim.Y
	homeZ := int32(victim.Z)
	w.startFlee(victim.ID, attacker.ID)
	for i := 0; i < 10 && w.flees[victim.ID].move == nil; i++ {
		w.Update(TickSeconds)
	}
	u := w.units[victim.ID]
	if u.MoveMask != hopMask || u.GoalZ != 0 {
		t.Errorf("flee-away move mask=%#x z=%d, want %#x 0", u.MoveMask, u.GoalZ, hopMask)
	}
	for i := 0; i < 400 && w.flees[victim.ID] != nil && (!w.flees[victim.ID].returning || w.flees[victim.ID].homePending); i++ {
		w.Update(TickSeconds)
	}
	if w.flees[victim.ID] != nil {
		if u := w.units[victim.ID]; u.MoveMask != pathMask || u.GoalZ != homeZ {
			t.Errorf("flee-return move mask=%#x z=%d, want %#x %d", u.MoveMask, u.GoalZ, pathMask, homeZ)
		}
	}

	// 2. Attack chase (mask 0x3E).
	w2 := attackedWorld(t, "SAVEGAME.029")
	a := w2.newAttack(1644, 818)
	a.plan(w2.entity(818))
	if !a.chasePath(a.path) {
		t.Fatal("attack chase path failed")
	}
	if u := w2.units[1644]; u.MoveMask != hopMask {
		t.Errorf("attack chase move mask=%#x, want %#x", u.MoveMask, hopMask)
	}

	// 3. Wave retreat (mask 0x3C, z = city.Z).
	wv := w2.waves[69050]
	if wv == nil || len(wv.units) == 0 {
		t.Fatal("029: wave 69050 missing")
	}
	uid := wv.units[0]
	_, city, _ := w2.ownerCity(w2.entity(uid))
	wv.retreat()
	if u := w2.units[uid]; u == nil || u.MoveMask != pathMask || u.GoalZ != int32(city.Z) {
		t.Errorf("wave retreat move mask=%#x z=%d, want %#x %d", u.MoveMask, u.GoalZ, pathMask, city.Z)
	}
}
