package sim

import (
	"path/filepath"
	"sort"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestSpiralOrder: the original's spiral visits the centre, then ring r from
// (r,-r) along +y, -x, -y, +x (the start corner twice), then ring r+1
// from (r+1,-(r+1)).
func TestSpiralOrder(t *testing.T) {
	var got []Point
	spiral(Point{}, 3, func(p Point, ring int) bool {
		got = append(got, p)
		return false
	})
	want := []Point{{0, 0},
		{1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1},
		{2, -2}, {2, -1}, {2, 0}, {2, 1}, {2, 2}, {1, 2}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("spiral %v, want prefix %v", got[:len(want)], want)
		}
	}
	if len(got) != 1+9+17 {
		t.Fatalf("%d cells for rings 0..2", len(got))
	}
}

// TestGatherWorkStep: stage 5 fells a standing object first (25 ticks),
// then a non-Hunter claims one unit (+0x30 = 1, object +0x54 += 1) and
// works 100 ticks; the destructor the original returns the claim.
func TestGatherWorkStep(t *testing.T) {
	s := &assets.Savegame{N: 16, Cells: make([]assets.Cell, 256)}
	u := assets.Entity{ID: 1, Slot: 0x13, Kind: 0}
	u.Unit.Active, u.Unit.Task = true, 7
	o := assets.Entity{ID: 2, Kind: 2, X: 1, Cargo: 1, Load: 6, Active: true}
	o.Resource = assets.ResourceState{Standing: true, Removable: true, Capacity: 6}
	s.Entities = []assets.Entity{u, o}
	w := NewWorld(s, testTiles(t))
	g := &gatherTask{w: w, unit: 1, object: 2, stage: gatherWorking, resource: 1}
	g.bind(&Task{ID: 7, Type: TaskGather})
	w.gathers[1] = g
	if d := g.run(); d != gatherFell || g.stage != gatherWorking || w.entity(2).Resource.Standing {
		t.Fatalf("fell: delay %d stage %d standing %v", d, g.stage, w.entity(2).Resource.Standing)
	}
	if d := g.run(); d != gatherWork || g.stage != gatherTake || g.reserved != 1 || w.entity(2).Resource.Reserved != 1 {
		t.Fatalf("work: delay %d stage %d reserved %d/%d", d, g.stage, g.reserved, w.entity(2).Resource.Reserved)
	}
	g.free()
	if w.entity(2).Resource.Reserved != 0 || w.gathers[1] != nil || w.entity(1).Unit.Task != -1 {
		t.Fatalf("free: reserved %d, linked %v, unit task %d", w.entity(2).Resource.Reserved, w.gathers[1] != nil, w.entity(1).Unit.Task)
	}
}

// TestGatherTasksRestored: every saved top-level gather task (51 in the
// shipped saves) is restored with its child chain; a carry child shares the
// gather's task.
func TestGatherTasksRestored(t *testing.T) {
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	files, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	sort.Strings(files)
	total := 0
	for _, f := range files {
		s, err := assets.LoadSavegameODB(f, odb)
		if err != nil {
			continue
		}
		saved := 0
		for _, st := range s.Scheduler.Tasks {
			if st.Type == TaskGather {
				saved++
			}
		}
		w := NewWorld(s, testTiles(t))
		w.objects = odb
		// A gather parked by an interrupt (defend 0x08, flee 0x26; +0x04
		// = 5) is restored into its park entry (linkParks), not w.gathers:
		// SAVEGAME.025/026, the AI attack wave.
		parked := 0
		for _, ps := range w.parks {
			for _, pe := range ps {
				if pe.task != nil && pe.task.Type == TaskGather {
					parked++
				}
			}
		}
		if len(w.gathers)+parked != saved {
			t.Errorf("%s: %d gathers restored (+%d parked), %d saved", filepath.Base(f), len(w.gathers), parked, saved)
		}
		for unit, g := range w.gathers {
			if c, ok := g.sub.(*carryTask); ok && (w.carries[unit] != c || c.task != g.task || !c.child) {
				t.Errorf("%s: unit %d carry child not linked", filepath.Base(f), unit)
			}
		}
		total += saved
		for i := 0; i < 600; i++ {
			w.Update(TickSeconds)
		}
	}
	if total != 617 {
		t.Fatalf("%d saved gather tasks, want 617", total)
	}
}

