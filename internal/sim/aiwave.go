package sim

import (
	"slices"

	"github.com/Yeti47/open-nations/internal/assets"
)

// The AI attack wave 0x35: the controller's military pool walks to a target
// cell and attacks the hostile objects around it; mode 0 weighs both sides
// and retreats, mode 1 only fights.

// TaskAIWave is the AI's attack wave.
const TaskAIWave = assets.TaskAIWave

const (
	aiWavePeriod    = 50 // a round's return
	aiWaveMove      = 2  // the original's move delay
	aiWaveRetreat   = 1  // mode 0's retreat move delay
	aiWaveHome      = 10 // the destructor's rand() % 10 + 2
	aiWaveHomeMin   = 2
	aiWaveHPWeight  = 100
	aiWaveDmgWeight = 500
	aiWaveOwnRatio  = 2
	aiWaveEnemyRate = 1
	aiWaveTownHall  = 10 // Town halls count only for waves of 10 units
	slotPriestEnemy = 0x16
	slotPoliceman   = 0x15
	slotLab         = slotLaboratory
	slotWaveExtraA  = 56
	slotWaveExtraB  = 43
)

// aiWaveEnemySlots are the target city's lists mode 0 adds to its enemy
// set; aiWaveTargets the target-set candidates, first non-empty wins.
var (
	aiWaveEnemySlots = []int{slotSmallTower, slotLargeTower, slotBarracks, slotWaveExtraA, slotWaveExtraB}
	aiWaveTargets    = []int{slotBarracks, slotSchool, slotLab, slotLargeTower, slotSmallTower, slotTownHall}
)

// aiWave is the 0x44-byte 0x35: +0x1C controller, +0x24 unit list,
// +0x2C..+0x34 target cell, +0x38 radius, +0x3C target city, +0x40 mode.
type aiWave struct {
	w      *World
	task   *Task
	ctl    *aiController
	ctlID  int32
	target [3]int
	radius int
	city   *assets.CityState
	mode   int32
	units  []uint16
}

// newAIWave: the target city's reference count +0x38 grows and the wave
// joins the helpers.
func (w *World) newAIWave(c *aiController, target [3]int, radius int, city *assets.CityState, mode int32) *aiWave {
	wv := &aiWave{w: w, ctl: c, ctlID: c.task.ID, target: target, radius: radius, city: city, mode: mode}
	if city != nil {
		city.CityFlag++
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskAIWave}
	wv.bind(t)
	w.addHelper(c.task.ID, t.ID)
	return wv
}

func (wv *aiWave) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(wv.ctlID)
		for _, v := range wv.target {
			r.i32(int32(v))
		}
		r.i32(int32(wv.radius))
		r.i32(wv.mode)
		r.cityRef(wv.city)
		r.i32(int32(len(wv.units)))
		for _, id := range wv.units {
			r.i32(int32(id))
		}
		rec.Payload = r
	}
	wv.task = t
	t.Run = wv.run
	t.Free = wv.free
	if wv.w.waves == nil {
		wv.w.waves = map[int32]*aiWave{}
	}
	wv.w.waves[t.ID] = wv
}

