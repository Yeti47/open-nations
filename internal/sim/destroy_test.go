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

// pickBuilding returns the first active building in state st of a founded
// city whose test accepts it.
func pickBuilding(t *testing.T, w *World, st int32, ok func(*assets.Entity) bool) *assets.Entity {
	t.Helper()
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind != 1 || !e.Active || e.BuildingState != st {
			continue
		}
		if _, c, found := w.ownerCity(e); !found || !c.Founded {
			continue
		}
		if ok(e) {
			return e
		}
	}
	t.Skip("no matching building")
	return nil
}

// debrisOf lists the Debris objects on the building's footprint.
func debrisOf(w *World, x0, y0, x1, y1 int) []*assets.Entity {
	var out []*assets.Entity
	n := w.n()
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if e := w.entity(w.save.Cells[wrap(y, n)*n+wrap(x, n)].Entity); e != nil &&
				e.Layer == debrisLayer && e.Slot == debrisSlot {
				out = append(out, e)
			}
		}
	}
	return out
}

// TestDestroyFinishedBuilding: an empty finished building is deactivated
// at once, collapses over 9 one-tick stages after the delay-0 queue and is
// removed on the 10th tick; its workers join the unemployed queue, the
// city loses it from its slot list and +0x4C (not +0x44/+0x48: no unit
// death), and its stone cost lies as Debris.
func TestDestroyFinishedBuilding(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.070")
	b := pickBuilding(t, w, assets.BuildingFinished, func(e *assets.Entity) bool {
		o, _ := w.object(e.Layer, e.Slot)
		return len(e.Occupants) == 0 && o.Costs[resourceStone] > 0 && e.Slot != slotTownHall
	})
	id := b.ID
	obj, _ := w.object(b.Layer, b.Slot)
	_, c, _ := w.ownerCity(b)
	pop, res, fin, sites := c.Population, c.Residents, c.Finished, c.Constructing
	workers := append([]uint32(nil), b.WorkerList...)
	queue := len(c.ResidentList)
	x0, y0, x1, y1 := w.footprint(b)

	w.destroyBuilding(id)
	if b.Active || b.BuildingState != assets.BuildingInactive || w.collapses[id] == nil {
		t.Fatalf("after the first call: active %v state %d collapse %v", b.Active, b.BuildingState, w.collapses[id])
	}
	ticks := 0
	for w.collapses[id] != nil && ticks < 50 {
		w.Update(TickSeconds)
		ticks++
	}
	if ticks != 10 {
		t.Errorf("removed after %d ticks, want 10 (delay 0, 9 stages)", ticks)
	}
	b = w.entity(id)
	if b != nil && (b.HasArt || b.Active) {
		t.Fatalf("building still drawn/active")
	}
	for _, s := range c.BuildingSlots[obj.Slot] {
		if s == uint32(id) {
			t.Errorf("still in its city slot list")
		}
	}
	if c.Finished != fin-1 || c.Constructing != sites {
		t.Errorf("finished %d sites %d, want %d %d", c.Finished, c.Constructing, fin-1, sites)
	}
	if c.Population != pop || c.Residents != res {
		t.Errorf("population %d residents %d changed (unit death path)", c.Population, c.Residents)
	}
	active := 0
	for _, wid := range workers {
		u := w.entity(uint16(wid))
		if u == nil || !u.Active {
			continue
		}
		active++
		if u.Unit.Workplace != -1 {
			t.Errorf("worker %d keeps workplace %d", wid, u.Unit.Workplace)
		}
	}
	if len(c.ResidentList) != queue+active {
		t.Errorf("unemployed queue %d, want %d", len(c.ResidentList), queue+active)
	}
	// Debris: chunk = max(stone/(rows*cols), 3), or the stone when <= 2.
	rubble := int32(obj.Costs[resourceStone])
	cells := int32(max(obj.Rows, 1) * max(obj.Cols, 1))
	chunk := rubble / cells
	if chunk < 3 {
		chunk = min(rubble, 3)
	}
	want := min(rubble, chunk*cells)
	got := int32(0)
	debris := debrisOf(w, x0, y0, x1, y1)
	for _, d := range debris {
		got += d.Load
		// The original: +0x4D = 1, +0x4E = 0 (class 0 takes no case).
		if d.Cargo != resourceStone || !d.Resource.Removable || d.Resource.Standing {
			t.Errorf("debris %d cargo %d removable %v standing %v", d.ID, d.Cargo, d.Resource.Removable, d.Resource.Standing)
		}
	}
	if got != want {
		t.Errorf("debris holds %d stone, want %d (cost %d over %d cells)", got, want, rubble, cells)
	}
	// Taking the last unit clears the pile off the map.
	if len(debris) == 0 {
		t.Fatal("no Debris")
	}
	d := debris[0]
	d.Load = 0
	w.yieldChanged(d)
	if d.Active || w.save.At(d.X, d.Y).Entity == d.ID {
		t.Errorf("emptied debris %d still on the map (active %v)", d.ID, d.Active)
	}
}

