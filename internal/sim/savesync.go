package sim

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Saving the World. The original writes every bucketed task through its
// vtable save slot: a header (+0x04, +0x18, +0x19, +0x08,
// child), then the type's payload. The port mirrors that with Task.Save;
// entities, players, cities, the grid and the territory are already the
// save's own structures and are written as they stand.

// Marshal writes the current World in the SAVEGAME.xxx format. It fails
// while any live task has no save slot (Task.Save) or a saved task the port
// keeps off the ring would be lost, so a written save never carries stale
// task records.
func (w *World) Marshal() ([]byte, error) {
	s, err := w.syncedSave(false)
	if err != nil {
		return nil, err
	}
	return s.Marshal()
}

// syncedSave returns a shallow copy of the save with the live tick, slot and
// task ring. With fallback set (tests only), tasks without a save slot are
// written from their loaded record, or left out when created in play.
func (w *World) syncedSave(fallback bool) (*assets.Savegame, error) {
	if w.save == nil {
		return nil, fmt.Errorf("no savegame")
	}
	if err := w.save.DecodeErr(); err != nil {
		return nil, fmt.Errorf("the loaded save was not fully decoded: %w", err)
	}
	loaded := w.loadedRecords()
	w.saveErr = nil
	ss := w.save.Scheduler
	ss.Slot = int32(w.sched.Slot)
	ss.Tasks = nil
	missing := map[int32]int{}
	onRing := map[int32]bool{}
	type entry struct {
		st  assets.SchedTask
		seq int64
	}
	var buckets [assets.SchedulerSlots][]entry
	for b := range w.sched.buckets {
		for _, t := range w.sched.buckets[b] {
			onRing[t.ID] = true
			rec, err := w.taskRecord(t, loaded[t.ID], fallback)
			if err == nil && w.saveErr != nil {
				err, w.saveErr = w.saveErr, nil
				if fallback && loaded[t.ID] != nil {
					rec, err = loaded[t.ID], nil
				}
			}
			if err != nil {
				missing[t.Type]++
				continue
			}
			if rec == nil {
				continue
			}
			buckets[b] = append(buckets[b], entry{assets.SchedTask{ID: t.ID, Type: t.Type, Bucket: b, Record: rec}, t.seq})
		}
	}
	// The unit's own move 0x06 runs on the unit loop (world.go Update);
	// the original keeps it on the ring, re-queued after every run with
	// the hop's delay, so its bucket is the one of the unit's ready tick.
	for unit, m := range w.topMoves {
		if m == nil || m.task == nil {
			continue
		}
		rec, b := w.topMoveRecord(unit, m)
		if rec == nil {
			missing[0x06]++
			continue
		}
		onRing[m.task.ID] = true
		buckets[b] = append(buckets[b], entry{assets.SchedTask{ID: m.task.ID, Type: 0x06, Bucket: b, Record: rec}, m.seq})
	}
	for unit, m := range w.deadMoves {
		if w.topMoves[unit] != nil {
			continue
		}
		rec, b := w.topMoveRecord(unit, m)
		if rec == nil {
			continue
		}
		onRing[m.task.ID] = true
		buckets[b] = append(buckets[b], entry{assets.SchedTask{ID: m.task.ID, Type: 0x06, Bucket: b, Dead: true, Record: rec}, m.seq})
	}
	for _, id := range w.order {
		if u := w.units[id]; u != nil && u.Moving && !u.Driven && w.topMoves[id] == nil && w.deadMoves[id] == nil {
			missing[0x06]++ // a walk without its task would be lost
		}
	}
	for b := range buckets {
		sort.SliceStable(buckets[b], func(i, j int) bool { return buckets[b][i].seq < buckets[b][j].seq })
		for _, e := range buckets[b] {
			ss.Tasks = append(ss.Tasks, e.st)
		}
	}
	for id, rec := range loaded {
		if !onRing[id] && w.unrestored[id] {
			missing[rec.Type]++
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("tasks without a save slot: %s", typeCounts(missing))
	}
	s := *w.save
	if len(w.gone) != 0 {
		// Released objects are gone in the original: no slot, no body.
		kept := make([]assets.Entity, 0, len(w.save.Entities)-len(w.gone))
		for i := range w.save.Entities {
			if !w.gone[i] {
				kept = append(kept, w.save.Entities[i])
			}
		}
		s.Entities = kept
	}
	s.Ticks = w.sched.Ticks
	s.Scheduler = ss
	s.Raw.TaskRaw = nil
	return &s, nil
}

// unfreezable marks a parked task whose record could not be kept.
var unfreezable = &assets.TaskRecord{Type: -1}

// freeze keeps t's record as it stands when t is parked (interrupt),
// before the interrupting task takes over the unit's move state.
func (w *World) freeze(t *Task) {
	if t.Save == nil {
		return
	}
	var tpl *assets.TaskRecord
	for _, st := range w.save.Scheduler.Tasks {
		if st.ID == t.ID {
			tpl = st.Record
			break
		}
	}
	saveErr := w.saveErr
	if rec, err := w.taskRecord(t, tpl, false); err == nil && w.saveErr == saveErr {
		t.frozenRec = rec
	} else {
		t.frozenRec = unfreezable // the live state is no longer the parked one
	}
	w.saveErr = saveErr
}

// parkedID is a task's +0x20: the id of the task it parks (park.go),
// else -1.
func (w *World) parkedID(unit uint16, by *Task) int32 {
	if pe := w.parkedUnder(unit, by.ID); pe != nil && pe.task != nil {
		return pe.task.ID
	}
	return noParent
}

// offRing reports whether a loaded task that is not on the ring is still
// live in the port (kept elsewhere) rather than ended. topMoveRecord
// writes a unit's own move 0x06 (save routine, as moveRecord) with its
// task's header, and the bucket of the unit's next run: a unit loop pass
// runs after the Step of its ready tick.
func (w *World) topMoveRecord(unit uint16, m *topMove) (*assets.TaskRecord, int) {
	u := w.units[unit]
	if u == nil || !u.Moving || u.Driven {
		return nil, 0
	}
	rec := w.moveRecord(unit)
	t := m.task
	rec.ID, rec.Type, rec.Override, rec.Dead, rec.Order = t.ID, 0x06, t.Override, t.Dead, t.Order
	d := max(u.ReadyTick-w.tick, 1)
	return rec, wrap(w.sched.Slot+int(d)-1, assets.SchedulerSlots)
}

func (w *World) offRing(id int32) bool {
	for _, m := range w.topMoves {
		if m != nil && m.task != nil && m.task.ID == id {
			return true
		}
	}
	return false
}

// finishRestore puts every bucket back into its saved list order and
// records the saved tasks NewWorld did not rebuild at all (types the port
// does not run), so Marshal refuses to drop them. NewWorld restores the
// unit-bound tasks in a second pass, after the units exist; without the
// reorder they would sit after the others in a shared bucket, and the run
// loop pops a bucket tail-first.
func (w *World) finishRestore() {
	pos := make(map[int32]int, len(w.save.Scheduler.Tasks))
	for i, st := range w.save.Scheduler.Tasks {
		pos[st.ID] = i
	}
	w.unrestored = map[int32]bool{}
	on := map[int32]bool{}
	for b := range w.sched.buckets {
		bucket := w.sched.buckets[b]
		key := func(i int) int {
			if p, ok := pos[bucket[i].ID]; ok {
				return p
			}
			return len(pos) // created while restoring: keep at the tail
		}
		sort.SliceStable(bucket, func(i, j int) bool { return key(i) < key(j) })
		for i, t := range bucket {
			on[t.ID] = true
			t.seq = int64(key(i) - len(pos) - 1) // before every task queued in play
		}
	}
	for _, m := range w.topMoves {
		if p, ok := pos[m.task.ID]; ok {
			m.seq = int64(p - len(pos) - 1)
		}
	}
	for _, st := range w.save.Scheduler.Tasks {
		if !on[st.ID] && !w.offRing(st.ID) {
			w.unrestored[st.ID] = true
		}
	}
}

// loadedRecords indexes the save's task records by id.
func (w *World) loadedRecords() map[int32]*assets.TaskRecord {
	m := make(map[int32]*assets.TaskRecord, len(w.save.Scheduler.Tasks))
	for _, st := range w.save.Scheduler.Tasks {
		if st.Record != nil {
			m[st.ID] = st.Record
		}
	}
	return m
}

// taskRecord builds t's record: the generic header from the live task,
// +0x19 from the loaded record, the payload from its save slot.
func (w *World) taskRecord(t *Task, tpl *assets.TaskRecord, fallback bool) (*assets.TaskRecord, error) {
	if t.frozenRec == unfreezable {
		return nil, fmt.Errorf("task %d type 0x%02X: parked with a child that has no save slot", t.ID, t.Type)
	}
	if t.frozenRec != nil {
		f := *t.frozenRec
		f.ID, f.Type, f.Override, f.Dead, f.Order = t.ID, t.Type, t.Override, t.Dead, t.Order
		return &f, nil
	}
	if t.Save == nil {
		if fallback {
			return tpl, nil // nil: created in play, left out
		}
		return nil, fmt.Errorf("task %d type 0x%02X has no save slot", t.ID, t.Type)
	}
	rec := &assets.TaskRecord{ID: t.ID, Type: t.Type, Override: t.Override, Dead: t.Dead, Order: t.Order}
	if tpl != nil {
		rec.Success = tpl.Success
		rec.Payload, rec.Child = tpl.Payload, tpl.Child
	}
	t.Save(rec)
	return rec, nil
}

func typeCounts(m map[int32]int) string {
	var ks []int
	for k := range m {
		ks = append(ks, int(k))
	}
	sort.Ints(ks)
	var b strings.Builder
	for i, k := range ks {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "0x%02X×%d", k, m[int32(k)])
	}
	return b.String()
}

