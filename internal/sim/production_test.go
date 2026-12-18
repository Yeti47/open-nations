package sim

import (
	"slices"
	"testing"
)

// TestProductionReplays: the Maggotist 178 (SAVEGAME.034..030, Sajiki player
// 2) makes resource 8 from 2 raw material and 1 wood. 033 → 032 and 032 →
// 031 replay its queue exactly: countdown +0x3C (5 → 2 → 1), the due tick,
// the building's stock and its wanted list. 034 → 033 is not used: the
// city's wood and stone jump by 35/51 at unchanged gold (trading, not
// ported); 031 → 030 depends on delivery timing.
func TestProductionReplays(t *testing.T) {
	for _, tc := range [][2]string{{"SAVEGAME.033", "SAVEGAME.032"}, {"SAVEGAME.032", "SAVEGAME.031"}} {
		s, tables, odb := researchFixture(t, tc[0])
		want, _, _ := researchFixture(t, tc[1])
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		ww := NewWorld(want, testTiles(t))
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
		}
		q, wq := w.productions[178], ww.productions[178]
		if q == nil || wq == nil {
			t.Fatalf("%s: queue %v, want %v", tc[0], q != nil, wq != nil)
		}
		st, _ := taskByID(want, wq.task.ID)
		due, _ := w.sched.Due(q.task)
		if q.left != wq.left || len(q.orders) != len(wq.orders) || len(q.orders[0].inputs) != len(wq.orders[0].inputs) ||
			due != want.Scheduler.Delay(st) {
			t.Errorf("%s → %s: left %d orders %d due %d, want %d %d %d", tc[0], tc[1],
				q.left, len(q.orders), due, wq.left, len(wq.orders), want.Scheduler.Delay(st))
		}
		b, wb := w.entity(178), ww.entity(178)
		if b.Stock != wb.Stock || !slices.Equal(b.Wanted, wb.Wanted) || !slices.Equal(b.Pickup, wb.Pickup) {
			t.Errorf("%s → %s: stock %v wanted %v pickup %v, want %v %v %v", tc[0], tc[1],
				b.Stock, b.Wanted, b.Pickup, wb.Stock, wb.Wanted, wb.Pickup)
		}
	}
}

// TestProductionCompletes031: SAVEGAME.031's Maggotist order is one run
// from done (+0x3C = 1, raw material 1 in stock, one raw and one wood on
// order). Completion puts one resource 8 into the building's own stock with
// a pickup and a kind-2 job, and appends the same order again before the
// old one is popped: its inputs (2 raw, 1 wood) post the missing 1 raw and
// 1 wood as kind-2 jobs.
func TestProductionCompletes031(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.031")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	q, b := w.productions[178], w.entity(178)
	if q == nil || q.left != 1 || b.Stock[0] != 1 || b.Stock[1] != 0 {
		t.Fatal("031: Maggotist one run from completion expected")
	}
	wanted, jobs := len(b.Wanted), len(w.dispatchers[cityKey{2, 2}].jobs[2])
	due, _ := w.sched.Due(q.task)
	for i := 0; i < due; i++ {
		w.sched.Step()
	}
	b = w.entity(178)
	if b.Stock[8] != 1 || !slices.Equal(b.Pickup, []uint32{8}) {
		t.Fatalf("stock %v pickup %v", b.Stock, b.Pickup)
	}
	if len(q.orders) != 1 || q.orders[0].object != 8 || len(q.orders[0].inputs) != 2 || q.orders[0].total != 3 {
		t.Fatalf("orders %+v", q.orders)
	}
	if len(b.Wanted) != wanted+2 || len(w.dispatchers[cityKey{2, 2}].jobs[2]) != jobs+3 {
		t.Fatalf("wanted %d (was %d), list-2 jobs %d (was %d)", len(b.Wanted), wanted,
			len(w.dispatchers[cityKey{2, 2}].jobs[2]), jobs)
	}
	if due, ok := w.sched.Due(q.task); !ok || due != productionRun {
		t.Fatalf("next run in %d (%v)", due, ok)
	}
}

// TestFinishStartsProduction: the original on a producer (.odb +0x11C = 8
// for the Maggotist) stores a new 0x13 queue with its first order (delay
// 1); with a queue already in +0x30 it only unparks it.
func TestFinishStartsProduction(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.031")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	b := w.entity(178)
	obj, _ := w.object(b.Layer, b.Slot)
	old := w.productions[178]
	old.task.Override = 5
	b.BuildingState = 1
	w.finishBuilding(b, obj)
	if w.productions[178] != old || old.task.Override != 0 {
		t.Fatal("existing queue not unparked")
	}
	old.task.Dead = true
	delete(w.productions, 178)
	b.BuildingState = 1
	w.finishBuilding(b, obj)
	q := w.productions[178]
	if q == nil || len(q.orders) != 1 || q.orders[0].object != obj.ProductionID || !q.start {
		t.Fatalf("queue %+v", q)
	}
	// Delay 1 from outside a tick: Schedule counts from the bucket being
	// run (Slot), which the next Step runs first.
	if due, ok := w.sched.Due(q.task); !ok || due != 2 {
		t.Fatalf("due %d (%v)", due, ok)
	}
}

// TestProductionPercent pins the original: 0 while the head waits for its
// inputs, then (10 - left) * 10 percent.
func TestProductionPercent(t *testing.T) {
	for left, want := range map[int]int{0: 0, 10: 0, 9: 10, 5: 50, 1: 90} {
		if got := (ProductionState{Left: left}).Percent(); got != want {
			t.Errorf("left %d: %d, want %d", left, got, want)
		}
	}
}
