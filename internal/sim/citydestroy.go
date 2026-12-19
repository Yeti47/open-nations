package sim

import "github.com/Yeti47/open-nations/internal/assets"

// City destruction ("City destruction"): a Town hall's removal runs its
// city's destructor. The city's units move to the owner's nearest
// other city with a Town hall or die, its buildings collapse, and a
// player without a city left is out.

// destroyCity is the city's destructor. Message 0x15
// goes to the owner at the city cell. The view events
// 0x4C and 0x41 are posted (citylist.go).
// [deviation] The reference count +0x38 is not tracked, so the city stays in
// p.Cities unfounded (as SAVEGAME.044's does) instead of being unlinked
// when its last reference goes.
func (w *World) destroyCity(p *assets.PlayerState, c *assets.CityState) {
	// 1. The original: the name index leaves the used-name set +0x248.
	names := p.UsedNames[:0:0]
	for _, n := range p.UsedNames {
		if int32(n) != c.NameIndex {
			names = append(names, n)
		}
	}
	p.UsedNames = names
	w.messageCity(p, c, MsgCityDestroyed, 0)
	w.removeCity(p, c) // event 0x4C
	// 2.
	c.Founded = false
	// 3. The refuge: the nearest other city with a Town hall listed
	// (+0x29C, the count of slot 40's list), the first one on a tie.
	refuge := w.refugeCity(p, c)
	layer := int(p.ID)
	// 4. Units, by unit type of the owner's layer (custom slots after the
	// original ones).
	pop := func(slot int) { c.SetSlot(slot, c.Slot(slot)[1:]) }
	for _, slot := range storedSlots(c) {
		if obj, ok := w.objectAtSlot(layer, slot); !ok || obj.Kind != 0 {
			continue
		}
		for len(c.Slot(slot)) != 0 {
			id := uint16(c.Slot(slot)[0])
			u := w.entity(id)
			if u == nil {
				pop(slot)
				continue
			}
			w.retire(id) // +0x30 killed
			u = w.entity(id)
			switch {
			case refuge != nil:
				w.moveToCity(p, u, slot, c, refuge)
				refuge.ResidentList = append(refuge.ResidentList, uint32(id))
			case !u.Active:
				pop(slot)
			default:
				w.atZeroHP(u) // The original unlinks it
				if l := c.Slot(slot); len(l) != 0 && l[0] == uint32(id) {
					pop(slot) // a unit of another owner
				}
			}
		}
	}
	// 5. The refuge's Dwellings and Large dwellings hire from its queue.
	if refuge != nil {
		for _, slot := range []int{slotDwelling, slotLargeDwelling} {
			for _, bid := range append([]uint32(nil), w.roleList(refuge, slot)...) {
				if len(refuge.ResidentList) == 0 {
					break
				}
				b := w.entity(uint16(bid))
				if b == nil || !b.Active {
					continue
				}
				if obj, ok := w.object(b.Layer, b.Slot); ok {
					w.hire(b, obj, refuge)
				}
			}
		}
	}
	// 6. Buildings: an active one collapses (zero-HP handler, first call) and is
	// unlinked on the next pass; an inactive one is unlinked.
	for _, slot := range storedSlots(c) {
		if obj, ok := w.objectAtSlot(layer, slot); !ok || obj.Kind != 1 {
			continue
		}
		for len(c.Slot(slot)) != 0 {
			id := uint16(c.Slot(slot)[0])
			b := w.entity(id)
			if b != nil && b.Active {
				w.destroyBuilding(id)
				if b = w.entity(id); b != nil && b.Active {
					// Not reachable: the first call always deactivates.
					pop(slot)
				}
				continue
			}
			// An inactive Town hall would loop forever in the original;
			// the destroyed one is already unlinked.
			pop(slot)
		}
	}
	// 7. Erase the destroyed city id from every active AI controller's
	// +0x3C set.
	for _, ctl := range w.controllers {
		if ctl.player != nil && ctl.player.AI && !ctl.player.Out {
			ctl.removeKnownCity(c.ID)
		}
	}
	// 8. The player is out, or its active city moves to the first listed.
	if len(p.UsedNames) == 0 {
		w.playerOut(p)
	} else if p.ActiveCityID == c.ID && len(p.Cities) != 0 {
		p.ActiveCityID = p.Cities[0].ID // may be c itself: it stays listed
		w.selectCity(p, p.ActiveCityID) // event 0x41
	}
	// 9. The unemployed queue is emptied.
	c.ResidentList = nil
	// 10. The city tasks +0x04, +0x10, +0x14, +0x0C, +0x08 are killed.
	for _, ref := range []int{0, 3, 1, 2} {
		if t := w.sched.byID(c.TaskRefs[ref]); t != nil {
			t.Dead = true
		}
		c.TaskRefs[ref] = -1
	}
	key := cityKey{p.ID, c.ID}
	if rt := w.research[key]; rt != nil {
		rt.task.Dead = true
		delete(w.research, key)
	}
	c.ResearchTaskID = -1
	// 11. The city's own reference.
	c.CityFlag--
}

