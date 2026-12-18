package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func loadWeapons(t *testing.T) *assets.WDB {
	t.Helper()
	wdb, err := assets.LoadWDB(testdata.EN("Data", "dv.wdb"))
	if err != nil {
		t.Skipf("dv.wdb not present (%v)", err)
	}
	return wdb
}

// TestAttackReplays029To028 restores SAVEGAME.029's ten attack tasks (four
// units shooting at 1651, three chasing 195, two walking to
// building 818) and runs to 028's tick. rand() is not saved, so only the
// outcomes that every seed shares are checked: the saved fight's two
// deaths, 1651 (shot by 1585, 1593, 1604 and 12) and 195 (chased by 1371,
// 1466 and 1566).
// (818 is not compared: its two attackers are still arriving in 028 and the
// port's chase is quicker).
func TestAttackReplays029To028(t *testing.T) {
	for seed := uint32(1); seed <= 5; seed++ {
		s, tables, odb := researchFixture(t, "SAVEGAME.029")
		want, _, _ := researchFixture(t, "SAVEGAME.028")
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		w.SetWeapons(loadWeapons(t))
		w.Seed(seed)
		if len(w.attacks) != 10 {
			t.Fatalf("restored %d attack tasks", len(w.attacks))
		}
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
		}
		for _, id := range []uint16{1651, 195} {
			if e := w.entity(id); e.HP != 0 || e.Active {
				t.Errorf("seed %d: entity %d HP %d active %v, saved dead", seed, id, e.HP, e.Active)
			}
			if w.attacks[id] != nil {
				t.Errorf("seed %d: dead unit %d keeps its attack task", seed, id)
			}
		}
	}
}

// TestKillUnit covers the death bookkeeping: the city's slot list and
// counters, the workplace's worker list and the map cell.
func TestKillUnit(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var id uint16
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Kind == 0 && e.Active && e.Unit.Workplace != -1 && e.Unit.Target == -1 && w.units[e.ID] != nil {
			id = e.ID
			break
		}
	}
	if id == 0 {
		t.Skip("no working unit outside a building")
	}
	u := w.entity(id)
	_, c, ok := w.ownerCity(u)
	if !ok {
		t.Skip("unit without a city")
	}
	b := w.entity(uint16(u.Unit.Workplace))
	pop, res, workers, slot := c.Population, c.Residents, b.Workers, len(c.BuildingSlots[u.Slot])
	var effects [][2]int
	w.OnDeathEffect = func(eid uint16, slot int) {
		if w.entity(eid) == nil || !w.entity(eid).Active {
			t.Fatal("death effect posted after the unit left the map")
		}
		effects = append(effects, [2]int{int(eid), slot})
	}
	w.killUnit(id)
	w.killUnit(id) // a second slot-1 call makes no second effect
	if want := [][2]int{{int(id), u.Layer + deathPuff}}; len(effects) != 1 || effects[0] != want[0] {
		t.Fatalf("death effects %v, want %v", effects, want)
	}
	if u.Active || w.units[id] != nil || c.Population != pop-1 || c.Residents != res-1 ||
		len(c.BuildingSlots[u.Slot]) != slot-1 || b.Workers != workers-1 {
		t.Fatalf("after death: active %v pop %d/%d residents %d/%d slot list %d/%d workers %d/%d",
			u.Active, c.Population, pop, c.Residents, res, len(c.BuildingSlots[u.Slot]), slot, b.Workers, workers)
	}
	for _, wid := range b.WorkerList {
		if wid == uint32(id) {
			t.Fatal("dead unit still in the worker list")
		}
	}
	if cell := s.Cells[u.Y*s.N+u.X].Entity; cell == id {
		t.Fatal("dead unit still on the map")
	}
}

