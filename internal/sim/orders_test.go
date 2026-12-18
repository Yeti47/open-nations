package sim

import (
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// nearestOfClass is the active kind-2 object of a class nearest to at,
// other than skip.
func nearestOfClass(w *World, at Point, class int32, skip int32) *assets.Entity {
	var best *assets.Entity
	bestD := 1 << 30
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind != 2 || !e.Active || int32(e.ID) == skip || w.objClass(e) != class || e.Load == e.Resource.Reserved {
			continue
		}
		if d := mapDistance(w.n(), e.X, e.Y, at.X, at.Y); d < bestD {
			best, bestD = e, d
		}
	}
	return best
}

// TestOrderGather071: a 0x15 order on another tree retires Woodcutter
// 562's saved gather and gives it a retargeting gather on the new tree,
// marked as a player order; repeating the order changes nothing. The new
// gather claims a unit of the new tree once the work starts, and the old
// tree is left alone.
func TestOrderGather071(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	old := w.gathers[562]
	if old == nil || old.object != 14 {
		t.Fatal("071: Woodcutter 562 gathering tree 14 expected")
	}
	u := w.entity(562)
	tree := nearestOfClass(w, Point{u.X, u.Y}, classTree, 14)
	if tree == nil {
		t.Fatal("no other tree")
	}
	oldRes := w.entity(14).Resource.Reserved
	if n := w.OrderTarget([]uint16{562}, u.Owner, tree.ID, false); n != 1 {
		t.Fatalf("OrderTarget = %d", n)
	}
	g := w.gathers[562]
	if g == nil || g == old || !old.task.Dead || g.object != int32(tree.ID) || !g.retarget || !g.task.Order || u.Unit.Task != g.task.ID {
		t.Fatalf("new gather %+v, old dead %v", g, old.task.Dead)
	}
	if n := w.OrderTarget([]uint16{562}, u.Owner, tree.ID, false); n != 0 || w.gathers[562] != g {
		t.Fatal("repeated order replaced the gather")
	}
	for i := 0; i < 2000 && g.stage != gatherTake; i++ {
		w.Update(TickSeconds)
	}
	if g.stage != gatherTake || g.reserved != 1 || w.entity(tree.ID).Resource.Reserved < 1 {
		t.Fatalf("stage %d reserved %d, tree reserved %d", g.stage, g.reserved, w.entity(tree.ID).Resource.Reserved)
	}
	if w.entity(14).Resource.Reserved != oldRes {
		t.Fatalf("tree 14 reserved %d, was %d", w.entity(14).Resource.Reserved, oldRes)
	}
}

// TestOrderApproachAndStop071: a unit that does not work the object (a
// Transporter on a tree) gets an approach (0x07); the selection loop
// stops at the first unit the player may not command.
func TestOrderApproachAndStop071(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var tr *assets.Entity
	for _, id := range s.Players[0].Cities[0].BuildingSlots[SlotTransporter] {
		if e := w.entity(uint16(id)); e != nil && e.Unit.Target == -1 && w.units[e.ID] != nil {
			tr = e
			break
		}
	}
	if tr == nil {
		t.Fatal("no Transporter on the map")
	}
	tree := nearestOfClass(w, Point{tr.X, tr.Y}, classTree, -1)
	if w.works(tree, tr) {
		t.Fatal("Transporter works a tree")
	}
	// AI unit 574 first: the loop stops before the Transporter.
	if n := w.OrderTarget([]uint16{574, tr.ID}, tr.Owner, tree.ID, false); n != 0 || w.approaches[tr.ID] != nil {
		t.Fatalf("loop did not stop at a foreign unit: %d", n)
	}
	if n := w.OrderTarget([]uint16{tr.ID}, tr.Owner, tree.ID, false); n != 1 || w.approaches[tr.ID] == nil {
		t.Fatal("no approach order")
	}
	start := Point{tr.X, tr.Y}
	ticks := 0
	for i := 0; i < 3000 && w.approaches[tr.ID] != nil; i++ {
		ticks++
		w.Update(TickSeconds)
	}
	tr = w.entity(tr.ID)
	if mapDistance(w.n(), start.X, start.Y, tree.X, tree.Y) <= 2 || ticks < 10 {
		t.Fatalf("Transporter started next to the tree (%v, %d ticks)", start, ticks)
	}
	if w.approaches[tr.ID] != nil || tr.Unit.Task != -1 {
		t.Fatalf("approach still running, task %d", tr.Unit.Task)
	}
	if d := mapDistance(w.n(), tr.X, tr.Y, tree.X, tree.Y); d > 2 {
		t.Fatalf("Transporter ended %d from the tree", d)
	}
}

