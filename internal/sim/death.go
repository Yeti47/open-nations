package sim

import "github.com/Yeti47/open-nations/internal/assets"

// killUnit is a unit's death: the unit vtable's slot 1, the
// original, reached when a hit takes its HP to 0.
//
//  1. The workplace forgets it.
//  2. It leaves its container's occupant list.
//  3. Its city's slot list and the counters +0x44/+0x48 drop it and the
//     wishes are recomputed.
//  4. The original: it turns inactive, its task is killed and it leaves
//     the map.
//
// The death event 0x1E makes no sound or effect for a unit; it only clears
// the cell and detaches the display, which the removal above does.
//
// [deviation] Occupants of a unit (none exist) are not killed.
func (w *World) killUnit(id uint16) {
	u := w.entity(id)
	if u == nil || !u.Active {
		return
	}
	if w.scriptWants(ScriptUnitKilled) { // [enhancement] sim_scripts: as it was
		ev := ScriptEvent{Kind: ScriptUnitKilled, Entity: w.scriptEntity(u)}
		if w.scriptKiller >= 0 {
			if a := w.entity(uint16(w.scriptKiller)); a != nil {
				ev.By, ev.HasBy = w.scriptEntity(a), true
			}
		}
		w.scriptQueue = append(w.scriptQueue, ev)
	}
	if wp := u.Unit.Workplace; wp != -1 {
		w.leaveWorkplace(id, uint16(wp))
		u.Unit.Workplace = -1
	}
	if t := u.Unit.Target; t != -1 {
		if b := w.entity(uint16(t)); b != nil {
			b.Occupants = removeID(b.Occupants, uint32(id))
		}
		u.Unit.Target = -1
	}
	if p, c, ok := w.ownerCity(u); ok {
		c.SetSlot(u.Slot, removeID(c.Slot(u.Slot), uint32(id)))
		c.Population--
		c.Residents--
		w.recomputeWishes(p, c)
	}
	// the task in +0x30 is marked dead (+0x18), the unit goes off the
	// map; its event 0x1E shows the death effect.
	w.deathEffect(u)
	w.retire(id)
	delete(w.leaving, id)
	u.Active = false
	u.Unit.Task = -1
	w.hide(id)
	delete(w.combat, id)
	w.releaseID(id)
}

// Death effects: a kind-0 object's removal makes a layer-7 effect,
// deathExplosion for the bomb weapons, else deathPuff + the object's layer
// (AZDIE, PIDIE, SADIE).
const (
	deathPuff      = 0x0B
	deathExplosion = 0x13
)

// deathEffectSlot is the layer-7 effect slot the original makes for a
// dying object, or -1 for none (.odb +0xA4 != 0: buildings, animals).
func deathEffectSlot(o assets.ODBObject) int {
	if o.Kind != 0 {
		return -1
	}
	if o.Weapon == 4 || o.Weapon == 0x10 { // .odb +0x144
		return deathExplosion
	}
	return o.Layer + deathPuff // .odb +0xA0 + 0x0B
}

// deathEffect posts event 0x1E's effect; the view applies the drawn
// (+0xC8) gate and plays the effect's .odb +0x08.
func (w *World) deathEffect(u *assets.Entity) {
	if w.OnDeathEffect == nil {
		return
	}
	if o, ok := w.object(u.Layer, u.Slot); ok {
		if slot := deathEffectSlot(o); slot >= 0 {
			w.OnDeathEffect(u.ID, slot)
		}
	}
}

// leaveWorkplace: the unit leaves the worker list; an active building
// loses a worker (+0xB4), a spawner (0x22) sends its occupants out and
// is killed, and a building without a task gets a staffing task (0x0A)
// due in 599 ticks.
func (w *World) leaveWorkplace(unit, building uint16) {
	b := w.entity(building)
	if b == nil {
		return
	}
	b.WorkerList = removeID(b.WorkerList, uint32(unit))
	if !b.Active {
		return
	}
	b.Workers--
	if sp := w.spawners[building]; sp != nil {
		for len(b.Occupants) != 0 {
			w.sendOut(uint16(b.Occupants[0]), building)
		}
		sp.task.Dead = true
		delete(w.spawners, building)
	}
	if !w.holdsTask(building) {
		s := &staffingTask{building: building}
		t := &Task{ID: w.nextTaskID(), Type: assets.TaskStaffing}
		w.bindStaffing(s, t)
		w.sched.Schedule(t, staffingPeriod)
	}
}

// removeID drops every occurrence of id from a list.
func removeID(l []uint32, id uint32) []uint32 {
	out := l[:0:0]
	for _, v := range l {
		if v != id {
			out = append(out, v)
		}
	}
	return out
}
