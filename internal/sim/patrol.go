package sim

import (
	"github.com/Yeti47/open-nations/internal/assets"
)

// The patrol task 0x27: a soldier that walks a closed route of up to
// eight waypoints and attacks the hostile units it meets within its .odb
// +0xB0 + 1 cells. The original builds it, save, load, describer.

const (
	TaskPatrol = 0x27

	patrolDelay     = 2 // the original's queue delay
	patrolMoveDelay = 3 // the run's return after it starts a walk
	patrolMax       = 8 // waypoints
	patrolFirst     = 0x1D
	patrolLast      = 0x24 // the soldier slots, .odb +0xA8

	TextAttacks = 262 // "Attacks %s"
	TextPatrols = 276 // "Patrols"
)

type patrolPoint struct{ X, Y, Z int32 }

// patrolTask is the 0x8C-byte 0x27: +0x1C unit, +0x14 the running child (an
// attack 0x08 or a move 0x06), +0x24 eight (x, y, z) waypoints, +0x84 the
// current index and +0x88 the count (the ring steps).
type patrolTask struct {
	w     *World
	task  *Task
	unit  uint16
	pts   [patrolMax]patrolPoint
	idx   int32
	count int32
	sub   child // *attackTask or *moveChild
}

// OrderPatrol is the PATROL button's event 0x4E: a soldier of slot
// 0x1D..0x24 outside a building drops its task and gets a patrol whose
// only waypoint is where it stands, first run after 2 ticks. Further
// waypoints are appended by event 0x4F (AddPatrolWaypoint).
func (w *World) OrderPatrol(unit uint16, owner int32) bool {
	e := w.entity(unit)
	if !w.orderable(e, owner) || w.roleOf(e) < patrolFirst || w.roleOf(e) > patrolLast {
		return false
	}
	w.dropTask(unit)
	if u := w.units[unit]; u != nil && u.Moving && !u.Driven {
		w.stop(u) // the dead move task ends with it
	}
	p := &patrolTask{w: w, unit: unit, count: 1}
	p.pts[0] = patrolPoint{int32(e.X), int32(e.Y), int32(e.Z)}
	t := &Task{ID: w.nextTaskID(), Type: TaskPatrol}
	p.bind(t)
	w.patrols[unit] = p
	e.Unit.Task = t.ID // stored straight in +0x30 (no)
	w.sched.Schedule(t, patrolDelay)
	return true
}

// AddPatrolWaypoint is event 0x4F (posted by the viewport left release
// while in patrol waypoint mode): appends (x, y, 0) to the soldier's
// running 0x27 patrol up to patrolMax (8) waypoints.
func (w *World) AddPatrolWaypoint(unit uint16, owner int32, x, y int) bool {
	e := w.entity(unit)
	if !w.orderable(e, owner) || w.roleOf(e) < patrolFirst || w.roleOf(e) > patrolLast {
		return false
	}
	p := w.patrols[unit]
	if p == nil || e.Unit.Task != p.task.ID || p.count >= patrolMax {
		return false
	}
	n := w.n()
	p.pts[p.count] = patrolPoint{int32(wrap(x, n)), int32(wrap(y, n)), 0}
	p.count++
	return true
}

func (p *patrolTask) bind(t *Task) {
	p.task = t
	t.Run = p.run
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(int32(p.unit))
		r.i32(p.w.parkedID(p.unit, t))
		r.i32(p.idx)
		r.i32(p.count)
		for _, q := range p.pts {
			r.i32(q.X)
			r.i32(q.Y)
			r.i32(q.Z)
		}
		rec.Payload = r
		rec.Child = nil
		switch p.sub.(type) {
		case *attackTask:
			rec.Child = p.w.childRecords(p.sub, p.unit)
		case *moveChild:
			rec.Child = p.w.moveRecord(p.unit)
		}
	}
	t.Free = func() {
		p.dropChild()
		if p.w.patrols[p.unit] == p {
			delete(p.w.patrols, p.unit)
			if e := p.w.entity(p.unit); e != nil && e.Unit.Task == t.ID {
				e.Unit.Task = -1
			}
		}
	}
}

// dropChild is the child's destructor (vtable slot 0).
func (p *patrolTask) dropChild() {
	switch c := p.sub.(type) {
	case *attackTask:
		c.killChild()
	case *moveChild:
		if u := p.w.units[p.unit]; u != nil && u.Driven {
			p.w.stop(u)
			u.Driven = false
		}
	}
	p.sub = nil
}

