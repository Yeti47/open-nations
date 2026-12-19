package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The original's pathfinder: the original builds it, searches, the
// original writes the route into the move task's list.

// Cell flags.
const (
	cellRoad     = 0x01   // cell +2 bit 0
	cellUnit     = 0x02   // kind-0 entity
	cellBuilding = 0x04   // kind-1 entity
	cellPool     = 0x08   // id 0xF000..0xF00F
	cellResource = 0x10   // kind-2 entity
	cellWater    = 0x20   // tile index >= the type-11 group
	cellHidden   = 0x80   // cell +3 == 0
	cellHigh     = 0x100  // height >
	cellMid      = 0x200  // height..
	cellLow      = 0x400  // height <
	cellLand     = 0x2000 // tile index below the type-11 group

	// firstWaterTile is the first global tile of terrain type 11 (the
	// wasser1 re-load stamps with = 11); flag 0x20 compares the tile
	// index against it.
	firstWaterTile = 177
	heightHigh     = 250
	heightLow      = 130

	// Unit masks set by the unit constructor: +0x24 blocks a hop (and is
	// written into move +0x40 by the move's creator), +0x28 is the path search's mask (move
	// +0x40 of all other moves).
	hopMask  = 0x3E
	pathMask = 0x3C

	pfRunIterations = 100  // pathfinder +0x0C
	pfMaxIterations = 2000 // Run: more is result 3
	pfUnitRadius    = 0x20 // units block within this of the start
	pfHashBuckets   = 0x2000
	pfSeedF         = 999999
	pfClassRoadCost = 7 // .odb +0xC0 7: road cells cost << 2, list 3

	// Move task +0x30: 0 = a route, 0xFF = none yet; the pathfinder's
	// failures are 1 (goal side empty), 2 (start side empty), 3 (too long).
	pathNone = 0xFF
)

// cellFlags is the flag word of cell (x, y).
func (w *World) cellFlags(x, y int) uint32 {
	n := w.n()
	c := w.save.Cells[wrap(y, n)*n+wrap(x, n)]
	var f uint32
	if c.Fog&1 != 0 {
		f |= cellRoad
	}
	if c.Fog>>8 == 0 {
		f |= cellHidden
	}
	if c.TileIndex() < firstWaterTile {
		f |= cellLand
	} else {
		f |= cellWater
	}
	switch h := int(c.Height); {
	case h > heightHigh:
		f |= cellHigh
	case h < heightLow:
		f |= cellLow
	default:
		f |= cellMid
	}
	id := c.Entity
	if id == assets.EmptyEntity {
		return f
	}
	if id >= 0xF000 && id < 0xF010 {
		return f | cellPool
	}
	if i, ok := w.entIdx[id]; ok {
		switch w.save.Entities[i].Kind {
		case 0:
			f |= cellUnit
		case 1:
			f |= cellBuilding
		case 2:
			f |= cellResource
		}
	}
	return f
}

// pfNode is a 0x30-byte search node.
type pfNode struct {
	x, y       int
	f          int     // +0x10: g + 4*(h + cost)
	g          int     // +0x14: 2 per straight step, 3 per diagonal
	hc         int     // +0x18: h + cost
	parent     *pfNode // +0x1C
	prev, next *pfNode // +0x20/+0x24: the side's open list, ascending f
	hnext      *pfNode // +0x28: hash chain
	closed     bool    // +0x2C
	fromStart  bool    // +0x2D: 1 = searching from the start
}

// pathfinder is the 0x8094-byte object the original builds.
type pathfinder struct {
	w          *World
	n          int
	start, end Point // +0x8070/+0x8078, +0x8080/+0x8088
	cost       [4]int
	mask       uint32     // +0x44 (move +0x40)
	ignoreNear bool       // +0x10: units do not block near the start
	chase      bool       // +0x11: forward-only attack chase until Weapon reaches
	roadShift  uint       // +0x8090
	open       [2]*pfNode // +0x805C (goal side), +0x8058 (start side)
	hash       [pfHashBuckets]*pfNode
	count      int // +0x8060
}

func side(fromStart bool) int {
	if fromStart {
		return 1
	}
	return 0
}

// dist is the shortest signed ring delta per axis, and octile is
// 2*max + min of the absolute deltas.
func (p *pathfinder) octile(a, b Point) int {
	dx, dy := abs(wrapDelta(a.X-b.X, p.n)), abs(wrapDelta(a.Y-b.Y, p.n))
	return octile2(dx, dy)
}

