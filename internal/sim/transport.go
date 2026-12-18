package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Cargo transfer.

// noResource marks an empty cargo/collect slot (-1).
const noResource = -1

// CityDeposit: food deliveries count into +0x60; raw material (r = 0) is
// converted into food through +0x68/+0x6C when a transform factor is
// set; the stock is capped at +0x54.
// [deviation] float64 stands in for the x87 intermediates.
func CityDeposit(c *assets.CityState, r int, n int32) {
	switch {
	case r == 0 && c.TransformPer != 0:
		acc := float64(n) + float64(c.TransformAcc)
		c.TransformAcc = float32(acc)
		if !(acc < float64(c.TransformPer)) {
			q := acc / float64(c.TransformPer)
			room := c.StorageCap - c.Resources[resourceFood]
			if fr := float64(float32(room)); !(q < fr) {
				q = fr
			}
			k := ftol(q)
			add := 2 * k
			if add >= room {
				add = room
			}
			c.Resources[resourceFood] += add
			c.FoodProduced += add
			n -= k
			c.TransformAcc = float32(float64(c.TransformAcc) - float64(float64(k)*float64(c.TransformPer))) // no FMA
		}
	case r == resourceFood:
		c.FoodProduced += n
	}
	if r < 0 || r >= len(c.Resources) {
		return
	}
	if v := c.Resources[r] + n; v < c.StorageCap {
		c.Resources[r] = v
	} else {
		c.Resources[r] = c.StorageCap
	}
}

// CityWithdraw: stock = max(stock - n, 0).
func CityWithdraw(c *assets.CityState, r int, n int32) {
	if r < 0 || r >= len(c.Resources) {
		return
	}
	if v := c.Resources[r] - n; v > 0 {
		c.Resources[r] = v
	} else {
		c.Resources[r] = 0
	}
}

// CityRoom: min(n, max(+0x54 - stock, 0)).
func CityRoom(c *assets.CityState, r int, n int32) int32 {
	room := c.StorageCap - c.Resources[r]
	if room < 0 {
		room = 0
	}
	if room < n {
		return room
	}
	return n
}

// buildingRoom: max(.odb +0x120 - stock[r], 0).
func buildingRoom(b *assets.Entity, obj assets.ODBObject, r int) int32 {
	if v := obj.Production - b.Stock[r]; v > 0 {
		return v
	}
	return 0
}

// usesCityStock is the test the original repeat: a finished storage
// building (.odb +0xB8 & 1) trades through the city stock, any other
// building through its own +0x7C. cargoRoom is the room test: one unit
// of r fits the building's own stock (.odb +0x120) or, for a city store
// (.odb +0xB8 & 1), the city's.
func (w *World) cargoRoom(b *assets.Entity, obj assets.ODBObject, r int) bool {
	if r < 0 || r >= len(b.Stock) {
		return true
	}
	if obj.Flags&1 == 0 {
		return buildingRoom(b, obj, r) >= 1
	}
	_, c, ok := w.ownerCity(b)
	return !ok || CityRoom(c, r, 1) != 0
}

func usesCityStock(b *assets.Entity, obj assets.ODBObject) bool {
	return obj.Flags&1 != 0 && b.BuildingState != assets.BuildingConstructing
}

// carryJob is the type-0x05 task: +0x24 destination, +0x28 source (0 =
// none), +0x2C the referenced building, +0x30 cargo and +0x34 collect
// resource.
type carryJob struct {
	unit              uint16
	dest, source, ref int32 // entity ids, -1 = none
	cargo, collect    int32
}

// stockOf returns the stock cell b trades with for resource r.
func (w *World) stockOf(b *assets.Entity, obj assets.ODBObject, r int) *int32 {
	if usesCityStock(b, obj) {
		if _, c, ok := w.ownerCity(b); ok {
			return &c.Resources[r]
		}
		return nil
	}
	return &b.Stock[r]
}

// deposit adds n of r to b (building stock or CityDeposit).
func (w *World) deposit(b *assets.Entity, obj assets.ODBObject, r int, n int32) {
	if usesCityStock(b, obj) {
		if _, c, ok := w.ownerCity(b); ok {
			CityDeposit(c, r, n)
		}
		return
	}
	b.Stock[r] += n
}

// take removes one r from b: the building stock unclamped, the city's
// (clamped at 0).
func (w *World) take(b *assets.Entity, obj assets.ODBObject, r int) {
	if usesCityStock(b, obj) {
		if _, c, ok := w.ownerCity(b); ok {
			CityWithdraw(c, r, 1)
		}
		return
	}
	b.Stock[r]--
}

