package sim

import (
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Weapon reach: the attack run's in-range test and the test for the end of
// the saved route are one routine: melee is footprint adjacency, a ranged
// weapon walks a 3-D Bresenham line from the shooter to the target's
// footprint centre and pays a cost per cell against a budget.

const (
	// sightBlock is the weapon object's +0x0C, which its constructors
	// (and siblings) always set to 4: a building cell on the line blocks
	// the shot.
	sightBlock = cellBuilding
	// sightLift raises both line ends above their cells' height (+0x40).
	sightLift = 0x40
	sightMax  = math.MaxInt32 // the original's blocked cost
)

type sightPoint struct{ x, y, z int }

// cellAt is the map cell at (x, y), wrapped.
func (w *World) cellAt(x, y int) assets.Cell {
	n := w.n()
	return w.save.Cells[wrap(y, n)*n+wrap(x, n)]
}

// reaches is whether weapon wp fired from cell from reaches target t: a
// unit's line of fire, with no tower and no bonus.
func (w *World) reaches(wp *assets.Weapon, from Point, t *assets.Entity) bool {
	return w.lineOfFire(wp, from, t, false, 0)
}

// lineOfFire walks the line from a shooter to its target. With tower (the
// tower fire, a building id in the original) buildings on the line do not
// block and no cell is free. bonus widens it: the reach is
// max(2·range, 2·bonus), the target within reach + bonus and the budget
// grows by bonus.
func (w *World) lineOfFire(wp *assets.Weapon, from Point, t *assets.Entity, tower bool, bonus int) bool {
	if wp.Range == 0 {
		return w.adjacent(from, t)
	}
	x0, y0, x1, y1 := w.footprint(t)
	lim := max(int(wp.Range)*2, bonus*2)
	if lim < 0 {
		lim = 0
	}
	goal := sightPoint{(x0 + x1) >> 1, (y0 + y1) >> 1, 0}
	if mapDistance(w.n(), goal.x, goal.y, from.X, from.Y) > lim+bonus {
		return false
	}
	span := y1 - y0
	if span < x1-x0 {
		span = x1 - x0
	}
	budget := span>>1 + lim + bonus
	step := w.sightStep
	if tower {
		step = w.towerSightStep
	}
	stop := w.cellAt(x1, y1).Entity
	start := sightPoint{from.X, from.Y, int(w.cellAt(from.X, from.Y).Height) + sightLift}
	goal.z = int(w.cellAt(goal.x, goal.y).Height) + sightLift
	sign := func(v int) int {
		if v < 0 {
			return -1
		}
		return 1
	}
	sx, sy, sz := sign(goal.x-start.x), sign(goal.y-start.y), sign(goal.z-start.z)
	dx, dy, dz := sx*(goal.x-start.x), sy*(goal.y-start.y), sz*(goal.z-start.z)
	reached := func(p sightPoint) bool {
		return stop != assets.EmptyEntity && w.cellAt(p.x, p.y).Entity == stop
	}
	cur, prev := start, start
	cost, e1, ez := 0, 0, 0
	if dy < dx {
		for i := 0; i < dx; i++ {
			if budget <= cost {
				return false
			}
			cost = step(cost, start, goal, cur, prev)
			prev = cur
			if dx <= e1 {
				cur.y += sy
				e1 -= dx
			}
			if dx <= ez {
				cur.z += sz
				ez -= dx
			}
			if reached(cur) {
				i = dx // the target's cell ends the walk
			}
			cur.x += sx
			e1 += dy
			ez += dz
		}
	} else {
		// The y-major walk never advances its previous cell: slope and
		// step size are measured from the shooter (as in the original).
		for i := 0; i < dy; i++ {
			if budget <= cost {
				return false
			}
			cost = step(cost, start, goal, cur, prev)
			if dy <= e1 {
				cur.x += sx
				e1 -= dy
			}
			if dy <= ez {
				cur.z += sz
				ez -= dy
			}
			if reached(cur) {
				i = dy
			}
			cur.y += sy
			e1 += dx
			ez += dz
		}
	}
	return cost < budget
}

// sightStep: the cost of cell cur on the line from shooter to centre,
// coming from prev. The shooter's cell and the target's own cells are
// free; a building cell or terrain above the line blocks; else an axis
// step costs 2, a diagonal 3, and a climb (descent) of more than 1/16
// height step one more (less).
func (w *World) sightStep(cost int, shooter, centre, cur, prev sightPoint) int {
	c := w.cellAt(cur.x, cur.y)
	if cur.x == shooter.x && cur.y == shooter.y || c.Entity == w.cellAt(centre.x, centre.y).Entity {
		return cost
	}
	if w.cellFlags(cur.x, cur.y)&sightBlock != 0 || cur.z < int(c.Height>>6) {
		return sightMax
	}
	slope := (int(c.Height) - int(w.cellAt(prev.x, prev.y).Height)) >> 4
	step := 3
	if cur.x == prev.x || cur.y == prev.y {
		step = 2
	}
	cost += step
	switch {
	case slope > 1:
		cost++
	case slope < -1:
		cost--
	}
	return cost
}

// towerSightStep is the cell cost of a tower's line of fire: only terrain above the line blocks; the step and slope
// costs are sightStep's.
func (w *World) towerSightStep(cost int, _, _, cur, prev sightPoint) int {
	c := w.cellAt(cur.x, cur.y)
	if cur.z < int(c.Height>>6) {
		return sightMax
	}
	slope := (int(c.Height) - int(w.cellAt(prev.x, prev.y).Height)) >> 4
	step := 3
	if cur.x == prev.x || cur.y == prev.y {
		step = 2
	}
	cost += step
	switch {
	case slope > 1:
		cost++
	case slope < -1:
		cost--
	}
	return cost
}

// nearestCorner: of the target's footprint corners, the first nearest to
// from. The original measures x with .odb +0x0C and y with +0x10 here (the
// opposite of), and its last corner's y adds +0x0C − +0x10; both only
// matter for non-square footprints and are kept.
func (w *World) nearestCorner(t *assets.Entity, from Point) Point {
	o, _ := w.object(t.Layer, t.Slot)
	rows, cols := max(o.Rows, 1), max(o.Cols, 1)
	n := w.n()
	y1 := t.Y + 1 - cols
	x1 := t.X + 1 - rows
	corners := [4]Point{{t.X, t.Y}, {t.X, y1}, {x1, y1}, {x1, y1 - 1 + rows}}
	best, bd := corners[0], mapDistance(n, from.X, from.Y, t.X, t.Y)
	for _, c := range corners[1:] {
		if d := mapDistance(n, from.X, from.Y, c.X, c.Y); d < bd {
			best, bd = c, d
		}
	}
	return best
}
