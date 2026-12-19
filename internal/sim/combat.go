package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Combat: the attack task 0x08, its shot step 0x09 and the delayed hit
// task 0x15 with the weapon hit routines. Melee only: the ranged
// line-of-sight walk and the original's chase pathfinder object are
// deviations.

const (
	TaskAttack = 0x08
	TaskShot   = 0x09
	TaskHit    = 0x15

	// attackRange is the 0x1D cut-off on the distance between the target's
	// cell now and the cell the task was made for.
	attackRange = 0x1D
	// attackRetries is the original's "+0x48 < 6" re-plan limit.
	attackRetries = 6
)

// Attack modes (task +0x40).
const (
	modeIdle  = 0
	modeShoot = 1
	modeChase = 2
)

// Experience level thresholds of the original apply to these classes.
func levelClass(class int) bool {
	return class > 0x1C && class < 0x25 || class == 0x15 || class == 0x11
}

// combatState is what the port keeps of a unit's +0x70 (the tick the next
// shot is measured from), +0x80 (level) and +0x84 (experience); none is
// decoded from the save yet.
type combatState struct {
	lastShot int64
	level    int32
	exp      int32
}

// SetWeapons gives the world dv.wdb (the weapon table).
func (w *World) SetWeapons(t *assets.WDB) {
	w.weapons = t
	w.armCheck = true // [enhancement] content_packs: a pack may arm buildings
}

func (w *World) combatOf(id uint16) *combatState {
	c := w.combat[id]
	if c == nil {
		c = &combatState{}
		if e := w.entity(id); e != nil {
			c = &combatState{lastShot: int64(e.Unit.LastShot), level: e.Unit.Level, exp: e.Unit.Exp}
		}
		w.combat[id] = c
	}
	return c
}

// weaponOf is the weapon object behind unit +0x74: .odb +0x144 → .wdb.
func (w *World) weaponOf(e *assets.Entity) *assets.Weapon {
	if w.weapons == nil || e == nil {
		return nil
	}
	o, ok := w.object(e.Layer, e.Slot)
	if !ok {
		return nil
	}
	return w.weapons.Weapon(o.Weapon)
}

// footprint: the cells an object covers, x0..x1 by y0..y1 (an object's
// cell is its bottom corner).
func (w *World) footprint(e *assets.Entity) (x0, y0, x1, y1 int) {
	o, _ := w.object(e.Layer, e.Slot)
	cols, rows := o.Cols, o.Rows
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	return e.X - cols + 1, e.Y - rows + 1, e.X, e.Y
}

// within reports a lies in [lo, hi] on the torus, the sum-of-distances
// test (|a-lo| + |a-hi| == |hi-lo| on wrapped distances).
func within(n, a, lo, hi int) bool {
	d := func(p, q int) int { return abs(wrapDelta(q-p, n)) }
	return d(a, lo)+d(a, hi) == d(lo, hi)
}

// cellOf is the cell a unit acts from: its container's while inside a
// building (+0x6C), else its own.
func (w *World) cellOf(e *assets.Entity) Point {
	if e.Unit.Target != -1 {
		if b := w.entity(uint16(e.Unit.Target)); b != nil {
			return Point{b.X, b.Y}
		}
	}
	return Point{e.X, e.Y}
}

// adjacent is the melee range test: the cell lies in the target's
// footprint grown by one cell on every side.
func (w *World) adjacent(c Point, t *assets.Entity) bool {
	n := w.n()
	x0, y0, x1, y1 := w.footprint(t)
	return within(n, c.X, x0-1, x1+1) && within(n, c.Y, y0-1, y1+1)
}

// valid: the target is active and reachable (outside a building unless
// the attacker's kind allows it).
// [deviation] kind-2 targets (+0x4C) are accepted while active.
func (w *World) valid(t *assets.Entity) bool {
	if t == nil || !t.Active {
		return false
	}
	if t.Kind == 2 {
		return t.Resource.Guarded // +0x4C: a live animal
	}
	o, _ := w.object(t.Layer, t.Slot)
	return o.Kind != 0 || t.Unit.Target == -1
}