// TestDeathEffectSlot: the original's tail picks AZDIE/PIDIE/SADIE
// (11/12/13) by layer, expl3 (0x13) for the weapons 4 and 0x10, and
// nothing for animals or buildings.
func TestDeathEffectSlot(t *testing.T) {
	odb, err := assets.LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skip(err)
	}
	bombs := 0
	for _, o := range odb.Objects() {
		got := deathEffectSlot(o)
		switch {
		case o.Kind != 0:
			if got != -1 {
				t.Fatalf("%s (kind %d): slot %d", o.Name, o.Kind, got)
			}
		case o.Weapon == 4 || o.Weapon == 0x10:
			bombs++
			if got != 0x13 {
				t.Fatalf("%s: slot %d, want 0x13", o.Name, got)
			}
		case got != 11+o.Layer:
			t.Fatalf("%s (layer %d): slot %d", o.Name, o.Layer, got)
		}
	}
	if bombs == 0 {
		t.Fatal("no unit with weapon 4 or 0x10")
	}
	for slot, name := range map[int]string{11: "Die", 12: "Die", 13: "Die", 0x13: "expl3"} {
		if o, ok := odb.At(7, slot); !ok || o.Name != name {
			t.Fatalf("layer 7 slot %d is %q, want %q", slot, o.Name, name)
		}
	}
}

// TestCriminalReplays040To039: Criminal 1384 is attacking Transporter 1382
// (HP 9) in 040; by 039 the victim is dead and the Criminal's 0x17 lives
// on (it picks the next victim after 50 ticks). The Criminal gives up once
// its victim lost more than 9 since the attack began (+0x24 = 14), so the
// kill needs a hit of 5 or more from HP 5..9: it depends on the unsaved
// rand() stream, which every other draw (planting, idle dispatch 0x03)
// shifts. The saved outcome must hold for most seeds of 1..9.
func TestCriminalReplays040To039(t *testing.T) {
	killed := 0
	for seed := uint32(1); seed <= 9; seed++ {
		s, tables, odb := researchFixture(t, "SAVEGAME.040")
		want, _, _ := researchFixture(t, "SAVEGAME.039")
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		w.SetWeapons(loadWeapons(t))
		w.Seed(seed)
		c := w.criminals[1384]
		if c == nil || c.child == nil || c.child.target != 1382 || c.base != 14 {
			t.Fatalf("restored criminal %+v", c)
		}
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
		}
		if v := w.entity(1382); !v.Active && v.HP == 0 {
			killed++
		}
		if w.criminals[1384] == nil {
			t.Errorf("seed %d: the Criminal's task ended", seed)
		}
	}
	if killed < 5 {
		t.Errorf("victim killed on %d of 9 seeds, saved dead", killed)
	}
}

// TestStartCriminal: a new Criminal's 0x17 is due after 50 ticks and is the
// unit's task; with no Transporter in the city it just waits.
func TestStartCriminal(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.040")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	c := w.criminals[1384]
	w.retire(1384)
	w.startCriminal(1384)
	c = w.criminals[1384]
	if c == nil || w.topType(1384) != TaskCriminal {
		t.Fatal("no criminal task")
	}
	if d, ok := w.sched.Due(c.task); !ok || d != criminalPeriod+1 {
		t.Fatalf("due %d %v", d, ok)
	}
}

// TestPoliceHuntsCriminal turns a Transporter of SAVEGAME.037's Sajiki city
// (a Police station, no Criminals) into a Criminal: the Police spawner
// sends its resident on a hunt (0x18), the attack child wears the Criminal
// down to 80 %, it is jailed (0x19) and, after the sentence, released as
// a Transporter. No saved pair covers a live hunt, so the whole loop runs
// for several seeds.
func TestPoliceHuntsCriminal(t *testing.T) {
	for seed := uint32(1); seed <= 4; seed++ {
		s, tables, odb := researchFixture(t, "SAVEGAME.037")
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		w.SetWeapons(loadWeapons(t))
		w.Seed(seed)
		var cr uint16
		for i := range s.Entities {
			e := &s.Entities[i]
			if e.Kind == 0 && e.Active && e.Owner == 2 && e.Slot == SlotTransporter && e.Unit.Target == -1 && w.units[e.ID] != nil {
				cr = e.ID
				break
			}
		}
		if cr == 0 {
			t.Skip("no Transporter outside")
		}
		w.retire(cr)
		w.convert(cr, SlotCriminal)
		hunted, jailed, released := -1, -1, -1
		for i := 0; i < 2500; i++ {
			w.Update(TickSeconds)
			for _, h := range w.hunts {
				if h.target == int32(cr) && hunted < 0 {
					hunted = i
				}
			}
			if w.jails[cr] != nil && jailed < 0 {
				jailed = i
			}
			if w.entity(cr).Slot == SlotTransporter && released < 0 {
				released = i
			}
		}
		if hunted < 0 || jailed < hunted || released < jailed+jailTerm-50 {
			t.Errorf("seed %d: hunted %d jailed %d released %d", seed, hunted, jailed, released)
		}
		if e := w.entity(cr); e.Slot != SlotTransporter || !e.Active || e.HP == 0 {
			t.Errorf("seed %d: Criminal ends as slot %d HP %d active %v", seed, e.Slot, e.HP, e.Active)
		}
	}
}

