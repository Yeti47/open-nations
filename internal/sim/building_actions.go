package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Player building actions from panel 1 and panel 15: Demolish (0x21), Repair
// (0x54), Deactivate (0x08) and Construction Pause/Resume (0x5F).

const (
	constructionPauseDelay = 50 // The original sets +0x04 = 0x32
	// MaxCityNameLen is the original's INPUT1 byte limit.
	MaxCityNameLen = 12
)

// RenameCity is event 0x4B: sets the selected Town hall's city name (+0x80,
// up to MaxCityNameLen bytes) and notifies open panels. Empty names leave the
// current name unchanged.
func (w *World) RenameCity(building uint16, owner int32, name string) bool {
	if w == nil {
		return false
	}
	b := w.entity(building)
	if b == nil || b.Kind != 1 || b.Owner != owner || !b.Active ||
		w.roleOf(b) != slotTownHall || b.BuildingState == assets.BuildingConstructing {
		return false
	}
	p, c, ok := w.ownerCity(b)
	if !ok || !c.Founded {
		return false
	}
	if len(name) > MaxCityNameLen {
		name = name[:MaxCityNameLen]
	}
	if name != "" {
		c.Name = name
	}
	w.AnnounceCity(p, c) // event 0x1C: the entry moves to the end
	if w.OnPanelRefresh != nil {
		w.OnPanelRefresh(p.ID)
	}
	return true
}

// DemolishBuilding is event 0x21: requires an active local building whose
// city's first Town hall is active, and runs the building's zero-HP
// handler (destroyBuilding).
func (w *World) DemolishBuilding(building uint16, owner int32) bool {
	if w == nil {
		return false
	}
	b := w.entity(building)
	if b == nil || b.Kind != 1 || b.Owner != owner || !b.Active {
		return false
	}
	_, c, ok := w.ownerCity(b)
	head, has := w.roleHead(c, slotTownHall)
	if !ok || !has {
		return false
	}
	th := w.entity(head)
	if th == nil || !th.Active {
		return false
	}
	w.destroyBuilding(b.ID)
	return true
}

// RepairBuilding is event 0x54: queues a Master-builder (0x0B) worker
// request on the damaged building's city.
func (w *World) RepairBuilding(building uint16, owner int32) bool {
	if w == nil {
		return false
	}
	b := w.entity(building)
	if b == nil || b.Kind != 1 || b.Owner != owner || !b.Active ||
		b.BuildingState == assets.BuildingConstructing {
		return false
	}
	obj, ok := w.object(b.Layer, b.Slot)
	if !ok || b.HP >= obj.MaxHP {
		return false
	}
	w.postRequest(b, slotBuilder)
	return true
}

// DeactivateBuilding is event 0x08: sends a resident occupant matching .odb
// +0xD8 out with the player flag, or kills the outside resident's task (or
// parked task under 0x0D), clears +0xA8 and deactivates the building.
func (w *World) DeactivateBuilding(building uint16, owner int32) bool {
	if w == nil {
		return false
	}
	b := w.entity(building)
	if b == nil || b.Kind != 1 || b.Owner != owner || !b.Active ||
		b.BuildingState == assets.BuildingConstructing {
		return false
	}
	obj, ok := w.object(b.Layer, b.Slot)
	if !ok || obj.BehavesAs() == slotTownHall || obj.ResidentSlot == -1 {
		return false
	}
	for _, occID := range b.Occupants {
		u := w.entity(uint16(occID))
		if u != nil && w.isResident(u.Slot, obj) {
			w.sendOutFlag(u.ID, b.ID, true)
			return true
		}
	}
	if b.Resident == -1 {
		return false
	}
	resID := uint16(b.Resident)
	w.dropTask(resID)
	w.clearResident(b)
	w.deactivate(b)
	return true
}

// BuildingDeactivating reports whether building's resident is currently
// walking out on a player-ordered deactivation (0x0D leave with player flag).
func (w *World) BuildingDeactivating(building uint16) bool {
	if w == nil {
		return false
	}
	b := w.entity(building)
	if b == nil || b.Resident == -1 {
		return false
	}
	lt := w.leaving[uint16(b.Resident)]
	return lt != nil && lt.building == building && lt.player
}

// ToggleConstructionPause is event 0x5F: pauses (+0x04 = 50) or resumes
// (+0x04 = 0) a site's type-0x11 construction queue.
func (w *World) ToggleConstructionPause(building uint16, owner int32) bool {
	if w == nil {
		return false
	}
	b := w.entity(building)
	if b == nil || b.Kind != 1 || b.Owner != owner || !b.Active ||
		b.BuildingState != assets.BuildingConstructing {
		return false
	}
	q := w.sites[b.ID]
	if q == nil || q.task == nil || q.task.Dead {
		return false
	}
	if q.task.Override <= 0 {
		w.pauseConstruction(b, q)
	} else {
		w.resumeConstruction(b, q)
	}
	return true
}

// pauseConstruction: sets queue +0x04 = 50, cancels queued builders,
// removes b from the city dispatcher's four job lists, and clears b +0xC8
// wanted resources.
func (w *World) pauseConstruction(b *assets.Entity, q *constructionQueue) {
	q.task.Override = constructionPauseDelay
	for _, uid := range append([]uint16(nil), q.builders...) {
		if bt := w.builds[uid]; bt != nil && bt.building == b.ID {
			w.dropTask(uid)
		}
	}
	q.builders = nil
	if p, c, ok := w.ownerCity(b); ok {
		if d := w.dispatchers[cityKey{p.ID, c.ID}]; d != nil {
			target := uint32(b.ID)
			for k := range d.jobs {
				kept := d.jobs[k][:0]
				for _, id := range d.jobs[k] {
					if id != target {
						kept = append(kept, id)
					}
				}
				d.jobs[k] = kept
			}
		}
	}
	b.Wanted = nil
}

// resumeConstruction: clears queue +0x04, requests a Master builder (0x0B),
// and re-posts missing head-order inputs to job list 1.
func (w *World) resumeConstruction(b *assets.Entity, q *constructionQueue) {
	q.task.Override = 0
	w.postRequest(b, slotBuilder)
	if len(q.orders) == 0 {
		return
	}
	obj, _ := w.object(b.Layer, b.Slot)
	for _, in := range q.orders[0].inputs {
		r, need := int(in[0]), in[1]
		var have int32
		if stock := w.stockOf(b, obj, r); stock != nil {
			have = *stock
		}
		if missing := need - have; missing > 0 {
			for i := int32(0); i < missing; i++ {
				b.Wanted = append(b.Wanted, uint32(r))
			}
			w.postJob(b, 1, int(missing))
		}
	}
}
