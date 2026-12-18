package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestTrainingReplays replays saved training queues (0x12) to the next
// save of the same game: 071 → 070 and 074 → 073 advance the AI School 558
// by +5 per 30-tick run (0 → 25, 10 → 40); 085 → 084 starts the human
// School 1300's Scholar order once trainee 1308 is inside (start flag
// cleared, target 50 = the Scholar's HP); 086 → 085 brings the trainee in
// on its go-to without touching the queue; 060 → 059 (686 ticks, School
// 1166) finishes two orders and runs the third to 25/50. The queue's due
// tick and the city's +0x39C counters match too.
func TestTrainingReplays(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		building      uint16
	}{
		{"SAVEGAME.071", "SAVEGAME.070", 558},
		{"SAVEGAME.074", "SAVEGAME.073", 558},
		{"SAVEGAME.085", "SAVEGAME.084", 1300},
		{"SAVEGAME.086", "SAVEGAME.085", 1300},
		{"SAVEGAME.060", "SAVEGAME.059", 1166},
	} {
		s, tables, odb := researchFixture(t, tc.before)
		want, _, _ := researchFixture(t, tc.after)
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		ww := NewWorld(want, testTiles(t))
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
		}
		q, wq := w.trainings[tc.building], ww.trainings[tc.building]
		if q == nil || wq == nil {
			t.Fatalf("%s: queue %v, want %v", tc.before, q != nil, wq != nil)
		}
		if q.progress != wq.progress || q.target != wq.target || q.start != wq.start || len(q.orders) != len(wq.orders) {
			t.Errorf("%s → %s: progress %d/%d start %v orders %d, want %d/%d %v %d", tc.before, tc.after,
				q.progress, q.target, q.start, len(q.orders), wq.progress, wq.target, wq.start, len(wq.orders))
		}
		st, ok := taskByID(want, wq.task.ID)
		if due, found := w.sched.Due(q.task); !ok || !found || due != want.Scheduler.Delay(st) {
			t.Errorf("%s → %s: due %d (%v), want %d", tc.before, tc.after, due, found, want.Scheduler.Delay(st))
		}
		b, wb := w.entity(tc.building), entityOf(want, tc.building)
		if len(b.Occupants) != len(wb.Occupants) || (len(b.Occupants) > 0 && b.Occupants[0] != wb.Occupants[0]) {
			t.Errorf("%s → %s: occupants %v, want %v", tc.before, tc.after, b.Occupants, wb.Occupants)
		}
		_, c, _ := w.ownerCity(b)
		_, wc, _ := ww.ownerCity(ww.entity(tc.building))
		if c.Training != wc.Training {
			t.Errorf("%s → %s: city +0x39C differs", tc.before, tc.after)
		}
	}
}

func taskByID(s *assets.Savegame, id int32) (assets.SchedTask, bool) {
	for _, st := range s.Scheduler.Tasks {
		if st.ID == id {
			return st, true
		}
	}
	return assets.SchedTask{}, false
}

// TestTrainingCompletes073: SAVEGAME.073's AI School 558 is at 40/50 with
// trainee 569 inside. Two runs later (completion) the Transporter is a
// Scholar (slot 23, its HP, moved from the city's slot-9 list to slot
// 23), the +0x39C count is back to 0, it leaves the School (leave task
// 0x0D) and the empty queue is deleted.
func TestTrainingCompletes073(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.073")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	school := w.entity(558)
	_, c, _ := w.ownerCity(school)
	if q := w.trainings[558]; q == nil || q.progress != 40 || !listed(school.Occupants, 569) || c.Training[23] != 1 {
		t.Fatal("073: School 558 at 40/50 with trainee 569 expected")
	}
	for i := 0; i < 37 && w.trainings[558] != nil; i++ {
		w.sched.Step()
	}
	if w.trainings[558] != nil {
		t.Fatal("queue not finished after 37 ticks")
	}
	u := w.entity(569)
	obj, _ := w.object(u.Layer, 23)
	if u.Slot != 23 || u.HP != obj.MaxHP || listed(c.BuildingSlots[9], 569) || !listed(c.BuildingSlots[23], 569) {
		t.Fatalf("569 slot %d HP %d; in slot-9 list %v, slot-23 list %v", u.Slot, u.HP,
			listed(c.BuildingSlots[9], 569), listed(c.BuildingSlots[23], 569))
	}
	if c.Training[23] != 0 || listed(w.entity(558).Occupants, 569) || w.leaving[569] == nil {
		t.Fatalf("+0x39C %d, occupants %v, leaving %v", c.Training[23], w.entity(558).Occupants, w.leaving[569] != nil)
	}
}

