package sim

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// Mission Hunter 1826 of SAVEGAME.095 → 000 → 099 → 098 → 069 → 068 →
// 067 (one session): hunting ground (93,147), task 121, animal 265,
// storage 1807.
const (
	hunter1826   = 1826
	huntTask1826 = 121
	animal265    = 265
	storage1807  = 1807
)

var ground1826 = Point{93, 147}

func huntingWorld(t *testing.T, name string, seed uint32) (*World, *assets.Savegame) {
	t.Helper()
	s, tables, odb := researchFixture(t, name)
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	w.Seed(seed)
	return w, s
}

// shape is a child chain's task types as the port holds them.
func (h *huntingTask) shape() string {
	switch c := h.sub.(type) {
	case nil:
		return ""
	case *groundMove:
		return "6"
	case *gatherTask:
		s := "16"
		switch gc := c.sub.(type) {
		case *carryTask:
			s += " 5"
		case *approach:
			s += " 7"
		case *attackTask:
			s += " 8"
			if gc.shot != nil {
				s += " 9"
			} else if gc.move != nil {
				s += " 6"
			}
		}
		return s
	}
	return "?"
}

func savedShape(r *assets.TaskRecord) string {
	s := ""
	for c, d := r.Child, 0; c != nil && d < 3; c, d = c.Child, d+1 {
		if s != "" {
			s += " "
		}
		s += fmt.Sprintf("%x", c.Type)
	}
	return s
}

// TestHuntingRestores rebuilds every saved 0x2B (34 in 20 saves) with its
// ground and the first levels of its child chain.
func TestHuntingRestores(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(files) == 0 {
		t.Skip("no savegames: original/ is absent")
	}
	n := 0
	for _, f := range files {
		w, s := huntingWorld(t, filepath.Base(f), 1)
		for _, st := range s.Scheduler.Tasks {
			if st.Type != TaskHunting {
				continue
			}
			n++
			r := st.Record
			h := w.hunters[uint16(i32(r, 0))]
			if h == nil || h.task.ID != st.ID {
				t.Errorf("%s: 0x2B %d not restored", filepath.Base(f), st.ID)
				continue
			}
			if h.ground != (Point{int(i32(r, 2)), int(i32(r, 3))}) || h.z != i32(r, 4) {
				t.Errorf("%s: 0x2B %d ground %v z %d", filepath.Base(f), st.ID, h.ground, h.z)
			}
			want := savedShape(r)
			// The approach's own move child and the carry's approach are
			// not part of the port's shape.
			if got := h.shape(); len(want) < len(got) || want[:len(got)] != got {
				t.Errorf("%s: 0x2B %d children %q, saved %q", filepath.Base(f), st.ID, got, want)
			}
			if w.topType(h.unit) != TaskHunting {
				t.Errorf("%s: unit %d top task %#x", filepath.Base(f), h.unit, w.topType(h.unit))
			}
		}
	}
	if n != 34 {
		t.Fatalf("%d saved 0x2B tasks, want 34", n)
	}
}

// TestHunterKillsAndCarries000To099: SAVEGAME.000's Hunter shoots animal
// 265 (gather stage 7, a shot child); by 099's tick (42 ticks later) the
// animal is dead and taken (capacity 4, removed), and the Hunter, at
// (93,146), carries the 4 units to storage 1807 with the gather's object
// released, as saved. Animal 265 is saved grazing (0x24 state 2): under
// some seeds (2 and 9 of 1..9) its graze walks it out of reach first, so
// most seeds, not all, reach the saved state (rand() is not saved).
func TestHunterKillsAndCarries000To099(t *testing.T) {
	after, _, _ := researchFixture(t, "SAVEGAME.099")
	ae, _ := after.EntityByID(hunter1826)
	reached := 0
	for seed := uint32(1); seed <= 9; seed++ {
		w, _ := huntingWorld(t, "SAVEGAME.000", seed)
		if h := w.hunters[hunter1826]; h == nil || h.shape() != "16 8 9" {
			t.Fatal("000: Hunter 1826 shooting expected")
		}
		replayTo(w, after)
		u, a := w.entity(hunter1826), w.entity(animal265)
		h := w.hunters[hunter1826]
		if h == nil || h.task.ID != huntTask1826 || h.ground != ground1826 {
			t.Fatalf("seed %d: hunting task %+v", seed, h)
		}
		if a := w.entity(animal265); a.Resource.Guarded {
			continue // escaped while grazing under this seed
		}
		reached++
		g, _ := h.sub.(*gatherTask)
		if g == nil || g.object != -1 || g.stage != gatherCarry || h.shape() != "16 5" {
			t.Fatalf("seed %d: child %q %+v", seed, h.shape(), g)
		}
		if c := w.carries[hunter1826]; c == nil || c.job.dest != storage1807 {
			t.Fatalf("seed %d: carry %+v", seed, c)
		}
		if a.Active || a.Resource.Guarded || a.HP != 0 {
			t.Fatalf("seed %d: animal active %v guarded %v hp %d", seed, a.Active, a.Resource.Guarded, a.HP)
		}
		if u.X != ae.X || u.Y != ae.Y || u.Load != ae.Load || u.Cargo != ae.Cargo {
			t.Fatalf("seed %d: Hunter at (%d,%d) load %d/%d, want (%d,%d) %d/%d",
				seed, u.X, u.Y, u.Cargo, u.Load, ae.X, ae.Y, ae.Cargo, ae.Load)
		}
	}
	if reached < 6 {
		t.Fatalf("%d of 9 seeds reach 099's state, want at least 6", reached)
	}
}

