package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The AI founding expedition 0x36: an idle City founder of an AI city
// walks to within 8..15 cells of a free site and founds a city there
// (founding.go).

const (
	TaskExpedition   = 0x36
	expeditionPeriod = 50 // the original's return
	expeditionMove   = 5  // delay of the move 0x06 it queues
	siteRadius       = 7  // The original
	clusterSearch    = 20 // The original radius around a list-4 centre
	approachSearch   = 30 // The original radius around the target
	foundNear        = 7  // found when near < d < far
	foundFar         = 16
	spiralCoarse     = 15 // The original steps rings by 2 above this radius
	clusterList      = 3  // Savegame.Clusters index
)

// expeditionTask is the 0x34-byte 0x36: +0x1C the AI controller 0x30's
// task id (-1 none), +0x20..+0x28 the target, +0x2C the city, +0x30 the
// founder (-1 none). The controller creates it.
type expeditionTask struct {
	w      *World
	task   *Task
	parent int32
	target [3]int
	player *assets.PlayerState
	city   *assets.CityState
	unit   int32
}

// restoreExpedition rebuilds a saved 0x36: +0x1C task id, target x, y,
// z, city reference (city id, player; one word when -1), unit.
func (w *World) restoreExpedition(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil || len(r.Payload) < 24 {
		return nil
	}
	k := 4
	cityID := i32(r, k)
	var p *assets.PlayerState
	var c *assets.CityState
	if cityID != -1 {
		k++
		pl, ok := w.save.PlayerByID(int(i32(r, k)))
		if !ok {
			return nil
		}
		if c, ok = pl.CityByID(cityID); !ok {
			return nil
		}
		p = pl
	}
	k++
	e := &expeditionTask{w: w, parent: i32(r, 0), player: p, city: c, unit: i32(r, k),
		target: [3]int{int(i32(r, 1)), int(i32(r, 2)), int(i32(r, 3))}}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	e.bind(t)
	return t
}

func (e *expeditionTask) bind(t *Task) {
	t.Save = func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(e.parent)
		for _, v := range e.target {
			r.i32(int32(v))
		}
		r.cityRef(e.city)
		r.i32(e.unit)
		rec.Payload = r
	}
	e.task, t.Run, t.Free = t, e.run, e.free
	if e.w.expeditions == nil {
		e.w.expeditions = map[int32]*expeditionTask{}
	}
	e.w.expeditions[t.ID] = e
}

// free is the helper base destructor the original: the task leaves the
// controller's list.
func (e *expeditionTask) free() {
	delete(e.w.expeditions, e.task.ID)
	e.w.dropHelper(e.parent, e.task.ID)
}

// run steps the AI founding expedition (0x36).
//
// After the founding the city's planner +0x25C (the controller's founder
// quota) is cleared.
// [deviation] A dead founder ends the task instead of being walked on.
func (e *expeditionTask) run() int {
	w := e.w
	if e.city == nil || e.player == nil {
		return 0
	}
	if e.unit == -1 {
		if id, ok := w.firstIdle(e.city, slotFounder); ok {
			e.unit = int32(id)
			w.entity(id).Unit.Mode = TaskExpedition
		}
	}
	if e.unit == -1 {
		return 0
	}
	unit := uint16(e.unit)
	u := w.entity(unit)
	if u == nil || !u.Active || u.Unit.Target != -1 {
		return 0
	}
	if !w.siteOK(e.target[0], e.target[1], e.player) {
		for _, c := range w.save.Clusters[clusterList] {
			hit, ok := w.spiralSearch(Point{int(c[0]), int(c[1])}, clusterSearch,
				func(x, y int) bool { return w.siteOK(x, y, e.player) })
			if !ok {
				continue
			}
			e.target = [3]int{hit.X, hit.Y, 0}
			if u.Unit.Task != -1 {
				w.dropTask(unit)
			}
			return expeditionPeriod
		}
		return 0
	}
	n := w.n()
	d := mapDistance(n, u.X, u.Y, e.target[0], e.target[1])
	if d > foundNear && d < foundFar {
		if f := w.founds[unit]; f != nil && u.Unit.Task == f.task.ID {
			return expeditionPeriod
		}
		w.foundCity(unit, e.target)
		if pl := w.planners[e.city]; pl != nil {
			pl.quota[aiQuotaFounder] = 0
		}
		e.unit = -1
		return expeditionPeriod
	}
	if u.Unit.Task != -1 {
		return expeditionPeriod
	}
	goal, ok := w.spiralSearch(Point{e.target[0], e.target[1]}, approachSearch, func(x, y int) bool {
		if w.cellFlags(x, y)&hopMask != 0 {
			return false
		}
		d := mapDistance(n, x, y, e.target[0], e.target[1])
		return d > foundNear && d < foundFar
	})
	if !ok {
		return 0
	}
	if w.OrderMove(unit, goal) {
		if m := w.units[unit]; m != nil && m.Moving {
			m.ReadyTick = max(m.ReadyTick, w.tick+expeditionMove)
			w.setTopMove(unit, &Task{ID: w.nextTaskID(), Type: 0x06})
		}
	}
	return expeditionPeriod
}