// attackTask is the 0x08 task: +0x1C unit, +0x24 target, +0x40 mode,
// +0x4C/+0x50 the target's cell when it was made, +0x48 re-plan count.
type attackTask struct {
	id int32 // task +0x0C
	// pathZ is the z of each saved path node; pathState is +0x34 (0xFF
	// before the first search, 0 after) and searching u8 +0x38. The port
	// never fills the list (its chase uses a move child).
	pathZ     []int32
	pathState uint32
	searching byte
	w         *World
	task      *Task
	unit      uint16
	target    uint16
	mode      int
	cell      Point
	retries   int
	// path is the saved +0x28 list (an AI plan); only its first node is
	// read, for the secondary range test.
	path []Point
	shot *shotStep
	move *moveChild
	// ok is +0x19: cleared when the task ends without reaching its goal.
	success bool
	// retarget is +0x44: when the attack gives up it picks another target
	// of the old target's faction near it. Not saved (a loaded attack has
	// it uninitialised; the port clears it). Set on player orders,
	// defenders, waves and military (StartAttack), hunting gather and
	// patrol; clear on Criminal, healer and Police hunt.
	retarget bool
}

// shotStep is the 0x09 child: it turns toward the target and fires on the
// weapon's reload.
type shotStep struct {
	id           int32 // task +0x0C
	w            *World
	unit, target uint16
	success      bool
}

func (s *shotStep) ok() bool { return s.success }

// StartAttack is the attack-chase order (type-8 branch): the unit's
// running task is retired and an attack task on target queued. It reports
// whether the order was accepted.
func (w *World) StartAttack(unit, target uint16) bool {
	u, t := w.entity(unit), w.entity(target)
	if u == nil || t == nil || !t.Active || w.weaponOf(u) == nil {
		return false
	}
	w.retire(unit)
	task := &Task{ID: w.nextTaskID(), Type: TaskAttack}
	a := &attackTask{w: w, id: task.ID, unit: unit, target: target, cell: Point{t.X, t.Y}, pathState: pathNone, retarget: true}
	a.bind(task)
	w.attacks[unit] = a
	w.queueAssigned(unit, task)
	return true
}

func (a *attackTask) bind(t *Task) {
	a.task = t
	t.Run = a.run
	t.Save = func(rec *assets.TaskRecord) {
		rec.Payload = a.payload(a.w.parkedID(a.unit, t))
		rec.Child = a.childRecord()
	}
	t.Free = func() {
		if a.w.attacks[a.unit] == a {
			delete(a.w.attacks, a.unit)
			if u := a.w.entity(a.unit); u != nil && u.Unit.Task == t.ID {
				u.Unit.Task = -1
			}
		}
	}
}

// reset: drop the children and the re-plan count; with +0x44 set, look
// for another target of the old target's faction within the unit's .odb
// +0xB0 + 3 cells of the old one (threat ceiling 4) and keep attacking
// it (+0x08 cleared, return 1).
func (a *attackTask) reset() int {
	a.retries, a.mode = 0, modeIdle
	a.dropMove()
	a.shot = nil
	if !a.retarget {
		return 0
	}
	w := a.w
	u, t := w.entity(a.unit), w.entity(a.target)
	if u == nil || t == nil {
		return 0
	}
	uo, _ := w.object(u.Layer, u.Slot)
	to, _ := w.object(t.Layer, t.Slot)
	nt, ok := w.pickTarget(u, w.discObjects(t.X, t.Y, int(uo.Radius)+3), int32(to.Layer), 4)
	if !ok {
		return 0
	}
	a.target = nt
	if a.task != nil {
		a.task.Order = false
	}
	return 1
}

// dropMove: end the chase move.
func (a *attackTask) dropMove() {
	if a.move != nil {
		if u := a.w.units[a.unit]; u != nil && u.Driven {
			a.w.stop(u)
			u.Driven = false
		}
		a.move = nil
	}
}

// killChild: delete the running child, returning its success byte.
func (a *attackTask) killChild() bool {
	ok := false
	switch {
	case a.shot != nil:
		ok = a.shot.success
		a.shot = nil
	case a.move != nil:
		ok = a.move.ok()
		a.dropMove()
	}
	return ok
}

