package sim

import (
	"slices"

	"github.com/Yeti47/open-nations/internal/assets"
)

// AI controller: the type-0x30 task of an AI player. It sets the diplomacy
// consents and sends Diplomats, puts idle Scouts on errands (0x28,
// scout.go), writes the planner's quotas +0x234, gathers the military pool
// for attack waves (0x35, aiwave.go) and creates the founding expeditions
// (0x36, expedition.go).

// TaskAIController is the AI player's controller task.
const TaskAIController = assets.TaskAIController

const (
	aiControllerPeriod = 150  // every state function returns 0x96
	aiDiploWait        = 6001 // t - last[q] >= 6001
	aiDiploOdds        = 15   // ... and rand() % 15 == 0
	aiStrengthBase     = 500  // The original
	aiMinR             = 0x7FFF
	aiEarlyWave        = 54000 // state 0: t < 54000 attacks anyone
	aiWaveRadius       = 0x28  // the original's radius argument
	aiWaveFirst        = 50    // the wave is queued with rand() % 50
	aiExpeditionFirst  = 50    // rand() % 50 + 1
	aiScoutFirst       = 5     // rand() % 5 + 1
	aiReserve          = 25    // state 0: military +0x38 = 25
	slotScout          = 0x18
	slotScoutOwned     = TaskAIController // the original's +0x48 == 0x30
	aiQuotaFounder     = 10               // planner +0x25C
	aiQuotaHunter      = 17               // planner +0x278
	aiQuotaScout       = 24               // planner +0x294
	aiHunterCap        = 5                // min(q, 5)
	aiFactionA         = 10.0 / 13        // faction 0
	aiFactionB         = 2.0 / 3          // faction 1
)

// aiStrengthSlots are the original's unit slots: the military 29..36, the
// Hunter 17 and slot 26.
var aiStrengthSlots = []int{29, 30, 31, 32, 33, 34, 35, 36, 17, 26}

// aiController is the 0x5C-byte 0x30: state +0x1C, the diplomacy ticks
// +0x20..+0x28, the last wave run +0x2C, the cooldown +0x30, the running
// wave +0x38 (re-derived on load), the known-city id set +0x3C (not saved,
// rebuilt by hops and open-map unit creation), the helper list +0x50 and the
// player +0x58. The "wave wanted" byte +0x34 is written and never read.
type aiController struct {
	w           *World
	task        *Task
	player      *assets.PlayerState
	state       int32
	diplo       [3]int32
	lastWave    int32
	cooldown    int32
	wanted      bool
	knownCities []int32 // +0x3C RB-tree set, sorted ascending, not saved
	wave        *aiWave
	helpers     []int32
}

// addKnownCity inserts id into the ascending city-id set +0x3C.
func (c *aiController) addKnownCity(id int32) {
	i, found := slices.BinarySearch(c.knownCities, id)
	if !found {
		c.knownCities = slices.Insert(c.knownCities, i, id)
	}
}

// removeKnownCity erases id from the city-id set +0x3C.
func (c *aiController) removeKnownCity(id int32) {
	if i, found := slices.BinarySearch(c.knownCities, id); found {
		c.knownCities = slices.Delete(c.knownCities, i, i+1)
	}
}

func (c *aiController) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(c.state)
		r.i32(c.cooldown)
		for _, d := range c.diplo {
			r.i32(d)
		}
		r.i32(c.lastWave)
		r.i32(c.player.ID)
		r.i32(int32(len(c.helpers)))
		for _, id := range c.helpers {
			r.i32(id)
		}
		rec.Payload = r
	}
	c.task = t
	t.Run = c.run
	t.Free = func() {
		// every listed helper loses its controller.
		for _, id := range c.helpers {
			c.w.unlinkController(id)
		}
		if c.w.controllers[c.player.ID] == c {
			delete(c.w.controllers, c.player.ID)
		}
	}
	if c.w.controllers == nil {
		c.w.controllers = map[int32]*aiController{}
	}
	c.w.controllers[c.player.ID] = c
}