// refugeCity: the other city with a Town hall listed at the smallest
// the original distance.
func (w *World) refugeCity(p *assets.PlayerState, c *assets.CityState) *assets.CityState {
	var best *assets.CityState
	bestD := int(^uint(0) >> 1)
	for _, o := range p.Cities {
		if o == c || w.roleCount(o, slotTownHall) == 0 {
			continue
		}
		if d := cityDistance(w.n(), int(c.X), int(c.Y), int(o.X), int(o.Y)); d < bestD {
			best, bestD = o, d
		}
	}
	return best
}

// cityDistance: both cells wrapped into 0..n-1, the shorter
// toroidal |dx| and |dy|, then max + min/2.
func cityDistance(n, x0, y0, x1, y1 int) int {
	if n <= 0 {
		return 0
	}
	axis := func(a, b int) int {
		d := wrap(b, n) - wrap(a, n)
		alt := d - n
		if d < 0 {
			alt = d + n
		}
		if abs(alt) <= abs(d) {
			d = alt
		}
		return abs(d)
	}
	dx, dy := axis(x0, x1), axis(y0, y1)
	return max(dx, dy) + min(dx, dy)>>1
}

// moveToCity: the unit leaves its workplace and its old city's slot
// list and counters +0x44/+0x48 (wishes recomputed), and joins the new
// city's list and counters.
func (w *World) moveToCity(p *assets.PlayerState, u *assets.Entity, slot int, from, to *assets.CityState) {
	id := u.ID
	if wp := u.Unit.Workplace; wp != -1 {
		w.leaveWorkplace(id, uint16(wp))
		if u = w.entity(id); u == nil {
			return
		}
		u.Unit.Workplace = -1
	}
	from.SetSlot(slot, removeID(from.Slot(slot), uint32(id)))
	from.Residents--
	from.Population--
	w.recomputeWishes(p, from)
	from.CityFlag--
	u.CityID = to.ID
	to.CityFlag++
	to.AddToSlot(slot, uint32(id))
	to.Population++
	to.Residents++
	w.recomputeWishes(p, to)
}

// playerOut: a human player's panel is rebuilt once (through
// OnPanelRefresh), then its income 0x2C, panel refresh 0x2F and AI
// controller 0x30 (+0x228) are killed and the live flag +0x0C cleared.
// Every other player with a sink gets message 0x17 + p (no cell).
func (w *World) playerOut(p *assets.PlayerState) {
	if !p.AI && w.OnPanelRefresh != nil {
		w.OnPanelRefresh(p.ID)
	}
	for i := range w.save.Players {
		if o := &w.save.Players[i]; o.ID != p.ID {
			w.messageNoCell(o, MsgDefeated+int(p.ID), true, 0)
		}
	}
	if ctl := w.controllers[p.ID]; ctl != nil {
		ctl.task.Dead = true
		delete(w.controllers, p.ID)
	}
	for _, t := range w.playerTasks[p.ID] {
		t.Dead = true
	}
	delete(w.playerTasks, p.ID)
	p.Out = true
}
