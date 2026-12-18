package assets

import "fmt"

// Building states at first-object +0xB0 (kind 1):
//
//	the building constructor sets 1, completion sets 2 and adds the
//	upkeep/storage, deactivation resets it to 0 and
//	takes them back.
const (
	BuildingInactive     = 0
	BuildingConstructing = 1
	BuildingFinished     = 2
)

// UnitState holds the kind-0 first-object fields the original reads to find
// a city's idle transporters ("Residents panel"). Saved by the original.
type UnitState struct {
	Active bool  // +0x34
	Task   int32 // +0x30 task reference as a task id, -1 = none
	Mode   int32 // +0x48: 0 for human-owned units, an AI task's type (0x32, 0x33 for the AI economy's lists, ...) for AI-held ones
	Job    int32 // +0x78, -1 = none
	// Target is +0x6C, an entity id (-1 = none): the original stores the
	// building a unit is inside (its carrier) here.
	Target int32
	// Workplace is +0x7C, the building the unit works in, as an entity
	// id, -1 = none.
	Workplace int32
	// Level (+0x80, u8), Exp (+0x84) and LastShot (+0x70, a scheduler tick)
	// are the combat fields the original saves.
	Level, Exp, LastShot int32
}

// ResourceState holds the kind-2 first-object fields (resource objects:
// trees, stones, bushes, animals, Cocoa piles) saved by the original after
// the 57-byte base: u8 +0x4C, u8 +0x4E, u8 +0x4D, u32 +0x50, +0x58, +0x54.
// The yield is Entity.Cargo (+0x38 resource) and Entity.Load (+0x3C).
type ResourceState struct {
	// Task is +0x30, the regrowth task 0x1E as a task id.
	Task int32
	// Guarded is +0x4C, a live animal: a gatherer first gets a type-0x08
	// child instead of the approach; the death clears it and the carcass
	// is gathered.
	Guarded bool
	// Removable is +0x4D: the original removes an exhausted object instead
	// of scheduling regrowth.
	Removable bool
	// Standing is +0x4E: the first gather step fells it (stage 5) before
	// any yield is taken.
	Standing bool
	// Capacity is +0x50, the full yield the original scales the display
	// stage by; +0x58 is saved but not read by the gather path.
	Capacity, U58 int32
	// Reserved is +0x54: units claimed by gather tasks (stage 5 adds one,
	// stage 2 or the task's destructor takes it back). The original treats
	// the object as exhausted when +0x3C == +0x54.
	Reserved int32
}

// bodyRecord is what the sequential walk learns about one slot.
type bodyRecord struct {
	x, y, z       int
	layer, slot   int
	direction     uint8
	frame         uint8
	anim          Anim
	displayActive bool
	ambientMS     int32
	active        bool
	hp            int32
	threat        int32
	cargo, load   int32
	originX       int
	originY       int
	owner         int32
	city          int32
	state         int32
	door          int32
	workers       int32
	stock         [11]int32
	lists         [4][]uint32
	occupants     []uint32
	resident      int32
	unit          UnitState
	res           ResourceState
	raw           EntityRaw
}