// restoreAIController rebuilds a saved 0x30. The running wave is
// linked after the ring is restored (linkControllers).
func (w *World) restoreAIController(st assets.SchedTask) *Task {
	a := st.AIController
	p, ok := w.save.PlayerByID(int(a.Player))
	if !ok {
		return nil
	}
	c := &aiController{w: w, player: p, state: a.State, diplo: a.DiploTicks,
		lastWave: a.LastWave, cooldown: a.Cooldown}
	for _, id := range a.Helpers {
		if id != -1 {
			c.helpers = append(c.helpers, id)
		}
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	c.bind(t)
	return t
}

// restoreAIHelperStub restores the base-class 0x31. The original does not
// run its child or touch the controller; it only returns the next delay.
func (w *World) restoreAIHelperStub(st assets.SchedTask) *Task {
	controller := w.controllerByID(i32(st.Record, 0))
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Order: st.Record.Order}
	t.Run = func() int { return 50 }
	t.Free = func() { // The original
		if controller != nil {
			controller.dropHelper(t.ID)
		}
	}
	t.Save = func(rec *assets.TaskRecord) {
		// The generic save header preserves the untouched child.
		id := int32(-1)
		if controller != nil && w.sched.byID(controller.task.ID) == controller.task {
			id = controller.task.ID
		}
		var r recWriter
		r.i32(id)
		rec.Payload = r
	}
	return t
}

// linkControllers is the loader's +0x38: the first helper of type 0x35.
func (w *World) linkControllers() {
	for _, c := range w.controllers {
		for _, id := range c.helpers {
			if wv := w.waves[id]; wv != nil {
				c.wave = wv
				break
			}
		}
	}
	for _, wv := range w.waves {
		wv.ctl = w.controllerByID(wv.ctlID)
	}
}

func (w *World) controllerByID(id int32) *aiController {
	for _, c := range w.controllers {
		if c.task.ID == id {
			return c
		}
	}
	return nil
}

// controllerID is player +0x228's task id, -1 without a controller.
func (w *World) controllerID(p *assets.PlayerState) int32 {
	if c := w.controllers[p.ID]; c != nil {
		return c.task.ID
	}
	return -1
}

// addHelper: a helper built on the original joins the controller's
// list.
func (w *World) addHelper(controller, task int32) {
	if c := w.controllerByID(controller); c != nil && controller != -1 {
		c.helpers = append(c.helpers, task)
	}
}

// dropHelper drops a helper task; the helper base destructor calls it.
func (w *World) dropHelper(controller, task int32) {
	if controller == -1 {
		return
	}
	c := w.controllerByID(controller)
	if c != nil {
		c.dropHelper(task)
	}
}

func (c *aiController) dropHelper(task int32) {
	for i, id := range c.helpers {
		if id == task {
			c.helpers = append(c.helpers[:i:i], c.helpers[i+1:]...)
			break
		}
	}
	if c.wave != nil && c.wave.task.ID == task {
		c.wave = nil
	}
}

// unlinkController is the original's +0x1C = 0 on a helper.
func (w *World) unlinkController(task int32) {
	if t := w.sched.byID(task); t != nil && t.Type == assets.TaskAIHelperStub {
		t.Dead = true // The original; the removed controller saves as null
		return
	}
	for _, p := range w.planners {
		if p.task.ID == task {
			p.controller = -1
		}
	}
	for _, m := range w.militaries {
		if m.task.ID == task {
			m.controller = -1
		}
	}
	if e := w.expeditions[task]; e != nil {
		e.parent = -1
	}
	if wv := w.waves[task]; wv != nil {
		wv.ctl, wv.ctlID = nil, -1
	}
}

// run steps the AI controller (0x30).
func (c *aiController) run() int {
	a, b := c.thresholds()
	c.diplomacy(a, b)
	switch c.state {
	case 0:
		c.state0()
	case 1:
		c.state1()
	case 2:
		c.state2()
	case 3:
		c.state35(false)
	case 4:
		c.state4()
	case 5:
		c.state35(true)
	}
	return aiControllerPeriod
}

// thresholds: the strength ratios by state, scaled by the faction
// (float32 results).
func (c *aiController) thresholds() (float32, float32) {
	var a, b float32
	switch c.state {
	case 0:
		a, b = 1.5, 1.0
	case 1:
		a, b = 0.75, 0.3
	case 4:
		a, b = 0, 0
	default:
		a, b = 1.0, 0.5
	}
	switch c.player.ID {
	case 0:
		a, b = float32(float64(a)*aiFactionA), float32(float64(b)*aiFactionA)
	case 1:
		a, b = float32(float64(a)*aiFactionB), float32(float64(b)*aiFactionB)
	}
	return a, b
}

// strength: 500 plus, per city, each strength slot's count times its
// first unit's weapon damage max (.wdb +0x10).
// [deviation] The original dereferences the first unit's weapon unchecked;
// the port counts an unarmed or missing first unit as 0.
func (w *World) strength(p *assets.PlayerState) int32 {
	s := int32(aiStrengthBase)
	for _, c := range p.Cities {
		if c == nil {
			continue
		}
		// Content packs: each slot of the role union counts by its own
		// head's weapon.
		for _, role := range aiStrengthSlots {
			for _, slot := range w.roleSlots(c, role) {
				list := c.Slot(slot)
				if len(list) == 0 || list[0] > 0xFFFF {
					continue
				}
				if e := w.entity(uint16(list[0])); e != nil {
					if wp := w.weaponOf(e); wp != nil {
						s += wp.DamageMax * int32(len(list))
					}
				}
			}
		}
	}
	return s
}