// TestPlayerMoveRetiresTask071: a 0x14 order marks the unit's gather dead
// and stores the new move task in +0x30; the destructor then returns
// nothing (no claim), the unit is no longer a gatherer, and +0x30 is empty
// once the walk ends. (071's player 0 is AI-flagged and 562 is in its 0x33
// Woodcutter list, whose phase 0 would give it a gather again; it is taken
// off the list here.)
func TestPlayerMoveRetiresTask071(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	for _, e := range w.aiEconomies {
		for i, l := range e.lists {
			e.lists[i] = slices.DeleteFunc(l, func(id uint16) bool { return id == 562 })
		}
	}
	g := w.gathers[562]
	u := w.entity(562)
	if g == nil {
		t.Fatal("no gather")
	}
	to := Point{u.X + 3, u.Y}
	if n := w.PlayerMove([]uint16{562}, u.Owner, func(uint16) Point { return to }); n != 1 {
		t.Fatal("move not ordered")
	}
	m := w.topMoves[562]
	if !g.task.Dead || w.gathers[562] != nil || m == nil || u.Unit.Task != m.task.ID || u.Unit.Task == g.task.ID {
		t.Fatalf("gather dead %v linked %v task %d move %v", g.task.Dead, w.gathers[562] != nil, u.Unit.Task, m)
	}
	for i := 0; i < 100; i++ {
		w.Update(TickSeconds)
	}
	u = w.entity(562) // births can reallocate the entity slice
	if w.gathers[562] != nil || u.Unit.Task != -1 {
		t.Fatalf("gather back %v, +0x30 = %d after the walk", w.gathers[562] != nil, u.Unit.Task)
	}
}

// TestOrderAttack029: a 0x15 order of the human Hunter 206 on the enemy
// unit 1644 (another faction true) installs an attack task 0x08 marked
// as a player order; repeating it changes nothing, and the Hunter hurts
// its target. The same click as an own target (+0x0F set) gives an
// approach instead.
func TestOrderAttack029(t *testing.T) {
	hurt := 0
	for seed := uint32(1); seed <= 4; seed++ {
		s, tables, odb := researchFixture(t, "SAVEGAME.029")
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		w.SetWeapons(loadWeapons(t))
		w.Seed(seed)
		u, foe := w.entity(206), w.entity(1644)
		if u == nil || foe == nil || !w.mayAct(u, foe, true) {
			t.Fatal("029: Hunter 206 may not attack 1644")
		}
		hp := foe.HP
		if n := w.OrderTarget([]uint16{206}, u.Owner, 1644, false); n != 1 {
			t.Fatalf("OrderTarget = %d", n)
		}
		a := w.attacks[206]
		if a == nil || a.target != 1644 || !a.task.Order || u.Unit.Task != a.task.ID {
			t.Fatalf("attack %+v", a)
		}
		if n := w.OrderTarget([]uint16{206}, u.Owner, 1644, false); n != 0 || w.attacks[206] != a {
			t.Fatal("repeated order replaced the attack")
		}
		for i := 0; i < 400 && w.entity(1644).HP == hp; i++ {
			w.Update(TickSeconds)
		}
		if w.entity(1644).HP < hp {
			hurt++
		}
	}
	if hurt == 0 {
		t.Fatal("no seed hurt 1644")
	}

	s, tables, odb := researchFixture(t, "SAVEGAME.029")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	if n := w.OrderTarget([]uint16{206}, w.entity(206).Owner, 1644, true); n != 1 || w.attacks[206] != nil || w.approaches[206] == nil {
		t.Fatal("own target: approach expected")
	}
}