// TestDestroyWaitsForOccupants: occupants are sent out first and the
// collapse waits (10 ticks per check) until they are out.
func TestDestroyWaitsForOccupants(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.070")
	b := pickBuilding(t, w, assets.BuildingFinished, func(e *assets.Entity) bool {
		return len(e.Occupants) > 0 && e.Slot != slotTownHall
	})
	id := b.ID
	occ := append([]uint32(nil), b.Occupants...)
	w.destroyBuilding(id)
	if len(w.entity(id).Occupants) != 0 {
		t.Fatalf("occupants %v not sent out", w.entity(id).Occupants)
	}
	for _, o := range occ {
		if w.leaving[uint16(o)] == nil {
			t.Errorf("occupant %d has no leave task", o)
		}
	}
	for i := 0; i < 500 && w.collapses[id] != nil; i++ {
		w.Update(TickSeconds)
	}
	if w.collapses[id] != nil {
		t.Fatal("collapse never ended")
	}
	for _, o := range occ {
		if u := w.entity(uint16(o)); u != nil && u.Unit.Target != -1 {
			t.Errorf("occupant %d still inside %d", o, u.Unit.Target)
		}
	}
}

// TestDestroySite: a construction site's collapse counts its progress in
// tenths, its debris is the stone cost minus the stone still needed plus
// the stone delivered, and it leaves +0x50, not +0x4C.
func TestDestroySite(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.071")
	b := pickBuilding(t, w, assets.BuildingConstructing, func(e *assets.Entity) bool {
		q := w.sites[e.ID]
		return q != nil && len(q.orders) > 0 && e.Slot != slotTownHall && len(e.Occupants) == 0
	})
	id := b.ID
	_, c, _ := w.ownerCity(b)
	fin, sites := c.Finished, c.Constructing
	o := w.sites[id].orders[0]
	wantStages := (o.total - o.remaining) * 10 / o.total
	w.destroyBuilding(id)
	col := w.collapses[id]
	if col == nil || col.stages != wantStages {
		t.Fatalf("collapse %+v, want %d stages", col, wantStages)
	}
	if w.sites[id] != nil {
		t.Error("construction queue kept")
	}
	for i := 0; i < 50 && w.collapses[id] != nil; i++ {
		w.Update(TickSeconds)
	}
	if c.Constructing != sites-1 || c.Finished != fin {
		t.Errorf("sites %d finished %d, want %d %d", c.Constructing, c.Finished, sites-1, fin)
	}
}

// TestHitDestroysBuilding: a hit taking a building to 0 goes through the
// building's zero-HP handler, not the unit death.
func TestHitDestroysBuilding(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.070")
	b := pickBuilding(t, w, assets.BuildingFinished, func(e *assets.Entity) bool { return e.Slot != slotTownHall })
	_, c, _ := w.ownerCity(b)
	pop := c.Population
	b.HP = 0
	w.atZeroHP(b)
	if w.collapses[b.ID] == nil {
		t.Fatal("no collapse task")
	}
	if c.Population != pop {
		t.Errorf("population %d → %d", pop, c.Population)
	}
}