// TestOrderTraining071: the human player of SAVEGAME.071 orders a Scout
// (slot 24) at School 559, as between 071 and 070. The original creates
// the queue with its start flag, the original charges the Scout's gold and
// posts a Transporter request; the dispatcher gives the nearest idle
// Transporter a go-to to the School (delay 5). The city's +0x39C count
// matches 070's.
func TestOrderTraining071(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	want, _, _ := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	school := w.entity(559)
	p, c, _ := w.ownerCity(school)
	gold := p.Gold
	if r := w.OrderTraining(559, 24); r != TrainOK {
		t.Fatalf("CanTrain = %d", r)
	}
	scout, _ := w.object(school.Layer, 24)
	q := w.trainings[559]
	if q == nil || len(q.orders) != 1 || q.orders[0].object != 24 || !q.start || p.Gold != gold-scout.Upkeep {
		t.Fatalf("queue %+v, gold %d (was %d, price %d)", q, p.Gold, gold, scout.Upkeep)
	}
	wp, _ := want.PlayerByID(int(p.ID))
	if c.Training != wp.Cities[0].Training {
		t.Errorf("+0x39C %v, want 070's", c.Training[24])
	}
	d := w.dispatchers[cityKey{p.ID, c.ID}]
	if d == nil || len(d.requests) != 1 || d.requests[0] != [2]int32{SlotTransporter, 559} {
		t.Fatalf("requests %v", d)
	}
	var trainee uint16
	for i := 0; i < 50 && trainee == 0; i++ {
		w.Update(TickSeconds)
		for id, g := range w.gotos {
			if g.building == 559 {
				trainee = id
			}
		}
	}
	if trainee == 0 || w.entity(trainee).Slot != SlotTransporter || len(d.requests) != 0 {
		t.Fatalf("trainee %d, requests %v", trainee, d.requests)
	}
	// A second order with no trainee inside asks for a second Transporter;
	// the queue holds at most five.
	for i := 0; i < 6; i++ {
		w.queueTraining(559, 24)
	}
	if len(q.orders) != trainingMax || c.Training[24] != trainingMax {
		t.Fatalf("orders %d, +0x39C %d", len(q.orders), c.Training[24])
	}
}

// TestCanTrain: the original's refusals.
func TestCanTrain(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, _, _ := w.ownerCity(w.entity(559))
	if r := w.CanTrain(559, 32); r != TrainWrongPlace {
		t.Errorf("Master alchemist at a School = %d", r)
	}
	if r := w.CanTrain(559, 35); r != TrainWrongPlace {
		t.Errorf("Cannon at a School = %d", r)
	}
	saved := p.Gold
	p.Gold = 0
	if r := w.CanTrain(559, 23); r != TrainNoGold {
		t.Errorf("Scholar without gold = %d", r)
	}
	if r := w.OrderTraining(559, 23); r != TrainNoGold || w.trainings[559] != nil {
		t.Errorf("order without gold = %d, queue %v", r, w.trainings[559] != nil)
	}
	p.Gold = saved
	for slot := 13; slot <= 28; slot++ {
		o, _ := w.object(w.entity(559).Layer, slot)
		if o.ProducerSlot != 55 || o.ResearchID < 0 || ResearchDone(tables[p.ID], p, o.ResearchID) {
			continue
		}
		if r := w.CanTrain(559, slot); r != TrainNoResearch {
			t.Errorf("slot %d before research %d = %d", slot, o.ResearchID, r)
		}
		return
	}
	t.Log("071: every School unit researched")
}