// huntUnderway runs SAVEGAME.037 with a Transporter made a Criminal until
// a Police hunt has an attack child on it, and returns the world and hunt.
func huntUnderway(t *testing.T) (*World, *huntTask) {
	t.Helper()
	s, tables, odb := researchFixture(t, "SAVEGAME.037")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	w.Seed(1)
	var cr uint16
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Kind == 0 && e.Active && e.Owner == 2 && e.Slot == SlotTransporter && e.Unit.Target == -1 && w.units[e.ID] != nil {
			cr = e.ID
			break
		}
	}
	if cr == 0 {
		t.Skip("no Transporter outside")
	}
	w.retire(cr)
	w.convert(cr, SlotCriminal)
	for i := 0; i < 500; i++ {
		w.Update(TickSeconds)
		for _, h := range w.hunts {
			if h.target == int32(cr) && h.police != -1 && h.sub != nil {
				return w, h
			}
		}
	}
	t.Fatal("no hunt started")
	return nil, nil
}

// freeHunt steps until the retired hunt's task is popped and deleted.
func freeHunt(t *testing.T, w *World, h *huntTask) {
	t.Helper()
	for i := 0; i < 600; i++ {
		if _, queued := w.sched.Due(h.task); !queued {
			return
		}
		w.Update(TickSeconds)
	}
	t.Fatal("hunt task never deleted")
}

// TestPolicemanDeathDeactivatesPolice: the hunt's destructor the original for
// a dead Policeman clears the Police building's resident, deactivates it
// (state 0, upkeep returned, spawner killed) and requests a new Police
// resident.
func TestPolicemanDeathDeactivatesPolice(t *testing.T) {
	w, h := huntUnderway(t)
	b := w.entity(uint16(h.police))
	obj, _ := w.object(b.Layer, b.Slot)
	_, c, _ := w.ownerCity(b)
	charges := c.StandingCharges
	w.killUnit(h.unit)
	freeHunt(t, w, h)
	if b = w.entity(b.ID); b.BuildingState != assets.BuildingInactive || b.Resident != -1 || w.spawners[b.ID] != nil {
		t.Fatalf("Police state %d resident %d spawner %v", b.BuildingState, b.Resident, w.spawners[b.ID] != nil)
	}
	if c.StandingCharges != charges-obj.Upkeep {
		t.Errorf("standing charges %d, want %d", c.StandingCharges, charges-obj.Upkeep)
	}
	p, c2, _ := w.ownerCity(b)
	found := false
	for _, r := range w.cityDispatcher(p, c2).requests {
		found = found || r == [2]int32{slotPolice, int32(b.ID)}
	}
	for _, g := range w.gotos {
		found = found || g.building == b.ID
	}
	if !found {
		t.Error("no replacement request for the Police")
	}
}

