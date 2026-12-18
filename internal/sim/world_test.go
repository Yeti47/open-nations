package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func testWorld(n int, units map[uint16]Point) (*World, *assets.Savegame) {
	s := &assets.Savegame{N: n, Cells: make([]assets.Cell, n*n)}
	for i := range s.Cells {
		s.Cells[i].Entity = assets.EmptyEntity
		s.Cells[i].Height = 128
	}
	s.Entities = nil
	for id, p := range units {
		s.Entities = append(s.Entities, assets.Entity{ID: id, Kind: 0, HasArt: true, X: p.X, Y: p.Y})
		s.Cells[p.Y*n+p.X].Entity = id
	}
	tiles := &assets.GlobalTiles{Ranges: []assets.TileRange{{File: "wiese.os", First: 0, Count: 1}}}
	return NewWorld(s, tiles), s
}

// requestWait is the first move call's path request: the order runs one
// tick after it is given and hops three ticks later.
const requestWait = 1 + 3

// advance runs n scheduler ticks (95 ms slots).
func advance(w *World, n int) {
	for i := 0; i < n; i++ {
		w.Update(TickSeconds + 1e-9)
	}
}

// TestDirForStep pins the original, including its 2:1 quantisation of long
// vectors.
func TestDirForStep(t *testing.T) {
	cases := []struct {
		dx, dy int
		want   uint8
	}{
		{-1, -1, 0}, {-1, 0, 1}, {-1, 1, 2}, {0, 1, 3},
		{1, 1, 4}, {1, 0, 5}, {1, -1, 6}, {0, -1, 7},
		{5, 1, 5}, {1, 5, 3}, {-1, -5, 7}, {3, 2, 4}, {-3, 2, 2}, {-5, -1, 1},
	}
	for _, c := range cases {
		got, ok := DirForStep(c.dx, c.dy)
		if !ok || got != c.want {
			t.Errorf("DirForStep(%d,%d) = %d,%v, want %d", c.dx, c.dy, got, ok, c.want)
		}
	}
	if _, ok := DirForStep(0, 0); ok {
		t.Fatal("zero step has a direction")
	}
}

// TestTurnInPlaceBeforeStep: the original turns one 45 degree step per tick
// and only moves once the facing is within one step of the target. The
// first call requests the route (tick 1); turning starts at tick 4.
func TestTurnInPlaceBeforeStep(t *testing.T) {
	w, s := testWorld(10, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction = 0
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{4, 3}) { // step (+1,0): facing 5
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, requestWait+1)
	if u.X != 3 || u.Y != 3 || u.Dir != 6 {
		t.Fatalf("after 2 ticks = (%d,%d) dir %d, want (3,3) dir 6", u.X, u.Y, u.Dir)
	}
	advance(w, 1)
	if u.X != 4 || u.Y != 3 || u.Dir != 5 {
		t.Fatalf("after 3 ticks = (%d,%d) dir %d, want (4,3) dir 5", u.X, u.Y, u.Dir)
	}
}

// TestStepDelays: the hop is instant and the unit then waits odb[+0xC4]+1
// ticks (6 on flat ground with the shipped 5,6,7,8), diagonals (6 -> 9).
func TestStepDelays(t *testing.T) {
	w, s := testWorld(12, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction = 5
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{5, 3}) {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, requestWait)
	if u.X != 4 {
		t.Fatalf("first hop at tick 4: x=%d, want 4", u.X)
	}
	advance(w, 5) // tick 9
	if u.X != 4 {
		t.Fatalf("hopped early: x=%d at tick 9", u.X)
	}
	advance(w, 1) // tick 10
	if u.X != 5 {
		t.Fatalf("second hop at tick 7: x=%d, want 5", u.X)
	}

	w, s = testWorld(12, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction = 4
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{5, 5}) {
		t.Fatal("OrderMove failed")
	}
	u = w.Unit(7)
	advance(w, requestWait+8)
	if u.X != 4 || u.Y != 4 {
		t.Fatalf("diagonal at tick 9 = (%d,%d), want (4,4)", u.X, u.Y)
	}
	advance(w, 1)
	if u.X != 5 || u.Y != 5 {
		t.Fatalf("diagonal at tick 10 = (%d,%d), want (5,5)", u.X, u.Y)
	}
}