// TestMayAct checks the original's rule table on SAVEGAME.029's units.
func TestMayAct(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.029")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	find := func(layer, slot int) *assets.Entity {
		for i := range s.Entities {
			e := &s.Entities[i]
			if e.Kind == 0 && e.Active && e.Layer == layer && e.Slot == slot {
				return e
			}
		}
		return nil
	}
	hunter, foe := w.entity(206), w.entity(1644)
	ally := find(hunter.Layer, SlotTransporter)
	if ally == nil {
		t.Skip("no Transporter of the Hunter's faction")
	}
	if !w.mayAct(hunter, foe, true) || w.mayAct(hunter, ally, true) {
		t.Error("Hunter: other faction yes, own faction no")
	}
	cr := *hunter
	cr.Slot = SlotCriminal
	if w.weaponOf(&cr) != nil && (w.mayAct(&cr, foe, true) || !w.mayAct(&cr, ally, true)) {
		t.Error("Criminal: own Transporters only")
	}
	dead := *foe
	dead.Active = false
	if w.mayAct(hunter, &dead, true) {
		t.Error("inactive target")
	}
}

// TestOrderPoliceHunt037: a Police unit ordered onto a Criminal gets a hunt
// 0x18 without a building, marked as a player order.
func TestOrderPoliceHunt037(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.037")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	var trs []uint16
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Kind == 0 && e.Active && e.Owner == 2 && e.Slot == SlotTransporter && e.Unit.Target == -1 && w.units[e.ID] != nil {
			trs = append(trs, e.ID)
		}
	}
	if len(trs) < 2 {
		t.Skip("need two Transporters outside")
	}
	cop, cr := trs[0], trs[1]
	w.retire(cop)
	w.convert(cop, slotPolice)
	w.retire(cr)
	w.convert(cr, SlotCriminal)
	if n := w.OrderTarget([]uint16{cop}, 2, cr, true); n != 1 {
		t.Fatalf("OrderTarget = %d", n)
	}
	h := w.hunts[cop]
	if h == nil || h.police != -1 || !h.task.Order || w.entity(cop).Unit.Task != h.task.ID {
		t.Fatalf("hunt %+v", h)
	}
}

// TestOrderBuildAndDeliver071: a Master builder ordered onto its city's
// construction site gets a build task 0x0C and the city's pending
// builder request for that site is dropped; a Transporter that carries
// something gets a carry 0x05 to a building trading through the city
// stock.
func TestOrderBuildAndDeliver071(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var builder, carrier, site, store *assets.Entity
	for i := range s.Entities {
		e := &s.Entities[i]
		if !e.Active || e.Owner != s.Players[0].ID {
			continue
		}
		switch {
		case e.Kind == 0 && e.Slot == slotBuilder && e.Unit.Target == -1 && builder == nil:
			builder = e
		case e.Kind == 0 && e.Slot == SlotTransporter && e.Unit.Target == -1 && w.units[e.ID] != nil && carrier == nil:
			carrier = e
		case e.Kind == 1 && e.BuildingState == assets.BuildingConstructing && site == nil:
			site = e
		case e.Kind == 1 && store == nil:
			if o, _ := w.object(e.Layer, e.Slot); usesCityStock(e, o) {
				store = e
			}
		}
	}
	if builder == nil || site == nil {
		t.Skip("071: no free Master builder or no site")
	}
	if p, c, ok := w.ownerCity(builder); ok {
		d := w.cityDispatcher(p, c)
		d.requests = append(d.requests, [2]int32{slotBuilder, int32(site.ID)})
	}
	if n := w.OrderTarget([]uint16{builder.ID}, builder.Owner, site.ID, true); n != 1 {
		t.Fatalf("OrderTarget = %d", n)
	}
	b := w.builds[builder.ID]
	if b == nil || b.building != site.ID || !b.task.Order {
		t.Fatalf("build %+v", b)
	}
	p, c, _ := w.ownerCity(builder)
	for _, r := range w.dispatchers[cityKey{p.ID, c.ID}].requests {
		if r == [2]int32{slotBuilder, int32(site.ID)} {
			t.Fatal("builder request kept")
		}
	}
	if carrier == nil || store == nil {
		t.Fatal("071: no Transporter outside or no city-stock building")
	}
	carrier.Load = 0
	if w.accepts(store, carrier) {
		t.Fatal("an empty-handed unit delivers")
	}
	carrier.Cargo, carrier.Load = 1, 3
	if n := w.OrderTarget([]uint16{carrier.ID}, carrier.Owner, store.ID, true); n != 1 {
		t.Fatalf("deliver OrderTarget = %d", n)
	}
	cj := w.carries[carrier.ID]
	if cj == nil || cj.job.dest != int32(store.ID) || cj.job.source != -1 || cj.job.cargo != carrier.Cargo || !cj.task.Order {
		t.Fatalf("carry %+v", cj)
	}
}