// TestHuntCutShortDeactivatesPolice: a player move (0x14) retires a hunt
// whose attack child is running; the destructor deactivates the Police
// building but requests no replacement (the Policeman lives).
func TestHuntCutShortDeactivatesPolice(t *testing.T) {
	w, h := huntUnderway(t)
	b := w.entity(uint16(h.police))
	u := w.entity(h.unit)
	p, c, _ := w.ownerCity(u)
	before := len(w.cityDispatcher(p, c).requests)
	to := Point{u.X + 2, u.Y}
	if n := w.PlayerMove([]uint16{h.unit}, u.Owner, func(uint16) Point { return to }); n != 1 {
		t.Fatal("move not ordered")
	}
	freeHunt(t, w, h)
	if b = w.entity(b.ID); b.BuildingState != assets.BuildingInactive || b.Resident != -1 {
		t.Fatalf("Police state %d resident %d", b.BuildingState, b.Resident)
	}
	if n := len(w.cityDispatcher(p, c).requests); n > before {
		t.Errorf("requests %d -> %d for a living Policeman", before, n)
	}
}

func spawnTestUnit(t *testing.T, w *World, layer, slot int, at Point) *assets.Entity {
	t.Helper()
	id, ok := w.allocID()
	if !ok {
		t.Fatal("allocID failed")
	}
	obj, ok := w.object(layer, slot)
	if !ok {
		t.Fatalf("object (%d,%d) missing", layer, slot)
	}
	e := assets.Entity{
		ID: id, Kind: 0, X: at.X, Y: at.Y, W: 1, H: 1,
		Layer: layer, Slot: slot, Owner: int32(layer), CityID: -1, BuildingState: -1,
		Active: true, HP: obj.MaxHP, BodyDecoded: true,
		Unit: assets.UnitState{Active: true, Task: -1, Target: -1, Workplace: -1},
	}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	if n := w.n(); n > 0 {
		idx := wrap(at.Y, n)*n + wrap(at.X, n)
		w.save.Cells[idx].Entity = id
		w.occ[idx] = id
	}
	return w.entity(id)
}

func TestWeaponBombConsumesBomberAndDamagesTarget(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.029")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	w.Seed(1)

	// Spawn an Amazons Saboteur (slot 0x1A, weapon 4 "SabotageBombe": 500..600)
	// and target an enemy Pimmons building at Peace (relation 2 -> drops to 1).
	var target *assets.Entity
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Active && e.Kind == 1 && e.Layer == 1 && e.HP > 600 {
			target = e
			break
		}
	}
	if target == nil {
		t.Fatal("no Pimmons high-HP building in SAVEGAME.029")
	}
	w.setRelation(0, 1, 2)
	targetID, beforeHP := target.ID, target.HP
	sab := spawnTestUnit(t, w, 0, slotSaboteur, Point{target.X, target.Y})
	target = w.entity(targetID)
	h := &hitTask{w: w, target: targetID, hitter: sab.ID, cell: Point{target.X, target.Y}}
	h.run()

	if sab = w.entity(sab.ID); sab.Active {
		t.Errorf("Saboteur remained alive after bomb: active=%v", sab.Active)
	}
	target = w.entity(targetID)
	dmg := beforeHP - target.HP
	if dmg < 500 || dmg > 600 {
		t.Errorf("Saboteur bomb damage = %d, want 500..600", dmg)
	}
}

func TestMayActPriestAlliedHealAndSaboteur(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.029")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))

	var bldg *assets.Entity
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.Active && e.Kind == 1 && e.Layer == 1 {
			bldg = e
			break
		}
	}
	if bldg == nil {
		t.Fatal("no Pimmons building in SAVEGAME.029")
	}
	priest := spawnTestUnit(t, w, 0, slotPriest, Point{10, 10})
	sab := spawnTestUnit(t, w, 0, slotSaboteur, Point{11, 10})
	ally := spawnTestUnit(t, w, 1, SlotTransporter, Point{10, 11})
	ally.HP = 1

	w.setRelation(0, 1, 2) // Peace (not Alliance)
	if w.mayAct(priest, ally, true) {
		t.Error("Priest healed non-allied Peace unit")
	}
	w.setRelation(0, 1, relationAlliance)
	if !w.mayAct(priest, ally, true) {
		t.Error("Priest refused hurt allied unit (relation 3, heal=true)")
	}
	if w.mayAct(priest, ally, false) {
		t.Error("Priest healed allied unit when heal=false (scan path)")
	}
	ally.HP = 99999
	if w.mayAct(priest, ally, true) {
		t.Error("Priest targeted full-HP allied unit")
	}

	if !w.mayAct(sab, bldg, true) {
		t.Error("Saboteur refused enemy building")
	}
	if w.mayAct(sab, ally, true) {
		t.Error("Saboteur targeted unit instead of kind-1 building")
	}
}

