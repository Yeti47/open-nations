package sim

import (
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// replayTo runs w to the after save's tick.
func replayTo(w *World, after *assets.Savegame) {
	for w.sched.Ticks < after.Ticks {
		w.Update(TickSeconds)
	}
}

// pileAt is the pile standing on the cell, or nil.
func pileAt(w *World, x, y int) *assets.Entity {
	n := w.n()
	id := w.save.Cells[wrap(y, n)*n+wrap(x, n)].Entity
	if id == assets.EmptyEntity {
		return nil
	}
	if e := w.entity(id); e != nil && e.Kind == 2 && e.Active {
		return e
	}
	return nil
}

// dueOf is the ticks until the restored or created task with this id runs.
func dueOf(w *World, id int32) int {
	for b := range w.sched.buckets {
		for _, t := range w.sched.buckets[b] {
			if t.ID == id {
				d, _ := w.sched.Due(t)
				return d
			}
		}
	}
	return -1
}

// savedSet is the set the save writer stores: the original ends a playing
// one-shot first, so it is the base set.
func savedSet(e *assets.Entity) int32 {
	if e.Anim.Playing {
		return e.Anim.Base
	}
	return e.Anim.Group
}

// TestRipeningReplays034To033: every pile SAVEGAME.034 holds unripe (yield
// 0, set 1, a 0x1D task) is, 498 ticks later in 033, either ripe (yield 1,
// set 0, no task) or still waiting with the same due tick.
func TestRipeningReplays034To033(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	want, _, _ := researchFixture(t, "SAVEGAME.033")
	var unripe []uint16
	for _, e := range s.Entities {
		if e.Kind == 2 && e.Layer == pileLayer && e.Slot >= 17 && e.Slot <= 28 && e.Active && e.Load == 0 && e.Resource.Task != -1 {
			unripe = append(unripe, e.ID)
		}
	}
	if len(unripe) == 0 {
		t.Fatal("no unripe pile in 034")
	}
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	replayTo(w, want)
	ripened := 0
	for _, id := range unripe {
		g, ok := want.EntityByID(id)
		if !ok || !g.Active {
			continue
		}
		e := w.entity(id)
		if e.Load != g.Load || savedSet(e) != g.Anim.Group || (e.Resource.Task == -1) != (g.Resource.Task == -1) {
			t.Errorf("pile %d: yield %d set %d task %d, want %d %d %d", id, e.Load, savedSet(e), e.Resource.Task,
				g.Load, g.Anim.Group, g.Resource.Task)
			continue
		}
		if g.Resource.Task == -1 {
			ripened++
			continue
		}
		st, _ := taskByID(want, g.Resource.Task)
		if d := dueOf(w, e.Resource.Task); d != want.Scheduler.Delay(st) {
			t.Errorf("pile %d: ripening due %d, want %d", id, d, want.Scheduler.Delay(st))
		}
	}
	if ripened == 0 {
		t.Error("no pile ripened")
	}
}

// TestPlantingReplays034To033: Maggot keeper 1634 is in stage 2 at (98,
// 212, 93) in SAVEGAME.034. It walks back to Maggot culturing 1650; on its
// first step off the cell the Maggots pile (slot 25) is created there,
// unripe, with its ripening task due exactly as 033's pile 1478, and posted
// as a gather job. (033 gives it id 1478: that session's free list had
// already handed out the lower ids; a load starts from the lowest.)
func TestPlantingReplays034To033(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	want, _, _ := researchFixture(t, "SAVEGAME.033")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	if p := w.plantings[1634]; p == nil || p.stage != 2 || p.at != [3]int{98, 212, 93} || p.slot != 25 {
		t.Fatalf("restored planting %+v", p)
	}
	replayTo(w, want)
	g, _ := want.EntityByID(1478)
	e := pileAt(w, 98, 212)
	if e == nil {
		t.Fatal("no pile planted at (98, 212)")
	}
	if e.Slot != g.Slot || e.Z != g.Z || e.Load != 0 || e.Anim.Group != 1 || e.Resource.Capacity != g.Resource.Capacity {
		t.Errorf("pile slot %d z %d yield %d set %d capacity %d, want %d %d 0 1 %d",
			e.Slot, e.Z, e.Load, e.Anim.Group, e.Resource.Capacity, g.Slot, g.Z, g.Resource.Capacity)
	}
	st, _ := taskByID(want, g.Resource.Task)
	if d := dueOf(w, e.Resource.Task); d != want.Scheduler.Delay(st) {
		t.Errorf("ripening due %d, want %d", d, want.Scheduler.Delay(st))
	}
	b := w.entity(1650)
	p, c, _ := w.ownerCity(b)
	if d := w.dispatchers[cityKey{p.ID, c.ID}]; d == nil || !slices.Contains(d.jobs[3], uint32(e.ID)) {
		t.Error("pile not posted as a gather job (list 3)")
	}
}

// TestPlantingReplays033To032: SAVEGAME.033's planting of 1634 is in stage
// 1 (walking to its cell). 87 ticks later, in 032, it is in stage 3 with
// the cell recorded and the pile placed: the port ends in the same stage,
// cell and due tick, and the Maggots pile on (98, 218) ripens on 032's
// tick.
func TestPlantingReplays033To032(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.033")
	want, _, _ := researchFixture(t, "SAVEGAME.032")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	replayTo(w, want)
	p := w.plantings[1634]
	st, ok := taskByID(want, 70127)
	if p == nil || !ok {
		t.Fatalf("planting %v, saved %v", p != nil, ok)
	}
	r := st.Record
	pl := r.Payload
	at := [3]int{int(int32(u32le(pl[17:]))), int(int32(u32le(pl[21:]))), int(int32(u32le(pl[25:])))}
	if p.stage != int(i32(r, 2)) || p.placed != (r.Payload[12] != 0) || p.at != at {
		t.Errorf("stage %d placed %v at %v, want %d %v %v", p.stage, p.placed, p.at, i32(r, 2), r.Payload[12] != 0, at)
	}
	if d := dueOf(w, p.task.ID); d != want.Scheduler.Delay(st) {
		t.Errorf("due %d, want %d", d, want.Scheduler.Delay(st))
	}
	g, _ := want.EntityByID(1575)
	e := pileAt(w, g.X, g.Y)
	if e == nil || e.Slot != g.Slot {
		t.Fatalf("pile at (%d, %d): %v", g.X, g.Y, e)
	}
	ws, _ := taskByID(want, g.Resource.Task)
	if d := dueOf(w, e.Resource.Task); d != want.Scheduler.Delay(ws) {
		t.Errorf("ripening due %d, want %d", d, want.Scheduler.Delay(ws))
	}
}

// TestGrowerWaitsAtTenPiles: Mushroom farm 1458 has 10 Mushrooms within
// radius 6 in SAVEGAME.034..032, so its spawner 57435 only ever returns 99
// (the saved due ticks replay).
func TestGrowerWaitsAtTenPiles(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	want, _, _ := researchFixture(t, "SAVEGAME.033")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	b := w.entity(1458)
	if n := w.countPiles(Point{b.X, b.Y}, 21); n != pileLimit {
		t.Fatalf("%d piles, want %d", n, pileLimit)
	}
	replayTo(w, want)
	st, _ := taskByID(want, 57435)
	if d := dueOf(w, 57435); d != want.Scheduler.Delay(st) {
		t.Errorf("spawner due %d, want %d", d, want.Scheduler.Delay(st))
	}
}

// TestDwellingSendsTransporterOut: a Transporter that goes into a finished
// dwelling (.odb +0xB8 & 8) with nothing in +0x30 starts a spawner (299);
// its run sends the last Transporter out again (default branch) and ends
// with the building empty, clearing +0x30.
func TestDwellingSendsTransporterOut(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var dw, tr *assets.Entity
	for i := range s.Entities {
		e := &s.Entities[i]
		if dw == nil && e.Kind == 1 && e.Slot == 37 && e.Finished() && len(e.Occupants) == 0 && !w.holdsTask(e.ID) {
			dw = e
		}
	}
	for i := range s.Entities {
		e := &s.Entities[i]
		if dw != nil && e.Kind == 0 && e.Slot == SlotTransporter && e.Layer == dw.Layer && w.units[e.ID] != nil &&
			w.topType(e.ID) == -1 && w.leaving[e.ID] == nil {
			tr = e
			break
		}
	}
	if dw == nil || tr == nil {
		t.Fatal("no empty dwelling with an idle Transporter")
	}
	bid, uid := dw.ID, tr.ID
	w.goInside(uid, bid)
	sp := w.spawners[bid]
	// Queued outside a run, a delay-d task runs on the (d+1)th tick.
	if sp == nil || dueOf(w, sp.task.ID) != spawnerHousing+1 {
		t.Fatalf("spawner %v", sp != nil)
	}
	for i := 0; i <= spawnerHousing; i++ {
		w.Update(TickSeconds)
	}
	if w.leaving[uid] == nil || slices.Contains(w.entity(bid).Occupants, uint32(uid)) {
		t.Error("Transporter not sent out")
	}
	if w.spawners[bid] != nil {
		t.Error("spawner kept in +0x30 after the building emptied")
	}
}

// TestSpawnerSendsPlanter: Maggot culturing 1400 holds 5 Maggots piles in
// SAVEGAME.033, so its spawner 70293 (due in 89 ticks) kills keeper 1376's
// task, gives it a planting task for slot 25 + rand() % 4, queues it and
// sends the keeper out, then ends (+0x30 cleared). Once outside, stage 0
// picks a cell beside the building and the keeper walks there.
func TestSpawnerSendsPlanter(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.033")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	b := w.entity(1400)
	if n := w.countPiles(Point{b.X, b.Y}, 25); n >= pileLimit {
		t.Fatalf("%d piles", n)
	}
	due := dueOf(w, 70293)
	for i := 0; i < due; i++ {
		w.Update(TickSeconds)
	}
	p := w.plantings[1376]
	if p == nil || p.building != 1400 || p.slot < 25 || p.slot >= 25+pileSlots {
		t.Fatalf("planting %+v", p)
	}
	if w.spawners[1400] != nil || w.leaving[1376] == nil || p.task.Override != assignDelay {
		t.Errorf("spawner kept %v, leaving %v, parked %d", w.spawners[1400] != nil, w.leaving[1376] != nil, p.task.Override)
	}
	for i := 0; i < 40 && p.stage == 0; i++ {
		w.Update(TickSeconds)
	}
	if p.stage != 1 && !(p.stage == 2 && p.placed) {
		t.Errorf("stage %d placed %v", p.stage, p.placed)
	}
}

// TestPlanterWalksHomeInWalkSet033: grower 1634 (SAVEGAME.033, planting
// stage 1) plays its work set with 100 repeats (event 0x19) at the planting
// cell, then walks back to its building. The first hop's display event 0x13
// ends the playing one-shot, so the unit walks in its base set, not gliding
// in the work set.
func TestPlanterWalksHomeInWalkSet033(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.033")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p := w.plantings[1634]
	if p == nil || p.stage != 1 {
		t.Fatalf("033: planting %+v", p)
	}
	worked, walked := false, false
	for i := 0; i < 400 && !walked; i++ {
		w.Update(TickSeconds)
		u := w.entity(1634)
		switch {
		case p.stage == 2 && u.Anim.Playing && u.Anim.Group == AnimWork:
			worked = true
		case p.stage == 3 && (u.X != p.at[0] || u.Y != p.at[1]):
			if u.Anim.Playing || u.Anim.Group != u.Anim.Base {
				t.Fatalf("walking home in set %d (playing %v, base %d)", u.Anim.Group, u.Anim.Playing, u.Anim.Base)
			}
			walked = true
		}
	}
	if !worked || !walked {
		t.Fatalf("worked %v walked %v", worked, walked)
	}
}
