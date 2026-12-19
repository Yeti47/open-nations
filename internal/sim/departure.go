package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Leaving a building ("Departure of a resident"): the building's place-out
// method puts the unit on the map, its send-out method queues the leave
// task 0x0D whose +0x28 flag reaches the place-out, and the player's
// "Send out of building" (panel 9, event 0x3A, handler) is the only
// caller with the flag set.

// depart places unit out of a building that is not a construction site
// (the site branch, which only clears +0x6C and unparks the task, is in
// finishDelivery): the door counter +0xAC drops, the unit stands on the
// cell facing away from the door (3 when .odb +0x94 < 0, else 5) and shows
// its carry state, and a unit of the building's resident slot (.odb +0xD8)
// and layer deactivates the building unless it is the registered resident
// +0xA8 leaving on the game's behalf (flag clear).
// [deviation] A class-2 unit leaving an empty class-6 building does not
// kill its 0x1C task (unported).
func (w *World) depart(b *assets.Entity, unit uint16, at Point, player bool) {
	b.Door--
	w.closeDoor(b.ID) // the display event
	w.place(unit, at, b.Z)
	obj, _ := w.object(b.Layer, b.Slot)
	dir := uint8(5)
	if obj.DoorDX < 0 {
		dir = 3
	}
	u := w.entity(unit)
	if u == nil {
		return
	}
	u.Direction = dir
	if mu := w.units[unit]; mu != nil {
		mu.Dir = dir
	}
	if w.isResident(u.Slot, obj) && u.Layer == b.Layer &&
		(int32(unit) != b.Resident || player) {
		w.deactivate(b)
	}
}

// SendOut is the player's event 0x3A on building b: slot -1 sends every
// occupant out, any other slot the first occupant of that slot, both
// through the send-out with the flag set. Criminals (slot 0x0C) are never sent
// out, nor a City founder from a Town hall. It returns the units sent.
func (w *World) SendOut(building uint16, slot int) int {
	b := w.entity(building)
	if b == nil || b.Kind != 1 || w.role(slot) == SlotCriminal ||
		(w.role(slot) == slotFounder && w.roleOf(b) == slotTownHall) {
		return 0
	}
	n := 0
	if slot == -1 {
		for len(b.Occupants) != 0 {
			w.sendOutFlag(uint16(b.Occupants[0]), building, true)
			b = w.entity(building)
			n++
		}
		return n
	}
	for _, id := range b.Occupants {
		if u := w.entity(uint16(id)); u != nil && u.Slot == slot {
			w.sendOutFlag(u.ID, building, true)
			return 1
		}
	}
	return 0
}