// TestYieldStageAndCollapseDisplay covers the M5 display events from Slice 2:
// building collapse 0x49/0x4A stepping Frame down from 9 to 0, yield stage
// 0x26 on debris/sapling growth, and felled tree base switch + WO0 one-shot.
func TestYieldStageAndCollapseDisplay(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.070")
	w.SetFrames = func(layer, slot, set int) int { return 4 }

	b := pickBuilding(t, w, assets.BuildingFinished, func(e *assets.Entity) bool {
		o, _ := w.object(e.Layer, e.Slot)
		return len(e.Occupants) == 0 && o.Costs[resourceStone] > 0 && e.Slot != slotTownHall
	})
	bid := b.ID
	x0, y0, x1, y1 := w.footprint(b)
	w.destroyBuilding(bid)
	b = w.entity(bid)
	if b.Anim.Group != 0 || b.Frame != 9 {
		t.Fatalf("collapse start display: group=%d frame=%d, want (0, 9)", b.Anim.Group, b.Frame)
	}
	w.Update(TickSeconds)
	b = w.entity(bid)
	if b.Frame != 8 {
		t.Fatalf("after 1 collapse tick: frame=%d, want 8", b.Frame)
	}
	for ticks := 0; w.collapses[bid] != nil && ticks < 50; ticks++ {
		w.Update(TickSeconds)
	}
	debris := debrisOf(w, x0, y0, x1, y1)
	if len(debris) == 0 {
		t.Fatal("expected Debris after stone building collapsed")
	}
	d := debris[0]
	if d.Load > 0 && d.Resource.Capacity > 1 {
		d.Load--
		want := uint8(((d.Resource.Capacity - d.Load) * 3) / d.Resource.Capacity % 4)
		w.yieldChanged(d)
		if d.Frame != want {
			t.Errorf("debris yield stage frame=%d, want %d (load=%d cap=%d)", d.Frame, want, d.Load, d.Resource.Capacity)
		}
	}

	var unitID, treeID uint16
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if !e.Active {
			continue
		}
		if unitID == 0 && e.Kind == 0 {
			unitID = e.ID
		}
		if treeID == 0 && e.Kind == 2 && e.Resource.Standing && w.objClass(e) == classTree {
			treeID = e.ID
		}
	}
	if unitID == 0 || treeID == 0 {
		t.Skip("no active unit/tree in SAVEGAME.070")
	}
	tree := w.entity(treeID)
	treeSlot := tree.Slot
	emptyCell := Point{tree.X, tree.Y}
	g := &gatherTask{w: w, unit: unitID}
	g.work(w.entity(unitID), tree)
	if tree.Resource.Standing || tree.Anim.Base != 0 || tree.Anim.Group != AnimWork || !tree.Anim.Playing {
		t.Errorf("felled tree state: standing=%v anim=%+v, want false, base=0 group=%d playing=true",
			tree.Resource.Standing, tree.Anim, AnimWork)
	}

	w.removeObject(tree)
	sid, ok := w.createResource(emptyCell, treeSlot, true)
	if !ok {
		t.Fatal("createResource sapling failed")
	}
	for step := 1; step <= 3; step++ {
		s := w.entity(sid)
		if w.grow(s) {
			t.Fatalf("sapling matured early at step %d", step)
		}
		if int(s.Frame) != step {
			t.Errorf("sapling step %d: frame=%d, want %d", step, s.Frame, step)
		}
	}
	s := w.entity(sid)
	if !w.grow(s) {
		t.Fatal("sapling did not mature at step 4")
	}
	if s.Frame != 0 || !s.Resource.Standing || s.Anim.Base != treeStanding || s.Load != s.Resource.Capacity {
		t.Errorf("grown tree state: frame=%d standing=%v base=%d load=%d cap=%d",
			s.Frame, s.Resource.Standing, s.Anim.Base, s.Load, s.Resource.Capacity)
	}
}

