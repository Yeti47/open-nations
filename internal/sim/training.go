package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Training queue (0x12).

const (
	TaskTraining  = 0x12
	trainingRun   = 30
	trainingStep  = 5 // progress +0x34 per run
	trainingMax   = 5 // orders per queue
	resourceSlots = 9 // .odb slots below 9 are layer-6 resources
	orderInputs   = 6 // The original reads .odb +0xF0..+0x104
	kindUnit      = 0 // .odb +0xA4
	kindBuilding  = 1
	// layerResources is the .odb layer of resources (object table +4 +
	// 6*0x10).
	layerResources = 6
)

// Training availability, the original's return values.
const (
	TrainOK          = 1
	TrainNoResearch  = 2
	TrainNoResources = 3
	TrainNoGold      = 6
	TrainWrongPlace  = -1
)

// trainingQueue is the 0x48-byte type-0x12 task held in building +0x30.
type trainingQueue struct {
	w        *World
	task     *Task
	building uint16               // +0x1C
	orders   []*constructionOrder // +0x2C, count +0x30 (orders)
	progress int32                // +0x34
	target   int32                // +0x38
	x3c      int32                // +0x3C
	start    bool                 // +0x44: the head order has not started
}

// TrainingState is the read-only view of a building's queue for the UI.
type TrainingState struct {
	Slots    []int32 // queued unit slots, head first
	Progress int     // progress, percent
}

// Training returns building's queue, if it has one.
func (w *World) Training(building uint16) (TrainingState, bool) {
	q := w.trainings[building]
	if q == nil {
		return TrainingState{}, false
	}
	st := TrainingState{Progress: q.percent()}
	for _, o := range q.orders {
		st.Slots = append(st.Slots, o.object)
	}
	return st, true
}

// percent is the queue's progress: +0x34*100/+0x38, at least 1 once started, 0
// without a head order or target.
func (q *trainingQueue) percent() int {
	if len(q.orders) == 0 || q.target == 0 {
		return 0
	}
	if p := q.progress * 100 / q.target; p >= 2 {
		return int(p)
	}
	return 1
}

// CanTrain reports whether building b can train slot.
func (w *World) CanTrain(building uint16, slot int) int {
	b := w.entity(building)
	if b == nil {
		return TrainWrongPlace
	}
	o, ok := w.object(b.Layer, slot)
	// Content packs: a unit is trained at its producer or a clone of
	// it.
	if !ok || !w.descends(b.Slot, o.ProducerSlot) {
		return TrainWrongPlace
	}
	p, c, ok := w.ownerCity(b)
	if !ok {
		return TrainWrongPlace
	}
	if info := w.idb[p.ID]; info == nil || !ResearchDone(info, p, o.ResearchID) {
		// [deviation] Without a loaded DV.idb the port cannot tell and
		// refuses, like an id outside the table.
		return TrainNoResearch
	}
	if p.Gold < o.Upkeep {
		return TrainNoGold
	}
	for r := 0; r < len(o.Costs) && r < len(c.Resources); r++ {
		if c.Resources[r] < int32(o.Costs[r]) {
			return TrainNoResources
		}
	}
	return TrainOK
}

// OrderTraining is the player's training click: the order is placed only
// when CanTrain returns TrainOK or TrainNoResources. It returns CanTrain's
// result.
func (w *World) OrderTraining(building uint16, slot int) int {
	r := w.CanTrain(building, slot)
	if r == TrainOK || r == TrainNoResources {
		w.queueTraining(building, slot)
	}
	return r
}

// CancelTraining is the panel-7 queue click (0x29): the original cancels
// order index when it trains slot, and city +0x39C[slot] is decremented
// either way.
// [deviation] Event 0x3F (gold display) is not modelled.
func (w *World) CancelTraining(building uint16, slot, index int) {
	b := w.entity(building)
	q := w.trainings[building]
	if b == nil || q == nil {
		return
	}
	q.cancel(b, slot, index)
	if _, c, ok := w.ownerCity(b); ok && c.TrainingAt(slot) > 0 {
		c.AddTraining(slot, -1)
	}
}

