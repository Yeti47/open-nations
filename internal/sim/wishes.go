package sim

import (
	"sort"

	"github.com/Yeti47/open-nations/internal/assets"
)

// wishGrowth is the 2.2 (f64) the original multiplies a finished
// building's requirement by.
const wishGrowth = 2.2

// recomputeWishes: the city's wish set +0x4C4 from its requirement
// list +0x4BC and the three luxury goods.
//
// Each requirement wishes for its slot once the residents reach its
// threshold and drops the wish below it. Luxury good 6+g (g = player [g],
// when present) uses its .odb +0x128, truncated after ×1.5 (+1.0 per
// foreign player before it) for another player's good, and is no wish
// while the city stocks it. Each wish (re-)added posts the
// original(owner.odb +0x130, 1, rand() % 120000 + 120000, city +0x28)
// (wishMessage).
func (w *World) recomputeWishes(p *assets.PlayerState, c *assets.CityState) {
	for _, r := range c.Requirements {
		if c.Residents < r.Residents {
			c.Wishes = wishErase(c.Wishes, r.Slot)
			continue
		}
		c.Wishes = wishInsert(c.Wishes, r.Slot)
		w.wishMessage(p, c, r.Slot, w.rng.next())
	}
	k := foreignLuxuryMul
	for g := 0; g < 3; g++ {
		lp, ok := w.save.PlayerByID(g)
		if !ok {
			continue
		}
		slot := int32(resourceLuxury + g)
		var need int32
		if w.objects != nil {
			if o, ok := w.object(6, int(slot)); ok {
				need = o.WishResidents
			}
		}
		if p == nil || lp.ID != p.ID {
			need = ftol(float64(need) * k)
			k += foreignLuxuryInc
		}
		if c.Residents < need || c.Resources[slot] != 0 {
			c.Wishes = wishErase(c.Wishes, slot)
			continue
		}
		c.Wishes = wishInsert(c.Wishes, slot)
		w.wishMessage(p, c, slot, w.rng.next())
	}
}

// wishMessage: the owner layer's .odb +0x130 when layer 0's object at the
// slot is a building, else layer 6's (the luxury goods), throttled by
// rand() % 120000 + 120000.
func (w *World) wishMessage(p *assets.PlayerState, c *assets.CityState, slot int32, r int32) {
	if p == nil || w.objects == nil {
		return
	}
	layer := 6
	if o, ok := w.object(0, int(slot)); ok && o.Kind == 1 {
		layer = int(p.ID)
	}
	if o, ok := w.object(layer, int(slot)); ok {
		w.messageCity(p, c, int(o.Message), int(r)%msgThrottle+msgThrottle)
	}
}

// fulfilWish books the wish of a finished building with .odb +0x128
// set: its requirement grows ×2.2 (truncated) and moves to its sorted
// place again unless the building is unique (.odb +0xB8 & 2), and its
// slot leaves the wish set.
// [deviation] With no requirement for the slot the original files the .odb
// record itself (+0x00..+0x08) as one; every slot with +0x128 gets a
// requirement when the city is founded, so the port skips it.
//
// Content packs: a clone fulfils its role's requirement.
func fulfilWish(c *assets.CityState, obj assets.ODBObject) {
	slot := int32(obj.BehavesAs())
	var found *assets.WishRequirement
	for i := 0; i < len(c.Requirements); i++ {
		r := c.Requirements[i]
		if r.Slot != slot {
			continue
		}
		r.Residents = ftol(float64(r.Residents) * wishGrowth)
		r.MinResidents = ftol(float64(r.MinResidents) * wishGrowth)
		found = &r
		c.Requirements = append(c.Requirements[:i:i], c.Requirements[i+1:]...)
		i--
	}
	if found != nil && obj.Flags&assets.FlagUnique == 0 {
		insertRequirement(c, *found)
	}
	c.Wishes = wishErase(c.Wishes, slot)
}

// insertRequirement files r before the first requirement whose threshold
// is not below it (the list walk of).
func insertRequirement(c *assets.CityState, r assets.WishRequirement) {
	i := 0
	for i < len(c.Requirements) && c.Requirements[i].Residents < r.Residents {
		i++
	}
	c.Requirements = append(c.Requirements, assets.WishRequirement{})
	copy(c.Requirements[i+1:], c.Requirements[i:])
	c.Requirements[i] = r
}

// wishInsert adds slot to the sorted set (std::set insert).
func wishInsert(set []uint32, slot int32) []uint32 {
	v := uint32(slot)
	i := sort.Search(len(set), func(i int) bool { return set[i] >= v })
	if i < len(set) && set[i] == v {
		return set
	}
	set = append(set, 0)
	copy(set[i+1:], set[i:])
	set[i] = v
	return set
}

// wishErase removes slot from the sorted set (equal_range + erase).
func wishErase(set []uint32, slot int32) []uint32 {
	v := uint32(slot)
	i := sort.Search(len(set), func(i int) bool { return set[i] >= v })
	if i < len(set) && set[i] == v {
		return append(set[:i:i], set[i+1:]...)
	}
	return set
}