func octile2(dx, dy int) int {
	hi, lo := 2*dx, 2*dy
	if hi < lo {
		hi, lo = lo, hi
	}
	return lo>>1 + hi
}

// searchPath runs a pathfinder from u's cell to goal to completion. It
// returns the route (the cells after the start, ending at goal) and the
// Run's result code (0 = found).
// [deviation] The original runs 100 iterations per turn of its process
// list (frame-paced); the port finishes the search at once. The move task
// polls it no earlier than three ticks later, by which time a search
// within the 2000-iteration limit has finished in the original too unless
// the frame rate is very low.
func (w *World) searchPath(u *Unit, goal Point, ignoreNear bool) ([]Point, int) {
	n := w.n()
	p := &pathfinder{w: w, n: n, start: Point{wrap(u.X, n), wrap(u.Y, n)},
		end: Point{wrap(goal.X, n), wrap(goal.Y, n)}, cost: u.StepCost,
		mask: u.pathMask(), ignoreNear: ignoreNear}
	if e, ok := w.entIdx[u.ID]; ok {
		if o, ok := w.object(w.save.Entities[e].Layer, w.save.Entities[e].Slot); ok && o.Class == pfClassRoadCost {
			p.roadShift = 2
		}
	}
	h := p.octile(p.start, p.end)
	s := &pfNode{x: p.start.X, y: p.start.Y, f: pfSeedF, hc: h, fromStart: true}
	g := &pfNode{x: p.end.X, y: p.end.Y, f: pfSeedF, hc: h}
	p.open[1], p.open[0] = s, g
	p.hashPush(s)
	p.hashPush(g)
	for {
		fwd, back := p.open[1], p.open[0]
		if fwd == nil {
			return nil, 2
		}
		if back == nil {
			return nil, 1
		}
		p.count++
		var done *pfNode
		if p.reached(fwd) {
			done = fwd
		} else if p.reached(back) {
			done = back
		}
		if done != nil {
			if p.count > pfMaxIterations {
				return nil, 3
			}
			return p.route(done), 0
		}
		p.expand(fwd)
		p.expand(back)
		if p.count >= pfMaxIterations+pfRunIterations {
			return nil, 3
		}
	}
}

// searchChasePath runs the chase search (+0x11 = 1, forward-only A*) from
// u toward target's footprint midpoint until a popped passable cell
// reaches target with weapon wp.
func (w *World) searchChasePath(u *Unit, wp *assets.Weapon, target *assets.Entity) ([]Point, int) {
	if u == nil || wp == nil || target == nil {
		return nil, 2
	}
	n := w.n()
	x0, y0, x1, y1 := w.footprint(target)
	mid := Point{wrap((x0+x1)>>1, n), wrap((y0+y1)>>1, n)}
	p := &pathfinder{w: w, n: n, start: Point{wrap(u.X, n), wrap(u.Y, n)},
		end: mid, cost: u.StepCost, mask: u.pathMask(), chase: true}
	if e, ok := w.entIdx[u.ID]; ok {
		if o, ok := w.object(w.save.Entities[e].Layer, w.save.Entities[e].Slot); ok && o.Class == pfClassRoadCost {
			p.roadShift = 2
		}
	}
	h := p.octile(p.start, p.end)
	s := &pfNode{x: p.start.X, y: p.start.Y, f: pfSeedF, hc: h, fromStart: true}
	p.open[1] = s
	p.hashPush(s)
	for {
		fwd := p.open[1]
		if fwd == nil {
			return nil, 2
		}
		p.count++
		if p.count > pfMaxIterations {
			return nil, 3
		}
		if w.reaches(wp, Point{fwd.x, fwd.y}, target) &&
			((fwd.x == p.start.X && fwd.y == p.start.Y) || w.cellFlags(fwd.x, fwd.y)&pathMask == 0) {
			return p.route(fwd), 0
		}
		p.expand(fwd)
	}
}

// reached: a start-side node on the goal or a goal-side node on the
// start.
func (p *pathfinder) reached(nd *pfNode) bool {
	if nd.fromStart {
		return nd.x == p.end.X && nd.y == p.end.Y
	}
	return nd.x == p.start.X && nd.y == p.start.Y
}

func (p *pathfinder) bucket(x, y int) int { return (y*0x100 + x) & (pfHashBuckets - 1) }