// run steps the patrol (0x27).
func (p *patrolTask) run() int {
	w := p.w
	delay := 0
	if p.sub != nil {
		delay = p.sub.run()
		if delay == 0 {
			if _, mv := p.sub.(*moveChild); mv && p.count > 0 {
				p.idx = (p.idx + 1) % p.count // The original
			}
			p.dropChild()
		}
	}
	if _, atk := p.sub.(*attackTask); atk {
		return delay
	}
	u := w.entity(p.unit)
	if u == nil {
		return 0
	}
	// The hostile search: the disc of .odb +0xB0 + 1 cells around the unit.
	uo, _ := w.object(u.Layer, u.Slot)
	c := w.cellOf(u)
	if id, ok := w.pickTarget(u, w.discObjects(c.X, c.Y, int(uo.Radius)+1), -1, 1); ok {
		if t := w.entity(id); w.mayAct(u, t, false) {
			p.dropChild()
			a := w.newAttack(p.unit, id)
			a.retarget = true
			p.sub = a
			return 1
		}
	}
	if delay != 0 {
		return delay
	}
	q := p.pts[p.idx&(patrolMax-1)]
	w.startMove(p.unit, Point{int(q.X), int(q.Y)})
	w.setMoveZ(p.unit, q.Z)
	p.sub = &moveChild{w, p.unit}
	return patrolMoveDelay
}

func (p *patrolTask) describe() Action {
	if a, ok := p.sub.(*attackTask); ok {
		return Action{Text: TextAttacks, Args: w2args(p.w, a.target)}
	}
	return Action{Text: TextPatrols}
}

func w2args(w *World, target uint16) []ActionArg {
	if a, ok := w.objectArg(int32(target)); ok {
		return []ActionArg{a}
	}
	return nil
}

// restorePatrol rebuilds a saved 0x27 (unit, parked task, index, count,
// eight waypoints) with its attack or move child. The attack's +0x44 is
// not saved (see attackFromRecord).
func (w *World) restorePatrol(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 16+patrolMax*12 || st.Dead {
		return t
	}
	unit := uint16(i32(r, 0))
	if e := w.entity(unit); e == nil || e.Unit.Task != st.ID {
		return t
	}
	p := &patrolTask{w: w, unit: unit, idx: i32(r, 2), count: i32(r, 3)}
	for k := range p.pts {
		p.pts[k] = patrolPoint{i32(r, 4+3*k), i32(r, 5+3*k), i32(r, 6+3*k)}
	}
	if c := r.Child; c != nil {
		switch c.Type {
		case TaskAttack:
			p.sub = w.attackFromRecord(c, unit)
		case 0x06:
			w.restoreMove(c, unit)
			p.sub = &moveChild{w, unit}
		}
	}
	p.bind(t)
	w.patrols[unit] = p
	return t
}

// pickTarget: the best enemy of the object set. Candidates are active,
// allowed by mayAct, not a Trader (slot 0x1C) or Diplomat (0x0D), and
// either (layer −1) at war or without relation with the unit's faction, or
// (layer ≥ 0) of that layer; their threat class (+0x20) may not exceed the
// running ceiling, which each accepted candidate lowers to its own. The
// score is 1; 2 within the weapon's range + 2; +2 more within the range;
// +1 when the weapon's minimum damage is below the target's HP; against an
// armed unit (.odb +0xA4 == 0) up to +3 by its damage (+0x10) against the
// unit's. A candidate replaces the pick when it beats the best score of
// its own threat class (the last such one wins).
// [deviation] the original's set is ordered by object address; the port
// orders it by id.
func (w *World) pickTarget(u *assets.Entity, set []uint16, layer int32, ceiling int32) (uint16, bool) {
	wp := w.weaponOf(u)
	if wp == nil {
		return 0, false
	}
	var best [8]int
	var pick uint16
	found := false
	uo, _ := w.object(u.Layer, u.Slot)
	from := w.cellOf(u)
	n := w.n()
	for _, id := range set {
		o := w.entity(id)
		if o == nil || !o.Active || !w.mayAct(u, o, false) {
			continue
		}
		oo, _ := w.object(o.Layer, o.Slot)
		if r := oo.BehavesAs(); r == 0x1C || r == slotDiplomat {
			continue
		}
		if layer == -1 {
			if r := w.save.Relations.Relation(int32(oo.Layer), int32(uo.Layer)); r != 0 && r != 1 {
				continue
			}
		} else if layer != int32(oo.Layer) {
			continue
		}
		if o.Threat > ceiling || o.Threat < 0 || o.Threat >= int32(len(best)) {
			continue
		}
		s := 1
		d := mapDistance(n, o.X, o.Y, from.X, from.Y)
		if d <= int(wp.Range)+2 {
			s = 2
		}
		if d <= int(wp.Range) {
			s += 2
		}
		if wp.DamageMin < o.HP {
			s++
		}
		if ow := w.weaponOf(o); oo.Kind == kindUnit && ow != nil {
			switch dmg := ow.DamageMax; {
			case dmg >= 0x97 && wp.DamageMax >= 0x51:
				s += 3
			case dmg >= 0x47 && wp.DamageMax >= 0x1F:
				s += 2
			case dmg > 0x14:
				s++
			}
		}
		ceiling = o.Threat
		if best[o.Threat] < s {
			best[o.Threat] = s
			pick, found = id, true
		}
	}
	return pick, found
}
