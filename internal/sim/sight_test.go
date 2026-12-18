package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// sightWorld is SAVEGAME.029 with a flat, empty 21×21 square around unit
// 1651 (the only object left in it), and the bow KampfBogen (range 6).
func sightWorld(t *testing.T) (*World, *assets.Entity, *assets.Weapon) {
	w := attackedWorld(t, "SAVEGAME.029")
	tg := w.entity(1651)
	wp := w.weapons.Weapons[3]
	if tg == nil || wp == nil || wp.Range != 6 {
		t.Fatal("fixture changed")
	}
	n := w.n()
	for dy := -10; dy <= 10; dy++ {
		for dx := -10; dx <= 10; dx++ {
			c := &w.save.Cells[wrap(tg.Y+dy, n)*n+wrap(tg.X+dx, n)]
			c.Height = 200
			c.Entity = assets.EmptyEntity
			if dx == 0 && dy == 0 {
				c.Entity = tg.ID
			}
		}
	}
	return w, tg, wp
}

// TestReachRanged: on open flat ground the walk's cost (2 per axis step,
// 3 per diagonal, the shooter's cell free) stays under the budget 2·range
// up to range cells on an axis and 5 on a diagonal; a building cell on the
// line blocks, and a climb costs one more per step.
func TestReachRanged(t *testing.T) {
	w, tg, wp := sightWorld(t)
	at := func(dx, dy int) Point { return Point{tg.X + dx, tg.Y + dy} }
	for d := 1; d <= 8; d++ {
		if got, want := w.reaches(wp, at(d, 0), tg), d <= 6; got != want {
			t.Errorf("axis %d: reach %v, want %v", d, got, want)
		}
		if got, want := w.reaches(wp, at(0, -d), tg), d <= 6; got != want {
			t.Errorf("axis -y %d: reach %v, want %v", d, got, want)
		}
		// A 45° line takes the y-major walk, whose previous cell stays the
		// shooter's: x lags one cell, so the first step costs 2, then 3s.
		if got, want := w.reaches(wp, at(-d, -d), tg), d <= 5; got != want {
			t.Errorf("diagonal %d: reach %v, want %v", d, got, want)
		}
	}
	if !w.reaches(w.weapons.Weapons[6], at(1, 1), tg) || w.reaches(w.weapons.Weapons[6], at(2, 0), tg) {
		t.Error("melee reach is not adjacency")
	}
	n := w.n()
	cell := func(dx, dy int) *assets.Cell { return &w.save.Cells[wrap(tg.Y+dy, n)*n+wrap(tg.X+dx, n)] }

	// A rising line: every step toward the target climbs 40 (>> 4 = 2),
	// one more each: 5 cells cost 3 → 15 ≥ 12.
	for d := 0; d <= 6; d++ {
		cell(d, 0).Height = uint16(200 + 40*(6-d))
	}
	if w.reaches(wp, at(6, 0), tg) {
		t.Error("a climb should exceed the budget")
	}
	for d := 0; d <= 6; d++ {
		cell(d, 0).Height = uint16(200 + 40*d)
	}
	if !w.reaches(wp, at(6, 0), tg) {
		t.Error("a descent costs one less per step")
	}
	for d := 0; d <= 6; d++ {
		cell(d, 0).Height = 200
	}

	// A building cell blocks the line.
	var bld uint16
	for _, e := range w.save.Entities {
		if e.Kind == 1 {
			bld = e.ID
			break
		}
	}
	cell(3, 0).Entity = bld
	if w.reaches(wp, at(6, 0), tg) {
		t.Error("a building cell should block")
	}
	if !w.reaches(wp, at(0, 6), tg) {
		t.Error("the other axis is still open")
	}
}

// TestNearestCorner: the original picks the first nearest of its four
// corners. Building 818 is 2 rows × 3 columns; the routine takes y with
// the columns and x with the rows, and its last corner's y adds rows −
// cols, so the corners are (X,Y), (X,Y−2), (X−1,Y−2), (X−1,Y−1).
func TestNearestCorner(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	b := w.entity(818)
	o, _ := w.object(b.Layer, b.Slot)
	if o.Rows != 2 || o.Cols != 3 {
		t.Fatalf("building 818 is %d×%d", o.Rows, o.Cols)
	}
	X, Y := b.X, b.Y
	cases := []struct{ from, want Point }{
		{Point{X + 5, Y + 5}, Point{X, Y}},
		{Point{X + 5, Y - 7}, Point{X, Y - 2}},
		{Point{X - 6, Y - 7}, Point{X - 1, Y - 2}},
		{Point{X - 7, Y}, Point{X - 1, Y - 1}},
		{Point{X - 6, Y + 3}, Point{X, Y}}, // a tie keeps the first corner
	}
	for _, c := range cases {
		if got := w.nearestCorner(b, c.from); got != c.want {
			t.Errorf("from %v: corner %v, want %v", c.from, got, c.want)
		}
	}
	u := w.entity(1651)
	if got := w.nearestCorner(u, Point{u.X + 3, u.Y - 2}); got != (Point{u.X, u.Y}) {
		t.Errorf("unit corner %v", got)
	}
}

// TestRangedAttackFiresFromAfar: an archer (KampfBogen, range 6) ordered
// on a unit it reaches shoots from where it stands; it neither walks up
// nor waits for adjacency (the old melee-only test).
func TestRangedAttackFiresFromAfar(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	const archer, target = 1644, 1651
	tg := w.entity(target)
	wp := w.weaponOf(w.entity(archer))
	if wp == nil || wp.Range != 6 {
		t.Fatal("fixture changed")
	}
	n := w.n()
	var at Point
	found := false
	for d := 4; d <= 5 && !found; d++ {
		for _, p := range []Point{{tg.X + d, tg.Y}, {tg.X - d, tg.Y}, {tg.X, tg.Y + d}, {tg.X, tg.Y - d}} {
			p = Point{wrap(p.X, n), wrap(p.Y, n)}
			if w.cellAt(p.X, p.Y).Entity == assets.EmptyEntity && w.cellFlags(p.X, p.Y)&pathMask == 0 && w.reaches(wp, p, tg) {
				at, found = p, true
				break
			}
		}
	}
	if !found {
		t.Fatal("no free cell in reach")
	}
	w.retire(archer)
	a, u := w.entity(archer), w.units[archer]
	old := a.Y*n + a.X
	w.save.Cells[old].Entity, w.occ[old] = assets.EmptyEntity, assets.EmptyEntity
	a.X, a.Y, u.X, u.Y = at.X, at.Y, at.X, at.Y
	w.save.Cells[at.Y*n+at.X].Entity, w.occ[at.Y*n+at.X] = archer, archer
	if !w.StartAttack(archer, target) {
		t.Fatal("attack refused")
	}
	before := w.combatOf(archer).lastShot
	for i := 0; i < 60 && w.combatOf(archer).lastShot == before; i++ {
		w.Update(TickSeconds)
		if p := w.units[archer]; p.X != at.X || p.Y != at.Y {
			t.Fatalf("archer walked to %d,%d", p.X, p.Y)
		}
	}
	if w.combatOf(archer).lastShot == before {
		t.Fatal("archer never fired")
	}
}
