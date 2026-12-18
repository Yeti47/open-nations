package sim

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func wildWorld(t *testing.T, name string, seed uint32) (*World, *assets.Savegame) {
	t.Helper()
	s, tables, odb := researchFixture(t, name)
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.Seed(seed)
	return w, s
}

// shape is the 0x24's child as the saved type ("6", "1f", "2a", "2a 6").
func (a *animalTask) shape() string {
	switch c := a.sub.(type) {
	case nil:
		return ""
	case *moveChild:
		return "6"
	case *turnTask:
		return "1f"
	case *grazeTask:
		if c.sub != nil {
			return "2a 6"
		}
		return "2a"
	}
	return "?"
}

// TestWildlifeRestores rebuilds every saved animal behaviour 0x24 with
// its home, state and child, every regrowth 0x1E and the global respawn
// list 0x37.
func TestWildlifeRestores(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(files) == 0 {
		t.Skip("no savegames: original/ is absent")
	}
	animals, regrowths, respawns := 0, 0, 0
	for _, f := range files {
		name := filepath.Base(f)
		w, s := wildWorld(t, name, 1)
		for _, st := range s.Scheduler.Tasks {
			r := st.Record
			switch st.Type {
			case TaskAnimal:
				if st.Dead || r == nil {
					continue
				}
				animals++
				a := w.animals[uint16(i32(r, 0))]
				if a == nil || a.task.ID != st.ID {
					t.Errorf("%s: 0x24 %d not restored", name, st.ID)
					continue
				}
				if a.home != (Point{int(i32(r, 2)), int(i32(r, 3))}) || a.state != i32(r, 4) {
					t.Errorf("%s: 0x24 %d home %v state %d", name, st.ID, a.home, a.state)
				}
				want := ""
				if c := r.Child; c != nil {
					want = fmt.Sprintf("%x", c.Type)
					if c.Type == TaskGraze && c.Child != nil && c.Child.Type == 0x06 {
						want += " 6"
					}
				}
				if got := a.shape(); got != want {
					t.Errorf("%s: 0x24 %d child %q, saved %q", name, st.ID, got, want)
				}
				if u := w.units[a.animal]; u == nil || u.Mask != animalMask {
					t.Errorf("%s: animal %d is not a 0x3D mover", name, a.animal)
				}
			case TaskRegrowth:
				regrowths++
				if findTask(w, st.ID) == nil {
					t.Errorf("%s: 0x1E %d not restored", name, st.ID)
				}
			case TaskRespawn:
				respawns++
				if w.respawn == nil || w.respawn.task.ID != st.ID || len(w.respawn.entries) != int(i32(r, 0)) {
					t.Errorf("%s: 0x37 %d not restored", name, st.ID)
				}
			}
		}
	}
	if animals == 0 || regrowths == 0 || respawns == 0 {
		t.Fatalf("restored %d 0x24, %d 0x1E, %d 0x37", animals, regrowths, respawns)
	}
	t.Logf("%d 0x24, %d 0x1E, %d 0x37", animals, regrowths, respawns)
}

// TestRegrowthLoadQuirk: a loaded 0x1E has +0x28 = 0, so it adds one unit
// when its countdown reaches 0 and then never again.
func TestRegrowthLoadQuirk(t *testing.T) {
	w, s := wildWorld(t, "SAVEGAME.029", 1)
	n := 0
	for _, st := range s.Scheduler.Tasks {
		if st.Type != TaskRegrowth || st.Dead {
			continue
		}
		task := findTask(w, st.ID)
		o := w.entity(uint16(i32(st.Record, 0)))
		count := i32(st.Record, 2)
		if task == nil || o == nil || count < 1 || o.Load+1 >= o.Resource.Capacity {
			continue
		}
		n++
		load := o.Load
		for k := int32(0); k < count+30; k++ {
			if d := task.Run(); d != regrowPeriod {
				t.Fatalf("object %d: run %d returned %d", o.ID, k, d)
			}
		}
		if o.Load != load+1 {
			t.Errorf("object %d: load %d → %d, want one unit", o.ID, load, o.Load)
		}
	}
	if n == 0 {
		t.Fatal("no loaded regrowth with a countdown")
	}
}

// TestRespawnCountsDown: one 0x37 run takes the due head entries and
// counts the rest down by one.
func TestRespawnCountsDown(t *testing.T) {
	w, _ := wildWorld(t, "SAVEGAME.029", 1)
	rs := w.respawn
	if rs == nil || len(rs.entries) == 0 {
		t.Fatal("no saved respawn list")
	}
	before := append([]respawnEntry(nil), rs.entries...)
	due := 0
	for due < len(before) && before[due].count == 0 {
		due++
	}
	if d := rs.run(); d != respawnPeriod {
		t.Fatalf("run returned %d", d)
	}
	if len(rs.entries) != len(before)-due {
		t.Fatalf("%d entries left of %d (%d due)", len(rs.entries), len(before), due)
	}
	for i, e := range rs.entries {
		if want := before[due+i].count - 1; e.count != want {
			t.Errorf("entry %d countdown %d, want %d", i, e.count, want)
		}
	}
}