// TestGatherReplays071To070: SAVEGAME.071 has five gatherers (two
// Woodcutters, three Miners across both cities), two of them delivering.
// Replayed to SAVEGAME.070's tick both cities' stocks match, which closes
// the AI city's former one-wood/one-stone gap, and so do every gather
// task's object, stage and claim, the units' cargo and the objects' yield
// and reservations (+0x3C/+0x54).
func TestGatherReplays071To070(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.071")
	want, _, _ := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	ww := NewWorld(want, testTiles(t))
	for w.sched.Ticks < want.Ticks {
		w.Update(TickSeconds)
	}
	for pi := range s.Players {
		for ci := range s.Players[pi].Cities {
			if got, exp := s.Players[pi].Cities[ci].Resources, want.Players[pi].Cities[ci].Resources; got != exp {
				t.Errorf("player %d city %d stock %v, want %v", pi, ci, got, exp)
			}
		}
	}
	for _, id := range []uint16{555, 562, 567, 574, 576} {
		g, wg := w.gathers[id], ww.gathers[id]
		if g == nil || wg == nil || g.object != wg.object || g.stage != wg.stage || g.reserved != wg.reserved {
			t.Errorf("unit %d gather %+v, want %+v", id, g, wg)
			continue
		}
		u, wu := w.entity(id), entityOf(want, id)
		if u.Cargo != wu.Cargo || u.Load != wu.Load {
			t.Errorf("unit %d carries %d/%d, want %d/%d", id, u.Cargo, u.Load, wu.Cargo, wu.Load)
		}
		o, wo := w.entity(uint16(g.object)), entityOf(want, uint16(g.object))
		if o.Load != wo.Load || o.Resource.Reserved != wo.Resource.Reserved {
			t.Errorf("object %d yield %d reserved %d, want %d %d", g.object, o.Load, o.Resource.Reserved, wo.Load, wo.Resource.Reserved)
		}
	}
}

// TestDispatcherGathersCocoa067: SAVEGAME.067's dispatcher lists six Cocoa
// piles that stay because the city's Cocoa stock is at its cap. With one
// unit taken out, the dispatcher gives the nearest idle Transporter a
// gather task: it fetches a pile (removed when exhausted) and brings the
// stock back to the cap; the entry is dropped and the Transporter is idle
// again.
func TestDispatcherGathersCocoa067(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.067")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	d := w.dispatchers[cityKey{0, 0}]
	if d == nil || len(d.jobs[3]) != 6 {
		t.Fatal("067 dispatcher with six Cocoa piles not restored")
	}
	c := d.city
	c.Resources[0]--
	var unit uint16
	var pile int32
	for i := 0; i < 3000 && (unit == 0 || w.gathers[unit] != nil); i++ {
		w.Update(TickSeconds)
		if unit != 0 {
			continue
		}
		for id, g := range w.gathers {
			if w.entity(id).Slot == SlotTransporter && !g.retarget {
				unit, pile = id, g.object
			}
		}
	}
	if unit == 0 {
		t.Fatal("no gather task assigned")
	}
	if w.gathers[unit] != nil {
		t.Fatalf("Transporter %d still gathering", unit)
	}
	p := w.entity(uint16(pile))
	u := w.entity(unit)
	if c.Resources[0] != c.StorageCap || p.Active || p.Load != 0 || u.Load != 0 || u.Unit.Task != -1 {
		t.Fatalf("stock %d/%d, pile %d active %v load %d, unit load %d task %d",
			c.Resources[0], c.StorageCap, pile, p.Active, p.Load, u.Load, u.Unit.Task)
	}
	for _, id := range d.jobs[3] {
		if int32(id) == pile {
			t.Fatal("served pile still listed")
		}
	}
}
