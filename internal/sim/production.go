package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Production queue (0x13), "Production queue".

const (
	TaskProduction  = 0x13
	productionRun   = 30
	productionSteps = 10 // +0x3C after the inputs are consumed
)

// productionQueue is the 0x48-byte type-0x13 task held in building +0x30.
type productionQueue struct {
	w        *World
	task     *Task
	building uint16               // +0x1C
	orders   []*constructionOrder // +0x2C, count +0x30 (orders)
	x34, x38 int32                // +0x34, +0x38 (saved, unused by the run)
	left     int32                // +0x3C: runs until the head completes
	start    bool                 // +0x44
}

// ProductionState is the read-only view of a building's queue for the UI.
type ProductionState struct {
	Slots   []int32 // queued product slots, head first
	Waiting bool    // the head still waits for its inputs
	Left    int     // runs (of 30 ticks) until the head completes
}

// Production returns building's production queue, if it has one.
func (w *World) Production(building uint16) (ProductionState, bool) {
	q := w.productions[building]
	if q == nil {
		return ProductionState{}, false
	}
	st := ProductionState{Left: int(q.left)}
	for i, o := range q.orders {
		st.Slots = append(st.Slots, o.object)
		if i == 0 {
			st.Waiting = len(o.inputs) != 0
		}
	}
	return st, true
}

func (q *productionQueue) bind(t *Task) {
	t.Save = q.save
	q.task = t
	t.Run = q.run
	t.Free = q.free
}

// startProduction: a new queue (delay 1) with the first order of .odb
// +0x11C when building +0x30 is empty, or an existing +0x30 task (e.g.
// paused queue or Cocoa plantation 0x22 spawner) unparked with event 0x2D
// (the work layers start).
func (w *World) startProduction(b *assets.Entity, obj assets.ODBObject) {
	if t := w.buildingTask(b.ID); t != nil {
		t.Override = 0
		w.startWork(b.ID)
		return
	}
	q := w.newProduction(b.ID)
	q.orders = append(q.orders, w.newOrder(b, q.orders, int(obj.ProductionID)))
}

// newProduction: an empty queue in building +0x30.
func (w *World) newProduction(building uint16) *productionQueue {
	q := &productionQueue{w: w, building: building, start: true}
	t := &Task{ID: w.nextTaskID(), Type: TaskProduction}
	q.bind(t)
	w.productions[building] = q
	w.sched.Schedule(t, 1)
	return q
}

// run steps the production queue (0x13); starting a batch posts event
// 0x2D (the work layers start).
func (q *productionQueue) run() int {
	w := q.w
	b := w.entity(q.building)
	if b == nil || !b.Active || len(q.orders) == 0 {
		return 0
	}
	if b.BuildingState != assets.BuildingFinished {
		return productionRun
	}
	h := q.orders[0]
	bobj, _ := w.object(b.Layer, b.Slot)
	if len(h.inputs) == 0 {
		if q.left--; q.left == 0 {
			q.complete(b, bobj, h)
			q.orders = q.orders[1:]
		}
	} else {
		for _, in := range h.inputs {
			if s := w.stockOf(b, bobj, int(in[0])); s == nil || *s < in[1] {
				return productionRun
			}
		}
		w.startWork(b.ID) // event 0x2D
		city := usesCityStock(b, bobj)
		for _, in := range h.inputs {
			r, a := int(in[0]), in[1]
			s := w.stockOf(b, bobj, r)
			if *s -= a; city && *s < 1 {
				*s = 0 // The original
			}
			// The next batch is ordered at once: a - (stock after).
			for n := a - *s; n > 0; n-- {
				b.Wanted = append(b.Wanted, uint32(r))
				w.postJob(b, 2, 1)
			}
		}
		h.inputs = nil
		q.left = productionSteps
	}
	if len(q.orders) == 0 {
		return 0
	}
	return productionRun
}

// complete is the queue's completion step: one unit of the product, a pickup for the
// Transporters, and the same order again; event 0x40 stops the work
// layers.
func (q *productionQueue) complete(b *assets.Entity, bobj assets.ODBObject, h *constructionOrder) {
	w := q.w
	w.stopWork(b.ID)
	r := int(h.object)
	if usesCityStock(b, bobj) {
		if _, c, ok := w.ownerCity(b); ok {
			CityDeposit(c, r, 1)
		}
	} else if r >= 0 && r < len(b.Stock) {
		b.Stock[r]++
	}
	b.Pickup = append(b.Pickup, uint32(r))
	w.postJob(b, 2, 1)
	// The original on building +0x30, which is this queue.
	q.orders = append(q.orders, w.newOrder(b, q.orders, r))
}

// free is the destructor (event 0x40 at, the work layers stop) and the
// base the original: building +0x30 is cleared.
func (q *productionQueue) free() {
	q.w.stopWork(q.building)
	if q.w.productions[q.building] == q {
		delete(q.w.productions, q.building)
	}
}

// restoreProduction rebuilds a saved 0x13 task (the 0x12 layout).
func (w *World) restoreProduction(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil {
		return nil
	}
	p := &payload{b: r.Payload}
	q := &productionQueue{w: w, building: uint16(p.i32())}
	p.i32() // +0x20 task reference
	for n := p.i32(); n > 0 && p.ok(); n-- {
		o := &constructionOrder{object: p.i32(), total: p.i32(), remaining: p.i32(), count: p.i32()}
		for k := p.i32(); k > 0 && p.ok(); k-- {
			o.inputs = append(o.inputs, [2]int32{p.i32(), p.i32()})
		}
		q.orders = append(q.orders, o)
	}
	q.x34, q.x38, q.left = p.i32(), p.i32(), p.i32()
	q.start = p.u8() != 0
	if !p.ok() {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	q.bind(t)
	w.productions[q.building] = q
	return t
}

// Percent is the queue's progress, the value the
// production panel shows: 0 while the head waits (+0x3C == 0), else the
// share of the ten runs that have passed.
func (s ProductionState) Percent() int {
	if s.Left == 0 {
		return 0
	}
	return (10 - s.Left) * 100 / productionSteps
}