// end finishes the task (return 0 with +0x19 cleared).
func (a *attackTask) end() int {
	a.success = false
	a.killChild()
	return 0
}

// run steps the attack (0x08); the port's melee uses it too.
func (a *attackTask) run() int {
	w := a.w
	u := w.entity(a.unit)
	if u == nil || !u.Active || w.weaponOf(u) == nil {
		return a.end()
	}
	t := w.entity(a.target)
	if !w.valid(t) {
		a.killChild()
		return a.reset()
	}
	n := w.n()
	if mapDistance(n, a.cell.X, a.cell.Y, t.X, t.Y) > attackRange {
		return a.end()
	}
	wp := w.weaponOf(u)
	inRange := w.reaches(wp, w.cellOf(u), t)
	secondary := false
	if len(a.path) > 0 {
		secondary = w.reaches(wp, a.path[len(a.path)-1], t) // The original on sentinel->_Prev
	}
	delay := 0
	switch {
	case inRange:
		if a.mode != modeShoot {
			a.killChild()
			a.mode = modeShoot
			a.shot = &shotStep{w: w, id: w.nextTaskID(), unit: a.unit, target: a.target}
		}
	default:
		if a.mode == modeShoot {
			a.killChild()
			a.mode = modeIdle
		}
		if a.move != nil && (Point{t.X, t.Y} != a.cell) {
			if mu := w.units[a.unit]; mu != nil && !w.reaches(wp, mu.Goal, t) {
				if path, res := w.searchChasePath(mu, wp, t); res == 0 && len(path) > 0 {
					a.cell = Point{t.X, t.Y}
					a.retries = 0
					a.chasePath(path)
				}
			}
		}
		if !secondary {
			if a.move == nil {
				delay = a.plan(t)
			}
		} else if a.mode != modeChase {
			a.killChild()
			if !a.chasePath(a.path) {
				delay = a.plan(t)
			}
		}
	}
	switch {
	case a.shot != nil:
		r := a.shot.run()
		if r == 0 {
			if !a.killChild() {
				a.dropMove()
			}
			a.mode = modeIdle
			return 1
		}
		return r
	case a.move != nil:
		r := a.move.run()
		if r == 0 {
			if !a.killChild() {
				a.path = nil
			}
			a.mode = modeIdle
			return 1
		}
		return r
	}
	return delay
}

// plan: ask for a chase route to a cell where Weapon reaches the target
// (at most six failed/stalled tries) and wait two ticks before the
// original starts the move.
func (a *attackTask) plan(t *assets.Entity) int {
	a.retries++
	if a.retries >= attackRetries {
		return a.reset()
	}
	w := a.w
	moved := Point{t.X, t.Y} != a.cell
	a.cell = Point{t.X, t.Y}
	a.killChild()
	path, res := w.searchChasePath(w.units[a.unit], w.weaponOf(w.entity(a.unit)), t)
	a.pathState = uint32(res)
	a.searching = 0
	if res != 0 || len(path) == 0 {
		a.path, a.pathZ = nil, nil
		return 2
	}
	if moved {
		a.retries = 0
	}
	a.path = path
	a.pathZ = nil
	return 2
}

// chasePath: starts the move child along path and clears a.path /
// a.pathZ.
func (a *attackTask) chasePath(path []Point) bool {
	w := a.w
	mu := w.units[a.unit]
	if mu == nil || w.n() <= 0 || len(path) == 0 {
		a.path, a.pathZ = nil, nil
		return false
	}
	n := w.n()
	for len(path) > 0 && wrap(path[0].X, n) == mu.X && wrap(path[0].Y, n) == mu.Y {
		path = path[1:]
	}
	if len(path) == 0 {
		a.path, a.pathZ = nil, nil
		return false
	}
	goal := path[len(path)-1]
	w.startMove(a.unit, goal)
	mu.Path = append(mu.Path[:0], path...)
	mu.PathState = 0
	w.setMoveMask(a.unit, hopMask) // move +0x40 = unit +0x24 (0x3E)
	a.path, a.pathZ = nil, nil
	a.move = &moveChild{w, a.unit}
	a.mode = modeChase
	return true
}