// TestOrderMoveHomeAndDropCargo covers unit info panel events 0x20
// (MOVEHOME) and 0x53 (WEGWERFEN).
func TestOrderMoveHomeAndDropCargo(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var u *assets.Entity
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Kind == 0 && e.Active && e.Owner == s.Players[0].ID && e.Slot == SlotTransporter && e.Unit.Target == -1 && w.units[e.ID] != nil {
			u = e
			break
		}
	}
	if u == nil {
		t.Skip("071: no Transporter outside")
	}
	// DropCargo (0x53) clears Load and display state, retiring the running task.
	u.Cargo, u.Load = 1, 4
	w.setAnimState(u.ID, AnimCarry)
	if !w.DropCargo(u.ID, u.Owner) {
		t.Fatal("DropCargo refused")
	}
	if u.Load != 0 || u.Anim.Base != AnimWalk || u.Unit.Task != -1 {
		t.Fatalf("after DropCargo: load %d anim %d task %d", u.Load, u.Anim.Base, u.Unit.Task)
	}
	if w.DropCargo(u.ID, u.Owner) {
		t.Fatal("DropCargo accepted empty-handed unit")
	}
	// OrderMoveHome (0x20) sends the unit to a passable cell near the active city.
	p, _ := s.PlayerByID(int(u.Owner))
	c, _ := p.ActiveCity()
	if !w.OrderMoveHome(u.ID, u.Owner) {
		t.Fatal("OrderMoveHome refused")
	}
	m := w.units[u.ID]
	tm := w.topMoves[u.ID]
	if m == nil || !m.Moving || tm == nil || tm.task == nil || tm.task.Order || u.Unit.Task != tm.task.ID {
		t.Fatalf("after OrderMoveHome: mover %+v topMove %+v task %d", m, tm, u.Unit.Task)
	}
	if d := mapDistance(w.n(), m.Goal.X, m.Goal.Y, int(c.X), int(c.Y)); d > 10 {
		t.Fatalf("move-home goal %v too far from active city (%d,%d): d=%d", m.Goal, c.X, c.Y, d)
	}
	if m.GoalZ != 0 {
		t.Errorf("move-home goal z %d, want 0", m.GoalZ)
	}
}