// recWriter builds a task payload.
type recWriter []byte

func (r *recWriter) u32(v uint32) {
	*r = binary.LittleEndian.AppendUint32(*r, v)
}

func (r *recWriter) i32(v int32) { r.u32(uint32(v)) }

// cityRef: -1, or the city +0x24 id and its owner's id.
func (r *recWriter) cityRef(c *assets.CityState) {
	if c == nil {
		r.i32(-1)
		return
	}
	r.i32(c.ID)
	r.i32(c.OwnerPlayerID)
}

// savePlayerTask is the save slot of 0x2C, 0x2D and 0x2F: the player id.
func savePlayerTask(p *assets.PlayerState) func(*assets.TaskRecord) {
	return func(rec *assets.TaskRecord) {
		var r recWriter
		r.i32(p.ID)
		rec.Payload = r
	}
}

// saveCityValue is the shared save slot of types 1, 2 and 0x2E: the city
// reference and u32 +0x20.
func saveCityValue(c *assets.CityState, v func() uint32) func(*assets.TaskRecord) {
	return func(rec *assets.TaskRecord) {
		var r recWriter
		r.cityRef(c)
		r.u32(v())
		rec.Payload = r
	}
}

// saveCity is type 3's save slot: the city reference only.
func saveCity(c *assets.CityState) func(*assets.TaskRecord) {
	return func(rec *assets.TaskRecord) {
		var r recWriter
		r.cityRef(c)
		rec.Payload = r
	}
}

