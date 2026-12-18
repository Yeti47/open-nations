package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Parking: the attacked reaction's defend 0x08 and flee 0x26 give the
// unit's running task +0x04 = 5 and keep it in their +0x20; the base
// destructor the original resumes it (+0x04 = 0, unit +0x30 = +0x20) when
// the interrupting task ends as the unit's top task, and kills it
// otherwise.

// parkEntry is one +0x20 link: task (nil when the unit had none) parked
// under by.
type parkEntry struct {
	by, task *Task
	// restore re-registers the parked task's port state (its unit → task
	// map entries), which is taken out while it is parked so the port's
	// top-task lookups see the interrupting task.
	restore func()
	move    moveSnapshot
}

// moveSnapshot is the unit's move order when its task was parked.
type moveSnapshot struct {
	moving, driven bool
	goal           Point
	// id, z and mask are the parked move child's task id, target z and
	// +0x40 (it is the same task when it resumes).
	id, z int32
	mask  uint32
}

// interrupt parks unit's running task under by (+0x04 = 5, by +0x20),
// registers by through install and stores it in unit +0x30.
func (w *World) interrupt(unit uint16, by *Task, install func()) {
	old := w.currentTask(unit)
	if old != nil {
		old.Override = assignDelay
		w.freeze(old)
	}
	pe := &parkEntry{by: by, task: old, restore: w.stash(unit)}
	if u := w.units[unit]; u != nil && u.Moving {
		// The parked move child is not run while parked; a player move
		// (not driven by a task) would keep walking in Update, so stop it.
		pe.move = moveSnapshot{moving: true, driven: u.Driven, goal: u.Goal, id: u.MoveID, z: u.GoalZ, mask: u.MoveMask}
		w.stop(u)
		u.Driven = false
	}
	install()
	if e := w.entity(unit); e != nil {
		e.Unit.Task = by.ID
	}
	w.pushPark(unit, pe)
}

// pushPark links pe on unit's chain and hooks the base destructor's unpark
// into by's destructor.
func (w *World) pushPark(unit uint16, pe *parkEntry) {
	w.parks[unit] = append(w.parks[unit], pe)
	by, prev := pe.by, pe.by.Free
	by.Free = func() {
		top := false
		if e := w.entity(unit); e != nil {
			top = e.Unit.Task == by.ID
		}
		if prev != nil {
			prev()
		}
		w.unpark(unit, by, top)
	}
}

// unpark is the original's +0x20 branch for by.
func (w *World) unpark(unit uint16, by *Task, top bool) {
	chain := w.parks[unit]
	k := -1
	for i, pe := range chain {
		if pe.by == by {
			k = i
		}
	}
	if k < 0 {
		return // retired: retire already took the chain down
	}
	pe := chain[k]
	w.parks[unit] = append(chain[:k:k], chain[k+1:]...)
	if len(w.parks[unit]) == 0 {
		delete(w.parks, unit)
	}
	if !top || k != len(chain)-1 {
		if pe.task != nil {
			pe.task.Override, pe.task.Dead = 0, true
		}
		return
	}
	w.stash(unit) // the interrupting task's own entries (already freed)
	pe.restore()
	if pe.task != nil {
		pe.task.Override = 0
		pe.task.frozenRec = nil
	}
	if e := w.entity(unit); e != nil {
		e.Unit.Task = -1
		if pe.task != nil {
			e.Unit.Task = pe.task.ID
		}
	}
	w.resumeMove(unit, pe.move)
}

// resumeMove gives the unit back the move its parked task had.
// [deviation] The original's parked move child keeps its node list
// ([open] what does off the route); the port plans a fresh route to the
// same goal.
func (w *World) resumeMove(unit uint16, m moveSnapshot) {
	u := w.units[unit]
	if u == nil {
		return
	}
	if u.Moving {
		w.stop(u)
		u.Driven = false
	}
	if !m.moving {
		return
	}
	if m.driven {
		w.startMove(unit, m.goal)
		if m.id != 0 {
			u.MoveID, u.GoalZ, u.MoveMask = m.id, m.z, m.mask
		}
		return
	}
	w.OrderMove(unit, m.goal)
}

// dropParks is the retirement of a chain: every parked task gets +0x04 = 0
// and +0x18 = 1 (the base destructor's "not the top task" branch).
func (w *World) dropParks(unit uint16) {
	for _, pe := range w.parks[unit] {
		if pe.task != nil {
			pe.task.Override, pe.task.Dead = 0, true
		}
	}
	delete(w.parks, unit)
}