func clearFlatPatch(t *testing.T, w *World, x0, y0, x1, y1 int) {
	t.Helper()
	n := w.n()
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			idx := y*n + x
			w.save.Cells[idx].Entity = assets.EmptyEntity
			w.save.Cells[idx].Packed &= 0xFF
			w.save.Cells[idx].Height = 140
			w.save.Cells[idx].Fog &^= fogAnchor
			delete(w.occ, idx)
		}
	}
}

func moveTestUnit(t *testing.T, w *World, id uint16, to Point) *assets.Entity {
	t.Helper()
	w.retire(id)
	u := w.entity(id)
	mu := w.units[id]
	if u == nil || mu == nil {
		t.Fatalf("unit %d missing", id)
	}
	n := w.n()
	old := u.Y*n + u.X
	if w.save.Cells[old].Entity == id {
		w.save.Cells[old].Entity = assets.EmptyEntity
		w.save.Cells[old].Fog &^= fogAnchor
		delete(w.occ, old)
	}
	u.X, u.Y, mu.X, mu.Y = to.X, to.Y, to.X, to.Y
	idx := to.Y*n + to.X
	w.save.Cells[idx].Entity = id
	w.save.Cells[idx].Fog |= fogAnchor
	w.occ[idx] = id
	return u
}

// TestSearchChasePathStopsWhenRangedReaches verifies the original forward A*
// stops at a cell where the weapon's line of fire reaches rather than walking
// into melee range.
func TestSearchChasePathStopsWhenRangedReaches(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	clearFlatPatch(t, w, 10, 10, 32, 24)
	const archerID = 1644
	archer := moveTestUnit(t, w, archerID, Point{12, 16})
	wp := w.weaponOf(archer)
	if wp == nil || wp.Range != 6 {
		t.Fatalf("archer weapon = %+v, want range 6", wp)
	}
	tgt := spawnTestUnit(t, w, 1, SlotTransporter, Point{24, 16})
	path, res := w.searchChasePath(w.units[archerID], wp, tgt)
	if res != 0 || len(path) == 0 {
		t.Fatalf("searchChasePath res=%d len=%d", res, len(path))
	}
	goal := path[len(path)-1]
	if !w.reaches(wp, goal, tgt) {
		t.Fatalf("goal %v does not reach target %v", goal, Point{tgt.X, tgt.Y})
	}
	if d := mapDistance(w.n(), goal.X, goal.Y, tgt.X, tgt.Y); d < 4 {
		t.Errorf("ranged chase stopped too close at distance %d (goal=%v)", d, goal)
	}
	if !w.StartAttack(archerID, tgt.ID) {
		t.Fatal("StartAttack refused")
	}
	before := w.combatOf(archerID).lastShot
	for i := 0; i < 80 && w.combatOf(archerID).lastShot == before; i++ {
		w.Update(TickSeconds)
	}
	if w.combatOf(archerID).lastShot == before {
		t.Fatal("archer never fired after chasing into range")
	}
	archer = w.entity(archerID)
	if d := mapDistance(w.n(), archer.X, archer.Y, tgt.X, tgt.Y); d < 4 {
		t.Errorf("archer walked too close before firing: dist=%d at (%d,%d)", d, archer.X, archer.Y)
	}
}