// diplomacy runs the controller's diplomacy between players a and b.
func (c *aiController) diplomacy(a, b float32) {
	w, p := c.w, c.player
	t := int32(w.sched.Ticks)
	own := w.strength(p)
	for q := int32(0); q < 3; q++ {
		o, ok := w.save.PlayerByID(int(q))
		if !ok || q == p.ID || o.Out {
			continue
		}
		try := t-c.diplo[q] >= aiDiploWait && w.rng.next()%aiDiploOdds == 0
		s := w.strength(o)
		var wanted int32
		if float64(s) <= float64(own)*float64(a) {
			p.Diplomacy[q][0] = 0
			if float64(own)*float64(b) <= float64(s) {
				p.Diplomacy[q][1], wanted = 1, 2
			} else {
				p.Diplomacy[q][1], wanted = 0, 1
			}
		} else {
			p.Diplomacy[q][0], p.Diplomacy[q][1], wanted = 1, 1, relationAlliance
		}
		cur := w.save.Relations.Relation(p.ID, q)
		if !try || wanted == cur || cur == 0 || len(p.Cities) == 0 || p.Cities[0] == nil {
			continue
		}
		head, ok := w.roleHead(p.Cities[0], slotEmbassy)
		if !ok {
			continue
		}
		emb := w.entity(head)
		if emb == nil || emb.BuildingState != assets.BuildingFinished || emb.Resident == -1 {
			continue
		}
		if r := w.entity(uint16(emb.Resident)); r == nil || r.Unit.Target != int32(emb.ID) {
			continue
		}
		w.SendDiplomat(emb.ID, q, wanted)
		c.diplo[q] = t
	}
}

// aiCityRun is the per-city part every state shares: the city's planner,
// residents R and the minimum-R city.
type aiCityRun struct {
	minR    int32
	minCity *assets.CityState
	pool    []uint16
}

// cities iterates a copy of the player's city list, calling f for each
// city with a planner (city +0x1C), and tracks the smallest R.
func (c *aiController) cities(f func(run *aiCityRun, ct *assets.CityState, pl *aiPlanner, r int32)) *aiCityRun {
	run := &aiCityRun{minR: aiMinR}
	list := append([]*assets.CityState(nil), c.player.Cities...)
	for _, ct := range list {
		if ct == nil {
			continue
		}
		pl := c.w.planners[ct]
		if pl == nil {
			continue
		}
		r := ct.Residents
		if r < run.minR {
			run.minR, run.minCity = r, ct
		}
		f(run, ct, pl, r)
	}
	return run
}

// quotas: above thr residents, half of the remaining quota goes to each
// trainable military slot (0x24 down to 0x1D), the rest (at most 5) to the
// Hunters.
func (c *aiController) quotas(ct *assets.CityState, pl *aiPlanner, r, thr, div int32) {
	if r <= thr {
		return
	}
	w := c.w
	q := (r - thr) / div
	for s := slotMilitaryHi; s >= slotMilitaryLo; s-- {
		o, _ := w.object(int(c.player.ID), s)
		head, ok := w.roleHead(ct, o.ProducerSlot)
		if o.ProducerSlot < 0 || !ok {
			continue
		}
		b := w.entity(head)
		if b == nil || b.BuildingState != assets.BuildingFinished || w.CanTrain(b.ID, s) != TrainOK {
			continue
		}
		half := q >> 1
		q -= half
		pl.quota[s] = half
	}
	pl.quota[aiQuotaHunter] = min(q, aiHunterCap)
}

// addPool: the idle free Hunters, then the idle free units of the
// military slots 0x1D..0x24.
func (c *aiController) addPool(run *aiCityRun, ct *assets.CityState) {
	run.pool = append(run.pool, c.w.cityUnits(ct, slotHunter, 0)...)
	for s := slotMilitaryLo; s <= slotMilitaryHi; s++ {
		run.pool = append(run.pool, c.w.cityUnits(ct, s, 0)...)
	}
}

