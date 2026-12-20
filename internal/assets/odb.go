package assets

import "fmt"

// odbRecordSize is the fixed record size in dv.odb.
const odbRecordSize = 0x18C

// ODB is the object placement table (dv.odb): a layer/slot grid describing the
// interactive objects (units and buildings) and the decoration slots. A .dvm
// placement's (subtype, id) and a save entity's record both address this table,
// which then leads to dv.od for the sprite.
type ODB struct {
	objects map[[2]int]ODBObject
	order   []ODBObject
	custom  map[int]ODBObject // content packs' objects by slot (unique across layers)
}

// Custom is the content pack object at a custom slot (custom slots are
// numbered across layers, so a slot names one object).
func (o *ODB) Custom(slot int) (ODBObject, bool) {
	if o == nil || o.custom == nil {
		return ODBObject{}, false
	}
	obj, ok := o.custom[slot]
	return obj, ok
}

// ODBObject is one record of dv.odb.
type ODBObject struct {
	// Layer and Slot address the 8 x 62 object grid; they are authoritative
	// (the record's packed key is stale in four records).
	Layer int
	Slot  int
	// Kind is 0 for units, 1 for buildings, 2 for decorations.
	Kind int
	// Rows and Cols are the footprint in grid cells. The file stores rows
	// first (+0x0C) and columns second (+0x10); a 2x3 Rathaus is Rows=3,
	// Cols=2 in map coordinates.
	Rows, Cols int
	// Variant is the per-object art variant (+0x08, 0 in most records).
	Variant int
	// SoundFrame is +0x04, the trigger frame for a one-shot.
	SoundFrame int
	// SoundSet is +0x134: the display set that triggers the +0x08 sound.
	SoundSet int32
	// ImpactSlot is +0x148 for layer-7 projectiles: the layer-7 effect on
	// arrival, or -1 for none.
	ImpactSlot int32

	// UI/build fields in the same file-backed 396-byte record. Layer also
	// identifies the owning faction for interactive objects: 0 Amazons,
	// 1 Pimons, 2 Sajiki; decoration layers are not local players.
	Flags        uint32    // +0xB8: capability bits used by the original
	Class        int       // +0xC0: object class (for example 5 = training building)
	ResearchID   int32     // +0xE4: .idb research link, -1 = none
	ProducerSlot int       // +0xE8: building slot that produces this object
	Costs        [9]uint32 // +0xF0..+0x110: resource costs
	ProductionID int32     // +0x11C: produced resource/info icon, -1 = none
	Production   int32     // +0x120: nonzero enables the info production/status row
	Group        int       // +0x124: build/info list grouping key
	// MinResidents is +0x12C: the city residents a wished building needs
	// before the original counts the wish as fulfillable.
	MinResidents int32
	// Message is +0x130: the Mentor.tdb id posted when the city wishes for
	// the object or a delivery finds none of the resource (dispatcher).
	Message int32
	// StepCost is +0xC4..+0xD0: ticks per step by height band.
	StepCost [4]int
	// Upkeep is +0xD4, the building's standing charge: the original adds it
	// to city +0x4A0 when the building finishes, the original removes it.
	Upkeep int32
	// WishResidents is +0x128: the residents a city needs before it wishes
	// for the object. Buildings: the original files it in the city's
	// requirement list +0x4BC (x2.2 per finished one) and the original adds
	// the wish. Layer-6 luxury goods (slots 6..8): the food task consumes
	// that good and the original wishes for it (x1.5, x2.5 for other
	// factions' goods).
	WishResidents int32
	// DoorDX and DoorDY are +0x94/+0x98: the building's exit cell is its
	// cell plus this offset (building +0x70).
	DoorDX, DoorDY int32
	// MaxWorkers is +0xB4: the workers a building holds; the original fills
	// building +0xB4 up to it.
	MaxWorkers int32
	// MaxHP is +0xAC: the full condition of a building; the original caps
	// first-object +0x44 to it and averages +0x44*100/MaxHP.
	MaxHP int32
	// Radius is +0xB0, the cell radius the object's area scans use: the
	// Priest's patient search the original, the attack reset the
	// original, tasks 0x1C/0x26, placement the original.
	Radius int32
	// ResidentSlot is +0xD8: for kind-1 buildings, the worker unit slot (-1
	// when none); the original copies it into event 0x23 so panel 9
	// switches to the "In the building" view.
	ResidentSlot int32
	// MaxOccupants is +0xDC: the original admits a class-2 unit into a
	// class-6 building while its occupants +0x5C are below it; the original
	// posts that many slot-0x1D requests for an AI slot 0x34/0x35 building.
	MaxOccupants int32
	// Weapon is +0x144, the dv.wdb weapon id (-1 = unarmed): the original
	// builds the unit's weapon object from it.
	Weapon int32
	Name   string // +0x14C: NUL-terminated char[64]

	// Custom marks a content pack's new object (slot >= 256) and Role the
	// original slot it behaves as (the root of its extends chain).
	// Original records have neither.
	Custom  bool
	Role    int
	Extends int // the slot it extends (same layer), for a pack object
	// Standalone (a pack's counts_as_base: false) keeps the role for the
	// object's own behaviour but leaves it out of its ancestors' role
	// unions: it is not "the city's <base>".
	Standalone bool
}

