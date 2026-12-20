package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Roles. A content pack's new object is stored under its own custom slot
// but behaves as the original slot at the root of its extends chain, its
// role. Behaviour keyed by slot compares roles; "the city's X" fetches
// walk the role union; storage keeps the object's own slot. Without packs
// every slot is its own role and the union is the original list, so
// nothing changes. The logic is assets.ODB's; these are the World's
// shorthands over its table (w.roles, nil without a table).

// customObject is the pack object at a custom slot.
func (w *World) customObject(slot int) (assets.ODBObject, bool) { return w.roles.Custom(slot) }

// role is the slot an object stored under slot behaves as.
func (w *World) role(slot int) int { return w.roles.Role(slot) }

// roleOf is an entity's role.
func (w *World) roleOf(e *assets.Entity) int { return w.roles.Role(e.Slot) }

// descends reports whether slot is anc or a pack object extending it.
func (w *World) descends(slot, anc int) bool { return w.roles.Descends(slot, anc) }

func (w *World) roleSlots(c *assets.CityState, slot int) []int { return w.roles.RoleSlots(c, slot) }

func (w *World) roleList(c *assets.CityState, slot int) []uint32 { return w.roles.RoleList(c, slot) }

func (w *World) roleCount(c *assets.CityState, slot int) int { return w.roles.RoleCount(c, slot) }

func (w *World) roleHead(c *assets.CityState, slot int) (uint16, bool) {
	return w.roles.RoleHead(c, slot)
}

// isResident is "unit slot == building .odb +0xA0" (the resident slot) for
// a unit stored under slot: its own slot or its role (field equals slot).
// A standalone pack unit (counts_as_base: false) fills only buildings that
// name it, never its base's.
func (w *World) isResident(slot int, b assets.ODBObject) bool {
	if b.ResidentSlot == -1 {
		return false
	}
	if int32(slot) == b.ResidentSlot {
		return true
	}
	return int32(w.role(slot)) == b.ResidentSlot && !w.roles.Standalone(slot)
}

// roleRotate moves id to the tail of the list that stores it among the
// role union of slot (the AI's head-to-tail rotations).
func (w *World) roleRotate(c *assets.CityState, slot int, id uint32) {
	for _, s := range w.roleSlots(c, slot) {
		list := c.Slot(s)
		for i, x := range list {
			if x == id {
				copy(list[i:], list[i+1:])
				list[len(list)-1] = id
				return
			}
		}
	}
}

// storedSlots are the slots c stores objects under: the original 62, then
// the custom slots in ascending order.
func storedSlots(c *assets.CityState) []int {
	out := make([]int, len(c.BuildingSlots), len(c.BuildingSlots)+len(c.CustomSlots))
	for i := range out {
		out[i] = i
	}
	return append(out, c.CustomSlotIDs()...)
}

// objectAtSlot is the .odb record of an object stored under slot for an
// entity of layer: the layer's record, or the pack object (custom slots
// name one object across layers).
func (w *World) objectAtSlot(layer, slot int) (assets.ODBObject, bool) {
	if o, ok := w.customObject(slot); ok {
		return w.object(o.Layer, slot)
	}
	return w.object(layer, slot)
}