// noParent is a unit task's +0x20 (the parked task) when nothing is
// parked under it.
const noParent = -1

// childRecord is a child's record: the header the original writes for a
// running child is all zero but for its success byte.
func childRecord(id, typ int32, ok bool, payload []byte, child *assets.TaskRecord) *assets.TaskRecord {
	return &assets.TaskRecord{ID: id, Type: typ, Success: ok, Payload: payload, Child: child}
}

// moveRecord is a move 0x06's save slot from the mover's move state:
// unit, parent, target x/y/z, requests +0x3C, mask +0x40, the route (x,
// y, z per cell; z is always 0 in the saves), result +0x30 and the
// search-running byte +0x34 (the port's search finishes at once).
func (w *World) moveRecord(id uint16) *assets.TaskRecord {
	u := w.units[id]
	if u == nil {
		return nil
	}
	var r recWriter
	r.i32(int32(id))
	r.i32(noParent)
	r.i32(int32(u.Goal.X))
	r.i32(int32(u.Goal.Y))
	r.i32(u.GoalZ)
	r.i32(int32(u.RepathCount))
	r.u32(u.MoveMask)
	r.i32(int32(len(u.Path)))
	for _, p := range u.Path {
		r.i32(int32(p.X))
		r.i32(int32(p.Y))
		r.i32(0)
	}
	r.i32(int32(u.PathState))
	r = append(r, 0)
	var side *assets.TaskRecord
	if s := u.side; s != nil {
		side = childRecord(s.id, TaskSidestep, s.success, s.payload(), nil)
	}
	return childRecord(u.MoveID, 0x06, u.MoveOK, r, side)
}

func f32bits(v float32) uint32 { return math.Float32bits(v) }