// TestSearchChasePathAvoidsBuildingBlockForRanged checks that when a building
// blocks line of fire within range, the original routes around it until
// World.reaches succeeds instead of stopping behind the wall.
func TestSearchChasePathAvoidsBuildingBlockForRanged(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	clearFlatPatch(t, w, 10, 10, 26, 22)
	const archerID = 1644
	archer := moveTestUnit(t, w, archerID, Point{13, 16})
	wp := w.weaponOf(archer)
	tgt := spawnTestUnit(t, w, 1, SlotTransporter, Point{18, 16})

	// Put three inert building cells as a wall at x=16, y=15..17.
	n := w.n()
	for _, y := range []int{15, 16, 17} {
		wall := assets.Entity{ID: 6100 + uint16(y), Kind: 1, X: 16, Y: y, W: 1, H: 1, Layer: 1, Slot: slotDwelling,
			Active: true, BuildingState: assets.BuildingFinished}
		w.save.AddEntity(wall)
		w.entIdx[wall.ID] = len(w.save.Entities) - 1
		w.save.Cells[y*n+16].Entity = wall.ID
		w.occ[y*n+16] = wall.ID
	}
	archer = w.entity(archerID)
	tgt = w.entity(tgt.ID)
	if w.reaches(wp, Point{archer.X, archer.Y}, tgt) {
		t.Fatal("wall did not block initial line of fire")
	}
	path, res := w.searchChasePath(w.units[archerID], wp, tgt)
	if res != 0 || len(path) == 0 {
		t.Fatalf("searchChasePath around wall failed: res=%d len=%d", res, len(path))
	}
	goal := path[len(path)-1]
	if !w.reaches(wp, goal, tgt) {
		t.Errorf("goal %v does not have clear line of fire around wall to %v", goal, Point{tgt.X, tgt.Y})
	}
}

// TestAttackReplansWhenTargetMovesOutOfReach verifies an active chase move
// updates its path seamlessly when the target moves outside its current Goal's reach.
func TestAttackReplansWhenTargetMovesOutOfReach(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	clearFlatPatch(t, w, 10, 10, 42, 22)
	const archerID = 1644
	archer := moveTestUnit(t, w, archerID, Point{12, 16})
	wp := w.weaponOf(archer)
	tgt := spawnTestUnit(t, w, 1, SlotTransporter, Point{26, 16})
	tid := tgt.ID
	w.moverReady(tid)
	if !w.StartAttack(archerID, tid) {
		t.Fatal("StartAttack failed")
	}
	for i := 0; i < 12 && w.attacks[archerID] != nil && w.attacks[archerID].move == nil; i++ {
		w.Update(TickSeconds)
	}
	atk := w.attacks[archerID]
	if atk == nil || atk.move == nil {
		t.Fatal("attack chase move did not start")
	}
	oldGoal := w.units[archerID].Goal
	moveTestUnit(t, w, tid, Point{34, 16})
	tgt = w.entity(tid)
	if w.reaches(wp, oldGoal, tgt) {
		t.Fatal("oldGoal still reaches moved target")
	}
	for i := 0; i < 20; i++ {
		w.Update(TickSeconds)
	}
	if w.attacks[archerID] == nil || w.attacks[archerID].move == nil {
		t.Fatal("chase move ended unexpectedly")
	}
	newGoal := w.units[archerID].Goal
	if newGoal == oldGoal || !w.reaches(wp, newGoal, w.entity(tid)) {
		t.Errorf("did not replan Goal to reach moved target: old=%v new=%v", oldGoal, newGoal)
	}
}

// TestAttackMoveStepCostFast verifies the original line 170: a unit moving under
// top-level TaskAttack off-road gets base-1 step delay instead of base+1.
func TestAttackMoveStepCostFast(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	clearFlatPatch(t, w, 10, 10, 26, 20)
	// Ensure off-road (Fog&1 == 0) on step cell (13, 16) and (14, 16).
	n := w.n()
	for _, x := range []int{12, 13, 14} {
		w.save.Cells[16*n+x].Fog &^= 1
	}
	const unitID = 1644
	u := moveTestUnit(t, w, unitID, Point{12, 16})
	mu := w.units[unitID]
	east, _ := DirForStep(1, 0)
	mu.Dir = east
	u.Direction = east

	// 1. Plain move off-road: base + 1.
	w.startMove(unitID, Point{13, 16})
	mu.Path = []Point{{13, 16}}
	mu.PathState = 0
	if got, want := w.moveStep(mu), mu.StepCost[0]+1; got != want {
		t.Fatalf("plain off-road moveStep = %d, want %d (base+1)", got, want)
	}

	// 2. Top-level TaskAttack move off-road: base - 1.
	tgt := spawnTestUnit(t, w, 1, SlotTransporter, Point{24, 16})
	u = moveTestUnit(t, w, unitID, Point{12, 16})
	mu = w.units[unitID]
	mu.Dir = east
	u.Direction = east
	if !w.StartAttack(unitID, tgt.ID) {
		t.Fatal("StartAttack failed")
	}
	atk := w.attacks[unitID]
	atk.chasePath([]Point{{13, 16}})
	if got, want := w.moveStep(mu), mu.StepCost[0]-1; got != want {
		t.Errorf("TaskAttack off-road moveStep = %d, want %d (base-1)", got, want)
	}
}