// scouts is planner +0x294 = want, then the original.
func (c *aiController) scouts(ct *assets.CityState, pl *aiPlanner, want int32) {
	w := c.w
	pl.quota[aiQuotaScout] = want
	l := w.outsideUnits(ct, slotScout, slotScoutOwned)
	if int32(len(l)) < want {
		l = append(l, w.cityUnits(ct, slotScout, 0)...)
	}
	for int32(len(l)) > want {
		l = l[:len(l)-1]
	}
	for _, id := range l {
		if top := w.currentTask(id); top != nil && top.Type == TaskScout {
			continue
		}
		if e := w.entity(id); e != nil && e.Unit.Task != -1 {
			w.dropTask(id)
		}
		w.startScout(id)
	}
}

// expand looks for a city site to expand to.
func (c *aiController) expand(run *aiCityRun, floor int32, maxCities int) {
	w := c.w
	if run.minCity == nil || floor >= run.minR || len(c.player.Cities) >= maxCities {
		return
	}
	if pl := w.planners[run.minCity]; pl != nil {
		pl.quota[aiQuotaFounder] = 1
	}
	if len(w.cityUnits(run.minCity, slotFounder, 0)) == 0 {
		return
	}
	ct := run.minCity
	e := &expeditionTask{w: w, parent: c.task.ID, player: c.player, city: ct, unit: -1,
		target: [3]int{int(ct.X), int(ct.Y), int(ct.Z)}}
	t := &Task{ID: w.nextTaskID(), Type: TaskExpedition}
	e.bind(t)
	w.addHelper(c.task.ID, t.ID)
	w.sched.Schedule(t, int(w.rng.next()%aiExpeditionFirst)+1)
}

// waveDue is the pool test of states 0..2: n < |pool| (unsigned), the
// cooldown passed (+0x30 < t - +0x2C) and a non-empty pool.
func (c *aiController) waveDue(pool []uint16, n int32) bool {
	t := int32(c.w.sched.Ticks)
	return uint32(n) < uint32(len(pool)) && c.cooldown < t-c.lastWave && len(pool) != 0
}

// launch is the wave creation shared by the states: the original(ai, the
// city's cell, 0x28, city, rand() & 1), the original, queued with rand() %
// 50 and stored in +0x38.
func (c *aiController) launch(target *assets.CityState, pool []uint16) {
	w := c.w
	mode := w.rng.next() & 1
	wv := w.newAIWave(c, [3]int{int(target.X), int(target.Y), int(target.Z)}, aiWaveRadius, target, mode)
	wv.assign(pool)
	w.sched.Schedule(wv.task, int(w.rng.next()%aiWaveFirst))
	c.wave = wv
}

// feed is the running-wave branch: the original when the pool is not
// empty.
func (c *aiController) feed(pool []uint16) {
	if c.wave != nil && len(pool) != 0 {
		c.wave.assign(pool)
	}
}

// humanAtWar is the relation test of states 0/1 (the [quirk]: the pair is
// the local human's faction and the controller's, whoever the target is)
// and of states 2/3/5: found with state war or none.
func (c *aiController) humanAtWar() (found, war bool) {
	r := c.w.save.Relations.Relation(c.w.save.LocalFaction, c.player.ID)
	return r != -1, r == 0 || r == 1
}

// firstCity is the first non-null city of a player's list.
func firstCity(p *assets.PlayerState) *assets.CityState {
	for _, ct := range p.Cities {
		if ct != nil {
			return ct
		}
	}
	return nil
}

// target01 is the target search of states 0 and 1: the first other
// player in play passing cond; the relation search breaks once the pair
// is found, so a found pair that is not war/none ends it too.
func (c *aiController) target01(pool []uint16, cond func(o *assets.PlayerState) bool) {
	w := c.w
	for q := int32(0); q < 3; q++ {
		o, ok := w.save.PlayerByID(int(q))
		if !ok || q == c.player.ID {
			continue
		}
		found, war := c.humanAtWar()
		if !found || !war || o.Out || !cond(o) {
			continue
		}
		if ct := firstCity(o); ct != nil && c.wave == nil {
			c.launch(ct, pool)
		}
	}
}

// state0: defensive builder.
func (c *aiController) state0() {
	w := c.w
	run := c.cities(func(run *aiCityRun, ct *assets.CityState, pl *aiPlanner, r int32) {
		if m := w.militaries[ct]; m != nil && !m.busy {
			m.reserve = aiReserve
		}
		c.scouts(ct, pl, scoutWant(r))
		c.quotas(ct, pl, r, 6, 5-b2i32(c.wave != nil))
		c.addPool(run, ct)
	})
	c.wavePhase01(run, min(10, int32(w.sched.Ticks)/30000), func(o *assets.PlayerState, own int32) bool {
		return float64(w.strength(o))*0.5 < float64(own) || int32(w.sched.Ticks) < aiEarlyWave
	})
	c.expand(run, 20, 4)
}