// BehavesAs is the original slot the object behaves as: its own, or a
// pack object's role.
func (o ODBObject) BehavesAs() int {
	if o.Custom {
		return o.Role
	}
	return o.Slot
}

// LoadODB parses dv.odb. The file has no header: 215 fixed 396-byte
// records. Layer, kind and slot live at +0xA0, +0xA4 and +0xA8.
func LoadODB(path string) (*ODB, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if len(b)%odbRecordSize != 0 {
		return nil, fmt.Errorf("%s: size %d is not a multiple of %d", path, len(b), odbRecordSize)
	}
	o := &ODB{objects: make(map[[2]int]ODBObject, len(b)/odbRecordSize)}
	for i := 0; i < len(b)/odbRecordSize; i++ {
		off := i * odbRecordSize
		variant, _ := u32(b, off+0x08)
		rows, _ := u32(b, off+0x0C)
		cols, _ := u32(b, off+0x10)
		layer, _ := u32(b, off+0xA0)
		kind, _ := u32(b, off+0xA4)
		slot, _ := u32(b, off+0xA8)
		flags, _ := u32(b, off+0xB8)
		class, _ := u32(b, off+0xC0)
		research, _ := u32(b, off+0xE4)
		producer, _ := u32(b, off+0xE8)
		productionID, _ := u32(b, off+0x11C)
		production, _ := u32(b, off+0x120)
		group, _ := u32(b, off+0x124)
		if layer > 7 || slot > 61 {
			return nil, fmt.Errorf("%s: record %d has layer %d slot %d", path, i, layer, slot)
		}
		obj := ODBObject{
			Layer:         int(layer),
			Slot:          int(slot),
			Kind:          int(kind),
			Rows:          int(rows),
			Cols:          int(cols),
			Variant:       int(variant),
			SoundFrame:    int(int32(u32At(b, off+0x04))),
			SoundSet:      int32(u32At(b, off+0x134)),
			ImpactSlot:    int32(u32At(b, off+0x148)),
			Flags:         flags,
			Class:         int(int32(class)),
			ResearchID:    int32(research),
			ProducerSlot:  int(int32(producer)),
			ProductionID:  int32(productionID),
			Production:    int32(production),
			MaxHP:         int32(u32At(b, off+0xAC)),
			Radius:        int32(u32At(b, off+0xB0)),
			MaxWorkers:    int32(u32At(b, off+0xB4)),
			DoorDX:        int32(u32At(b, off+0x94)),
			DoorDY:        int32(u32At(b, off+0x98)),
			WishResidents: int32(u32At(b, off+0x128)),
			Group:         int(group),
			Upkeep:        int32(u32At(b, off+0xD4)),
			ResidentSlot:  int32(u32At(b, off+0xD8)),
			MaxOccupants:  int32(u32At(b, off+0xDC)),
			MinResidents:  int32(u32At(b, off+0x12C)),
			Message:       int32(u32At(b, off+0x130)),
			Weapon:        int32(u32At(b, off+0x144)),
			Name:          fixedString(b[off+0x14C : off+0x18C]),
		}
		for i := range obj.StepCost {
			obj.StepCost[i] = int(int32(u32At(b, off+0xC4+i*4)))
		}
		for i := range obj.Costs {
			obj.Costs[i] = u32At(b, off+0xF0+i*4)
		}
		o.objects[[2]int{obj.Layer, obj.Slot}] = obj
		o.order = append(o.order, obj)
	}
	return o, nil
}

// At returns the object filed at (layer, slot).
func (o *ODB) At(layer, slot int) (ODBObject, bool) {
	if o == nil {
		return ODBObject{}, false
	}
	obj, ok := o.objects[[2]int{layer, slot}]
	return obj, ok
}

// Len is the number of records.
func (o *ODB) Len() int { return len(o.order) }

// Objects returns the records in file order. The slice is a copy; the records
// themselves are values, so callers cannot mutate the loader's object grid.
func (o *ODB) Objects() []ODBObject {
	if o == nil {
		return nil
	}
	out := make([]ODBObject, len(o.order))
	copy(out, o.order)
	return out
}

// NewODB builds an object table from records, as LoadODB would from a file
// holding them in this order. A later record at the same (layer, slot)
// replaces the earlier one.
func NewODB(records []ODBObject) *ODB {
	o := &ODB{objects: make(map[[2]int]ODBObject, len(records))}
	for _, obj := range records {
		key := [2]int{obj.Layer, obj.Slot}
		if _, ok := o.objects[key]; ok {
			for i := range o.order {
				if o.order[i].Layer == obj.Layer && o.order[i].Slot == obj.Slot {
					o.order[i] = obj
				}
			}
		} else {
			o.order = append(o.order, obj)
		}
		o.objects[key] = obj
		if obj.Custom {
			if o.custom == nil {
				o.custom = map[int]ODBObject{}
			}
			o.custom[obj.Slot] = obj
		}
	}
	return o
}