// cancel removes order index of slot from the queue.
func (q *trainingQueue) cancel(b *assets.Entity, slot, index int) {
	w := q.w
	if index < 0 || index >= len(q.orders) || q.orders[index].object != int32(slot) {
		return
	}
	ord := q.orders[index]
	layer := b.Layer
	if slot < resourceSlots {
		layer = layerResources
	}
	o, _ := w.object(layer, slot)
	p, c, hasCity := w.ownerCity(b)
	if hasCity {
		w.addGold(p, o.Upkeep) // The original
	}
	var d *dispatcher
	if hasCity {
		d = w.dispatchers[cityKey{p.ID, c.ID}]
	}
	for _, in := range ord.inputs {
		// Withdraw up to amount jobs naming b, lists 0..3 in order
		// (reference count +0x2C is not modelled).
		n := in[1]
		if d != nil {
			for k := 0; k < len(d.jobs) && n > 0; k++ {
				list := d.jobs[k][:0]
				for _, id := range d.jobs[k] {
					if n > 0 && id == uint32(b.ID) {
						n--
						continue
					}
					list = append(list, id)
				}
				d.jobs[k] = list
			}
		}
		// Then up to amount wanted entries for the resource (b +0xC4).
		n = in[1]
		wanted := b.Wanted[:0]
		for _, r := range b.Wanted {
			if n > 0 && r == uint32(in[0]) {
				n--
				continue
			}
			wanted = append(wanted, r)
		}
		b.Wanted = wanted
	}
	if index == 0 {
		if !q.start {
			// The head already consumed its inputs: give them back.
			bobj, _ := w.object(b.Layer, b.Slot)
			for r := 0; r < orderInputs; r++ {
				if need := int32(o.Costs[r]); need != 0 {
					w.deposit(b, bobj, r, need)
				}
			}
		}
		q.start = true
		q.progress, q.target = 0, 0
	}
	q.orders = append(q.orders[:index:index], q.orders[index+1:]...)
}

// queueTraining: create the queue on demand (delay 1) and add an
// order while it holds fewer than five.
func (w *World) queueTraining(building uint16, slot int) {
	b := w.entity(building)
	if b == nil {
		return
	}
	q := w.trainings[building]
	if q == nil {
		q = &trainingQueue{w: w, building: building, start: true}
		t := &Task{ID: w.nextTaskID(), Type: TaskTraining}
		q.bind(t)
		w.trainings[building] = q
		w.sched.Schedule(t, 1)
	}
	if len(q.orders) >= trainingMax {
		return
	}
	q.orders = append(q.orders, w.newOrder(b, q.orders, slot))
	if _, c, ok := w.ownerCity(b); ok {
		c.AddTraining(slot, 1)
	}
}

// newOrder creates an order of slot for a queue on b holding orders: it requests
// the worker, charges a unit's gold, posts the missing inputs as jobs and
// returns the order (the caller appends it).
func (w *World) newOrder(b *assets.Entity, orders []*constructionOrder, slot int) *constructionOrder {
	layer := b.Layer
	if slot < resourceSlots {
		layer = layerResources
	}
	o, _ := w.object(layer, slot)
	kind := -1
	if k, ok := w.objectAtSlot(0, slot); ok {
		kind = k.Kind
	}
	p, c, hasCity := w.ownerCity(b)
	switch kind {
	case kindBuilding:
		w.postRequest(b, slotBuilder)
	case kindUnit:
		if hasCity {
			w.addGold(p, -o.Upkeep) // The original
		}
		if len(orders) >= len(b.Occupants) && w.role(slot) != SlotTransporter {
			w.postRequest(b, SlotTransporter)
		}
	}
	ord := &constructionOrder{object: int32(slot), count: 1}
	bobj, _ := w.object(b.Layer, b.Slot)
	for r := 0; r < orderInputs; r++ {
		need := int32(o.Costs[r])
		if need == 0 {
			continue
		}
		var stock int32
		if usesCityStock(b, bobj) {
			if hasCity {
				stock = c.Resources[r]
			}
		} else {
			stock = b.Stock[r]
		}
		missing, list := need-stock, 2
		switch {
		case slot >= resourceSlots && kind == kindBuilding:
			missing, list = need, 1
		case slot >= resourceSlots:
			list = 0
			if stock != 0 {
				total := need
				for _, q := range orders {
					for _, in := range q.inputs {
						if in[0] == int32(r) {
							total += in[1]
						}
					}
				}
				missing = min(need, max(0, total-stock))
			}
		}
		for ; missing > 0; missing-- {
			b.Wanted = append(b.Wanted, uint32(r))
			w.postJob(b, list, 1)
		}
		ord.inputs = append(ord.inputs, [2]int32{int32(r), need})
		ord.total += need
	}
	ord.remaining = ord.total
	return ord
}

func (q *trainingQueue) bind(t *Task) {
	t.Save = q.save
	q.task = t
	t.Run = q.run
	t.Free = q.free
}

// run steps the training queue (0x12).
func (q *trainingQueue) run() int {
	w := q.w
	b := w.entity(q.building)
	if b == nil || !b.Active || len(q.orders) == 0 {
		return 0
	}
	if b.BuildingState != assets.BuildingFinished || len(b.Occupants) == 0 || b.Occupants[0] == 0 {
		return trainingRun
	}
	h := q.orders[0]
	bobj, _ := w.object(b.Layer, b.Slot)
	for _, in := range h.inputs {
		if s := w.stockOf(b, bobj, int(in[0])); s == nil || *s < in[1] {
			return trainingRun
		}
	}
	if q.start {
		w.startWork(b.ID) // event 0x2D: the work layers start
		for _, in := range h.inputs {
			s := w.stockOf(b, bobj, int(in[0]))
			if *s -= in[1]; usesCityStock(b, bobj) && *s < 1 {
				*s = 0
			}
		}
		h.inputs = nil
		q.start = false
		q.progress = 0
		o, _ := w.object(b.Layer, int(h.object))
		q.target = o.MaxHP
	} else if q.progress += trainingStep; q.progress >= q.target {
		q.start = true
		q.complete(b, h)
		q.orders = q.orders[1:]
	}
	if len(q.orders) == 0 {
		return 0
	}
	return trainingRun
}

