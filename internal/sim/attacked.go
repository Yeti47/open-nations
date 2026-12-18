package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The attacked reaction runs when a shot fires, with the rally (defenders,
// Priests) and the flee 0x26 (flee.go). No rand() is drawn.

const (
	// rallyRadius is the original's the original disc radius.
	rallyRadius = 12
	// defendDelay and healDelay are the creators' the original delays.
	defendDelay = 1
	healDelay   = 1
)

// threatClass is entity +0x20: 0 fighters, 1 civilians, 2 Criminals,
// buildings and the rest; lower is more dangerous. slot is a role
// (World.role).
func threatClass(slot, kind int) int {
	switch {
	case slot > 0x1C && slot < 0x25, slot == 0x15, slot == 0x34, slot == 0x35,
		slot == slotHunter, slot == 0x1A:
		return 0
	case slot == 0x27, slot == 0x2B, slot == 0x38, kind == kindUnit && slot != SlotCriminal:
		return 1
	}
	return 2
}

func (w *World) threat(e *assets.Entity) int {
	o, _ := w.object(e.Layer, e.Slot)
	return threatClass(w.roleOf(e), o.Kind)
}

// onShot: not on resource objects, not for Priests, and not on a unit
// inside a building.
func (w *World) onShot(a, t *assets.Entity) {
	if t.Kind == 2 || w.roleOf(a) == slotPriest || w.weaponOf(a) == nil {
		return
	}
	if t.Kind == 0 && t.Unit.Target != -1 {
		return
	}
	w.attacked(t.ID, a.ID)
}

// attacked is the reaction of the victim's faction to an attacker.
//
// An attacker of another faction hitting an AI player's object inside
// that player's territory joins the intruder list of the city owning
// the region.
func (w *World) attacked(victim, attacker uint16) {
	v, a := w.entity(victim), w.entity(attacker)
	if v == nil || a == nil {
		return
	}
	vo, _ := w.object(v.Layer, v.Slot)
	ao, _ := w.object(a.Layer, a.Slot)
	if vo.Layer != ao.Layer {
		w.reportAttacker(v, vo, a)
		by := attacker
		if a.Kind == 0 && a.Unit.Target != -1 {
			by = uint16(a.Unit.Target) // shooting from inside a building
		}
		w.rally(victim, by)
	}
	v = w.entity(victim)
	if v == nil || vo.Kind != kindUnit {
		return
	}
	if r := w.roleOf(v); w.weaponOf(v) != nil && r != slotPriest && r != SlotCriminal {
		return
	}
	if top := w.currentTask(victim); top != nil && top.Order {
		return
	}
	w.startFlee(victim, attacker)
}

// rally: the units in the 12-cell disc around the victim defend it, and
// Priests come to heal it.
// [deviation] the original's list is a set ordered by object address; the
// port walks the disc's rows (dy outer, dx inner), as findPatient does.
// No rand() is drawn, so the order only decides task ids.
func (w *World) rally(victim, attacker uint16) {
	v := w.entity(victim)
	if v == nil {
		return
	}
	vo, _ := w.object(v.Layer, v.Slot)
	n := w.n()
	cx, cy := v.X, v.Y
	seen := map[uint16]bool{}
	for dy := -rallyRadius; dy <= rallyRadius; dy++ {
		for dx := -rallyRadius; dx <= rallyRadius; dx++ {
			if dx*dx+dy*dy >= rallyRadius*rallyRadius {
				continue
			}
			id := w.save.Cells[wrap(cy+dy, n)*n+wrap(cx+dx, n)].Entity
			if id == assets.EmptyEntity || seen[id] {
				continue
			}
			seen[id] = true
			e := w.entity(id)
			if e == nil {
				continue
			}
			eo, _ := w.object(e.Layer, e.Slot)
			if eo.Kind == kindUnit && eo.Layer == vo.Layer && w.weaponOf(e) != nil && w.roleOf(e) != slotPriest {
				w.defend(id, attacker)
			}
			v = w.entity(victim)
			if v == nil || vo.Kind != kindUnit || w.roleOf(e) != slotPriest || id == victim || v.HP >= vo.MaxHP {
				continue
			}
			if eo.Layer == vo.Layer || w.save.Relations.Relation(int32(vo.Layer), int32(eo.Layer)) == relationAlliance {
				w.priestHeals(id, victim)
			}
		}
	}
}

// defend: an attack 0x08 (+0x44 = 1) on the attacker parks the
// defender's task, unless it is busy with a player order or already
// fights something at least as dangerous.
func (w *World) defend(defender, attacker uint16) {
	d, a := w.entity(defender), w.entity(attacker)
	if d == nil || a == nil || w.weaponOf(d) == nil || !w.mayAct(d, a, false) {
		return
	}
	if top := w.currentTask(defender); top != nil {
		if at := w.attacks[defender]; at != nil && at.task == top {
			if at.target == attacker {
				return
			}
			if cur := w.entity(at.target); cur != nil && w.threat(cur) <= w.threat(a) {
				return
			}
			if top.Order {
				if aa := w.attacks[attacker]; aa == nil || aa.target != defender {
					return
				}
			}
		} else if top.Order {
			return
		}
	}
	t := &Task{ID: w.nextTaskID(), Type: TaskAttack}
	at := &attackTask{w: w, id: t.ID, unit: defender, target: attacker, cell: Point{a.X, a.Y}, pathState: pathNone, retarget: true}
	at.bind(t)
	w.interrupt(defender, t, func() { w.attacks[defender] = at })
	w.sched.Schedule(t, defendDelay)
}

// priestHeals: unless the Priest heals or follows a player order, its
// task is retired and a healing 0x29 on the victim (search flag set) is
// queued with delay 1.
func (w *World) priestHeals(priest, victim uint16) {
	if top := w.currentTask(priest); top != nil && (top.Type == TaskHeal || top.Order) {
		return
	}
	w.dropTask(priest)
	h := &healTask{w: w, unit: priest, patient: int32(victim), search: true}
	t := &Task{ID: w.nextTaskID(), Type: TaskHeal}
	h.task, t.Run, t.Free = t, h.run, h.free
	w.heals[priest] = h
	if e := w.entity(priest); e != nil {
		e.Unit.Task = t.ID
	}
	w.sched.Schedule(t, healDelay)
}

// reportAttacker: the victim's owner is AI, the region at the victim's
// cell is of the victim's faction, and the owner's city with the
// region's id has a military.
func (w *World) reportAttacker(v *assets.Entity, vo assets.ODBObject, a *assets.Entity) {
	p, ok := w.save.PlayerByID(int(v.Owner))
	if !ok || !p.AI {
		return
	}
	rg := w.territoryAt(v.X, v.Y)
	if rg == nil || rg.Faction != uint32(vo.Layer) {
		return
	}
	c, ok := p.CityByID(int32(rg.ID))
	if !ok {
		return
	}
	if m := w.militaries[c]; m != nil {
		m.addIntruder(a)
	}
}