// Transfer: the goods change hands when the carrier is inside building
// b. A Trader whose +0x30 is a 0x20 exchanges instead (trade.go).
func (w *World) Transfer(j *carryJob, building uint16) {
	ui, ok := w.entityIndex(j.unit)
	if !ok {
		return
	}
	bi, ok := w.entityIndex(building)
	if !ok {
		return
	}
	u := &w.save.Entities[ui]
	b := &w.save.Entities[bi]
	obj, ok := w.object(b.Layer, b.Slot)
	if !ok {
		return
	}
	if tr := w.traders[j.unit]; tr != nil && w.roleOf(u) == slotTrader && u.Unit.Task == tr.task.ID {
		w.exchange(tr, b)
		return
	}
	n := u.Load
	if j.source != int32(building) {
		// At the destination: unload everything.
		if r := int(u.Cargo); r >= 0 && r < len(b.Stock) {
			w.deposit(b, obj, r, n)
		}
		u.Load = 0
		j.cargo = noResource
		if j.collect != noResource {
			r := j.collect
			j.cargo, j.collect = r, noResource
			w.take(b, obj, int(r))
			u.Cargo, u.Load = r, u.Load+1
			if j.source == -1 {
				j.source = w.nearestStorage(b)
			}
			// Turn round: deliver to the storage, coming from b.
			old := j.dest
			j.ref, j.dest, j.source = j.source, j.source, old
			return
		}
		if len(b.Pickup) == 0 || w.roleOf(u) != SlotTransporter {
			return
		}
		r := int32(b.Pickup[0])
		b.Pickup = b.Pickup[1:]
		j.cargo = r
		if usesCityStock(b, obj) {
			if _, c, ok := w.ownerCity(b); ok {
				CityWithdraw(c, int(r), 1)
			}
		} else {
			b.Stock[r]--
		}
		u.Cargo, u.Load = r, u.Load+1
		j.source = j.dest
		st := w.nearestStorage(b)
		j.ref, j.dest = st, st
		return
	}
	// At the source: first put back what the carrier still holds.
	if n != 0 {
		r := int(u.Cargo)
		stored := false
		if !usesCityStock(b, obj) {
			stored = buildingRoom(b, obj, r) >= 1
		} else if _, c, ok := w.ownerCity(b); ok {
			stored = CityRoom(c, r, 1) != 0
		}
		if stored {
			w.deposit(b, obj, r, 1)
			if obj.Flags&1 == 0 {
				b.Pickup = append([]uint32{uint32(r)}, b.Pickup...)
				w.postJob(b, 1, 1)
			}
		}
		if !stored {
			// Message 0x11 to the carrier's owner at the building.
			if p, ok := w.save.PlayerByID(int(u.Owner)); ok {
				w.message(p, MsgStorageFull, msgThrottle, b.X, b.Y)
			}
		}
		if u.Load = n - 1; u.Load < 0 {
			u.Load = 0
		}
	}
	// Then load the cargo (or the collect resource).
	r := j.cargo
	if r == noResource {
		r = j.collect
		if r == noResource {
			return
		}
	}
	if p := w.stockOf(b, obj, int(r)); p == nil || *p == 0 {
		return
	}
	w.take(b, obj, int(r))
	u.Cargo, u.Load = r, u.Load+1
	if j.cargo == noResource {
		j.collect = noResource
	}
}

// slotStorehouse is the dv.odb slot of the Storehouse (city list +0x2A4).
const slotStorehouse = 41

// mapDistance: the toroidal deltas' larger component plus half the
// smaller one.
func mapDistance(n, x1, y1, x2, y2 int) int {
	d := func(a, b int) int {
		v := wrap(b, n) - wrap(a, n)
		alt := v - n
		if v < 0 {
			alt = v + n
		}
		if abs(alt) <= abs(v) {
			v = alt
		}
		return abs(v)
	}
	dx, dy := d(x1, x2), d(y1, y2)
	hi, lo := dx, dy
	if lo > hi {
		hi, lo = lo, hi
	}
	return lo>>1 + hi
}

// nearestStorage: the Town hall or a finished Storehouse, by distance plus
// twice its entry queue (+0x68); the Town hall wins ties. -1 without a
// Town hall.
func (w *World) nearestStorage(b *assets.Entity) int32 {
	_, c, ok := w.ownerCity(b)
	th, has := w.roleHead(c, assets.SlotTownHall)
	if !ok || !has {
		return -1
	}
	n := w.n()
	best := int32(-1)
	bestD := 0
	consider := func(id uint32, first bool) {
		if id > 0xFFFF {
			return
		}
		si, ok := w.entityIndex(uint16(id))
		if !ok {
			return
		}
		s := &w.save.Entities[si]
		if !first && s.BuildingState == assets.BuildingConstructing {
			return
		}
		d := mapDistance(n, s.X, s.Y, b.X, b.Y) + 2*len(s.EntryQueue)
		if first || d < bestD {
			best, bestD = int32(id), d
		}
	}
	consider(uint32(th), true)
	for _, id := range w.roleList(c, slotStorehouse) {
		consider(id, false)
	}
	return best
}