// state1: aggressive.
func (c *aiController) state1() {
	w := c.w
	run := c.cities(func(run *aiCityRun, ct *assets.CityState, pl *aiPlanner, r int32) {
		c.scouts(ct, pl, scoutWant(r))
		div := int32(6)
		if c.wave != nil {
			div = 4
		}
		c.quotas(ct, pl, r, 8, div)
		c.addPool(run, ct)
	})
	c.wavePhase01(run, min(20, int32(w.sched.Ticks)/20000), func(o *assets.PlayerState, own int32) bool {
		return w.strength(o) < own
	})
	c.expand(run, 10, 8)
}

// wavePhase01 is the wave step after the city loop of states 0 and 1.
func (c *aiController) wavePhase01(run *aiCityRun, n int32, cond func(o *assets.PlayerState, own int32) bool) {
	if c.wave == nil {
		if !c.waveDue(run.pool, n) {
			return
		}
		c.wanted = true
		own := c.w.strength(c.player)
		c.target01(run.pool, func(o *assets.PlayerState) bool { return cond(o, own) })
		return
	}
	c.feed(run.pool)
}

// state2: launches a wave at the first city of the ascending known-city
// set +0x3C that belongs to the local human, when relation is war/none and
// own strength > 1.5 * human strength.
func (c *aiController) state2() {
	w := c.w
	run := c.cities(func(run *aiCityRun, ct *assets.CityState, pl *aiPlanner, r int32) {
		c.scouts(ct, pl, b2i32(r > 15))
		div := int32(8)
		if c.wave != nil {
			div = 5
		}
		c.quotas(ct, pl, r, 8, div)
		c.addPool(run, ct)
	})
	if c.wave == nil {
		if c.waveDue(run.pool, min(20, int32(w.sched.Ticks)/30000)) {
			c.wanted = true
			if human, ok := w.save.PlayerByID(int(w.save.LocalFaction)); ok {
				if found, war := c.humanAtWar(); found && war {
					own := float32(w.strength(c.player))
					hs := w.strength(human)
					if float64(hs)*1.5 < float64(own) {
						c.launchKnownHumanCity(human, run.pool)
					}
				}
			}
		}
	} else {
		c.feed(run.pool)
	}
	c.expand(run, 30, 5)
}

func (c *aiController) launchKnownHumanCity(human *assets.PlayerState, pool []uint16) {
	for _, id := range c.knownCities {
		for _, ct := range human.Cities {
			if ct != nil && ct.ID == id {
				c.launch(ct, pool)
				return
			}
		}
	}
}

// state4: peaceful, scouts only.
func (c *aiController) state4() {
	run := c.cities(func(run *aiCityRun, ct *assets.CityState, pl *aiPlanner, r int32) {
		c.scouts(ct, pl, b2i32(r > 15))
	})
	c.expand(run, 30, 5)
}

// state35 is the controller's states 3 and 5: attacks on a random city of the local
// human, without cooldown; state 5 grows the wave with the game time.
func (c *aiController) state35(five bool) {
	w := c.w
	run := c.cities(func(run *aiCityRun, ct *assets.CityState, pl *aiPlanner, r int32) {
		div := int32(6)
		if c.wave != nil {
			div = 4
		}
		c.quotas(ct, pl, r, 6, div)
		c.addPool(run, ct)
	})
	t := int32(w.sched.Ticks)
	m := int32(1)
	if five && t > 60000 {
		m = min(t/20000+4, 15)
	}
	need := 2
	if five {
		need = int(m) + 1
	}
	if c.wave == nil && len(run.pool) > need {
		if !five {
			_ = w.rng.next() % 1 // rand() % 1 == 0: always
		}
		c.wanted = true
		var k int
		if five {
			k = int(w.rng.next()%3 + m)
		} else {
			k = int(w.rng.next()%3 + 1)
		}
		if len(run.pool) > k {
			run.pool = run.pool[len(run.pool)-k:]
		}
		human, ok := w.save.PlayerByID(int(w.save.LocalFaction))
		if found, war := c.humanAtWar(); ok && found && war {
			list := append([]*assets.CityState(nil), human.Cities...)
			if n := len(list); n > 0 {
				if ct := list[int(w.rng.next())%n]; ct != nil && c.wave == nil {
					c.launch(ct, run.pool)
				}
			}
		}
	} else {
		c.feed(run.pool)
	}
	c.expand(run, 30, 5)
}

// scoutWant is states 0/1's Scout count: R < 13 ? R / 6 : 2.
func scoutWant(r int32) int32 {
	if r < 13 {
		return r / 6
	}
	return 2
}

func b2i32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}
