package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestCarryToConstructionSite runs a whole carry job on SAVEGAME.071: an
// idle Transporter walks to the Town hall, queues, goes in, takes one of
// Dwellings 579's wanted materials and comes out, walks to the site and
// unloads into its own stock from the entrance cell (does not take units
// into a construction site).
func TestCarryToConstructionSite(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	school := w.entity(579)
	_, c, _ := w.ownerCity(school)
	hall := w.nearestStorage(school)
	var carrier uint16
	found := false
	for _, id := range c.BuildingSlots[SlotTransporter] {
		if u := w.units[uint16(id)]; u != nil && w.carries[uint16(id)] == nil {
			carrier, found = uint16(id), true
			break
		}
	}
	if !found {
		t.Fatal("no Transporter on the map")
	}
	r := int32(school.Wanted[0])
	// Start empty-handed so the city stock change is only the cargo.
	w.entity(carrier).Cargo, w.entity(carrier).Load = -1, 0
	cityStock, siteStock, wanted := c.Resources[r], school.Stock[r], len(school.Wanted)
	pending := siteInput(w, 579, r)
	h := w.entity(uint16(hall))
	doors := [2]int32{h.Door, school.Door}
	entered := 0
	w.OnEntityHidden = func(id uint16) {
		if id == carrier {
			entered++
		}
	}
	if !w.StartCarry(carrier, hall, 579, 579) {
		t.Fatal("StartCarry failed")
	}
	// The carry ends inside the site; the leave task then puts it outside.
	for i := 0; i < 3000 && (w.carries[carrier] != nil || w.units[carrier] == nil); i++ {
		w.Update(TickSeconds)
	}
	if w.carries[carrier] != nil {
		t.Fatal("carry did not finish in 3000 ticks")
	}
	// Re-resolve: staffing creates Transporter 581 in this window and the
	// entity slice may have moved.
	u := w.entity(carrier)
	school, h = w.entity(579), w.entity(uint16(hall))
	if entered != 1 || w.units[carrier] == nil || !u.HasArt || u.Load != 0 {
		t.Fatalf("entered %d times, on map %v, load %d", entered, w.units[carrier] != nil, u.Load)
	}
	// The site also receives the saved carry of Transporter 549 (stone, the
	// same resource), restored and finished in the same window; the saved
	// builder 548 uses what arrives.
	used := pending - siteInput(w, 579, r)
	if c.Resources[r] != cityStock-1 || school.Stock[r]+used != siteStock+2 || len(school.Wanted) != wanted-1 {
		t.Fatalf("city %d (was %d), site %d + used %d (was %d), wanted %d (was %d)",
			c.Resources[r], cityStock, school.Stock[r], used, siteStock, len(school.Wanted), wanted)
	}
	if h.Door != doors[0] || school.Door != doors[1] || len(h.EntryQueue) != 0 || len(school.EntryQueue) != 0 {
		t.Fatalf("doors %d/%d (were %v), queues %v %v", h.Door, school.Door, doors, h.EntryQueue, school.EntryQueue)
	}
	for _, o := range school.Occupants {
		if o == uint32(carrier) {
			t.Fatal("carrier left in the School's occupants")
		}
	}
}

// TestCarryFromEmptyStoreReposts: a carry whose store has run dry fails
// at the source; its destructor gives the cargo back to the site's wanted
// list with a new job, so the site is not forgotten (it was, until the
// player paused and resumed it).
func TestCarryFromEmptyStoreReposts(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	school := w.entity(579)
	p, c, _ := w.ownerCity(school)
	hall := w.nearestStorage(school)
	var carrier uint16
	found := false
	for _, id := range c.BuildingSlots[SlotTransporter] {
		if u := w.units[uint16(id)]; u != nil && w.carries[uint16(id)] == nil {
			carrier, found = uint16(id), true
			break
		}
	}
	if !found {
		t.Fatal("no Transporter on the map")
	}
	r := int32(school.Wanted[0])
	w.entity(carrier).Cargo, w.entity(carrier).Load = -1, 0
	count := func() (wanted, jobs int) {
		for _, v := range w.entity(579).Wanted {
			if int32(v) == r {
				wanted++
			}
		}
		if d := w.dispatchers[cityKey{p.ID, c.ID}]; d != nil {
			for _, l := range d.jobs[1:3] {
				for _, id := range l {
					if id == 579 {
						jobs++
					}
				}
			}
		}
		return
	}
	wanted, jobs := count()
	if !w.StartCarry(carrier, hall, 579, 579) {
		t.Fatal("StartCarry failed")
	}
	if n, _ := count(); n != wanted-1 {
		t.Fatalf("StartCarry popped %d wanted, want 1", wanted-n)
	}
	// The store stays empty, so no carrier can load it and the dispatcher
	// keeps the job. The carry ends inside the store, parked under the
	// leave task; the ring deletes it (destructor) once the leave is done.
	task := w.carries[carrier].task
	freed := false
	free := task.Free
	task.Free = func() { free(); freed = true }
	for i := 0; i < 3000 && !freed; i++ {
		c.Resources[r] = 0
		w.Update(TickSeconds)
	}
	if !freed {
		t.Fatal("carry was not deleted in 3000 ticks")
	}
	if u := w.entity(carrier); u.Load != 0 {
		t.Fatalf("carrier loaded %d from an empty store", u.Load)
	}
	school = w.entity(579)
	n, m := count()
	// One job per wanted entry, as in every shipped save (the test's own
	// StartCarry left its job behind, which the dispatcher dropped while the
	// wanted list was empty).
	if n != wanted || m != n || len(school.Wanted) == 0 || int32(school.Wanted[0]) != r {
		t.Fatalf("after the failed carry: wanted %d (was %d), jobs %d (were %d), head %v",
			n, wanted, m, jobs, school.Wanted)
	}
}