// TestHunterReturnsAndWatches: after the delivery (099) the Hunter leaves
// the storage and walks back to its ground, where it waits with no child
// (098); with no animal within .odb +0xB0 it stays there through 069,
// 068 and 067 (each run polls again in 20 ticks).
func TestHunterReturnsAndWatches(t *testing.T) {
	for _, p := range [][2]string{{"SAVEGAME.099", "SAVEGAME.098"}, {"SAVEGAME.098", "SAVEGAME.069"},
		{"SAVEGAME.069", "SAVEGAME.068"}, {"SAVEGAME.068", "SAVEGAME.067"}} {
		after, _, _ := researchFixture(t, p[1])
		w, _ := huntingWorld(t, p[0], 1)
		replayTo(w, after)
		u := w.entity(hunter1826)
		h := w.hunters[hunter1826]
		if h == nil || h.task.ID != huntTask1826 || h.sub != nil || h.ground != ground1826 {
			t.Fatalf("%s → %s: hunting task %+v", p[0], p[1], h)
		}
		ae, _ := after.EntityByID(hunter1826)
		if u.X != ae.X || u.Y != ae.Y || u.Load != 0 || !u.HasArt {
			t.Fatalf("%s → %s: Hunter at (%d,%d) load %d, want (%d,%d)", p[0], p[1], u.X, u.Y, u.Load, ae.X, ae.Y)
		}
		if got := w.Describe(hunter1826); got.Text != TextWatches {
			t.Fatalf("%s → %s: describe %+v", p[0], p[1], got)
		}
	}
}

// TestKillAnimal: a live animal hit to 0 becomes a carcass that keeps its
// yield; a dead one hit again is removed.
func TestKillAnimal(t *testing.T) {
	w, _ := huntingWorld(t, "SAVEGAME.000", 1)
	a := w.entity(animal265)
	load := a.Load
	w.atZeroHP(a)
	if !a.Active || a.Resource.Guarded || a.Resource.Task != -1 || a.Anim.Base != animCarcass || a.Load != load {
		t.Fatalf("carcass %+v", a)
	}
	if w.valid(a) {
		t.Fatal("a carcass is still a valid attack target")
	}
	w.atZeroHP(a)
	if a.Active || w.save.Cells[a.Y*w.n()+a.X].Entity == a.ID {
		t.Fatal("unguarded object not removed")
	}
}

// TestOrderHunt: the 0x15 order of a Hunter on an animal replaces its
// task with a hunting task whose ground is the animal's cell and whose
// child gathers it without retarget; the same order again is ignored. The
// Hunter then shoots the animal.
func TestOrderHunt(t *testing.T) {
	const hunter = 1348
	w, _ := huntingWorld(t, "SAVEGAME.040", 1)
	old := w.hunters[hunter]
	u := w.entity(hunter)
	if old == nil || u == nil {
		t.Fatal("040: Hunter 1348 with a hunting task expected")
	}
	a := nearestOfClass(w, Point{u.X, u.Y}, classAnimal, 0)
	if a == nil || !a.Resource.Guarded {
		t.Fatal("no live animal")
	}
	if n := w.OrderTarget([]uint16{hunter}, u.Owner, a.ID, false); n != 1 {
		t.Fatalf("OrderTarget = %d", n)
	}
	h := w.hunters[hunter]
	if h == nil || h == old || !old.task.Dead || !h.task.Order || u.Unit.Task != h.task.ID ||
		h.ground != (Point{a.X, a.Y}) {
		t.Fatalf("hunting task %+v, old dead %v", h, old.task.Dead)
	}
	g, _ := h.sub.(*gatherTask)
	if g == nil || g.object != int32(a.ID) || g.retarget || g.stage != gatherStart || g.task != h.task {
		t.Fatalf("gather child %+v", g)
	}
	if n := w.OrderTarget([]uint16{hunter}, u.Owner, a.ID, false); n != 0 || w.hunters[hunter] != h {
		t.Fatal("repeated order replaced the hunting task")
	}
	id := a.ID
	for i := 0; i < 3000 && w.entity(id).Resource.Guarded; i++ {
		w.Update(TickSeconds)
	}
	if a = w.entity(id); a.Resource.Guarded || a.HP != 0 {
		t.Fatalf("animal not killed: hp %d", a.HP)
	}
	if got := w.Describe(hunter); got.Text != TextCollects && got.Text != TextWayTo && got.Text != TextHunts {
		t.Fatalf("describe %+v", got)
	}
}