func TestAttackAnimationAndProjectile(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	clearFlatPatch(t, w, 10, 10, 26, 20)
	w.HasAnimSet = func(layer, slot, set int) bool {
		return slot != slotPriest && set == AnimWorkAlt
	}

	// 1. Ranged Archer (1644) firing at a distant enemy spawns ST0 one-shot and
	// a flying Projectile during flight.
	const archerID = 1644
	a := moveTestUnit(t, w, archerID, Point{12, 16})
	tgt := spawnTestUnit(t, w, 0, SlotTransporter, Point{16, 16})
	east, _ := DirForStep(1, 0)
	w.units[archerID].Dir = east
	a.Direction = east
	w.combatOf(archerID).lastShot = -1000
	s := &shotStep{w: w, unit: archerID, target: tgt.ID}
	s.run()

	a = w.entity(archerID)
	if !a.Anim.Playing || a.Anim.Group != AnimWorkAlt || a.Anim.Repeats != 0 {
		t.Fatalf("ranged Anim = %+v, want Playing=true Group=AnimWorkAlt Repeats=0", a.Anim)
	}
	if len(w.projectiles) != 1 {
		t.Fatalf("spawned projectiles = %d, want 1", len(w.projectiles))
	}
	p := w.projectiles[0]
	if p.Slot != 10 || p.From != (Point{12, 16}) || p.To != (Point{16, 16}) || p.End <= p.Start {
		t.Fatalf("projectile = %+v", p)
	}
	// Advance clock to mid-flight and verify Projectiles() returns it, then past End and verify pruning.
	for w.Clock() < p.Start {
		w.Update(TickSeconds)
	}
	if got, arrived := w.Projectiles(); len(got) != 1 || len(arrived) != 0 {
		t.Fatalf("mid-flight Projectiles() = %d, want 1", len(got))
	}
	for w.Clock() < p.End+TickSeconds {
		w.Update(TickSeconds)
	}
	if flying, arrived := w.Projectiles(); len(flying) != 0 || len(arrived) != 1 || arrived[0] != p {
		t.Fatalf("on arrival: flying=%v arrived=%v, want a single completed flight", flying, arrived)
	}
	if _, arrived := w.Projectiles(); len(arrived) != 0 {
		t.Fatal("projectile arrival was delivered twice")
	}

	// 2. Priest (no set 1) uses AnimWork (set 2) and spawns no projectile.
	priest := spawnTestUnit(t, w, 0, slotPriest, Point{13, 17})
	ally := spawnTestUnit(t, w, 0, SlotTransporter, Point{14, 17})
	ally.HP = 1
	priest.Direction = east
	w.units[priest.ID] = &Unit{ID: priest.ID, X: priest.X, Y: priest.Y, Dir: east}
	w.combatOf(priest.ID).lastShot = -1000
	(&shotStep{w: w, unit: priest.ID, target: ally.ID}).run()
	priest = w.entity(priest.ID)
	if !priest.Anim.Playing || priest.Anim.Group != AnimWork {
		t.Fatalf("priest Anim = %+v, want Playing=true Group=AnimWork", priest.Anim)
	}
	if len(w.projectiles) != 0 {
		t.Fatalf("priest spawned projectile: %+v", w.projectiles)
	}
}