// firstIdle: the city's slot list filtered by the original with +0x48 ==
// 0.
func (w *World) firstIdle(c *assets.CityState, slot int) (uint16, bool) {
	for _, id := range w.roleList(c, slot) {
		if id > 0xFFFF {
			continue
		}
		u := w.entity(uint16(id))
		if u != nil && u.BodyDecoded && u.Kind == 0 && transporterIdle(u.Unit, 0, w.taskOverride) {
			return u.ID, true
		}
	}
	return 0, false
}

// siteOK: the 7×7 placement box is clear of the flags 0x7E, and neither
// the cell nor any of the player's offsets lies in a territory.
func (w *World) siteOK(x, y int, p *assets.PlayerState) bool {
	if w.placementFlags(x, y, siteRadius, siteRadius, -1, placeBlocked) != 0 {
		return false
	}
	if w.inTerritory(x, y, 0, 0, false, -1) {
		return false
	}
	for _, o := range w.playerOffsets(p) {
		if w.inTerritory(x+o.X, y+o.Y, 0, 0, false, -1) {
			return false
		}
	}
	return true
}

// spiralSearch: the cells in spiral order, ring counter stepping by 2
// when radius > 15, rings with step·k >= radius not searched.
func (w *World) spiralSearch(c Point, radius int, pred func(x, y int) bool) (Point, bool) {
	step := 1
	if radius > spiralCoarse {
		step = 2
	}
	n := w.n()
	var hit Point
	found := false
	spiral(c, (radius+step-1)/step, func(p Point, _ int) bool {
		q := Point{wrap(p.X, n), wrap(p.Y, n)}
		if pred(q.X, q.Y) {
			hit, found = q, true
		}
		return found
	})
	return hit, found
}

// playerOffsets is the player's +0x04 list: the closest-point circle
// of the faction's Town-hall radius .odb +0xB0.
func (w *World) playerOffsets(p *assets.PlayerState) []Point {
	if w.offsets == nil {
		w.offsets = map[int32][]Point{}
	}
	if o, ok := w.offsets[p.ID]; ok {
		return o
	}
	th, _ := w.object(int(p.ID), slotTownHall)
	o := circleOffsets(int(th.Radius))
	w.offsets[p.ID] = o
	return o
}

// circleOffsets: (±r, 0), (0, ±r), then for x = 1.. ftol(r·0.707 + 0.5) the
// eight points (±r', ±x), (±x, ±r'), r' dropping by one whenever |d - 2r' +
// 1| < |d| (d += 2x - 1).
func circleOffsets(r int) []Point {
	out := []Point{{r, 0}, {-r, 0}, {0, -r}, {0, r}}
	steps := int(float64(float64(r)*0.707) + 0.5) // no FMA
	d := 0
	for x := 1; x <= steps; x++ {
		d += 2*x - 1
		if e := d - 2*r + 1; abs(e) < abs(d) {
			r--
			d = e
		}
		out = append(out, Point{r, x}, Point{-r, x}, Point{r, -x}, Point{-r, -x},
			Point{x, r}, Point{-x, r}, Point{x, -r}, Point{-x, -r})
	}
	return out
}