// TestHeightBandDelay: |height diff >> 4| selects odb[+0xC4 + 4*min(h,3)].
func TestHeightBandDelay(t *testing.T) {
	w, s := testWorld(12, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction = 5
	for y := 0; y < 12; y++ {
		// A slope across the whole column: the search cannot avoid it.
		s.Cells[y*12+4].Height = 160 // diff 32 -> band 2 -> cost 7 -> delay 8
	}
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{5, 3}) {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, requestWait+7)
	if u.X != 4 {
		t.Fatalf("hopped early on slope: x=%d at tick 8", u.X)
	}
	advance(w, 1)
	if u.X != 5 {
		t.Fatalf("slope hop at tick 9: x=%d, want 5", u.X)
	}
}

// TestReorderMidStepDoesNotMoveBack: a new order starts from the tile the unit
// already occupies and must not disturb its position or visual offset.
func TestReorderMidStepDoesNotMoveBack(t *testing.T) {
	w, s := testWorld(12, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction = 5
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{8, 3}) {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, requestWait+2)
	if u.X != 4 {
		t.Fatalf("x = %d, want 4", u.X)
	}
	fx0, fy0 := w.StepOffset(7)
	if fx0 >= 0 || fx0 < -1 {
		t.Fatalf("mid-hop offset = %v, want in [-1,0)", fx0)
	}
	if !w.OrderMove(7, Point{4, 8}) {
		t.Fatal("re-order failed")
	}
	if u.X != 4 || u.Y != 3 {
		t.Fatalf("re-order moved unit to (%d,%d)", u.X, u.Y)
	}
	if fx, fy := w.StepOffset(7); fx != fx0 || fy != fy0 {
		t.Fatalf("offset changed by re-order: (%v,%v) -> (%v,%v)", fx0, fy0, fx, fy)
	}
	advance(w, 2)
	if fx, _ := w.StepOffset(7); fx <= fx0 {
		t.Fatalf("offset did not decay toward 0: %v -> %v", fx0, fx)
	}
}