func entityOf(s *assets.Savegame, id uint16) assets.Entity {
	e, _ := s.EntityByID(id)
	return e
}

// siteInput is how much of resource r a site's construction order still
// has to consume (0 when the order is gone).
func siteInput(w *World, site uint16, r int32) int32 {
	q := w.sites[site]
	if q == nil || len(q.orders) == 0 {
		return 0
	}
	n := int32(0)
	for _, in := range q.orders[0].inputs {
		if in[0] == r {
			n += in[1]
		}
	}
	return n
}

// TestTransportReplays071To070: SAVEGAME.071 holds two carries in flight to
// Dwellings 579 (Transporter 550 queued with wood, 549 walking with stone)
// and a dispatcher with one more stone job. Replayed to SAVEGAME.070's tick,
// the restored carries deliver, the dispatcher hands the stone job to 550
// once its wood is in, and then deletes itself: the city stock, the
// rotation counters (+0x5C4..), city +0x04 and both carriers match 070.
// The saved builder 548 (build task 0x0C) uses the deliveries: the site's
// stock, HP, construction queue and the builder's work cell match too (road
// wear is unsaved rand(), so 7/9 seeds finish the final step by 070's tick).
func TestTransportReplays071To070(t *testing.T) {
	want, _, _ := researchFixture(t, "SAVEGAME.070")
	ww := NewWorld(want, testTiles(t))
	exact := 0
	for seed := uint32(1); seed <= 9; seed++ {
		s, tables, odb := researchFixture(t, "SAVEGAME.071")
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		w.Seed(seed)
		if w.carries[549] == nil || w.carries[550] == nil {
			t.Fatal("saved carries not restored")
		}
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
		}
		for _, id := range []uint16{549, 550} {
			got := w.entity(id)
			exp, _ := want.EntityByID(id)
			if w.carries[id] != nil || got.Load != exp.Load || got.Cargo != exp.Cargo {
				t.Errorf("seed %d Transporter %d: carrying %v, cargo %d load %d, want cargo %d load %d",
					seed, id, w.carries[id] != nil, got.Cargo, got.Load, exp.Cargo, exp.Load)
			}
		}
		c, wc := s.Players[0].Cities[0], want.Players[0].Cities[0]
		if c.Resources != wc.Resources || c.JobRotation != wc.JobRotation || c.TaskRefs[0] != wc.TaskRefs[0] {
			t.Fatalf("seed %d city stock %v rotation %v dispatcher %d, want %v %v %d",
				seed, c.Resources, c.JobRotation, c.TaskRefs[0], wc.Resources, wc.JobRotation, wc.TaskRefs[0])
		}
		if len(w.dispatchers) != 0 {
			t.Fatalf("seed %d dispatcher not deleted", seed)
		}
		site, ws := w.entity(579), entityOf(want, 579)
		q, wq := w.sites[579], ww.sites[579]
		b, wb := w.builds[548], ww.builds[548]
		u, wu := w.entity(548), entityOf(want, 548)
		if site.Stock == ws.Stock && site.HP == ws.HP && len(site.EntryQueue) == 0 && len(site.Wanted) == 0 &&
			q != nil && wq != nil && q.count == wq.count && q.orders[0].remaining == wq.orders[0].remaining &&
			len(q.orders[0].inputs) == len(wq.orders[0].inputs) && q.hpStep == wq.hpStep &&
			b != nil && wb != nil && b.stage == wb.stage && b.corner == wb.corner && b.work == wb.work && b.working == wb.working &&
			u.X == wu.X && u.Y == wu.Y && u.Direction == wu.Direction {
			exact++
		}
	}
	if exact < 7 {
		t.Fatalf("%d/9 seeds matched 070's construction state exactly, want >= 7", exact)
	}
}

// TestRedirectedCarrierLeavesEntryQueue: a Transporter that queues at a
// construction site to unload and is then sent to gather berries leaves the
// site's entry queue (its enter dies with the carry). Kept at the head, it
// blocked every later carrier and the Master builder for good, and the site
// never got its material.
func TestRedirectedCarrierLeavesEntryQueue(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	site := w.entity(579)
	_, c, _ := w.ownerCity(site)
	hall := w.nearestStorage(site)
	var carrier uint16
	found := false
	for _, id := range c.BuildingSlots[SlotTransporter] {
		if u := w.units[uint16(id)]; u != nil && w.carries[uint16(id)] == nil {
			carrier, found = uint16(id), true
			break
		}
	}
	if !found {
		t.Fatal("no Transporter on the map")
	}
	if !w.StartCarry(carrier, hall, 579, 579) {
		t.Fatal("StartCarry failed")
	}
	queued := func() bool {
		for _, id := range w.entity(579).EntryQueue {
			if id == uint32(carrier) {
				return true
			}
		}
		return false
	}
	for i := 0; i < 3000 && !queued(); i++ {
		w.Update(TickSeconds)
	}
	if !queued() {
		t.Fatal("the carrier never queued at the site")
	}
	var bush uint16
	for _, e := range w.save.Entities {
		if e.Active && e.Kind == 2 && w.works(&e, w.entity(carrier)) {
			bush = e.ID
			break
		}
	}
	if bush == 0 {
		t.Fatal("no resource object the Transporter works")
	}
	if w.OrderTarget([]uint16{carrier}, w.entity(carrier).Owner, bush, false) != 1 {
		t.Fatal("the gather order was refused")
	}
	if queued() {
		t.Fatalf("the redirected carrier is still in the site's entry queue %v", w.entity(579).EntryQueue)
	}
	if w.carries[carrier] != nil || w.gathers[carrier] == nil {
		t.Fatal("the carrier did not switch to gathering")
	}
}