func (p *pathfinder) hashPush(nd *pfNode) {
	b := p.bucket(nd.x, nd.y)
	nd.hnext = p.hash[b]
	p.hash[b] = nd
}

// expand: the eight neighbours in the original's order ((1,-1) is
// inlined first), then the node leaves its open list, closed.
func (p *pathfinder) expand(nd *pfNode) {
	for _, d := range [8][2]int{{1, -1}, {-1, -1}, {1, 1}, {-1, 1}, {0, -1}, {0, 1}, {1, 0}, {-1, 0}} {
		p.neighbour(nd, d[0], d[1])
	}
	p.unlink(nd)
	nd.closed = true
}

// neighbour visits node's neighbour at (dx, dy).
func (p *pathfinder) neighbour(nd *pfNode, dx, dy int) {
	x, y := wrap(nd.x+dx, p.n), wrap(nd.y+dy, p.n)
	c := p.cellCost(nd.x, nd.y, x, y)
	if c == 0 {
		return
	}
	other := p.start
	if nd.fromStart {
		other = p.end
	}
	h := p.octile(Point{x, y}, other)
	step := 2
	if dx != 0 && dy != 0 {
		step = 3
	}
	nn := &pfNode{x: x, y: y, g: nd.g + step, hc: h + c, parent: nd, fromStart: nd.fromStart}
	nn.f = nn.g + nn.hc*4
	p.insert(nn)
}

// cellCost is the cost of a step from (fx, fy) onto (x, y): 0 when
// blocked, else the slope's .odb +0xC4 cost doubled (or shifted by
// +0x8090 on a road).
func (p *pathfinder) cellCost(fx, fy, x, y int) int {
	mask := p.mask
	if !p.ignoreNear && p.octile(Point{x, y}, p.start) < pfUnitRadius {
		mask |= cellUnit
	}
	var flags uint32
	if !(x == p.start.X && y == p.start.Y) && (p.chase || !(x == p.end.X && y == p.end.Y)) {
		flags = p.w.cellFlags(x, y)
	}
	cells := p.w.save.Cells
	d := abs((int(cells[fy*p.n+fx].Height) - int(cells[y*p.n+x].Height)) >> 4)
	if d > 2 {
		d = 3
	}
	if mask&flags != 0 {
		return 0
	}
	if flags&cellRoad == 0 {
		return p.cost[d] << 1
	}
	return p.cost[d] << p.roadShift
}

// insert: look the cell up in its hash chain (up to the first node of
// the same side); a same-side node takes the better g and is re-sorted,
// a node of the other side quarters the new node's f.
func (p *pathfinder) insert(nn *pfNode) {
	var found *pfNode
	for c := p.hash[p.bucket(nn.x, nn.y)]; c != nil; c = c.hnext {
		if c.x == nn.x && c.y == nn.y {
			found = c
		}
		if c.fromStart == nn.fromStart {
			break
		}
	}
	nd := nn
	if found != nil && found.fromStart == nn.fromStart {
		if nn.g < found.g {
			found.g, found.parent = nn.g, nn.parent
			found.f = min(found.f, nn.f)
		}
		if found.closed {
			return
		}
		p.unlink(found)
		nd = found
	} else {
		if found != nil {
			nn.f >>= 2
		}
		p.hashPush(nn)
	}
	// Ascending f; a new node goes before equal ones.
	head := &p.open[side(nd.fromStart)]
	var prev *pfNode
	cur := *head
	for cur != nil && nd.f > cur.f {
		prev, cur = cur, cur.next
	}
	nd.prev, nd.next = prev, cur
	if cur != nil {
		cur.prev = nd
	}
	if prev == nil {
		*head = nd
	} else {
		prev.next = nd
	}
}

// unlink takes nd out of its side's open list.
func (p *pathfinder) unlink(nd *pfNode) {
	if nd.prev == nil {
		p.open[side(nd.fromStart)] = nd.next
	} else {
		nd.prev.next = nd.next
	}
	if nd.next != nil {
		nd.next.prev = nd.prev
	}
	nd.prev, nd.next = nil, nil
}

// route: the cells after the start up to the goal.
func (p *pathfinder) route(nd *pfNode) []Point {
	var r []Point
	if !nd.fromStart {
		for c := nd.parent; c != nil; c = c.parent {
			r = append(r, Point{c.x, c.y})
		}
		return r
	}
	for c := nd; c.parent != nil; c = c.parent {
		r = append(r, Point{c.x, c.y})
	}
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return r
}