// restoreAIWave rebuilds a saved 0x35; its controller is linked by
// linkControllers.
func (w *World) restoreAIWave(st assets.SchedTask) *Task {
	a := st.AIWave
	wv := &aiWave{w: w, ctlID: a.Controller, radius: int(a.Radius), mode: a.Mode,
		target: [3]int{int(a.X), int(a.Y), int(a.Z)}}
	if a.City != -1 {
		if p, ok := w.save.PlayerByID(int(a.Player)); ok {
			wv.city, _ = p.CityByID(a.City)
		}
	}
	for _, id := range a.Units {
		if id <= 0xFFFF {
			wv.units = append(wv.units, uint16(id))
		}
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	wv.bind(t)
	return t
}

// assign: the units join the wave (+0x48 = 0x35); one farther than half
// the radius from the target loses its task and walks to the first free
// cell around the target.
func (wv *aiWave) assign(pool []uint16) {
	w := wv.w
	n := w.n()
	for _, id := range pool {
		e := w.entity(id)
		if e == nil {
			continue
		}
		wv.units = append(wv.units, id)
		e.Unit.Mode = TaskAIWave
		if mapDistance(n, e.X, e.Y, wv.target[0], wv.target[1]) <= wv.radius>>1 {
			continue
		}
		w.dropTask(id)
		if goal, ok := w.spiralFree(Point{wv.target[0], wv.target[1]}); ok {
			w.walkTop(id, goal, aiWaveMove)
		}
	}
}

// walkTop is a unit's own move 0x06 stored in +0x30 and queued with delay
// (the pattern the AI tasks use).
func (w *World) walkTop(id uint16, goal Point, delay int) {
	if w.OrderMove(id, goal) {
		if m := w.units[id]; m != nil && m.Moving {
			m.ReadyTick = max(m.ReadyTick, w.tick+int64(delay))
			w.setTopMove(id, &Task{ID: w.nextTaskID(), Type: 0x06})
		}
	}
}

// free is the destructor the original: every unit is released (+0x48 = 0)
// and an active one walks home, to the first free cell around its city's
// cell, queued with rand() % 10 + 2; the target city is unreferenced and
// the controller's +0x38 cleared.
// [deviation] A unit inside a building keeps its task: the port has no
// mover for it (the original gives it the move anyway).
func (wv *aiWave) free() {
	w := wv.w
	for _, id := range wv.units {
		e := w.entity(id)
		if e == nil {
			continue
		}
		e.Unit.Mode = 0
		if !e.Active {
			continue
		}
		var goal Point
		ok := false
		if _, c, found := w.ownerCity(e); found {
			goal, ok = w.spiralFree(Point{int(c.X), int(c.Y)})
		}
		delay := int(w.rng.next()%aiWaveHome) + aiWaveHomeMin
		if ok && w.units[id] != nil {
			w.dropTask(id)
			w.walkTop(id, goal, delay)
		}
	}
	wv.units = nil
	if wv.city != nil {
		wv.city.CityFlag--
	}
	if wv.ctl != nil {
		wv.ctl.wave = nil
	}
	w.dropHelper(wv.ctlID, wv.task.ID)
	delete(w.waves, wv.task.ID)
}

// run: with a target city the wave ends unless its owner and the
// controller's player are at war or without relation.
// [deviation] A wave whose controller is gone (the original reads the
// cleared +0x1C) ends.
func (wv *aiWave) run() int {
	if wv.ctl == nil {
		return 0
	}
	if wv.city != nil {
		r := wv.w.save.Relations.Relation(wv.ctl.player.ID, wv.city.OwnerPlayerID)
		if r != 0 && r != 1 {
			return 0
		}
	}
	if wv.mode == 0 {
		return wv.weigh()
	}
	return wv.fight()
}

// hostile is the enemy test of both modes: active, a faction below 3 and,
// without a target city, at war or without relation with the controller's
// faction; with one, of the target city owner's faction.
func (wv *aiWave) hostile(e *assets.Entity) bool {
	if e == nil || !e.Active || e.Layer >= 3 {
		return false
	}
	if wv.city == nil {
		r := wv.w.save.Relations.Relation(int32(e.Layer), wv.ctl.player.ID)
		return r == 0 || r == 1
	}
	return int32(e.Layer) == wv.city.OwnerPlayerID
}

// discObjects: the units and buildings (.odb +0xA4 in {0, 1}) on the
// cells of the disc dx² + dy² < r².
// [deviation] The original set is ordered by object address; the port
// orders it by id.
func (w *World) discObjects(cx, cy, r int) []uint16 {
	n := w.n()
	seen := map[uint16]bool{}
	var out []uint16
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy >= r*r {
				continue
			}
			id := w.save.Cells[wrap(cy+dy, n)*n+wrap(cx+dx, n)].Entity
			if id == assets.EmptyEntity || seen[id] {
				continue
			}
			seen[id] = true
			if e := w.entity(id); e == nil || (e.Kind != 0 && e.Kind != 1) {
				continue
			}
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// value is mode 0's weight of an armed unit: +0x44 · 100 + .wdb +0x10 ·
// 500 / .wdb +0x20 (integer).
func (w *World) waveValue(e *assets.Entity) int32 {
	wp := w.weaponOf(e)
	if wp == nil || wp.Reload == 0 {
		return 0
	}
	return e.HP*aiWaveHPWeight + wp.DamageMax*aiWaveDmgWeight/wp.Reload
}

// begin is both modes' start: +0x2C = t on the controller; false when the
// wave has no units (it ends).
func (wv *aiWave) begin() bool {
	wv.ctl.lastWave = int32(wv.w.sched.Ticks)
	return len(wv.units) != 0
}

// weigh is mode 0.
func (wv *aiWave) weigh() int {
	w := wv.w
	if !wv.begin() {
		return 0
	}
	var own, enemy int32
	for _, id := range wv.units {
		e := w.entity(id)
		if e == nil || !e.Active {
			continue
		}
		if o, _ := w.object(e.Layer, e.Slot); o.Kind == kindUnit {
			own += w.waveValue(e)
		}
	}
	set := w.discObjects(wv.target[0], wv.target[1], wv.radius)
	var head []uint16
	if wv.city != nil {
		for _, s := range aiWaveEnemySlots {
			for _, id := range w.roleList(wv.city, s) {
				if id <= 0xFFFF && !slices.Contains(set, uint16(id)) {
					set = append(set, uint16(id))
				}
			}
		}
		slices.Sort(set)
		for _, s := range aiWaveTargets {
			for _, id := range w.roleList(wv.city, s) {
				if id <= 0xFFFF {
					head = append(head, uint16(id))
				}
			}
			if len(head) != 0 {
				break
			}
		}
		slices.Sort(head)
	}
	var buckets [4][]uint16
	if len(head) != 0 {
		buckets[0] = append(buckets[0], head[0])
	}
	for _, id := range set {
		e := w.entity(id)
		if !wv.hostile(e) {
			continue
		}
		if w.roleOf(e) == slotTownHall && len(wv.units) < aiWaveTownHall {
			continue // kept apart, unused
		}
		b := w.threat(e)
		buckets[b] = append(buckets[b], id)
		if o, _ := w.object(e.Layer, e.Slot); o.Kind == kindUnit && w.roleOf(e) != slotPriestEnemy {
			enemy += w.waveValue(e)
		}
	}
	if aiWaveOwnRatio*own < aiWaveEnemyRate*enemy {
		wv.retreat()
		return 0
	}
	delay := wv.attack(buckets, func(b int, cur *assets.Entity) bool {
		th := 3
		if cur != nil {
			th = w.threat(cur)
		}
		return b < th || (b == th && w.rng.next()%10 == 0)
	}, func(b int) int { return 5 - b })
	if delay != 0 {
		wv.mode = w.rng.next() & 1
	}
	return delay
}

// retreat is mode 0's withdrawal: every wave unit outside a building
// loses its task, walks to its city's cell (queued 1) and is released.
func (wv *aiWave) retreat() {
	w := wv.w
	for _, id := range wv.units {
		e := w.entity(id)
		if e == nil || e.Unit.Target != -1 {
			continue
		}
		w.dropTask(id)
		if _, c, ok := w.ownerCity(e); ok {
			w.walkTop(id, Point{int(c.X), int(c.Y)}, aiWaveRetreat)
			w.setMoveZ(id, int32(c.Z)) // The original line 322: city +0x30
		}
		e.Unit.Mode = 0
	}
}

// fight is mode 1: bucket 0 the military (slots 0x1D..0x24, the Hunter
// and the Policeman), 1 the other units, 2 civilians' threat class 1
// objects, 3 the rest; only buckets 0 and 1 are tried.
func (wv *aiWave) fight() int {
	w := wv.w
	if !wv.begin() {
		return 0
	}
	var buckets [4][]uint16
	for _, id := range w.discObjects(wv.target[0], wv.target[1], wv.radius) {
		e := w.entity(id)
		if !wv.hostile(e) {
			continue
		}
		o, _ := w.object(e.Layer, e.Slot)
		b := 3
		switch r := w.roleOf(e); {
		case r >= slotMilitaryLo && r <= slotMilitaryHi, r == slotHunter, r == slotPoliceman:
			b = 0
		case o.Kind == kindUnit:
			b = 1
		case w.threat(e) == 1:
			b = 2
		}
		buckets[b] = append(buckets[b], id)
	}
	buckets[2], buckets[3] = nil, nil
	delay := wv.attack(buckets, func(b int, cur *assets.Entity) bool {
		return b == 0 && (cur == nil || w.threat(cur) > 0)
	}, func(int) int { return 2 })
	if delay != 0 {
		wv.mode = w.rng.next() & 1
	}
	return delay
}

// attack is the assignment both modes share: the first non-empty bucket's
// objects are the heads in turn; an inactive unit leaves the wave, a unit
// without a task attacks the head, an attacking one re-targets when
// retarget says so, and one on another task (walking there) attacks once
// it is within the radius of the target or inside the target city's
// territory. The head advances after limit(b) + 1 tries.
func (wv *aiWave) attack(buckets [4][]uint16, retarget func(b int, cur *assets.Entity) bool, limit func(int) int) int {
	w := wv.w
	b := 0
	for b < 3 && len(buckets[b]) == 0 {
		b++
	}
	list := buckets[b]
	if len(list) == 0 {
		return 0 // +0x19 = 1: nothing left to fight
	}
	n := w.n()
	var rg *assets.TerritoryRegion
	if wv.city != nil {
		rg = w.regionFor(uint32(wv.city.ID))
	}
	h, tries := 0, 0
	kept := wv.units[:0]
	for _, id := range wv.units {
		e := w.entity(id)
		if e == nil || !e.Active {
			if e != nil {
				e.Unit.Mode = 0
			}
			continue
		}
		kept = append(kept, id)
		tried := false
		top := w.currentTask(id)
		switch {
		case top == nil && e.Unit.Task == -1:
			tried = true
		case top != nil && top.Type == TaskAttack:
			var cur *assets.Entity
			if a := w.attacks[id]; a != nil {
				cur = w.entity(a.target)
			}
			tried = retarget(b, cur)
		default:
			if mapDistance(n, e.X, e.Y, wv.target[0], wv.target[1]) < wv.radius ||
				(rg != nil && w.ownsCorners(rg, e.X, e.Y, 0, 0, false)) {
				w.dropTask(id)
				tried = true
			}
		}
		if tried {
			if t := w.entity(list[h]); t != nil && w.mayAct(e, t, false) {
				w.StartAttack(id, list[h])
			}
			tries++
		}
		if tries > limit(b) {
			h, tries = (h+1)%len(list), 0
		}
	}
	wv.units = kept
	return aiWavePeriod
}