// TestPlayerMoveFanOut verifies the original's 0x14 fan-out rules: expanding
// square spiral order (ring 0, then ring 1 from (r,-r) along +y), hopMask
// 0x3E filtering (blocking resources/water/units), skipping units already
// standing at target, skipping redundant re-orders to the same goal, and
// stopping at the first non-orderable unit.
func TestPlayerMoveFanOut(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	tiles, err := assets.LoadGlobalTiles(testdata.EN("Data"))
	if err != nil {
		t.Fatalf("LoadGlobalTiles: %v", err)
	}
	w := NewWorld(s, tiles)
	w.SetResearchTables(tables, odb)

	// Collect 3 own Transporters on open land.
	var own []uint16
	owner := s.Players[0].ID
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Kind == 0 && e.Active && e.Owner == owner && e.Slot != SlotCriminal && e.Unit.Target == -1 && w.units[e.ID] != nil {
			own = append(own, e.ID)
			if len(own) == 3 {
				break
			}
		}
	}
	if len(own) < 3 {
		t.Fatal("need 3 own units in 071")
	}

	// Find an open 3x3 patch away from the 3 units.
	n := w.n()
	var target Point
	found := false
	for y := 2; y < n-2 && !found; y++ {
		for x := 2; x < n-2 && !found; x++ {
			clear := true
			for dy := -1; dy <= 1 && clear; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if w.cellFlags(x+dx, y+dy)&hopMask != 0 {
						clear = false
						break
					}
				}
			}
			if clear {
				target = Point{x, y}
				found = true
			}
		}
	}
	if !found {
		t.Fatal("no open 3x3 patch in 071")
	}

	// Spiral order around target: (0,0), (1,-1), (1,0), (1,1), ...
	// Block (1,-1) with a Kind-2 resource object (cellResource) so unit 2 skips to (1,0).
	ring1Corner := Point{target.X + 1, target.Y - 1}
	resID, ok := w.allocID()
	if !ok {
		t.Fatal("allocID failed")
	}
	w.save.AddEntity(assets.Entity{
		ID: resID, Kind: 2, X: ring1Corner.X, Y: ring1Corner.Y, W: 1, H: 1,
		Layer: 6, Slot: 20, Owner: -1, CityID: -1, BuildingState: -1,
		Active: true, HP: 1, BodyDecoded: true,
	})
	w.entIdx[resID] = len(w.save.Entities) - 1
	w.save.Cells[ring1Corner.Y*n+ring1Corner.X].Entity = resID

	if got := w.PlayerMove(own, owner, func(uint16) Point { return target }); got != 3 {
		t.Fatalf("PlayerMove fan-out = %d, want 3", got)
	}
	wantGoals := []Point{
		target,
		{target.X + 1, target.Y},
		{target.X + 1, target.Y + 1},
	}
	for i, id := range own {
		m := w.units[id]
		tm := w.topMoves[id]
		if m == nil || !m.Moving || m.Goal != wantGoals[i] {
			t.Fatalf("unit %d goal = %v (moving=%v), want %v", id, m.Goal, m != nil && m.Moving, wantGoals[i])
		}
		if tm == nil || !tm.task.Order {
			t.Fatalf("unit %d topMove Order = false, want true (+0x08 = 1)", id)
		}
	}

	// Re-ordering unit[0] alone to target does not replace its already-ordered move.
	prevTaskID := w.topMoves[own[0]].task.ID
	if got := w.PlayerMove(own[:1], owner, func(uint16) Point { return target }); got != 0 {
		t.Fatalf("redundant PlayerMove = %d, want 0", got)
	}
	if w.topMoves[own[0]].task.ID != prevTaskID {
		t.Fatal("redundant PlayerMove replaced the active ordered move")
	}

	// Unit already standing at target is skipped without blocking subsequent units.
	e0 := w.entity(own[0])
	atE0 := Point{e0.X, e0.Y}
	otherGoal := Point{target.X - 1, target.Y}
	if got := w.PlayerMove([]uint16{own[0], own[1]}, owner, func(uint16) Point { return atE0 }); got != 1 {
		t.Fatalf("PlayerMove with unit[0] at target = %d, want 1", got)
	}
	if w.units[own[0]].Goal != target {
		t.Fatalf("unit[0] at target was re-ordered to %v", w.units[own[0]].Goal)
	}
	// unit[1] gets ring 1 corner of atE0 since atE0 itself has unit[0] (cellUnit).
	if w.units[own[1]].Goal == atE0 {
		t.Fatalf("unit[1] stacked onto occupied %v", atE0)
	}
	_ = otherGoal

	// Loop stops at first non-orderable unit (foreign unit in the middle).
	var foreign uint16
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Kind == 0 && e.Active && e.Owner != owner && e.Unit.Target == -1 {
			foreign = e.ID
			break
		}
	}
	if foreign == 0 {
		t.Fatal("no foreign unit in 071")
	}
	prevGoal2 := w.units[own[2]].Goal
	if got := w.PlayerMove([]uint16{own[0], foreign, own[2]}, owner, func(uint16) Point { return otherGoal }); got != 1 {
		t.Fatalf("PlayerMove across foreign unit = %d, want 1", got)
	}
	if w.units[own[2]].Goal != prevGoal2 {
		t.Fatalf("unit after foreign unit changed goal %v -> %v", prevGoal2, w.units[own[2]].Goal)
	}
}
