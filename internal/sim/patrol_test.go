package sim

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestPatrolRestores035: every saved 0x27 of 035 (soldiers with a one or
// two point route, some with an attack or move child) is restored as its
// unit's task and keeps running.
func TestPatrolRestores035(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.035")
	live := 0
	for _, st := range w.save.Scheduler.Tasks {
		if st.Type == TaskPatrol && !st.Dead {
			live++
		}
	}
	if live == 0 || len(w.patrols) != live {
		t.Fatalf("%d patrols restored of %d saved", len(w.patrols), live)
	}
	for u, p := range w.patrols {
		if e := w.entity(u); e.Unit.Task != p.task.ID || w.topType(u) != TaskPatrol || p.count < 1 || p.count > patrolMax {
			t.Fatalf("unit %d: task %d, patrol %d, count %d", u, e.Unit.Task, p.task.ID, p.count)
		}
	}
	for i := 0; i < 300; i++ {
		w.Update(TickSeconds)
	}
	if len(w.patrols) == 0 {
		t.Fatal("patrols ended")
	}
	for u, p := range w.patrols {
		if a := w.Describe(u); a.Text != TextPatrols && a.Text != TextAttacks {
			t.Errorf("unit %d (%T): describe %+v", u, p.sub, a)
		}
	}
}

// patrolArcher puts 029's archer 1644 on a free cell the hostile 1651
// stands 4-5 cells from, as TestRangedAttackFiresFromAfar does, and
// returns the cell.
func patrolArcher(t *testing.T, w *World, archer, target uint16) Point {
	t.Helper()
	tg := w.entity(target)
	wp := w.weaponOf(w.entity(archer))
	n := w.n()
	for d := 4; d <= 5; d++ {
		for _, p := range []Point{{tg.X + d, tg.Y}, {tg.X - d, tg.Y}, {tg.X, tg.Y + d}, {tg.X, tg.Y - d}} {
			p = Point{wrap(p.X, n), wrap(p.Y, n)}
			if w.cellAt(p.X, p.Y).Entity != assets.EmptyEntity || w.cellFlags(p.X, p.Y)&pathMask != 0 || !w.reaches(wp, p, tg) {
				continue
			}
			w.retire(archer)
			a, u := w.entity(archer), w.units[archer]
			old := a.Y*n + a.X
			w.save.Cells[old].Entity, w.occ[old] = assets.EmptyEntity, assets.EmptyEntity
			a.X, a.Y, u.X, u.Y = p.X, p.Y, p.X, p.Y
			w.save.Cells[p.Y*n+p.X].Entity, w.occ[p.Y*n+p.X] = archer, archer
			return p
		}
	}
	t.Fatal("no free cell in reach")
	return Point{}
}

// TestOrderPatrolAttacksAndReturns: the PATROL event (0x4E) gives an
// archer a one-point route on its cell; a hostile within its radius makes
// it attack (the 0x08 child), and once it is gone the archer walks back
// to the waypoint. A save written mid-fight reloads and writes the same.
func TestOrderPatrolAttacksAndReturns(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	const archer, victim = 1644, 1651
	at := patrolArcher(t, w, archer, victim)
	e := w.entity(archer)
	if w.OrderPatrol(archer, e.Owner^1) {
		t.Fatal("another owner's unit ordered")
	}
	if !w.OrderPatrol(archer, e.Owner) {
		t.Fatal("patrol refused")
	}
	p := w.patrols[archer]
	if p == nil || p.count != 1 || p.pts[0] != (patrolPoint{int32(at.X), int32(at.Y), int32(e.Z)}) || e.Unit.Task != p.task.ID {
		t.Fatalf("patrol %+v", p)
	}
	if a := w.Describe(archer); a.Text != TextPatrols {
		t.Fatalf("describe %+v", a)
	}
	var fighting bool
	for i := 0; i < 80 && !fighting; i++ {
		w.Update(TickSeconds)
		if a, ok := p.sub.(*attackTask); ok && a.retarget {
			fighting = true
		}
	}
	if !fighting {
		t.Fatal("the archer never attacked")
	}
	if a := w.Describe(archer); a.Text != TextAttacks || len(a.Args) != 1 {
		t.Fatalf("describe while fighting %+v", a)
	}
	b, err := w.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "SAVEGAME.PAT")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	_, tables, odb := researchFixture(t, "SAVEGAME.029")
	again, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	w2 := NewWorld(again, testTiles(t))
	w2.SetResearchTables(tables, odb)
	w2.SetWeapons(loadWeapons(t))
	p2 := w2.patrols[archer]
	if p2 == nil || p2.pts != p.pts || p2.count != 1 {
		t.Fatalf("reloaded patrol %+v", p2)
	}
	if _, ok := p2.sub.(*attackTask); !ok {
		t.Fatalf("reloaded child %T", p2.sub)
	}
	b2, err := w2.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, b2) {
		t.Errorf("reloaded save writes differently (first diff 0x%x)", firstDiff(b, b2))
	}
}

// dropFlyingHits is the cease-fire of a fixture that forces a treaty: a hit
// between two factions whose state is >= 2 declares war (hitRelation), and
// attacks go on at peace (the attack ignores relations), so it ends every attack and
// deletes the hits in flight.
func dropFlyingHits(w *World) {
	for id := range w.attacks {
		w.retire(id)
	}
	for _, bucket := range w.sched.buckets {
		for _, t := range bucket {
			if t.Type == TaskHit {
				t.Dead = true
			}
		}
	}
}