func TestWalkFrameFollowsHop(t *testing.T) {
	w, s := testWorld(16, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction, s.Entities[0].Frame = 5, 2
	w = NewWorld(s, w.tiles)
	u := w.Unit(7)
	w.SetFrameCount(7, 6)
	w.hop(u, Point{4, 3}, 1, 0)
	u.ReadyTick = w.tick + 6
	w.Update(0.011) // one 1/64-cell unit, below threshold
	if u.Frame != 2 {
		t.Fatalf("below distance threshold: frame = %d, want 2", u.Frame)
	}
	w.Update(0.035) // five units since the hop: one frame
	if u.Frame != 3 {
		t.Fatalf("above distance threshold: frame = %d, want 3", u.Frame)
	}
	w.Update(0.009) // less than 11 ms since last check
	if u.Frame != 3 {
		t.Fatalf("before next check: frame = %d, want 3", u.Frame)
	}
	w.Update(0.300) // a late check still advances only one frame
	if u.Frame != 4 {
		t.Fatalf("late check: frame = %d, want 4", u.Frame)
	}
	w.hop(u, Point{5, 3}, 1, 0)
	u.ReadyTick = w.tick + 6
	w.Update(0.050)
	if u.Frame != 5 {
		t.Fatalf("next hop reset the cycle: frame = %d, want 5", u.Frame)
	}
	w.Update(1)
	if u.Frame != 0 || s.Entities[0].Frame != 0 {
		t.Fatalf("walk frame did not wrap: mover=%d save=%d", u.Frame, s.Entities[0].Frame)
	}
	w.Update(1)
	if u.Frame != 0 {
		t.Fatalf("stationary unit advanced to frame %d", u.Frame)
	}
}

func TestPathAroundWallArrives(t *testing.T) {
	w, s := testWorld(10, map[uint16]Point{7: {1, 1}})
	const wall = 100
	s.Entities = append(s.Entities, assets.Entity{ID: wall, Kind: 1, HasArt: true})
	for y := 0; y < 10; y++ {
		if y == 5 {
			continue
		}
		s.Cells[y*10+5].Entity = wall
	}
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{8, 1}) {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, 1) // the first call requests the route
	prev := Point{u.X, u.Y}
	var lastStep [2]int
	for _, p := range u.Path {
		lastStep[0], lastStep[1] = wrapDelta(p.X-prev.X, 10), wrapDelta(p.Y-prev.Y, 10)
		prev = p
	}
	wantDir, _ := DirForStep(lastStep[0], lastStep[1])
	for i := 0; i < 400 && u.Moving; i++ {
		advance(w, 1)
	}
	if u.X != 8 || u.Y != 1 || u.Moving {
		t.Fatalf("arrival = (%d,%d) moving=%v, want (8,1) stopped", u.X, u.Y, u.Moving)
	}
	if u.Dir != wantDir {
		t.Fatalf("final dir = %d, want %d", u.Dir, wantDir)
	}
	if s.Cells[1*10+1].Entity != assets.EmptyEntity || s.Cells[1*10+8].Entity != 7 {
		t.Fatalf("grid not updated")
	}
}

func TestTorusWrapStep(t *testing.T) {
	w, s := testWorld(8, map[uint16]Point{7: {0, 1}})
	if !w.OrderMove(7, Point{7, 1}) {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, 1)
	if len(u.Path) != 1 {
		t.Fatalf("wrap path length = %d, want 1", len(u.Path))
	}
	advance(w, requestWait-1)
	if u.X != 7 || u.Y != 1 || u.Dir != 1 {
		t.Fatalf("wrap step = (%d,%d) dir=%d, want (7,1) dir=1", u.X, u.Y, u.Dir)
	}
	if s.Cells[1*8+0].Entity != assets.EmptyEntity || s.Cells[1*8+7].Entity != 7 {
		t.Fatalf("wrap grid not updated")
	}
}

func TestWaterAndUnitsBlock(t *testing.T) {
	_, s := testWorld(8, map[uint16]Point{7: {1, 1}, 8: {1, 2}})
	s.Cells[1*8+2].Packed = firstWaterTile << 8 // water tile (flag 0x20)
	w := NewWorld(s, &assets.GlobalTiles{Ranges: []assets.TileRange{
		{File: "wiese.os", First: 0, Count: firstWaterTile},
		{File: "wasser1.os", First: firstWaterTile, Count: 4},
	}})
	if !w.blocked(2, 1, 7) {
		t.Fatal("water cell is passable")
	}
	if !w.blocked(1, 2, 7) {
		t.Fatal("occupied cell is passable")
	}
	if w.blocked(1, 2, 8) {
		t.Fatal("unit's own cell is blocked")
	}
	if ok := w.OrderMove(7, Point{3, 1}); !ok {
		t.Fatal("OrderMove failed")
	}
	advance(w, 1)
	if len(w.Unit(7).Path) == 0 {
		t.Fatal("no route")
	}
	for _, p := range w.Unit(7).Path {
		if p.X == 2 && p.Y == 1 {
			t.Fatal("path crosses water")
		}
	}
}

