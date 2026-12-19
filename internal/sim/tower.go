package sim

import (
	"math"
	"sort"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Tower fire: a ranged unit garrisoned in an out-post shoots from
// inside it.

const (
	TaskTowerShot = 0x1B
	TaskTowerFire = 0x1C

	towerFireDelay = 20 // the original's queue delay and the run's return
	// The shooters are the occupants of slots 0x1D..0x24.
	towerSlotMin, towerSlotMax = 0x1D, 0x24
)

// towerShotLift raises an armed building's projectile above its cell (view
// only).
const towerShotLift = 40

// armed reports whether b is an armed building: active, finished and with
// a ranged weapon. No original building has a weapon; a content pack gives
// one.
//
// [enhancement] content_packs: building weapons.
func (w *World) armed(b *assets.Entity) bool {
	if b == nil || !b.Active || b.Kind != 1 || b.BuildingState != assets.BuildingFinished {
		return false
	}
	wp := w.weaponOf(b)
	return wp != nil && wp.Class == assets.WeaponRanged && wp.Range > 0 && wp.Projectile != -1
}

// arm gives an armed building its tower fire when +0x30 is empty.
func (w *World) arm(b uint16) {
	if w.armed(w.entity(b)) {
		w.startTowerFire(b)
	}
}

// armBuildings arms every armed building without a +0x30 task, in id
// order: a new mission, a loaded save, a snapshot (whose towers are
// already saved).
func (w *World) armBuildings() {
	if w.weapons == nil || w.save == nil {
		return
	}
	ids := make([]uint16, 0)
	for i := range w.save.Entities {
		if e := &w.save.Entities[i]; e.Kind == 1 && w.armed(e) {
			ids = append(ids, e.ID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		w.startTowerFire(id)
	}
}

// towerBonus is the tower shot's +0x28: ⌊wdb +0x14 · 1.5⌋.
func towerBonus(wp *assets.Weapon) int {
	return int(math.Trunc(float64(wp.Range) * 1.5))
}

// towerFire is the 0x1C in building +0x30.
type towerFire struct {
	w        *World
	task     *Task
	building uint16
}

// towerShot is a shooter's 0x1B in unit +0x30.
type towerShot struct {
	w        *World
	task     *Task
	unit     uint16
	building int32 // +0x24, the building id
	bonus    int   // +0x28
	target   uint16
	shot     *shotStep // +0x14, the shot 0x09
}

// startTowerFire: a ranged unit entering an out-post whose +0x30 is empty
// gives it a 0x1C (delay 20).
func (w *World) startTowerFire(b uint16) {
	if w.holdsTask(b) {
		return
	}
	f := &towerFire{w: w, building: b}
	t := &Task{ID: w.nextTaskID(), Type: TaskTowerFire}
	f.bind(t)
	w.towers[b] = f
	w.sched.Schedule(t, towerFireDelay)
}

func (f *towerFire) bind(t *Task) {
	f.task = t
	t.Run = f.run
	t.Save = func(rec *assets.TaskRecord) { // building, parent
		var r recWriter
		r.i32(int32(f.building))
		r.i32(noParent)
		rec.Payload = r
	}
	t.Free = func() {
		if f.w.towers[f.building] == f {
			delete(f.w.towers, f.building)
		}
	}
}

// restoreTowerFire rebuilds a saved 0x1C (building, parent).
func (w *World) restoreTowerFire(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 4 {
		return nil
	}
	b := uint16(i32(r, 0))
	if w.entity(b) == nil {
		return nil
	}
	f := &towerFire{w: w, building: b}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	f.bind(t)
	if !st.Dead {
		w.towers[b] = f
	}
	return t
}

// run steps the tower fire (0x1C).
//
// [deviation] the original's target set is ordered by object address; the
// port orders it by id (discObjects).
func (f *towerFire) run() int {
	w := f.w
	b := w.entity(f.building)
	if b == nil {
		return towerFireDelay
	}
	var shooters []uint16
	if w.armed(b) && w.towerShots[b.ID] == nil {
		shooters = append(shooters, b.ID) // [enhancement] content_packs: the building's own weapon first
	}
	for _, id := range b.Occupants {
		u := w.entity(uint16(id))
		if u == nil || w.roleOf(u) < towerSlotMin || w.roleOf(u) > towerSlotMax {
			continue
		}
		if u.Unit.Task != -1 && w.towerShots[u.ID] == nil {
			w.killUnitTask(u.ID)
		}
		if u.Unit.Task == -1 {
			shooters = append(shooters, u.ID)
		}
	}
	if len(shooters) == 0 {
		return towerFireDelay
	}
	bo, _ := w.object(b.Layer, b.Slot)
	targets := w.discObjects(b.X, b.Y, int(bo.Radius))
	from := Point{b.X, b.Y}
	for len(shooters) > 0 && len(targets) > 0 {
		s := w.entity(shooters[0])
		shooters = shooters[1:]
		wp := w.weaponOf(s)
		for i := 0; i < len(targets); {
			t := w.entity(targets[i])
			if t == nil || !w.towerHostile(s, t) {
				targets = append(targets[:i], targets[i+1:]...) // The original
				continue
			}
			if wp != nil && w.lineOfFire(wp, from, t, true, towerBonus(wp)) {
				w.startTowerShot(s.ID, b.ID, towerBonus(wp), t.ID)
				break
			}
			i++
		}
	}
	return towerFireDelay
}

// towerHostile is the target filter: relation the original of the two
// objects' .odb +0xA0 is 0 or 1 (none or war; no entry is -1), and the
// target is not a Diplomat.
func (w *World) towerHostile(s, t *assets.Entity) bool {
	so, _ := w.object(s.Layer, s.Slot)
	to, ok := w.object(t.Layer, t.Slot)
	if !ok || w.roleOf(t) == slotDiplomat {
		return false
	}
	r := w.save.Relations.Relation(int32(to.Layer), int32(so.Layer))
	return r == 0 || r == 1
}

// killUnitTask is the 0x1C's kill of an occupant's +0x30: +0x18 = 1 (its
// +0x04 stays) and +0x30 = 0.
func (w *World) killUnitTask(unit uint16) {
	if t := w.currentTask(unit); t != nil {
		ov := t.Override
		w.retire(unit)
		t.Override = ov
	}
	if e := w.entity(unit); e != nil {
		e.Unit.Task = -1
	}
}

// startTowerShot stores a 0x1B straight into the shooter's +0x30
// (no) and queues it with delay 1.
func (w *World) startTowerShot(unit, building uint16, bonus int, target uint16) {
	ts := &towerShot{w: w, unit: unit, building: int32(building), bonus: bonus, target: target}
	t := &Task{ID: w.nextTaskID(), Type: TaskTowerShot}
	ts.bind(t)
	w.towerShots[unit] = ts
	if e := w.entity(unit); e != nil && e.Kind == 0 { // an armed building's +0x30 holds the 0x1C
		e.Unit.Task = t.ID
	}
	w.sched.Schedule(t, 1)
}

func (ts *towerShot) bind(t *Task) {
	ts.task = t
	t.Run = ts.run
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(int32(ts.unit))
		r.i32(noParent)
		r.i32(ts.building)
		r.i32(int32(ts.bonus))
		r.i32(int32(ts.target))
		rec.Payload = r
		rec.Child = nil
		if s := ts.shot; s != nil {
			var c recWriter
			c.i32(int32(ts.unit))
			c.i32(noParent)
			c.i32(int32(s.target))
			rec.Child = childRecord(s.id, TaskShot, s.success, c, nil)
		}
	}
	t.Free = func() {
		// the shooter's +0x30 is cleared.
		if ts.w.towerShots[ts.unit] == ts {
			delete(ts.w.towerShots, ts.unit)
			if e := ts.w.entity(ts.unit); e != nil && e.Unit.Task == t.ID {
				e.Unit.Task = -1
			}
		}
	}
}

// restoreTowerShot rebuilds a saved 0x1B (shooter, parent, building
// id, bonus, target; the shot 0x09 child).
func (w *World) restoreTowerShot(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if r == nil || st.Dead || len(r.Payload) < 20 {
		return t
	}
	unit := uint16(i32(r, 0))
	if e := w.entity(unit); e == nil || e.Kind == 0 && e.Unit.Task != st.ID || e.Kind > 1 {
		return t
	}
	ts := &towerShot{w: w, unit: unit, building: i32(r, 2), bonus: int(i32(r, 3)), target: uint16(i32(r, 4))}
	if c := r.Child; c != nil && c.Type == TaskShot {
		ts.shot = &shotStep{w: w, id: c.ID, unit: unit, target: uint16(i32(c, 2)), success: c.Success}
	}
	ts.bind(t)
	w.towerShots[unit] = ts
	return t
}

// run steps a garrisoned shooter's shot (0x1B).
func (ts *towerShot) run() int {
	w := ts.w
	t := w.entity(ts.target)
	if t == nil || !t.Active {
		return 0 // +0x19 = 1
	}
	s := w.entity(ts.unit)
	wp := w.weaponOf(s)
	if s == nil || wp == nil || !w.lineOfFire(wp, w.shooterCell(s), t, ts.building != 0xFFFF, ts.bonus) {
		return 0
	}
	if ts.shot == nil {
		ts.shot = &shotStep{w: w, id: w.nextTaskID(), unit: ts.unit, target: ts.target}
		return 1
	}
	if r := ts.shot.run(); r != 0 {
		return r
	}
	ts.shot = nil
	return 1
}

// shooterCell is the cell a shot leaves from: a unit's (its building's
// when inside), an armed building's own.
func (w *World) shooterCell(e *assets.Entity) Point {
	if e.Kind == 1 {
		return Point{e.X, e.Y}
	}
	return w.cellOf(e)
}

// buildingShot is the shot step of an armed building: no turn, wind-up or
// animation; it fires on the weapon's reload from the building's cell, as
// a unit's shot does (the attacked reaction, the projectile, the hit and
// the reload's rand() draw).
//
// [enhancement] content_packs: building weapons.
func (s *shotStep) buildingShot(b, t *assets.Entity, wp *assets.Weapon) int {
	w := s.w
	cs := w.combatOf(b.ID)
	elapsed := int(int64(w.sched.Ticks) - cs.lastShot)
	if elapsed >= int(wp.Reload) {
		w.onShot(b, t)
		from := Point{b.X, b.Y}
		c := w.nearestCorner(t, from)
		dx, dy := abs(from.X-c.X)*64, abs(from.Y-c.Y)*64
		if dx < dy {
			dx, dy = dy, dx
		}
		travel := 0
		if wp.Speed > 0 {
			travel = (dx + dy>>1) * 1000 / int(wp.Speed)
		}
		n := w.n()
		dir, _ := DirForStep(wrapDelta(c.X-from.X, n), wrapDelta(c.Y-from.Y, n))
		start := w.Clock()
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
			FromZ: int(w.save.At(from.X, from.Y).Height) + towerShotLift,
			ToZ:   int(w.save.At(c.X, c.Y).Height),
			Dir:   dir,
			Start: start,
			End:   start + dur,
		})
		if w.OnBuildingShot != nil {
			w.OnBuildingShot(b.ID, wp.ID)
		}
		w.scheduleHit(b.ID, s.target, Point{t.X, t.Y}, travel/100+1)
		cs.lastShot = int64(w.sched.Ticks) + int64(int(w.rng.next())%(int(wp.Reload)/2+1)) + 1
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
