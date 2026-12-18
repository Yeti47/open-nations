package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Building placement ("Building placement"): the placement mode's
// validity check the original, event 0x17's execute (a site of the
// active city with its construction queue) and event 0x0D's active-city
// switch.

// Availability results.
const (
	BuildNotOffered = -1
	BuildAvailable  = 1
	BuildResearch   = 2
	BuildResources  = 3
	BuildUnique     = 4
)

const (
	placeHidden     = cellHidden // The original adds 0x80 to the hover mask
	producerOffered = 0x25       // .odb +0xE8 below is never offered
	uniqueFlag      = 2          // .odb +0xB8 bit: one per city
	buildInputs     = 5          // The original compares .odb +0xF0..+0x100
	siteQueueFirst  = 10         // The original queues the 0x11 with delay 10
)

// PlacementMask: the the original flags that block a building of .odb +0xA8 slot (a role: callers pass
// World.role). The Town hall (0x28) must lie outside every territory, the others inside the active city's
// (0x800); 0x2D may not stand on high ground (0x100), 0x32 only on high ground (0x200|0x400).
func PlacementMask(slot int) uint32 {
	switch slot {
	case slotTownHall:
		return 0x107E
	case 0x2D:
		return 0x97E
	case 0x32:
		return 0x67E
	}
	return 0x87E
}

// BuildStatus is a slot's build status in city for the player's
// faction: -1 not offered
// (.odb +0xE8 < 0x25), 2 research locked, 4 a unique building the city
// already lists (sites included), 3 a cost above the city stock, else 1.
func (w *World) BuildStatus(p *assets.PlayerState, c *assets.CityState, slot int) int {
	o, ok := w.object(int(p.ID), slot)
	if !ok || o.ProducerSlot < producerOffered {
		return BuildNotOffered
	}
	if o.ResearchID != -1 {
		info := w.idb[p.ID]
		if info == nil || !ResearchDone(info, p, o.ResearchID) {
			return BuildResearch
		}
	}
	// Content packs: unique per role, so a clone and its base exclude each
	// other.
	if o.Flags&uniqueFlag != 0 && w.roleCount(c, w.role(slot)) != 0 {
		return BuildUnique
	}
	for i := 0; i < buildInputs; i++ {
		if c.Resources[i] < int32(o.Costs[i]) {
			return BuildResources
		}
	}
	return BuildAvailable
}

// PlacementBlocked: the original with the placement mask the original |
// 0x80, and the active city's region (-1 for the Town hall). The
// original stores the result in map byte 0, which tints the ghost red.
func (w *World) PlacementBlocked(player int, slot, x, y int) bool {
	p, ok := w.save.PlayerByID(player)
	if !ok {
		return true
	}
	o, ok := w.object(player, slot)
	if !ok {
		return true
	}
	region := int64(-1)
	if w.role(slot) != slotTownHall {
		if c, ok := p.ActiveCity(); ok {
			region = int64(c.ID)
		}
	}
	return w.placementFlagsFor(player, x+1, y+1, o.Rows+2, o.Cols+2, region, PlacementMask(w.role(o.Slot))|placeHidden) != 0
}

// TerritoryCity returns the city id and faction owning cell (x, y)'s
// territory; the original switches the active city with event 0x0D when
// the hovered cell lies in another city of the player's faction.
func (w *World) TerritoryCity(x, y int) (int32, uint32, bool) {
	rg := w.territoryAt(x, y)
	if rg == nil {
		return 0, 0, false
	}
	return int32(rg.ID), rg.Faction, true
}

// SetActiveCity is event 0x0D's execute: player +0x258 becomes the player's
// city with id +0x0B, or none when the player has no such city.
func (w *World) SetActiveCity(player int, id int32) {
	p, ok := w.save.PlayerByID(player)
	if !ok {
		return
	}
	if _, ok := p.CityByID(id); ok {
		p.ActiveCityID = id
	} else {
		p.ActiveCityID = -1
	}
}

// PlaceBuilding is event 0x17's execute: with the player's active city
// founded and the original returning 1 or 3 (costs are not charged; the
// site's construction order asks for them), the footprint with a one-cell
// margin (the original's loop inline, rows+2 × cols+2 at (x+1, y+1)) must
// have none of the cell flags. The site joins the city's slot list and
// gets its construction queue. The message 0x4F (flag 0) goes to the
// placing player once the footprint is free. It returns the site's id.
// [deviation] The site's reference count +0x2C is not modelled.
func (w *World) PlaceBuilding(player int, slot, x, y int) (uint16, bool) {
	p, ok := w.save.PlayerByID(player)
	if !ok {
		return 0, false
	}
	c, ok := p.ActiveCity()
	if !ok || !c.Founded {
		return 0, false
	}
	if s := w.BuildStatus(p, c, slot); s != BuildAvailable && s != BuildResources {
		return 0, false
	}
	o, ok := w.object(player, slot)
	if !ok {
		return 0, false
	}
	// The inline loop ORs only the cell flags and the steep bit, so the
	// mask's territory bits 0x800/0x1000 never match here.
	mask := PlacementMask(w.role(o.Slot)) &^ (maskRegion | maskTerritory)
	if w.placementFlags(x+1, y+1, o.Rows+2, o.Cols+2, -1, mask) != 0 {
		return 0, false
	}
	w.messageNoCell(p, MsgPlaced, false, 0)
	id, ok := w.placeSite(p, c, [3]int{x, y, 0}, slot)
	if !ok {
		return 0, false
	}
	c.AddToSlot(o.Slot, uint32(id))
	w.newConstruction(id, o.Slot)
	return id, true
}

// newConstruction creates a site's 0x11 queue (+0x44 = 1) whose first order
// requests a Master builder and posts the building's costs as
// deliveries, stored in the site's +0x30 and queued with delay 10.
func (w *World) newConstruction(site uint16, slot int) {
	b := w.entity(site)
	if b == nil {
		return
	}
	q := &constructionQueue{building: site, init: true}
	q.orders = append(q.orders, w.newOrder(b, nil, slot))
	t := &Task{ID: w.nextTaskID(), Type: TaskConstruction, Save: q.save}
	t.Run = func() int { return constructionRun }
	q.task = t
	w.sites[site] = q
	w.sched.Schedule(t, siteQueueFirst)
}
