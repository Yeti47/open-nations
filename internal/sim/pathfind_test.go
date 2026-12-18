package sim

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// savedRoute reads a saved move child's route if its search succeeded
// (+0x30 == 0).
func savedRoute(r *assets.TaskRecord) []Point {
	p := &payload{b: r.Payload}
	for i := 0; i < 7; i++ { // unit, parent, target x/y/z, +0x3C, +0x40
		p.i32()
	}
	var out []Point
	for k := p.i32(); k > 0 && p.ok(); k-- {
		out = append(out, Point{int(p.i32()), int(p.i32())})
		p.i32()
	}
	if res := p.i32(); res != 0 || !p.ok() {
		return nil
	}
	return out
}

// TestPathfinderReproducesSavedRoutes runs the ported search from every
// saved move child's unit to its target and compares with the route the
// original saved. A route the unit has started walking came from a search
// at an earlier cell, and a greedy bidirectional search from mid-route may
// legitimately differ, so not all can match; the count pins the decoded
// details. Each alternative scores lower: no road preference 240, dearer
// roads 158, no f/4 for cells the other side reached 344, new nodes after
// equal f 325, units ignored on re-plans 358. The animals' routes (path
// mask 0x3D) are counted apart.
func TestPathfinderReproducesSavedRoutes(t *testing.T) {
	paths, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.*"))
	if len(paths) == 0 {
		t.Skip("original saves not present")
	}
	total, same, atotal, asame := 0, 0, 0, 0
	for _, path := range paths {
		s, tables, odb := researchFixture(t, filepath.Base(path))
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		for _, st := range s.Scheduler.Tasks {
			for r := st.Record; r != nil; r = r.Child {
				u := w.units[uint16(i32(r, 0))]
				if r.Type != 0x06 || u == nil {
					continue
				}
				animal := u.Mask == animalMask
				if animal {
					u = w.moverReady(u.ID) // the .odb step costs
				}
				saved := savedRoute(r)
				if saved == nil {
					continue
				}
				// A re-plan after a blocked hop counts units near the
				// start.
				got, res := w.searchPath(u, Point{int(i32(r, 2)), int(i32(r, 3))}, i32(r, 5) < 2)
				match := res == 0 && slices.Equal(got, saved)
				if animal {
					atotal++
					if match {
						asame++
					}
					continue
				}
				total++
				if match {
					same++
				}
			}
		}
	}
	if total != 820 || same != 414 {
		t.Fatalf("%d of %d saved unit routes reproduced, want 414 of 820", same, total)
	}
	// Animals: mask 0x3D (0x3C reproduced 1856 of 2895 on the corpus
	// before SAVEGAME.024..027).
	if atotal != 3055 || asame != 1969 {
		t.Fatalf("%d of %d saved animal routes reproduced, want 1969 of 3055", asame, atotal)
	}
}

// TestSavedRouteRestored: SAVEGAME.031's Transporter 52 is on the way to
// the Town hall with an 8-cell route (requests 2). The restored move child
// keeps it and the unit walks it until Transporter 1544 comes head-on at
// (119,207): 1544's own next hop is blocked, so the original gives no wait
// and 52 plans again (request 3) with units near it counted.
func TestSavedRouteRestored(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.031")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	u := w.units[52]
	want := []Point{{119, 204}, {120, 205}, {120, 206}, {119, 207}, {118, 207}, {117, 207}, {116, 206}, {115, 206}}
	if u == nil || !u.Driven || u.PathState != 0 || u.RepathCount != 2 || !slices.Equal(u.Path, want) {
		t.Fatalf("restored move %+v", u)
	}
	var walked []Point
	for i := 0; i < 20; i++ {
		w.Update(TickSeconds)
		if p := (Point{u.X, u.Y}); p != (Point{118, 204}) && (len(walked) == 0 || walked[len(walked)-1] != p) {
			walked = append(walked, p)
		}
	}
	if !slices.Equal(walked, want[:3]) || u.RepathCount != 3 {
		t.Fatalf("walked %v (requests %d), want %v then a re-plan", walked, u.RepathCount, want[:3])
	}
}

// TestRoadsAreCheaper: the original doubles the slope cost off the road
// (cell +2 bit 0) and keeps it on the road for a normal unit, so the
// search takes a detour of road cells over a shorter plain line.
func TestRoadsAreCheaper(t *testing.T) {
	w, s := testWorld(32, map[uint16]Point{7: {2, 5}})
	for x := 2; x <= 10; x++ {
		s.Cells[4*32+x].Fog |= 1 // a road one row up
	}
	w = NewWorld(s, w.tiles)
	got, res := w.searchPath(w.Unit(7), Point{10, 5}, true)
	if res != 0 {
		t.Fatalf("result %d", res)
	}
	onRoad := 0
	for _, p := range got {
		if p.Y == 4 {
			onRoad++
		}
	}
	if onRoad == 0 {
		t.Fatalf("route %v ignores the road", got)
	}
	s.Cells[4*32+6].Entity = 99 // unknown id: not a blocking entity
	if f := w.cellFlags(6, 4); f&cellRoad == 0 || f&pathMask != 0 {
		t.Fatalf("flags %#x", f)
	}
}