// walkBodies walks the save from the end of the player blocks to EOF:
// minimap, the 16 selection lists, one entity body pair per slot in
// slot-table order, the five global 0x0C lists, the territory, the
// relations and the trailer. It only succeeds if the walk ends exactly at
// EOF. The relations list is returned through rel.
func walkBodies(b []byte, off int, kinds []uint8, rel *Relations, clusters *[5][][3]int32, terr *Territory, raw *SaveRaw) ([]bodyRecord, error) {
	c := &byteCursor{b: b, off: off}
	// u32 mapN, u32 side, 2*side^2 bytes, u32 +0x70.
	mapN, err := c.u32()
	if err != nil {
		return nil, err
	}
	side, err := c.u32()
	if err != nil {
		return nil, err
	}
	if side > 4096 {
		return nil, fmt.Errorf("minimap side %d", side)
	}
	cellBytes := 2 * int(side) * int(side)
	if c.off+cellBytes+4 > len(b) {
		return nil, fmt.Errorf("minimap cells out of range")
	}
	var mm MinimapState
	mm.MapN = mapN
	mm.Side = side
	mm.Cells = append([]byte(nil), b[c.off:c.off+cellBytes]...)
	c.off += cellBytes
	mm.State, _ = c.u32()
	if raw != nil {
		raw.Minimap = mm
	}
	// 16 entity lists + u32 active.
	var sel SelectionLists
	for i := 0; i < 16; i++ {
		if sel.Lists[i], err = c.u32List(); err != nil {
			return nil, err
		}
	}
	if sel.Active, err = c.u32(); err != nil {
		return nil, err
	}
	if raw != nil {
		raw.Selection = sel
	}
	recs := make([]bodyRecord, len(kinds))
	for i, kind := range kinds {
		r := &recs[i]
		r.owner, r.city, r.state = -1, -1, -1
		// 108 bytes, u32 n + n ids, u32 layer, u32 slot.
		start := c.off
		if err := c.skip(108); err != nil {
			return nil, err
		}
		copy(r.raw.DisplayPrefix[:], b[start:start+108])
		if r.raw.DisplayList, err = c.u32List(); err != nil {
			return nil, err
		}
		layer, err := c.u32()
		if err != nil {
			return nil, err
		}
		slot, err := c.u32()
		if err != nil {
			return nil, err
		}
		r.x, r.y = int(u32At(b, start+0x3E)), int(u32At(b, start+0x42))
		r.z = int(u32At(b, start+0x46))
		r.layer, r.slot = int(layer), int(slot)
		// Same facing/frame rule as recordAt.
		if r.direction = b[start+4]; r.direction > 7 {
			r.direction = 0
		}
		r.frame = b[start+13]
		// Display animation state: +0x08 group +0xE0, +0x19 +0x1F0, +0x1A
		// playing +0x1F1, +0x1F repeats +0x1F8, +0x4A base +0x84.
		r.anim = Anim{Group: int32(u32At(b, start+0x08)), Base: int32(u32At(b, start+0x4A)),
			Playing: b[start+0x1A] != 0, Repeats: int32(u32At(b, start+0x1F))}
		r.displayActive = b[start+0x24] != 0 // display object +0x1FD
		// +0x3A: display +0x208, the ambience interval in ms.
		r.ambientMS = int32(u32At(b, start+0x3A))
		// +0x2A/+0x2E: display object +0xB8/+0xBC, subtracted with the
		// dv.od hotspot when the original places the sprite.
		r.originX, r.originY = int(int32(u32At(b, start+0x2A))), int(int32(u32At(b, start+0x2E)))
		// vtable+8: 57-byte base, then the kind's tail.
		base := c.off
		if err := c.skip(57); err != nil {
			return nil, err
		}
		if kind != KindDetached {
			r.active = b[base+12] != 0          // first-object +0x34
			r.hp = int32(u32At(b, base+45))     // first-object +0x44
			r.threat = int32(u32At(b, base+53)) // +0x20 threat class
			r.cargo = int32(u32At(b, base+4))   // +0x38 carried resource
			r.load = int32(u32At(b, base+8))    // +0x3C carried amount
		}
		switch kind {
		case KindDetached: // no first object: the 57-byte base is not written
			c.off = base
		case 2: // The original
			t := c.off
			if err := c.skip(15); err != nil {
				return nil, err
			}
			r.res = ResourceState{
				Task:    int32(u32At(b, base+33)),
				Guarded: b[t] != 0, Standing: b[t+1] != 0, Removable: b[t+2] != 0,
				Capacity: int32(u32At(b, t+3)), U58: int32(u32At(b, t+7)),
				Reserved: int32(u32At(b, t+11)),
			}
		case 0, 1:
			// The original(+0x4C) owner player, the original(+0x50) city.
			if r.owner, err = c.i32(); err != nil {
				return nil, err
			}
			if r.city, err = c.skipC190(); err != nil {
				return nil, err
			}
			if kind == 0 { // The original
				tail := c.off
				if err := c.skip(21); err != nil {
					return nil, err
				}
				r.unit = UnitState{
					Active:    r.active,
					Task:      int32(u32At(b, base+33)), // +0x30 (task id)
					Mode:      int32(u32At(b, base+49)), // +0x48
					Job:       int32(u32At(b, tail)),    // +0x78
					Target:    int32(u32At(b, tail+17)), // +0x6C (entity id)
					Workplace: int32(u32At(b, tail+13)), // +0x7C (entity id)
					Level:     int32(b[tail+4]),         // +0x80 (u8)
					Exp:       int32(u32At(b, tail+5)),  // +0x84
					LastShot:  int32(u32At(b, tail+9)),  // +0x70
				}
				break
			}
			// u32 +0xB0, u32 +0xAC, u32 +0xB4, 0x2C bytes from +0x7C,
			// five u32 lists (+0x58, +0x64, +0xBC, +0xC8, +0xD0),
			// u32.
			if r.state, err = c.i32(); err != nil {
				return nil, err
			}
			r.door = int32(u32At(b, c.off))      // +0xAC
			r.workers = int32(u32At(b, c.off+4)) // +0xB4
			for k := range r.stock {             // +0x7C building stock
				r.stock[k] = int32(u32At(b, c.off+8+4*k))
			}
			if err := c.skip(4 + 4 + 0x2C); err != nil {
				return nil, err
			}
			if r.occupants, err = c.u32List(); err != nil { // +0x58 occupant list
				return nil, err
			}
			for k := range r.lists { // +0x64, +0xBC, +0xC8, +0xD0
				if r.lists[k], err = c.u32List(); err != nil {
					return nil, err
				}
			}
			r.resident = int32(u32At(b, c.off)) // +0xA8 resident id
			if err := c.skip(4); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("slot %d: kind %d", i, kind)
		}
		if kind != KindDetached {
			copy(r.raw.FirstBase[:], b[base:base+57])
			r.raw.FirstTail = b[base+57 : c.off]
		}
	}
	// Five global 0x0C-byte lists.
	for i := 0; i < 5; i++ {
		n, err := c.u32()
		if err != nil {
			return nil, err
		}
		list := make([][3]int32, n)
		for j := range list {
			for k := range list[j] {
				v, err := c.u32()
				if err != nil {
					return nil, err
				}
				list[j][k] = int32(v)
			}
		}
		clusters[i] = list
	}
	// the territory regions and map.
	if *terr, err = readTerritory(c); err != nil {
		return nil, err
	}
	// u32 +0, u32 n, n nodes of 12 bytes (faction a, faction b,
	// state); then the trailer.
	head, err := c.u32()
	if err != nil {
		return nil, err
	}
	rc, err := c.u32()
	if err != nil {
		return nil, err
	}
	pairs := make([]Relation, 0, rc)
	for i := uint32(0); i < rc; i++ {
		var v [3]uint32
		for k := range v {
			if v[k], err = c.u32(); err != nil {
				return nil, err
			}
		}
		pairs = append(pairs, Relation{A: int32(v[0]), B: int32(v[1]), State: int32(v[2])})
	}
	trailer, err := c.u32()
	if err != nil {
		return nil, err
	}
	if raw != nil {
		raw.Trailer = trailer
	}
	if rel != nil {
		*rel = Relations{Head: head, Pairs: pairs}
	}
	if c.off != len(b) {
		return nil, fmt.Errorf("body walk ended at 0x%x, EOF 0x%x", c.off, len(b))
	}
	return recs, nil
}

