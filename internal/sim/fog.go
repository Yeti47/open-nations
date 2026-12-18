package sim

import "github.com/Yeti47/open-nations/internal/assets"

const (
	fogExplored = 0x02   // cell +2 explored bit
	fogDirty    = 0x40   // cell +2 redraw/dirty bit
	fogAnchor   = 0x80   // cell +2 entity anchor bit
	fogMask     = 0xFF02 // counts and exploration; other flags are shared
)

// FogAt returns the visibility/exploration bits for a faction, with the
// original toroidal wrap. The local plane is the one in the save format.
func (w *World) FogAt(player, x, y int) uint16 {
	if w == nil || w.save == nil {
		return 0
	}
	n := w.n()
	if n <= 0 || len(w.save.Cells) < n*n {
		return 0
	}
	idx := wrap(y, n)*n + wrap(x, n)
	if player == int(w.save.LocalFaction) {
		return w.save.Cells[idx].Fog & fogMask
	}
	if player >= 0 && player < len(w.fog) && w.fog[player] != nil {
		return w.fog[player][idx]
	}
	return 0
}

// restoreFog seeds only the non-local planes from current sight. The save's
// local counts and explored bits are trustworthy even when recomputation
// would differ, and the original format has no other exploration history.
func (w *World) restoreFog() {
	if w.save == nil || w.n() <= 0 || len(w.save.Cells) < w.n()*w.n() {
		return
	}
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if !e.Active || !e.HasArt {
			continue
		}
		obj, ok := w.object(e.Layer, e.Slot)
		if !ok {
			continue
		}
		if e.Kind == 0 && obj.Layer != int(w.save.LocalFaction) {
			w.changeFog(obj.Layer, e.X, e.Y, int(obj.Radius), true)
		} else if e.Kind == 1 && e.DisplayActive && e.BuildingState == assets.BuildingFinished {
			for viewer := range w.fog {
				if viewer != int(w.save.LocalFaction) && w.buildingRevealsTo(obj, viewer) {
					w.changeFog(viewer, e.X, e.Y, int(obj.Radius), true)
				}
			}
		}
	}
}

// changeFog implements the the original discs for one viewer. Only the
// local plane updates the shared redraw bit and saved minimap.
func (w *World) changeFog(player, x, y, radius int, reveal bool) {
	n := w.n()
	if player < 0 || player >= len(w.fog) || n <= 0 || radius <= 0 || len(w.save.Cells) < n*n {
		return
	}
	local := player == int(w.save.LocalFaction)
	plane := w.fog[player]
	if !local && plane == nil {
		if !reveal {
			return
		}
		plane = make([]uint16, n*n)
		w.fog[player] = plane
	}
	r2 := radius * radius
	for dy := -radius; dy <= radius; dy++ {
		row := wrap(y+dy, n) * n
		for dx := -radius; dx <= radius; dx++ {
			if dx*dx+dy*dy >= r2 {
				continue
			}
			idx := row + wrap(x+dx, n)
			if local {
				c := &w.save.Cells[idx]
				before := c.Fog
				c.Fog = stepFog(before, reveal)
				if reveal && (before>>8 == 0 || before&fogExplored == 0) || !reveal && before>>8 == 1 {
					c.Fog |= fogDirty
				}
			} else {
				plane[idx] = stepFog(plane[idx], reveal)
			}
		}
	}
	if local && reveal {
		w.exploreMinimap(x, y, radius)
	}
}

func stepFog(word uint16, reveal bool) uint16 {
	count := byte(word >> 8)
	if reveal {
		count++
		word |= fogExplored
	} else if count != 0 {
		count--
	}
	return word&0xFF | uint16(count)<<8
}

// exploreMinimap marks the permanent local minimap plane.
func (w *World) exploreMinimap(x, y, radius int) {
	mm := &w.save.Raw.Minimap
	side := int(mm.Side)
	if side <= 0 || len(mm.Cells) < 2*side*side {
		return
	}
	n := w.n()
	r := ((radius + 1) * side) / n
	mx0 := (side * wrap(x, n)) / n
	my0 := (side * wrap(y, n)) / n
	base := side * side
	for dy := -r; dy <= r; dy++ {
		my := wrap(my0+dy, side)
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				mx := wrap(mx0+dx, side)
				mm.Cells[base+my*side+mx] |= 1
			}
		}
	}
}

func sharedBuildingSight(slot int, relation int32) bool {
	return slot == slotEmbassy && relation != 0 || slot == slotMarket && relation == 3
}

// buildingRevealsTo is the original's test, evaluated for each viewer
// instead of reading.
func (w *World) buildingRevealsTo(obj assets.ODBObject, viewer int) bool {
	if obj.Layer == viewer {
		return true
	}
	if r := obj.BehavesAs(); r != slotEmbassy && r != slotMarket {
		return false
	}
	// The local client treats a missing relation (-1) as nonzero for an
	// Embassy. Do not seed an unused private plane for an absent faction.
	rel := w.save.Relations.Relation(int32(viewer), int32(obj.Layer))
	if rel == -1 && viewer != int(w.save.LocalFaction) {
		if _, ok := w.save.PlayerByID(viewer); !ok {
			return false
		}
	}
	return sharedBuildingSight(obj.BehavesAs(), rel)
}

func (w *World) buildingFog(b *assets.Entity, reveal bool) {
	obj, ok := w.object(b.Layer, b.Slot)
	if !ok {
		return
	}
	for viewer := range w.fog {
		if w.buildingRevealsTo(obj, viewer) {
			w.changeFog(viewer, b.X, b.Y, int(obj.Radius), reveal)
		}
	}
}

func (w *World) unitFog(e *assets.Entity, reveal bool) {
	if e == nil || e.Kind != 0 {
		return
	}
	if obj, ok := w.object(e.Layer, e.Slot); ok {
		w.changeFog(obj.Layer, e.X, e.Y, int(obj.Radius), reveal)
	}
}

func (w *World) unitReveal(e *assets.Entity) { w.unitFog(e, true) }
func (w *World) unitHide(e *assets.Entity)   { w.unitFog(e, false) }

// updateUnitSight handles an outdoor conversion whose new object has a
// different sight radius. Normal training converts a unit while indoors.
func (w *World) updateUnitSight(e *assets.Entity, oldSlot int) {
	if !e.HasArt || !e.Active || oldSlot == e.Slot {
		return
	}
	old, _ := w.object(e.Layer, oldSlot)
	next, _ := w.object(e.Layer, e.Slot)
	if old.Radius != next.Radius {
		w.changeFog(e.Layer, e.X, e.Y, int(old.Radius), false)
		w.changeFog(e.Layer, e.X, e.Y, int(next.Radius), true)
	}
}

// updateRelationFog applies the 0x5C change to both factions' peace/Embassy
// building sight, even if neither is local.
func (w *World) updateRelationFog(a, b, oldState, newState int32) {
	if a == b || oldState == newState {
		return
	}
	for i := range w.save.Entities {
		building := &w.save.Entities[i]
		if !building.Active || building.Kind != 1 || building.BuildingState != assets.BuildingFinished || !building.DisplayActive {
			continue
		}
		obj, ok := w.object(building.Layer, building.Slot)
		if !ok || int32(obj.Layer) != a && int32(obj.Layer) != b {
			continue
		}
		was, now := sharedBuildingSight(obj.BehavesAs(), oldState), sharedBuildingSight(obj.BehavesAs(), newState)
		if was != now {
			viewer := a + b - int32(obj.Layer)
			w.changeFog(int(viewer), building.X, building.Y, int(obj.Radius), now)
		}
	}
}