// run: face the target, then fire when reloaded.
func (s *shotStep) run() int {
	w := s.w
	t := w.entity(s.target)
	if t == nil || !t.Active {
		s.success = true
		return 0
	}
	u := w.entity(s.unit)
	mu := w.units[s.unit]
	wp := w.weaponOf(u)
	if u == nil || wp == nil || mu == nil && u.Unit.Target == -1 && u.Kind != 1 {
		s.success = true
		return 0
	}
	if u.Kind == 1 {
		return s.buildingShot(u, t, wp) // [enhancement] content_packs
	}
	// A shooter inside a building (the tower shot 0x1B) is off the map:
	// the port keeps no mover for it, so its facing and step cost come
	// from the entity and its object.
	dir, cost0 := u.Direction, defaultStepCost[0]
	if mu != nil {
		dir, cost0 = mu.Dir, mu.StepCost[0]
	} else if o, ok := w.object(u.Layer, u.Slot); ok && o.StepCost[0] > 0 {
		cost0 = o.StepCost[0]
	}
	n := w.n()
	from := w.cellOf(u)
	want, ok := DirForStep(wrapDelta(t.X-from.X, n), wrapDelta(t.Y-from.Y, n))
	if ok && want != dir {
		// the shortest signed difference mod 8 (4 → -4).
		d := ((int(want)-int(dir))%8 + 8) % 8
		if alt := d - 8; abs(alt) <= abs(d) {
			d = alt
		}
		step := 1
		if d < 0 {
			step = -1
		}
		dir = uint8(((int(dir)+step)%8 + 8) % 8)
		u.Direction = dir
		if mu != nil {
			mu.Dir = dir
		}
		if c := cost0; c&^1 > 2 {
			return c >> 1
		}
		return 1
	}
	cs := w.combatOf(s.unit)
	elapsed := int(int64(w.sched.Ticks) - cs.lastShot)
	if elapsed >= int(wp.Reload) {
		w.onShot(u, t) // before the hit and the +0x70 rand()
		o, _ := w.object(u.Layer, u.Slot)
		set := int32(AnimWork)
		if w.HasAnimSet != nil && w.HasAnimSet(u.Layer, u.Slot, AnimWorkAlt) {
			set = AnimWorkAlt
		}
		w.playAnimN(s.unit, set, 0) // event 0x19 / 0x1B one-shot
		travel := 0
		windup := o.SoundFrame * 1000 / 7 // the original's hit-task delay
		if wp.Projectile != -1 && wp.Speed > 0 {
			// The offset in 1/64 cells to the target's nearest
			// corner, unwrapped as in the original.
			c := w.nearestCorner(t, from)
			dx, dy := abs(from.X-c.X)*64, abs(from.Y-c.Y)*64
			if dx < dy {
				dx, dy = dy, dx
			}
			travel = (dx + dy>>1) * 1000 / int(wp.Speed)
			pDir, ok := DirForStep(wrapDelta(c.X-from.X, n), wrapDelta(c.Y-from.Y, n))
			if !ok {
				pDir = dir
			}
			start := w.Clock() + float64(windup)/1000.0
			dur := float64(travel) / 1000.0
			if dur <= 0 {
				dur = w.tickSeconds()
			}
			w.projectileID++
			w.projectiles = append(w.projectiles, Projectile{
				ID:    w.projectileID,
				Slot:  wp.Projectile,
				From:  from,
				To:    c,
				FromZ: int(w.save.At(from.X, from.Y).Height),
				ToZ:   int(w.save.At(c.X, c.Y).Height),
				Dir:   pDir,
				Start: start,
				End:   start + dur,
			})
		}
		w.scheduleHit(s.unit, s.target, Point{t.X, t.Y}, (travel+windup)/100+1)
		cs.lastShot = int64(w.sched.Ticks) + int64(int(w.rng.next())%(int(wp.Reload)/2+1)) + 1
		u.Unit.LastShot = int32(cs.lastShot)
		elapsed = 0
	}
	if r := int(wp.Reload) - elapsed; r > 1 {
		if r < 6 {
			return r
		}
		return 5
	}
	return 1
}