// stash takes the unit's task state out of the port's unit → task maps and
// returns the function that puts it back.
func (w *World) stash(unit uint16) func() {
	var rs []func()
	take(w.carries, unit, &rs)
	take(w.gathers, unit, &rs)
	take(w.gotos, unit, &rs)
	take(w.builds, unit, &rs)
	take(w.approaches, unit, &rs)
	take(w.sidesteps, unit, &rs)
	take(w.plantings, unit, &rs)
	take(w.news, unit, &rs)
	take(w.jails, unit, &rs)
	take(w.attacks, unit, &rs)
	take(w.criminals, unit, &rs)
	take(w.hunts, unit, &rs)
	take(w.diplomats, unit, &rs)
	take(w.traders, unit, &rs)
	take(w.founds, unit, &rs)
	take(w.heals, unit, &rs)
	take(w.hunters, unit, &rs)
	take(w.flees, unit, &rs)
	take(w.topMoves, unit, &rs)
	take(w.turns, unit, &rs)
	take(w.towerShots, unit, &rs)
	take(w.patrols, unit, &rs)
	return func() {
		for _, r := range rs {
			r()
		}
	}
}

func take[T any](m map[uint16]T, unit uint16, rs *[]func()) {
	if v, ok := m[unit]; ok {
		delete(m, unit)
		*rs = append(*rs, func() { m[unit] = v })
	}
}

// restoredTask is a saved unit task as restored, for linking parked chains.
type restoredTask struct {
	task *Task
	st   assets.SchedTask
	// parked is the saved +0x20 (-1 none) of an interrupting task (0x08,
	// 0x26); install registers it in its map.
	parked  int32
	unit    uint16
	install func()
}

// linkParks rebuilds the saved +0x20 chains (SAVEGAME.003 flee over flee,
// 034 attack over attack, 040 flee over carry): from the unit's +0x30
// down, each interrupting task parks the next, bottom first, and the top
// task's move child is the unit's move.
func (w *World) linkParks() {
	for _, e := range w.save.Entities {
		if e.Kind != 0 || e.Unit.Task == -1 {
			continue
		}
		top, ok := w.restored[e.Unit.Task]
		if !ok || top.install == nil || top.parked == -1 {
			continue
		}
		chain := []restoredTask{top}
		for cur := top; cur.parked != -1; {
			next, ok := w.restored[cur.parked]
			if !ok || next.install == nil || next.unit != e.ID {
				break
			}
			chain = append(chain, next)
			cur = next
		}
		unit := e.ID
		// Interrupt entries of the chain registered by their own restore.
		for _, c := range chain {
			if a := w.attacks[unit]; a != nil && a.task == c.task {
				delete(w.attacks, unit)
			}
			if f := w.flees[unit]; f != nil && f.task == c.task {
				delete(w.flees, unit)
			}
		}
		for i := len(chain) - 1; i >= 0; i-- {
			c := chain[i]
			pe := &parkEntry{by: c.task, restore: w.stash(unit)}
			if p, ok := w.restored[c.parked]; ok && p.unit == unit && !p.task.Dead {
				pe.task = p.task
				pe.task.frozenRec = p.st.Record
				if g, ok := moveGoal(p.st.Record); ok {
					mr := moveRecord(p.st.Record)
					pe.move = moveSnapshot{moving: true, driven: true, goal: g,
						id: mr.ID, z: int32(mr.U32(16)), mask: mr.U32(24)}
				}
			}
			c.install()
			w.pushPark(unit, pe)
		}
		if u := w.units[unit]; u != nil {
			if u.Moving {
				// Only the parked task's restored move is undone: the
				// saved display frame stays as loaded.
				var frame uint8
				e := w.entity(unit)
				if e != nil {
					frame = e.Frame
				}
				w.stop(u)
				u.Driven = false
				if e != nil {
					e.Frame = frame
				}
			}
			if mr := moveRecord(top.st.Record); mr != nil {
				w.restoreMove(mr, unit)
			}
		}
	}
}

// moveRecord is the first move child 0x06 in a saved task's child chain.
func moveRecord(r *assets.TaskRecord) *assets.TaskRecord {
	for c := r; c != nil; c = c.Child {
		if c != r && c.Type == 0x06 {
			return c
		}
	}
	return nil
}

// moveGoal is the goal of a saved task's move child.
func moveGoal(r *assets.TaskRecord) (Point, bool) {
	mr := moveRecord(r)
	if mr == nil || len(mr.Payload) < 16 {
		return Point{}, false
	}
	return Point{int(int32(mr.U32(8))), int(int32(mr.U32(12)))}, true
}