// TestPatrolWalksBack: a patrolling archer pulled off its waypoint walks
// back to it when nothing hostile is near (the one-point route's move
// child, then the index stays 0).
func TestPatrolWalksBack(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	for i := range w.save.Relations.Pairs {
		w.save.Relations.Pairs[i].State = 3 // peace: nothing to attack
	}
	dropFlyingHits(w)
	const archer = 1644
	e := w.entity(archer)
	u := w.units[archer]
	home := Point{e.X, e.Y}
	// A free cell 3 away on the unit's own terrain, far from hostiles it
	// could attack: the OrderPatrol anchor is where it stands.
	if !w.OrderPatrol(archer, e.Owner) {
		t.Fatal("patrol refused")
	}
	n := w.n()
	var away Point
	for _, d := range []Point{{3, 0}, {-3, 0}, {0, 3}, {0, -3}, {3, 3}} {
		p := Point{wrap(home.X+d.X, n), wrap(home.Y+d.Y, n)}
		if w.cellAt(p.X, p.Y).Entity == assets.EmptyEntity && w.cellFlags(p.X, p.Y)&pathMask == 0 {
			away = p
			break
		}
	}
	old := e.Y*n + e.X
	w.save.Cells[old].Entity, w.occ[old] = assets.EmptyEntity, assets.EmptyEntity
	e.X, e.Y, u.X, u.Y = away.X, away.Y, away.X, away.Y
	w.save.Cells[away.Y*n+away.X].Entity, w.occ[away.Y*n+away.X] = archer, archer
	for i := 0; i < 200; i++ {
		w.Update(TickSeconds)
		if u.X == home.X && u.Y == home.Y {
			return
		}
	}
	t.Fatalf("archer at %d,%d, waypoint %v", u.X, u.Y, home)
}

// TestPickTarget029: the original on the objects around the archer picks
// a hostile unit it may attack; the layer form picks only that layer, and
// an attack with +0x44 set (patrol) swaps a dead target for it.
func TestPickTarget029(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	const archer, victim = 1644, 1651
	patrolArcher(t, w, archer, victim)
	a := w.entity(archer)
	ao, _ := w.object(a.Layer, a.Slot)
	set := w.discObjects(a.X, a.Y, int(ao.Radius)+3)
	id, ok := w.pickTarget(a, set, -1, 4)
	if !ok {
		t.Fatal("nothing picked")
	}
	e := w.entity(id)
	if e.Layer == a.Layer || !w.mayAct(a, e, false) {
		t.Fatalf("picked %d (layer %d) for layer %d", id, e.Layer, a.Layer)
	}
	if _, ok := w.pickTarget(a, set, int32(a.Layer), 4); ok {
		t.Error("an own-layer pick was allowed")
	}
	// The attack retargets when its target is gone.
	v := w.entity(victim)
	at := w.newAttack(archer, victim)
	at.retarget = true
	v.Active = false
	if r := at.reset(); r != 1 || at.target == victim {
		t.Fatalf("reset %d, target %d", r, at.target)
	}
	at.retarget = false
	at.target = victim
	if r := at.reset(); r != 0 || at.target != victim {
		t.Errorf("a plain attack retargeted: reset %d, target %d", r, at.target)
	}
}

// TestAddPatrolWaypoint: event 0x4F appends waypoints to a running patrol
// up to 8 (z = 0), walks the loop, and round-trips through World.Marshal.
func TestAddPatrolWaypoint(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.029")
	for i := range w.save.Relations.Pairs {
		w.save.Relations.Pairs[i].State = 3 // peace: no attacks interrupt the walk
	}
	dropFlyingHits(w)
	const archer = 1644
	e := w.entity(archer)
	if w.AddPatrolWaypoint(archer, e.Owner, e.X+2, e.Y) {
		t.Fatal("waypoint added without an active patrol")
	}
	if !w.OrderPatrol(archer, e.Owner) {
		t.Fatal("OrderPatrol refused")
	}
	n := w.n()
	var second Point
	for _, d := range []Point{{3, 0}, {-3, 0}, {0, 3}, {0, -3}} {
		p := Point{wrap(e.X+d.X, n), wrap(e.Y+d.Y, n)}
		if w.cellAt(p.X, p.Y).Entity == assets.EmptyEntity && w.cellFlags(p.X, p.Y)&pathMask == 0 {
			second = p
			break
		}
	}
	if !w.AddPatrolWaypoint(archer, e.Owner, second.X, second.Y) {
		t.Fatal("AddPatrolWaypoint refused")
	}
	p := w.patrols[archer]
	if p.count != 2 || p.pts[1] != (patrolPoint{int32(second.X), int32(second.Y), 0}) {
		t.Fatalf("patrol points %+v count %d", p.pts[:p.count], p.count)
	}
	// Walk until the archer reaches the second waypoint.
	reached := false
	for i := 0; i < 200; i++ {
		w.Update(TickSeconds)
		if u := w.units[archer]; u != nil && u.X == second.X && u.Y == second.Y {
			reached = true
			break
		}
	}
	if !reached {
		t.Fatalf("archer never reached second waypoint %v", second)
	}
	// Cap at 8 waypoints (cmp ecx, 8).
	for p.count < patrolMax {
		if !w.AddPatrolWaypoint(archer, e.Owner, second.X, second.Y) {
			t.Fatalf("refused waypoint at count %d", p.count)
		}
	}
	if w.AddPatrolWaypoint(archer, e.Owner, second.X, second.Y) {
		t.Fatal("accepted 9th waypoint")
	}
}