// hitTask is the 0x15 task: +0x24 target, +0x28 attacker, +0x1C/+0x20 the
// target's cell.
type hitTask struct {
	w      *World
	target uint16
	hitter uint16
	cell   Point
}

func (w *World) scheduleHit(attacker, target uint16, cell Point, delay int) {
	h := &hitTask{w: w, target: target, hitter: attacker, cell: cell}
	t := &Task{ID: w.nextTaskID(), Type: TaskHit, Run: h.run, Save: h.save}
	w.sched.Schedule(t, delay)
}

// save is the 0x15's save slot: target +0x24, attacker +0x28,
// cell +0x1C/+0x20 (no unit or parent words).
func (h *hitTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(h.target))
	r.i32(int32(h.hitter))
	r.i32(int32(h.cell.X))
	r.i32(int32(h.cell.Y))
	rec.Payload = r
}

// run applies a delayed hit (0x15).
func (h *hitTask) run() int {
	w := h.w
	t, a := w.entity(h.target), w.entity(h.hitter)
	if t == nil || a == nil || !t.Active || t.HP == 0 {
		return 0
	}
	before := t.HP
	// The relation test reads both objects' faction after the hit, even for
	// a target the hit destroyed.
	var attackerFaction, targetFaction int32
	if o, ok := w.object(a.Layer, a.Slot); ok {
		attackerFaction = int32(o.Layer)
	}
	if o, ok := w.object(t.Layer, t.Slot); ok {
		targetFaction = int32(o.Layer)
	}
	w.applyHit(a, t)
	dmg := w.scaleDamage(t, before-t.HP)
	w.addExperience(a, dmg)
	// A hit building (.odb +0xA4 == 1) tells its owner: 0x16 for a Town
	// hall, else 0x14 (throttled).
	if t = w.entity(h.target); t != nil && t.Kind == 1 {
		id := MsgCityAttacked
		if w.roleOf(t) == slotTownHall {
			id = MsgTownHallAttacked
		}
		w.messageAt(t, id, msgThrottle)
	}
	w.hitRelation(attackerFaction, targetFaction)
	return 0
}

// applyHit is the weapon's slot 0 (melee/ranged heal bomb) on the target
// with the attacker's level.
func (w *World) applyHit(a, t *assets.Entity) {
	wp := w.weaponOf(a)
	if wp == nil {
		return
	}
	w.scriptKiller = int32(a.ID) // unit_killed's by [enhancement] sim_scripts
	defer func() { w.scriptKiller = -1 }()
	maxHP := int32(0)
	if o, ok := w.object(t.Layer, t.Slot); ok {
		maxHP = o.MaxHP
	}
	switch wp.Class {
	case assets.WeaponMelee, assets.WeaponRanged:
		if int32(w.rng.next()%100) >= wp.HitChance {
			return
		}
		dmg := wp.DamageMin + w.rng.next()%(wp.DamageMax-wp.DamageMin+1)
		switch w.combatOf(a.ID).level {
		case 1:
			dmg = dmg * 0x7D / 100
		case 2:
			dmg = dmg * 0x96 / 100
		case 3:
			dmg = dmg * 200 / 100
		}
		t.HP -= dmg
		if t.HP > maxHP {
			t.HP = maxHP
		} else if t.HP < 1 {
			t.HP = 0
			w.atZeroHP(t)
		}
	case assets.WeaponHeal:
		t.HP += wp.DamageMin + w.rng.next()%(wp.DamageMax-wp.DamageMin)
		if t.HP > maxHP {
			t.HP = maxHP
		} else if t.HP < 1 {
			t.HP = 0
			w.atZeroHP(t)
		}
	case assets.WeaponBomb:
		if !a.Active {
			return
		}
		if t.Active {
			if int32(w.rng.next()%100) < wp.HitChance {
				dmg := wp.DamageMin + w.rng.next()%(wp.DamageMax-wp.DamageMin+1)
				t.HP -= dmg
				if t.HP > maxHP {
					t.HP = maxHP
				} else if t.HP < 1 {
					t.HP = 0
					w.atZeroHP(t)
				}
			}
		}
		w.atZeroHP(a)
	}
}

