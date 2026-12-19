package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Deactivating a building, the reverse of finishing it. Callers in the
// original: the destructors of the hunt (0x18), the planting (0x21) and the
// Diplomat's mission (0x38), and a resident's departure.

// clearResident: b +0xA8 is cleared and the old resident's container
// +0x6C with it.
func (w *World) clearResident(b *assets.Entity) {
	if b.Resident == -1 {
		return
	}
	if r := w.entity(uint16(b.Resident)); r != nil {
		r.Unit.Target = -1
	}
	b.Resident = -1
}

// buildingTask is building +0x30 as far as the port tracks it.
func (w *World) buildingTask(b uint16) *Task {
	switch {
	case w.spawners[b] != nil:
		return w.spawners[b].task
	case w.staffings[b] != nil:
		return w.staffings[b].task
	case w.sites[b] != nil:
		return w.sites[b].task
	case w.trainings[b] != nil:
		return w.trainings[b].task
	case w.productions[b] != nil:
		return w.productions[b].task
	case w.collapses[b] != nil:
		return w.collapses[b].task
	case w.towers[b] != nil:
		return w.towers[b].task
	}
	return nil
}

// dropBuildingTask clears b +0x30 in the port's maps.
func (w *World) dropBuildingTask(b uint16) {
	delete(w.spawners, b)
	delete(w.staffings, b)
	delete(w.sites, b)
	delete(w.trainings, b)
	delete(w.productions, b)
	delete(w.towers, b)
}

// deactivate deactivates a building (state != 0 only): state 0, the standing
// charge, wish requirement and storage room given back, and building +0x30
// killed (a producer's task is parked with +0x04 = 10 instead, to be
// resumed later). An active building (+0x34) posts message 0x0B to its owner;
// a destroyed one is already inactive (clears +0x34 first). Event 0x2F
// stops the display's work layers (worklayers.go). An Embassy that leaves
// its player without a finished one resets the relations (embassyLost).
// [deviation] Not ported: the AI Town hall's city tasks +0x18,
// +0x1C, +0x20 (not run by the port).
func (w *World) deactivate(b *assets.Entity) {
	if b.BuildingState == assets.BuildingInactive {
		return
	}
	obj, _ := w.object(b.Layer, b.Slot)
	w.clearResident(b) // The original(+0xA8, 0) + the original
	if b.Active {
		w.messageAt(b, MsgShutDown, 0)
	}
	b.BuildingState = assets.BuildingInactive
	w.deactivateDisplay(b) // event 0x2F
	p, c, ok := w.ownerCity(b)
	if ok && obj.BehavesAs() == slotEmbassy {
		w.embassyLost(p)
	}
	if ok {
		c.StandingCharges -= obj.Upkeep
		if obj.WishResidents != 0 {
			unfulfilWish(c, obj, w.roleCount(c, obj.BehavesAs()))
			w.recomputeWishes(p, c)
		}
		if obj.Flags&1 != 0 && obj.Production != 0 {
			c.StorageCap -= obj.Production
			n := int32(w.roleCount(c, slotStorehouse)) // city +0x2A8
			for r := 0; r < 9; r++ {                   // +0x88..+0xA8
				c.Resources[r] = n * c.Resources[r] / (n + 1)
			}
		}
	}
	if t := w.buildingTask(b.ID); t != nil {
		if obj.ProductionID == -1 {
			t.Dead = true
			w.dropBuildingTask(b.ID)
		} else {
			t.Override = 10
		}
	}
}

// unfulfilWish is the reverse of fulfilling a wish: the slot's requirement
// restarts from .odb +0x128/+0x12C, grows ×2.2 (truncated) once per
// further building of the slot in the city (city +0xBC + slot*0x0C
// counts them, this one included) and is filed in its sorted place
// again. The caller recomputes the wishes.
// [deviation] With no requirement for the slot the original files the
// .odb record itself; every wished slot has one (see fulfilWish).
//
// n is the city's count of the slot's role union, the slot list's length
// without packs.
func unfulfilWish(c *assets.CityState, obj assets.ODBObject, n int) {
	slot := int32(obj.BehavesAs())
	var found *assets.WishRequirement
	for i := 0; i < len(c.Requirements); i++ {
		r := c.Requirements[i]
		if r.Slot != slot {
			continue
		}
		r.Residents, r.MinResidents = obj.WishResidents, obj.MinResidents
		for k := 1; k < n; k++ {
			r.Residents = ftol(float64(r.Residents) * wishGrowth)
			r.MinResidents = ftol(float64(r.MinResidents) * wishGrowth)
		}
		found = &r
		c.Requirements = append(c.Requirements[:i:i], c.Requirements[i+1:]...)
		i--
	}
	if found != nil {
		insertRequirement(c, *found)
	}
}

// requestReplacement is the destructors' the original(unit +0x50, unit's
// slot, b) for a dead unit whose city is founded (+0x34): a worker
// request the dispatcher serves with a go-to.
func (w *World) requestReplacement(u *assets.Entity, b uint16) {
	if u == nil {
		return
	}
	if p, c, ok := w.ownerCity(u); ok && c.Founded {
		d := w.cityDispatcher(p, c)
		d.requests = append(d.requests, [2]int32{int32(u.Slot), int32(b)})
	}
}