// TestTrainingGoldReplays071To070: the only player action between 071 and
// 070 is the Scout order at School 559. With it placed (charges the
// Scout's 50 gold) every player's gold replays exactly; the human's is 50
// too high without it.
func TestTrainingGoldReplays071To070(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	want, _, _ := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	if r := w.OrderTraining(559, 24); r != TrainOK {
		t.Fatalf("CanTrain = %d", r)
	}
	for w.sched.Ticks < want.Ticks {
		w.Update(TickSeconds)
	}
	for i := range want.Players {
		if s.Players[i].Gold != want.Players[i].Gold {
			t.Errorf("player %d gold %d, want %d", want.Players[i].ID, s.Players[i].Gold, want.Players[i].Gold)
		}
	}
}

// TestCancelTraining covers the original: cancelling 071's Scout order
// gives back its gold and the +0x39C count; its pending inputs withdraw up
// to their amount of the building's dispatcher jobs and wanted entries;
// cancelling 073's started head (40/50) resets the start flag, progress
// and target.
func TestCancelTraining(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	school := w.entity(559)
	p, c, _ := w.ownerCity(school)
	gold := p.Gold
	w.OrderTraining(559, 24)
	w.OrderTraining(559, 24)
	q := w.trainings[559]
	// Fake one pending input (2 wood) on the second order with its jobs.
	q.orders[1].inputs = [][2]int32{{1, 2}}
	school.Wanted = append(school.Wanted, 3, 1, 1, 1)
	w.postJob(school, 0, 3)
	d := w.dispatchers[cityKey{p.ID, c.ID}]

	w.CancelTraining(559, 23, 1) // wrong slot: only +0x39C[23] (0) is touched
	if len(q.orders) != 2 {
		t.Fatalf("mismatched cancel removed an order")
	}
	w.CancelTraining(559, 24, 1)
	jobs := 0
	for _, id := range d.jobs[0] {
		if id == 559 {
			jobs++
		}
	}
	scout, _ := w.object(school.Layer, 24)
	if len(q.orders) != 1 || c.Training[24] != 1 || p.Gold != gold-scout.Upkeep || jobs != 1 {
		t.Fatalf("orders %d, +0x39C %d, gold %d (want %d), jobs %d", len(q.orders), c.Training[24],
			p.Gold, gold-scout.Upkeep, jobs)
	}
	if got := school.Wanted[len(school.Wanted)-2:]; got[0] != 3 || got[1] != 1 {
		t.Fatalf("wanted tail %v", school.Wanted)
	}
	w.CancelTraining(559, 24, 0)
	if len(q.orders) != 0 || c.Training[24] != 0 || p.Gold != gold {
		t.Fatalf("orders %d, +0x39C %d, gold %d (want %d)", len(q.orders), c.Training[24], p.Gold, gold)
	}

	s, tables, odb = researchFixture(t, "SAVEGAME.073")
	w = NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	q = w.trainings[558]
	ap, ac, _ := w.ownerCity(w.entity(558))
	gold = ap.Gold
	scholar, _ := w.object(w.entity(558).Layer, 23)
	w.CancelTraining(558, 23, 0)
	if len(q.orders) != 0 || !q.start || q.progress != 0 || q.target != 0 || ac.Training[23] != 0 ||
		ap.Gold != gold+scholar.Upkeep {
		t.Fatalf("queue %+v, +0x39C %d, gold %d", q, ac.Training[23], ap.Gold)
	}
	for i := 0; i < 31; i++ {
		w.sched.Step()
	}
	if w.trainings[558] != nil {
		t.Fatal("empty queue still scheduled")
	}
}