// atZeroHP is the target's zero-HP handler, run when a hit takes it to 0:
// a unit dies, a building is destroyed, an animal becomes a carcass.
func (w *World) atZeroHP(t *assets.Entity) {
	switch t.Kind {
	case 1:
		w.destroyBuilding(t.ID)
	case 2:
		w.killAnimal(t)
	default:
		w.killUnit(t.ID)
	}
}

// killAnimal is the resource object's zero-HP handler: a guarded object (a live
// animal) loses its behaviour task (+0x30) and its guard (+0x4C) and
// shows the carcass (display state 4, event 7); any other is removed.
func (w *World) killAnimal(o *assets.Entity) {
	if !o.Resource.Guarded {
		w.removeObject(o)
		return
	}
	if w.OnSound != nil { // The original posts event 99 before changing the display
		sound := 0x3E
		if o.Slot == 0x25 {
			sound = 0x3D
		}
		w.OnSound(o.ID, sound)
	}
	if a := w.animals[o.ID]; a != nil {
		a.task.Dead = true // its 0x24 (+0x30) is marked dead
		a.free()
	}
	w.dropMover(o.ID)
	o.Resource.Task = -1
	o.Resource.Guarded = false
	if o.Anim.Base != animCarcass {
		o.Anim.Group, o.Anim.Base = animCarcass, animCarcass
		o.Frame = 0
	}
}

// scaleDamage: ×2 for classes 0x1D..0x24, ×½ for kind-1 objects, 0
// outside the player layers 0..2 or for a negative amount.
func (w *World) scaleDamage(t *assets.Entity, d int32) int32 {
	o, ok := w.object(t.Layer, t.Slot)
	if d < 0 || !ok || o.Layer < 0 || o.Layer > 2 {
		return 0
	}
	switch {
	case o.Class > 0x1C && o.Class < 0x25:
		return d << 1
	case o.Kind == 1:
		return d >> 1
	}
	return d
}

// addExperience: points raise the attacker's level at 2×, 6× and 18× its
// full condition.
func (w *World) addExperience(a *assets.Entity, d int32) {
	o, ok := w.object(a.Layer, a.Slot)
	if !ok || !levelClass(o.Class) {
		return
	}
	cs := w.combatOf(a.ID)
	cs.exp += d
	switch {
	case cs.exp > o.MaxHP*18:
		cs.level = 3
	case cs.exp > o.MaxHP*6:
		cs.level = 2
	case cs.exp > o.MaxHP*2:
		cs.level = 1
	default:
		cs.level = 0
	}
	a.Unit.Exp, a.Unit.Level = cs.exp, cs.level
}

// newAttack builds an attack task on target (constructor, as the
// Criminal's 0x17 makes it: no pathfinder result yet).
func (w *World) newAttack(unit, target uint16) *attackTask {
	a := &attackTask{w: w, id: w.nextTaskID(), unit: unit, target: target, pathState: pathNone}
	if t := w.entity(target); t != nil {
		a.cell = Point{t.X, t.Y}
	}
	return a
}

func (a *attackTask) ok() bool { return a.success }

// payload is the attack's save slot: unit, parent (the task it parks),
// target, mode +0x40, cell +0x4C/+0x50, the path list (count, x/y/z),
// u32 +0x34, u8 +0x38.
func (a *attackTask) payload(parent int32) []byte {
	var r recWriter
	r.i32(int32(a.unit))
	r.i32(parent)
	r.i32(int32(a.target))
	r.i32(int32(a.mode))
	r.i32(int32(a.cell.X))
	r.i32(int32(a.cell.Y))
	r.i32(int32(len(a.path)))
	for k, p := range a.path {
		z := int32(0)
		if k < len(a.pathZ) {
			z = a.pathZ[k]
		}
		r.i32(int32(p.X))
		r.i32(int32(p.Y))
		r.i32(z)
	}
	r.u32(a.pathState)
	return append(r, a.searching)
}

