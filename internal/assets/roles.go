package assets

// Roles. A content pack's new object is stored under its own custom slot
// (>= 256, unique across layers) but behaves as the original slot at the
// root of its extends chain, its role. Every method is nil-safe: without a
// table (or without packs) a slot is its own role and the role union of a
// slot is the city's own list.

// Role is the slot an object stored under slot behaves as.
func (o *ODB) Role(slot int) int {
	if c, ok := o.Custom(slot); ok {
		return c.Role
	}
	return slot
}

// Descends reports whether slot is anc or a pack object whose extends
// chain reaches anc without passing a standalone object (counts_as_base:
// false), which is not one of its ancestors' kind.
func (o *ODB) Descends(slot, anc int) bool {
	for i := 0; i < 1024; i++ { // chains are acyclic; the bound only guards
		if slot == anc {
			return true
		}
		c, ok := o.Custom(slot)
		if !ok || c.Standalone {
			return false
		}
		slot = c.Extends
	}
	return false
}

// Standalone reports whether slot is a pack object with counts_as_base:
// false.
func (o *ODB) Standalone(slot int) bool {
	c, ok := o.Custom(slot)
	return ok && c.Standalone
}

// RoleSlots are slot and the custom slots descending from it that c
// stores objects under, in role-union order.
func (o *ODB) RoleSlots(c *CityState, slot int) []int {
	out := []int{slot}
	if len(c.CustomSlots) == 0 || o == nil {
		return out
	}
	for _, s := range c.CustomSlotIDs() {
		if s != slot && o.Descends(s, slot) {
			out = append(out, s)
		}
	}
	return out
}

// RoleList is the role union of slot in c: c's list of slot, then the
// lists of the custom slots descending from it in ascending slot order,
// each in stored order. Without such a slot it is c's own list (no copy);
// otherwise a new slice. Never store into it.
func (o *ODB) RoleList(c *CityState, slot int) []uint32 {
	own := c.Slot(slot)
	if len(c.CustomSlots) == 0 || o == nil {
		return own
	}
	var out []uint32
	joined := false
	for _, s := range c.CustomSlotIDs() {
		if s == slot || !o.Descends(s, slot) {
			continue
		}
		if !joined {
			out, joined = append([]uint32(nil), own...), true
		}
		out = append(out, c.CustomSlots[s]...)
	}
	if !joined {
		return own
	}
	return out
}

// RoleCount is len(RoleList(c, slot)).
func (o *ODB) RoleCount(c *CityState, slot int) int {
	n := len(c.Slot(slot))
	if o == nil {
		return n
	}
	for s, l := range c.CustomSlots {
		if s != slot && o.Descends(s, slot) {
			n += len(l)
		}
	}
	return n
}

// RoleHead is the role union's first entry; false when it is empty or not
// an object id (> 0xFFFF).
func (o *ODB) RoleHead(c *CityState, slot int) (uint16, bool) {
	l := c.Slot(slot)
	if len(l) == 0 {
		l = o.RoleList(c, slot)
	}
	if len(l) == 0 || l[0] > 0xFFFF {
		return 0, false
	}
	return uint16(l[0]), true
}

// gridSlot reports a (layer, slot) inside the original's 8 x 62 object grid,
// or a content pack's custom slot of that layer in odb (such a save is
// port-only).
func gridSlot(odb *ODB, layer, slot int) bool {
	if layer < 0 || layer >= 8 || slot < 0 {
		return false
	}
	if slot < 62 {
		return true
	}
	o, ok := odb.Custom(slot)
	return ok && o.Layer == layer
}

// FlagUnique is the .odb +0xB8 bit of a building a city may have only one
// of (sites included).
const FlagUnique = 2

// UniqueRoot is the slot in whose role union a unique building is counted:
// its role, or the nearest standalone object (counts_as_base: false) on its
// extends chain. A clone and its base exclude each other; a standalone clone
// is unique on its own, beside its base.
func (o *ODB) UniqueRoot(slot int) int {
	for i := 0; i < 1024; i++ { // chains are acyclic; the bound only guards
		c, ok := o.Custom(slot)
		if !ok || c.Standalone {
			return slot
		}
		slot = c.Extends
	}
	return slot
}

// AlreadyBuilt reports whether c lists a building that a unique building
// stored under slot is counted with.
func (o *ODB) AlreadyBuilt(c *CityState, slot int) bool {
	return o.RoleCount(c, o.UniqueRoot(slot)) != 0
}