// TestAnimalsStayHome: after 3000 ticks of 029 nearly every animal is
// within its wander range of home (home ± 7, then the free-cell spiral);
// in the saves 97% are within 7 cells.
func TestAnimalsStayHome(t *testing.T) {
	w, _ := wildWorld(t, "SAVEGAME.029", 1)
	start := w.sched.Ticks
	for w.sched.Ticks < start+3000 {
		w.Update(TickSeconds)
	}
	n, near := 0, 0
	for id, a := range w.animals {
		e := w.entity(id)
		if e == nil {
			continue
		}
		n++
		dx, dy := wrapDelta(e.X-a.home.X, w.n()), wrapDelta(e.Y-a.home.Y, w.n())
		if max(abs(dx), abs(dy)) <= animalWander+1 {
			near++
		}
	}
	if n == 0 || near*100 < n*90 {
		t.Fatalf("%d of %d animals near home", near, n)
	}
}

// TestGrazeTakesOneUnit: a saved graze in stage 2 (claimed, eating) takes
// one unit from its plant and gives the claim back (stage 2).
func TestGrazeTakesOneUnit(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(files) == 0 {
		t.Skip("no savegames: original/ is absent")
	}
	checked := 0
	for _, f := range files {
		w, _ := wildWorld(t, filepath.Base(f), 1)
		for _, a := range w.animals {
			g, ok := a.sub.(*grazeTask)
			if !ok || g.stage != 2 || a.task.Override != 0 {
				continue
			}
			p := w.entity(g.plant)
			if p == nil || p.Resource.Reserved != 1 || p.Load < 2 {
				continue
			}
			load := p.Load
			if d := g.run(); d != 0 || !g.ok() {
				t.Fatalf("%s: graze of %d returned %d", filepath.Base(f), a.animal, d)
			}
			if p.Load != load-1 || p.Resource.Reserved != 0 {
				t.Errorf("%s: plant %d load %d → %d, claims %d", filepath.Base(f), p.ID, load, p.Load, p.Resource.Reserved)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no saved stage-2 graze")
	}
	t.Logf("%d grazes", checked)
}

// findTask is the queued task with the given id, or nil.
func findTask(w *World, id int32) *Task {
	for b := range w.sched.buckets {
		for _, t := range w.sched.buckets[b] {
			if t.ID == id {
				return t
			}
		}
	}
	return nil
}

// TestRespawnCreates: a due entry creates its object near the nearest
// class-8 tree within the entry's radius: a live animal with its own
// 0x24, or a sapling with a growing 0x1D.
func TestRespawnCreates(t *testing.T) {
	for _, class := range []int32{classAnimal, classTree} {
		w, s := wildWorld(t, "SAVEGAME.029", 1)
		var src *assets.Entity
		for i := range s.Entities {
			e := &s.Entities[i]
			if e.Kind == 2 && e.Active && w.objClass(e) == class && (class != classTree || e.Resource.Standing) &&
				w.nearestOfClass(Point{e.X, e.Y}, Point{e.X, e.Y}, classTree, respawnAnimalR) != nil {
				src = e
				break
			}
		}
		if src == nil {
			t.Fatalf("class %d: no source object", class)
		}
		slot := src.Slot
		w.queueRespawn(src, respawnAnimalR, 0)
		before := len(s.Entities)
		w.respawn.run()
		if len(s.Entities) != before+1 {
			t.Fatalf("class %d: %d entities created", class, len(s.Entities)-before)
		}
		e := &s.Entities[before]
		if e.Slot != slot || e.Kind != 2 || w.objClass(e) != class {
			t.Fatalf("class %d: created slot %d class %d", class, e.Slot, w.objClass(e))
		}
		switch class {
		case classAnimal:
			if !e.Resource.Guarded || w.animals[e.ID] == nil || e.Load != e.Resource.Capacity {
				t.Errorf("animal %d: alive %t task %v load %d", e.ID, e.Resource.Guarded, w.animals[e.ID], e.Load)
			}
		case classTree:
			if e.Resource.Standing || e.Load != 0 || e.Anim.Base != saplingSet || findTask(w, e.Resource.Task) == nil {
				t.Errorf("sapling %d: standing %t load %d set %d", e.ID, e.Resource.Standing, e.Load, e.Anim.Base)
			}
		}
	}
}