func TestBlockedGoalMovesToNearestFreeAndReserves(t *testing.T) {
	w, s := testWorld(8, map[uint16]Point{7: {1, 1}, 8: {1, 2}})
	const house = 100
	s.Entities = append(s.Entities, assets.Entity{ID: house, Kind: 1, HasArt: true})
	s.Cells[5*8+5].Entity = house
	w = NewWorld(s, w.tiles)
	if ok := w.OrderMove(7, Point{5, 5}); !ok {
		t.Fatal("first order failed")
	}
	if ok := w.OrderMove(8, Point{5, 5}); !ok {
		t.Fatal("second order failed")
	}
	a, b := w.Unit(7), w.Unit(8)
	if a.Goal == b.Goal {
		t.Fatalf("selected units share goal %v", a.Goal)
	}
	if a.Goal == (Point{5, 5}) || b.Goal == (Point{5, 5}) {
		t.Fatalf("blocked goal was not displaced: %v / %v", a.Goal, b.Goal)
	}
}

func TestZFollowsDestinationHeight(t *testing.T) {
	w, s := testWorld(8, map[uint16]Point{7: {1, 1}})
	s.Cells[1*8+5].Height = 211
	w = NewWorld(s, w.tiles)
	if ok := w.OrderMove(7, Point{5, 1}); !ok {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	for i := 0; i < 400 && u.Moving; i++ {
		advance(w, 1)
	}
	if s.Cells[1*8+5].Height != 211 {
	}
	if u.X != 5 || u.Y != 1 || u.Z != 211 {
		t.Fatalf("unit = (%d,%d,z=%d), want (5,1,z=211)", u.X, u.Y, u.Z)
	}
	e, ok := s.EntityByID(7)
	if !ok || e.Z != 211 || e.X != 5 || e.Y != 1 {
		t.Fatalf("save entity = %+v, want x=5 y=1 z=211", e)
	}
}

// TestRoadTileReducesDelay: cell+2 bit 0 (road/paved) selects base-1 instead
// of base+1.
func TestRoadTileReducesDelay(t *testing.T) {
	w, s := testWorld(12, map[uint16]Point{7: {3, 3}})
	s.Entities[0].Direction = 5
	s.Cells[3*12+4].Fog |= 1 // road bit 0 -> cost 5-1 = 4 ticks
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{5, 3}) {
		t.Fatal("OrderMove failed")
	}
	u := w.Unit(7)
	advance(w, requestWait) // hop to (4,3), delay 4
	if u.X != 4 {
		t.Fatalf("first hop = %d, want 4", u.X)
	}
	advance(w, 3) // tick 7
	if u.X != 4 {
		t.Fatalf("hopped early on road: x=%d at tick 7", u.X)
	}
	advance(w, 1) // tick 8
	if u.X != 5 {
		t.Fatalf("road hop at tick 8: x=%d, want 5", u.X)
	}
}

// TestRepathAroundDynamicBlocker: the original plans again when the next
// tile holds something the hop mask forbids after the route was built.
func TestRepathAroundDynamicBlocker(t *testing.T) {
	w, s := testWorld(10, map[uint16]Point{7: {2, 2}})
	s.Entities[0].Direction = 5
	s.Entities = append(s.Entities, assets.Entity{ID: 99, Kind: 1, HasArt: true})
	w = NewWorld(s, w.tiles)
	if !w.OrderMove(7, Point{6, 2}) {
		t.Fatal("OrderMove failed")
	}
	advance(w, requestWait) // unit 7 hops to (3,2); next in path is (4,2)
	// Place a dynamic blocker at (4,2) after the path was built.
	w.occ[2*10+4] = 99
	s.Cells[2*10+4].Entity = 99
	for i := 0; i < 200 && w.Unit(7).Moving; i++ {
		advance(w, 1)
	}
	if w.Unit(7).X != 6 || w.Unit(7).Y != 2 || w.Unit(7).Moving {
		t.Fatalf("unit 7 = (%d,%d) moving=%v, want (6,2) stopped", w.Unit(7).X, w.Unit(7).Y, w.Unit(7).Moving)
	}
}