// TestCollapseSaveRestore verifies 0x25 (TaskCollapse) save and restore
// round-trip both from an in-progress synthetic collapse and from
// pair-031-end-SAVEGAME.000.
func TestCollapseSaveRestore(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.070")
	b := pickBuilding(t, w, assets.BuildingFinished, func(e *assets.Entity) bool {
		return len(e.Occupants) > 0 && e.Slot != slotTownHall
	})
	id := b.ID
	w.destroyBuilding(id)
	w.Update(TickSeconds) // run once: leaving occupants still walking out
	c := w.collapses[id]
	if c == nil {
		t.Fatal("collapse ended in 1 tick")
	}
	wantStages, wantRubble, wantLeaving := c.stages, c.rubble, slices.Clone(c.leaving)

	raw, err := w.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	odb, err := assets.LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skip(err)
	}
	tmp := filepath.Join(t.TempDir(), "collapse.sav")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s2, err := assets.LoadSavegameODB(tmp, odb)
	if err != nil {
		t.Fatalf("LoadSavegameODB: %v", err)
	}
	w2 := NewWorld(s2, testTiles(t))
	c2 := w2.collapses[id]
	if c2 == nil {
		t.Fatalf("collapse %d not restored", id)
	}
	if c2.stages != wantStages || c2.rubble != wantRubble || !slices.Equal(c2.leaving, wantLeaving) {
		t.Fatalf("restored collapse = (stages=%d rubble=%d leaving=%v), want (%d %d %v)",
			c2.stages, c2.rubble, c2.leaving, wantStages, wantRubble, wantLeaving)
	}
	for i := 0; i < 200 && w2.collapses[id] != nil; i++ {
		w2.Update(TickSeconds)
	}
	if w2.collapses[id] != nil {
		t.Fatal("restored collapse did not finish")
	}

	// Real capture with a live 0x25 task on the ring.
	p031 := testdata.Traces("pair-031-end-SAVEGAME.000")
	s3, err := assets.LoadSavegameODB(p031, odb)
	if err != nil {
		return
	}
	w3 := NewWorld(s3, testTiles(t))
	if len(w3.collapses) == 0 {
		t.Fatal("expected live 0x25 collapse in pair-031-end-SAVEGAME.000")
	}
	got3, err := w3.Marshal()
	if err != nil {
		t.Fatalf("pair-031-end Marshal: %v", err)
	}
	if want3 := expectedAfterLoad(t, p031, odb); !bytes.Equal(got3, want3) {
		t.Errorf("pair-031-end strict Marshal differs (first diff 0x%x)", firstDiff(got3, want3))
	}
	for i := 0; i < 200 && len(w3.collapses) != 0; i++ {
		w3.Update(TickSeconds)
	}
	if len(w3.collapses) != 0 {
		t.Fatal("pair-031-end collapse did not finish")
	}
}

// TestCollapseStartPlaysSound covers event 0x49: a building's collapse start
// plays sound table entry 53 once, the later slot-1 call that removes it
// plays nothing.
func TestCollapseStartPlaysSound(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.070")
	b := pickBuilding(t, w, assets.BuildingFinished, func(e *assets.Entity) bool { return e.Slot != slotTownHall })
	type cue struct {
		id    uint16
		sound int
	}
	var got []cue
	w.OnSound = func(id uint16, sound int) { got = append(got, cue{id, sound}) }
	bid := b.ID
	b.HP = 0
	w.atZeroHP(b)
	if len(got) != 1 || got[0] != (cue{bid, 53}) {
		t.Fatalf("collapse start sounds = %v, want one (%d, 53)", got, bid)
	}
	for ticks := 0; w.collapses[bid] != nil && ticks < 200; ticks++ {
		w.Update(TickSeconds)
	}
	if len(got) != 1 {
		t.Errorf("sounds after the collapse ended = %v, want still one", got)
	}
}