// applyBodies makes the exact walk authoritative for every entity: position,
// object, facing, frame, owner, city and building state. An entity is
// drawable (HasArt) when its record's cell belongs to it on the grid and its
// (layer, slot) names a real object: the same test the position matcher
// applies, but on the record the walk actually read. Units inside or carried
// by another entity store that entity's cell and so are not drawn.
func (s *Savegame) applyBodies(recs []bodyRecord, odb *ODB) error {
	if len(recs) != len(s.Entities) {
		return fmt.Errorf("walk has %d records, table %d", len(recs), len(s.Entities))
	}
	for i := range s.Entities {
		e, r := &s.Entities[i], recs[i]
		e.X, e.Y, e.Z = r.x, r.y, r.z
		e.Layer, e.Slot = r.layer, r.slot
		e.Direction, e.Frame = r.direction, r.frame
		e.Anim = r.anim
		e.DisplayActive, e.Active = r.displayActive, r.active
		e.AmbientMS = r.ambientMS
		e.HP = r.hp
		e.Threat = r.threat
		e.Cargo, e.Load = r.cargo, r.load
		e.OriginX, e.OriginY = r.originX, r.originY
		e.Owner, e.CityID, e.BuildingState = r.owner, r.city, r.state
		e.Occupants = r.occupants
		e.Resident = -1
		if e.Kind == 1 {
			e.Resident = r.resident
		}
		e.Door, e.Workers = r.door, r.workers
		e.Stock = r.stock
		e.EntryQueue, e.WorkerList, e.Wanted, e.Pickup = r.lists[0], r.lists[1], r.lists[2], r.lists[3]
		e.Unit = r.unit
		e.Resource = r.res
		e.Raw = r.raw
		e.HasArt = s.recordDrawable(e, odb)
		e.BodyDecoded = true
	}
	return nil
}

func (s *Savegame) recordDrawable(e *Entity, odb *ODB) bool {
	if e.X < 0 || e.Y < 0 || e.X >= s.N || e.Y >= s.N {
		return false
	}
	if s.Cells[e.Y*s.N+e.X].Entity != e.ID {
		return false
	}
	if !gridSlot(odb, e.Layer, e.Slot) || (e.Layer == 0 && e.Slot == 0) {
		return false
	}
	if odb != nil {
		obj, ok := odb.At(e.Layer, e.Slot)
		if !ok || (e.Kind != KindDetached && obj.Kind != int(e.Kind)) {
			return false
		}
	}
	return true
}
