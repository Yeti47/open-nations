package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Idle Transporters: the type-3 city task.

// TaskIdleDispatch is the type of the human city's idle-Transporter task.
const TaskIdleDispatch = assets.TaskIdleDispatch

const (
	idlePeriod       = 199
	wanderDelayRange = 70 // the approach is queued rand() % 70 + 1 ticks later
	slotLargeDwell   = 0x26
	slotWarriors     = 0x3A // Warriors' Table
	slotTheater      = 0x39
)

// runIdleDispatch is on the city's stored list +0x4D8: a Transporter
// idle for two runs (+0x78 counts them) is sent to a random dwelling,
// Warriors' Table or Theater and marked +0x78 = -1.
func (w *World) runIdleDispatch(p *assets.PlayerState, c *assets.CityState) int {
	key := cityKey{p.ID, c.ID}
	list := w.avail[key]
	if len(list) == 0 {
		return idlePeriod
	}
	targets := [3][]uint16{
		append(w.strollTargets(c, slotDwelling), w.strollTargets(c, slotLargeDwell)...),
		w.strollTargets(c, slotWarriors),
		w.strollTargets(c, slotTheater),
	}
	kept := list[:0]
	for _, id := range list {
		u := w.entity(id)
		if u == nil || w.roleOf(u) != SlotTransporter {
			continue // dropped, +0x4DC -= 1
		}
		kept = append(kept, id)
		if u.Unit.Task != -1 || u.Unit.Job == -1 {
			continue
		}
		u.Unit.Job++
		if u.Unit.Job <= 1 {
			continue
		}
		k := int(w.rng.next() % 3)
		if len(targets[k]) == 0 {
			continue
		}
		i := int(w.rng.next() % int32(len(targets[k])))
		b := targets[k][i]
		t := w.newApproachTask(id, b)
		u = w.entity(id)
		u.Unit.Task = t.ID // stored directly, not the original
		w.sched.Schedule(t, int(w.rng.next()%wanderDelayRange)+1)
		u.Unit.Job = -1
		if be := w.entity(b); be != nil {
			if o, _ := w.object(be.Layer, be.Slot); o.MaxWorkers != 0 {
				targets[k] = append(targets[k][:i:i], targets[k][i+1:]...)
			}
		}
	}
	w.avail[key] = kept
	return idlePeriod
}

// seedAvail fills every city's +0x4D4 with the original's filter.
// [deviation] The list is not saved, so after a load the original starts
// with it empty until a dispatcher or motivation run rebuilds it. The save
// pairs come from continuing sessions, whose list was in memory; seeding
// it keeps the first idle run (and the replays) as in that session.
func (w *World) seedAvail() {
	for pi := range w.save.Players {
		p := &w.save.Players[pi]
		for ci := range p.Cities {
			c := p.Cities[ci]
			w.avail[cityKey{p.ID, c.ID}] = w.idleTransporters(p, c)
		}
	}
}

// strollTargets: the city's finished buildings of the slot whose +0x30 is
// empty or a spawner (0x22), in list order.
func (w *World) strollTargets(c *assets.CityState, slot int) []uint16 {
	var out []uint16
	for _, id := range w.roleList(c, slot) {
		if id > 0xFFFF {
			continue
		}
		b := w.entity(uint16(id))
		if b == nil || b.BuildingState != assets.BuildingFinished {
			continue
		}
		if w.holdsTask(b.ID) && w.spawners[b.ID] == nil {
			continue
		}
		out = append(out, b.ID)
	}
	return out
}