func boolU8(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// frozen is the save slot of a task restored dead: the original never
// touches it again, so it writes the record it was loaded with.
func frozen(*assets.TaskRecord) {}

// pendingMove is a move child made but not yet run: no requests, no
// route, result 0xFF, the mover's mask.
func (w *World) pendingMove(id int32, unit uint16, goal Point, z int32) *assets.TaskRecord {
	mask := uint32(pathMask)
	if u := w.units[unit]; u != nil {
		mask = u.pathMask()
	}
	var r recWriter
	r.i32(int32(unit))
	r.i32(noParent)
	r.i32(int32(goal.X))
	r.i32(int32(goal.Y))
	r.i32(z)
	r.i32(0)
	r.u32(mask)
	r.i32(0)
	r.i32(pathNone)
	r = append(r, 0)
	return childRecord(id, 0x06, false, r, nil)
}

// childRecords writes a wildlife child (wildlife.go): a move, a turn 0x1F
// (object, parent, +0x24, +0x2C, u8 +0x28) or a graze 0x2A (object,
// parent, stage, plant; its move child).
func (w *World) childRecords(c child, unit uint16) *assets.TaskRecord {
	switch c := c.(type) {
	case nil:
		return nil
	case *moveChild:
		return w.moveRecord(c.unit)
	case *groundMove:
		if !c.started {
			return w.pendingMove(c.id, c.unit, c.goal, 0)
		}
		return w.moveRecord(c.unit)
	case *gatherTask:
		// +0x19 is 0 while the gather runs (a parent deletes it when it ends).
		return childRecord(c.id, TaskGather, false, c.payload(), w.childRecords(c.sub, unit))
	case *turnTask:
		var r recWriter
		r.i32(int32(c.unit))
		r.i32(noParent)
		r.i32(int32(c.facing))
		r.i32(c.repeats)
		b := byte(0)
		if c.play {
			b = 1
		}
		r = append(r, b)
		return childRecord(c.id, TaskTurn, false, r, nil)
	case *approach:
		rec := childRecord(c.id, 0x07, c.success, nil, nil)
		c.record(rec)
		return rec
	case *carryTask:
		return childRecord(c.id, 0x05, false, c.payload(), w.childRecords(c.sub, unit))
	case *enter:
		// unit, parent, building, u8 +0x28 join, u8 +0x29 walking.
		var r recWriter
		r.i32(int32(c.unit))
		r.i32(noParent)
		r.i32(int32(c.building))
		r = append(r, boolU8(c.join), boolU8(c.walking))
		return childRecord(c.id, 0x0B, c.success, r, w.childRecords(c.sub, unit))
	case *attackTask:
		return childRecord(c.id, TaskAttack, c.success, c.payload(noParent), c.childRecord())
	case *grazeTask:
		var r recWriter
		r.i32(int32(c.animal))
		r.i32(noParent)
		r.i32(c.stage)
		r.i32(int32(c.plant))
		return childRecord(c.id, TaskGraze, c.success, r, w.childRecords(c.sub, unit))
	}
	w.saveErr = fmt.Errorf("unit %d: child %T has no save slot", unit, c)
	return nil
}

// orders writes a queue's order list (+0x2C per order): count, then
// object, total, remaining, count and the inputs (count, two words
// each).
func (r *recWriter) orders(os []*constructionOrder) {
	r.i32(int32(len(os)))
	for _, o := range os {
		r.i32(o.object)
		r.i32(o.total)
		r.i32(o.remaining)
		r.i32(o.count)
		r.i32(int32(len(o.inputs)))
		for _, in := range o.inputs {
			r.i32(in[0])
			r.i32(in[1])
		}
	}
}

// queueHead writes the building and +0x20 (no parent) of a queue.
func (r *recWriter) queueHead(building uint16) {
	r.i32(int32(building))
	r.i32(noParent)
}

// save is the 0x11's save slot: building, +0x20, the orders, +0x34,
// +0x38, +0x3C, u8 +0x44, the builders, +0x58, +0x54, +0x40.
func (q *constructionQueue) save(rec *assets.TaskRecord) {
	var r recWriter
	r.queueHead(q.building)
	r.orders(q.orders)
	r.i32(q.hpStep)
	r.i32(q.span)
	r.i32(q.per)
	r = append(r, boolU8(q.init))
	r.i32(int32(len(q.builders)))
	for _, b := range q.builders {
		r.i32(int32(b))
	}
	r.i32(q.rem)
	r.i32(q.count)
	r.i32(q.decile)
	rec.Payload = r
}

// save is the 0x12's save slot: building, +0x20, the orders, +0x34,
// +0x38, +0x3C, u8 +0x44.
func (q *trainingQueue) save(rec *assets.TaskRecord) {
	var r recWriter
	r.queueHead(q.building)
	r.orders(q.orders)
	r.i32(q.progress)
	r.i32(q.target)
	r.i32(q.x3c)
	rec.Payload = append(r, boolU8(q.start))
}

// save is the 0x13's save slot, laid out as the 0x12's.
func (q *productionQueue) save(rec *assets.TaskRecord) {
	var r recWriter
	r.queueHead(q.building)
	r.orders(q.orders)
	r.i32(q.x34)
	r.i32(q.x38)
	r.i32(q.left)
	rec.Payload = append(r, boolU8(q.start))
}