// complete is the queue's completion step: the first occupant becomes the trained unit
// and leaves the building; message 0x0D goes to the trainee's owner at
// the School's cell. Event 0x40 stops the work layers.
func (q *trainingQueue) complete(b *assets.Entity, h *constructionOrder) {
	w := q.w
	w.stopWork(b.ID)
	slot := int(h.object)
	if _, c, ok := w.ownerCity(b); ok && c.TrainingAt(slot) > 0 {
		c.AddTraining(slot, -1)
	}
	unit := uint16(b.Occupants[0])
	w.convert(unit, slot)
	w.sendOut(unit, q.building)
	if u, s := w.entity(unit), w.entity(q.building); u != nil && s != nil {
		if p, ok := w.save.PlayerByID(int(u.Owner)); ok {
			w.message(p, MsgTrainingDone, 0, s.X, s.Y)
		}
	}
	q.progress, q.target = 0, 0
}

// convert: the unit changes slot (object, HP and city slot list) and
// drops its load. The city's +0x48/+0x44 drop by one and rise again, each
// followed by the wish recompute the original.
// [deviation] The behaviour object +0x74 and a Criminal's 0x17 task are
// not modelled.
func (w *World) convert(unit uint16, slot int) {
	u := w.entity(unit)
	if u == nil {
		return
	}
	if p, c, ok := w.ownerCity(u); ok {
		c.Population--
		c.Residents--
		w.recomputeWishes(p, c)
		c.Population++
		c.Residents++
		w.recomputeWishes(p, c)
		list := c.Slot(u.Slot)
		for i, id := range list {
			if id == uint32(unit) {
				c.SetSlot(u.Slot, append(list[:i:i], list[i+1:]...))
				break
			}
		}
		c.AddToSlot(slot, uint32(unit))
	}
	oldSlot := u.Slot
	u.Slot = slot
	w.updateUnitSight(u, oldSlot)
	if o, ok := w.object(u.Layer, slot); ok {
		u.HP = o.MaxHP
	}
	u.Load = 0
	if w.role(slot) == SlotCriminal {
		w.startCriminal(unit) // a new Criminal gets its 0x17
	}
	if w.scriptWants(ScriptUnitTrained) { // [enhancement] sim_scripts
		w.scriptQueue = append(w.scriptQueue, ScriptEvent{Kind: ScriptUnitTrained, Entity: w.scriptEntity(u), FromSlot: oldSlot})
	}
}

// free is the destructor (with the base one, which clears
// building +0x30): event 0x40 stops the work layers, and remaining orders
// give back their city +0x39C counts.
func (q *trainingQueue) free() {
	w := q.w
	w.stopWork(q.building)
	if w.trainings[q.building] == q {
		delete(w.trainings, q.building)
	}
	b := w.entity(q.building)
	if b == nil {
		return
	}
	_, c, ok := w.ownerCity(b)
	if !ok {
		return
	}
	for _, o := range q.orders {
		if s := int(o.object); c.TrainingAt(s) > 0 {
			c.AddTraining(s, -1)
		}
	}
	q.orders = nil
}

// trainingWantsTrainee is the dispatcher's slot-9 test: b +0x30 is a
// training queue with fewer occupants than orders.
func (w *World) trainingWantsTrainee(b *assets.Entity) bool {
	q := w.trainings[b.ID]
	return q != nil && !q.task.Dead && len(b.Occupants) < len(q.orders)
}

// restoreTraining rebuilds a saved 0x12 task.
func (w *World) restoreTraining(st assets.SchedTask) *Task {
	r := st.Record
	if r == nil {
		return nil
	}
	p := &payload{b: r.Payload}
	q := &trainingQueue{w: w, building: uint16(p.i32())}
	p.i32() // +0x20 task reference
	for n := p.i32(); n > 0 && p.ok(); n-- {
		o := &constructionOrder{object: p.i32(), total: p.i32(), remaining: p.i32(), count: p.i32()}
		for k := p.i32(); k > 0 && p.ok(); k-- {
			o.inputs = append(o.inputs, [2]int32{p.i32(), p.i32()})
		}
		q.orders = append(q.orders, o)
	}
	q.progress, q.target, q.x3c = p.i32(), p.i32(), p.i32()
	q.start = p.u8() != 0
	if !p.ok() {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	q.bind(t)
	w.trainings[q.building] = q
	return t
}