// childRecord writes the attack's child: the shot 0x09 (unit, parent,
// target) or its move.
func (a *attackTask) childRecord() *assets.TaskRecord {
	switch {
	case a.shot != nil:
		var r recWriter
		r.i32(int32(a.unit))
		r.i32(noParent)
		r.i32(int32(a.shot.target))
		return childRecord(a.shot.id, TaskShot, a.shot.success, r, nil)
	case a.move != nil:
		return a.w.moveRecord(a.unit)
	}
	return nil
}

// attackFromRecord rebuilds a saved 0x08 (save routine: unit, parent,
// target, mode +0x40, cell +0x4C/+0x50, the path list) with its shot
// (0x09) or move (0x06) child.
func (w *World) attackFromRecord(r *assets.TaskRecord, unit uint16) *attackTask {
	a := &attackTask{w: w, id: r.ID, unit: unit, target: uint16(i32(r, 2)), mode: int(i32(r, 3)),
		cell: Point{int(i32(r, 4)), int(i32(r, 5))}, success: r.Success}
	cnt := int(i32(r, 6))
	for k := 0; k < cnt && 28+12*k+12 <= len(r.Payload); k++ {
		a.path = append(a.path, Point{int(i32(r, 7+3*k)), int(i32(r, 8+3*k))})
		a.pathZ = append(a.pathZ, i32(r, 9+3*k))
	}
	if off := 28 + 12*cnt; off+5 <= len(r.Payload) {
		a.pathState, a.searching = r.U32(off), r.Payload[off+4]
	}
	if r.Child != nil {
		switch r.Child.Type {
		case TaskShot:
			a.shot = &shotStep{w: w, id: r.Child.ID, unit: unit, target: a.target, success: r.Child.Success}
		case 0x06:
			w.restoreMove(r.Child, unit)
			a.move = &moveChild{w, unit}
		}
	}
	return a
}

// restoreAttack rebuilds a saved top-level 0x08; its +0x20 (the task it
// parks, payload word 1) is linked by linkParks.
func (w *World) restoreAttack(st assets.SchedTask) (*Task, *attackTask) {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 28 {
		return t, nil
	}
	unit := uint16(i32(r, 0))
	if st.Dead || w.entity(unit) == nil {
		return t, nil
	}
	a := w.attackFromRecord(r, unit)
	a.bind(t)
	w.attacks[unit] = a
	return t, a
}

// restoreHit rebuilds a pending 0x15 (save routine: target +0x24,
// attacker +0x28, cell +0x1C/+0x20).
func (w *World) restoreHit(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || len(r.Payload) < 16 || st.Dead {
		return t
	}
	h := &hitTask{w: w, target: uint16(i32(r, 0)), hitter: uint16(i32(r, 1)),
		cell: Point{int(i32(r, 2)), int(i32(r, 3))}}
	t.Run, t.Save = h.run, h.save
	return t
}

// Projectile is a flying shot object spawned by event 0x1B.
type Projectile struct {
	ID    uint64 // transient display identity, not saved
	Slot  int32  // dv.od layer 7 slot (.wdb +0x08)
	From  Point
	To    Point
	FromZ int
	ToZ   int
	Dir   uint8
	Start float64 // Clock() when projectile leaves attacker
	End   float64 // Clock() when projectile reaches target
}

// Projectiles consumes completed flights for the display's arrival handler
// and returns those currently in flight. Neither list affects the hit task.
func (w *World) Projectiles() (flying, arrived []Projectile) {
	if w == nil || len(w.projectiles) == 0 {
		return nil, nil
	}
	now := w.Clock()
	kept := w.projectiles[:0]
	for _, p := range w.projectiles {
		if now >= p.End {
			arrived = append(arrived, p)
			continue
		}
		kept = append(kept, p)
		if now >= p.Start {
			flying = append(flying, p)
		}
	}
	w.projectiles = kept
	return flying, arrived
}
