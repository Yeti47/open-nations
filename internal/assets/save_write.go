package assets

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

// MinimapState holds the minimap block written by the original.
type MinimapState struct {
	MapN  uint32
	Side  uint32
	Cells []byte // 2*Side*Side bytes
	State uint32 // +0x70
}

// SelectionLists holds the 16 entity-id lists and the active index of the
// savegame body.
type SelectionLists struct {
	Lists  [16][]uint32
	Active uint32
}

// SaveRaw holds the unmodeled or stack-padded raw bytes from a loaded savegame
// so that an unchanged Savegame.Marshal() round-trips byte-for-byte identically.
type SaveRaw struct {
	BodyWord      uint32         // body[1]
	PlayerSlotCnt uint32         // The original slot count (3)
	Minimap       MinimapState   // The original
	Selection     SelectionLists // The original
	Trailer       uint32
	TaskRaw       map[int32][]byte // top-level task id -> raw serialized bytes
}

// PlayerRaw holds the unmodeled fields of the original for byte-identical
// round-tripping.
type PlayerRaw struct {
	Field18 uint32 // +0x18
	Field20 uint32 // +0x20
	Field24 uint32 // +0x24
	Tail16  [16]byte
}

// EntityRaw holds an entity's raw display record and first-object bytes as
// the original wrote them, so unchanged entities round-trip byte-for-byte.
type EntityRaw struct {
	DisplayPrefix [108]byte // The original fixed 108 bytes (includes 8-byte)
	DisplayList   []uint32  // The original +0xB4 list
	FirstBase     [57]byte  // The original (empty when KindDetached)
	FirstTail     []byte    // kind-specific tail after FirstBase (empty when KindDetached)
}

// Write serializes s to path in the original's SAVEGAME.xxx format.
func (s *Savegame) Write(path string) error {
	b, err := s.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0644)
}

// Marshal serializes s in the original's SAVEGAME.xxx
// format.
func (s *Savegame) Marshal() ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("nil savegame")
	}
	if s.N != 128 && s.N != 256 && s.N != 512 {
		return nil, fmt.Errorf("unsupported map dimension %d", s.N)
	}
	if len(s.Cells) != s.N*s.N {
		return nil, fmt.Errorf("cell count %d != %d", len(s.Cells), s.N*s.N)
	}

	w := &byteWriter{b: make([]byte, 0, 1024*1024)}

	// 1. Header: "GSVD", version, slot count.
	ver := s.Version
	if ver == 0 {
		ver = 0x6A
	}
	w.u32(0x44565347)
	w.u32(ver)
	w.u32(uint32(len(s.Entities)))

	// 2. Save name: u16 length including NUL, followed by NUL-terminated bytes.
	nameBytes := append([]byte(s.Name), 0)
	w.u16(uint16(len(nameBytes)))
	w.bytes(nameBytes)

	// 3. Session globals (24 bytes).
	w.i32(s.LocalFaction)
	w.i32(s.LocalFaction + 3)
	w.u32(s.Campaign)
	w.u32(s.Mission)
	w.i32(int32(s.CameraX))
	w.i32(int32(s.CameraY))

	// 4. Map: shift, N, mask, N*N cells.
	var shift uint32
	switch s.N {
	case 128:
		shift = 7
	case 256:
		shift = 8
	case 512:
		shift = 9
	}
	w.u32(shift)
	w.u32(uint32(s.N))
	w.u32(uint32(s.N - 1))
	for _, c := range s.Cells {
		w.u16(c.Entity)
		w.u16(c.Fog)
		w.u16(c.Height)
		w.u16(c.Packed)
	}

	// 5. Body head: Ticks, body[1].
	w.u32(s.Ticks)
	w.u32(s.Raw.BodyWord)

	// 6. Slot table.
	for _, e := range s.Entities {
		if e.Kind == KindDetached {
			w.i32(-1)
		} else {
			w.u32(uint32(e.ID))
			w.u32(uint32(e.Kind))
		}
		w.u32(uint32(e.ID))
		w.u32(uint32(e.Sub))
	}

	// 7. Player slots.
	slotCnt := s.Raw.PlayerSlotCnt
	if slotCnt == 0 {
		slotCnt = 3
	}
	byPlayerID := make(map[int32]*PlayerState, len(s.Players))
	for i := range s.Players {
		byPlayerID[s.Players[i].ID] = &s.Players[i]
	}
	w.u32(slotCnt)
	for i := uint32(0); i < slotCnt; i++ {
		p, ok := byPlayerID[int32(i)]
		if !ok {
			w.i32(-1)
			continue
		}
		w.i32(p.ID)
		w.u32(uint32(len(p.Cities)))
		for _, c := range p.Cities {
			w.i32(c.ID)
		}
	}

	// 8. Scheduler.
	if err := w.writeScheduler(&s.Scheduler, s.Raw.TaskRaw); err != nil {
		return nil, err
	}

	// 9. NextCityID.
	w.u32(s.NextCityID)

	// 10. Live players & cities.
	for i := range s.Players {
		w.writePlayer(&s.Players[i])
	}

	// 11. Minimap.
	mm := s.Raw.Minimap
	if mm.MapN != 0 || mm.Side != 0 || len(mm.Cells) > 0 {
		w.u32(mm.MapN)
		w.u32(mm.Side)
		w.bytes(mm.Cells)
		w.u32(mm.State)
	} else {
		w.u32(uint32(s.N))
		w.u32(0)
		w.u32(0)
	}

	// 12. Selection lists.
	for i := 0; i < 16; i++ {
		w.u32List(s.Raw.Selection.Lists[i])
	}
	w.u32(s.Raw.Selection.Active)

	// 13. Entity bodies.
	for i := range s.Entities {
		w.writeEntityBody(&s.Entities[i])
	}

	// 14. Five global cluster lists.
	for i := 0; i < 5; i++ {
		list := s.Clusters[i]
		w.u32(uint32(len(list)))
		for _, item := range list {
			w.i32(item[0])
			w.i32(item[1])
			w.i32(item[2])
		}
	}

	// 15. Territory.
	w.writeTerritory(&s.Territory)

	// 16. Relations.
	w.u32(s.Relations.Head)
	w.u32(uint32(len(s.Relations.Pairs)))
	for _, p := range s.Relations.Pairs {
		w.i32(p.A)
		w.i32(p.B)
		w.i32(p.State)
	}

	// 17. Trailer.
	w.u32(s.Raw.Trailer)

	return w.b, nil
}

type byteWriter struct {
	b []byte
}

func (w *byteWriter) u8(v uint8) {
	w.b = append(w.b, v)
}

func (w *byteWriter) u16(v uint16) {
	var buf [2]byte
	binary.LittleEndian.PutUint16(buf[:], v)
	w.b = append(w.b, buf[:]...)
}

func (w *byteWriter) u32(v uint32) {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], v)
	w.b = append(w.b, buf[:]...)
}

func (w *byteWriter) i32(v int32) {
	w.u32(uint32(v))
}

func (w *byteWriter) f32(v float32) {
	w.u32(math.Float32bits(v))
}

func (w *byteWriter) bytes(p []byte) {
	w.b = append(w.b, p...)
}

func (w *byteWriter) lenString(s string) {
	raw := append([]byte(s), 0)
	w.u16(uint16(len(raw)))
	w.bytes(raw)
}

func (w *byteWriter) u32List(vs []uint32) {
	w.u32(uint32(len(vs)))
	for _, v := range vs {
		w.u32(v)
	}
}

func (w *byteWriter) cityRef(cityID, ownerID int32) {
	if cityID == -1 {
		w.i32(-1)
		return
	}
	w.i32(cityID)
	w.i32(ownerID)
}

func (w *byteWriter) writeScheduler(s *SchedulerState, rawTasks map[int32][]byte) error {
	w.i32(s.Slot)
	w.u32(s.NextTaskID)
	w.u32(SchedulerSlots)
	var buckets [SchedulerSlots][]SchedTask
	for _, t := range s.Tasks {
		if t.Bucket < 0 || t.Bucket >= SchedulerSlots {
			return fmt.Errorf("task %d bucket %d out of range", t.ID, t.Bucket)
		}
		buckets[t.Bucket] = append(buckets[t.Bucket], t)
	}
	for i := 0; i < SchedulerSlots; i++ {
		w.u32(uint32(len(buckets[i])))
		for _, t := range buckets[i] {
			w.i32(t.ID)
			w.i32(t.Type)
		}
	}
	for i := 0; i < SchedulerSlots; i++ {
		for _, t := range buckets[i] {
			if raw, ok := rawTasks[t.ID]; ok {
				w.bytes(raw)
				continue
			}
			if t.Record != nil {
				w.writeTaskRecord(t.Record)
				continue
			}
			return fmt.Errorf("task %d (type %d) has no record or raw bytes", t.ID, t.Type)
		}
	}
	return nil
}

func (w *byteWriter) writeTaskRecord(r *TaskRecord) {
	w.i32(r.Override)
	if r.Dead {
		w.u8(1)
	} else {
		w.u8(0)
	}
	if r.Success {
		w.u8(1)
	} else {
		w.u8(0)
	}
	if r.Order {
		w.u8(1)
	} else {
		w.u8(0)
	}
	if r.Child == nil {
		w.i32(-1)
	} else {
		w.i32(r.Child.ID)
		w.i32(r.Child.Type)
		w.writeTaskRecord(r.Child)
	}
	w.bytes(r.Payload)
}

func (w *byteWriter) writePlayer(p *PlayerState) {
	w.u32(p.Raw.Field18)
	w.i32(p.ID)
	w.i32(p.Gold)
	w.u32(p.Raw.Field20)
	w.u32(p.Raw.Field24)
	for _, v := range p.SlotArrayA {
		w.u32(v)
	}
	w.i32(p.Field14)
	w.lenString(p.Name)
	w.bytes(p.Raw.Tail16[:])
	if p.AI {
		w.u8(1)
	} else {
		w.u8(0)
	}
	if p.Out {
		w.u8(0)
	} else {
		w.u8(1)
	}
	for _, c := range p.Cities {
		w.writeCity(c)
	}
	w.u32List(p.EntityIDs)
	w.cityRef(p.ActiveCityID, p.ID)
	for _, v := range p.SlotArrayB {
		w.u32(v)
	}
	for _, r := range p.Research {
		w.f32(r.Progress)
		w.u8(r.Flag)
	}
	for _, d := range p.Diplomacy {
		w.u8(d[0])
		w.u8(d[1])
	}
	w.u32List(p.UsedNames)
}

func (w *byteWriter) writeCity(c *CityState) {
	w.i32(c.X)
	w.i32(c.Y)
	w.i32(c.Z)
	w.i32(c.OwnerPlayerID)
	w.lenString(c.Name)
	w.i32(c.CityFlag)
	w.i32(c.MotivationRate)
	w.i32(c.ResearchRate)
	w.i32(c.Residents)
	w.i32(c.StorageCap)
	for _, v := range c.Resources {
		w.i32(v)
	}
	for _, list := range c.BuildingSlots {
		w.u32List(list)
	}
	w.i32(c.Income)
	w.i32(c.MotivationMoney)
	w.i32(c.ResearchMoney)
	w.i32(c.StandingCharges)
	w.u32(uint32(len(c.Requirements)))
	for _, req := range c.Requirements {
		w.i32(req.Slot)
		w.i32(req.Residents)
		w.i32(req.MinResidents)
	}
	for _, id := range c.TaskRefs {
		w.i32(id)
	}
	for _, v := range c.Training {
		w.i32(v)
	}
	if c.Founded {
		w.u8(1)
	} else {
		w.u8(0)
	}
	for _, row := range c.TradeSettings {
		for _, v := range row {
			w.i32(v)
		}
	}
	w.i32(c.Population)
	w.i32(c.Finished)
	w.i32(c.Constructing)
	w.i32(c.ResearchTaskID)
	w.i32(c.ActiveResearch)
	w.u32List(c.Wishes)
	for _, v := range c.Motivation {
		w.i32(v)
	}
	w.i32(c.TransformRate)
	w.i32(c.FoodProduced)
	w.i32(c.FoodProducedPrev)
	w.f32(c.TransformAcc)
	w.f32(c.TransformPer)
	w.f32(c.FoodProduction)
	w.i32(c.NameIndex)
	w.u32List(c.ResidentList)
	w.f32(c.ResearchAccrued)
	w.i32(c.MotivationSpent)
	for _, v := range c.JobRotation {
		w.i32(v)
	}
}

func (w *byteWriter) writeEntityBody(e *Entity) {
	prefix := e.Raw.DisplayPrefix
	// Patch modeled display fields onto prefix while preserving unmodeled/stack bytes.
	// Note: DisplayPrefix[0x04:0x08] (direction) is only clamped to 0..7 in
	// memory when > 7; keep the raw byte if it was > 7 unless modified.
	if prefix[0x04] <= 7 || e.Direction != 0 {
		prefix[0x04] = e.Direction
	}
	binary.LittleEndian.PutUint32(prefix[0x08:0x0C], uint32(e.Anim.Group))
	prefix[0x0D] = e.Frame
	prefix[0x1A] = boolByte(e.Anim.Playing, prefix[0x1A])
	binary.LittleEndian.PutUint32(prefix[0x1F:0x23], uint32(e.Anim.Repeats))
	prefix[0x24] = boolByte(e.DisplayActive, prefix[0x24])
	binary.LittleEndian.PutUint32(prefix[0x2A:0x2E], uint32(int32(e.OriginX)))
	binary.LittleEndian.PutUint32(prefix[0x2E:0x32], uint32(int32(e.OriginY)))
	binary.LittleEndian.PutUint32(prefix[0x3A:0x3E], uint32(e.AmbientMS))
	binary.LittleEndian.PutUint32(prefix[0x3E:0x42], uint32(int32(e.X)))
	binary.LittleEndian.PutUint32(prefix[0x42:0x46], uint32(int32(e.Y)))
	binary.LittleEndian.PutUint32(prefix[0x46:0x4A], uint32(int32(e.Z)))
	binary.LittleEndian.PutUint32(prefix[0x4A:0x4E], uint32(e.Anim.Base))

	w.bytes(prefix[:])
	w.u32List(e.Raw.DisplayList)
	w.u32(uint32(e.Layer))
	w.u32(uint32(e.Slot))
	if e.Kind == KindDetached {
		return
	}

	base := e.Raw.FirstBase
	binary.LittleEndian.PutUint32(base[0x04:0x08], uint32(e.Cargo))
	binary.LittleEndian.PutUint32(base[0x08:0x0C], uint32(e.Load))
	base[0x0C] = boolByte(e.Active, base[0x0C])
	taskID := int32(-1)
	switch e.Kind {
	case 0:
		taskID = e.Unit.Task
	case 2:
		taskID = e.Resource.Task
	default:
		taskID = int32(binary.LittleEndian.Uint32(base[0x21:0x25]))
	}
	binary.LittleEndian.PutUint32(base[0x21:0x25], uint32(taskID))
	if binary.LittleEndian.Uint32(base[0x25:0x29]) == 0 && binary.LittleEndian.Uint32(base[0x29:0x2D]) == 0 {
		binary.LittleEndian.PutUint32(base[0x25:0x29], uint32(e.Layer))
		binary.LittleEndian.PutUint32(base[0x29:0x2D], uint32(e.Slot))
	}
	binary.LittleEndian.PutUint32(base[0x2D:0x31], uint32(e.HP))
	if e.Kind == 0 {
		binary.LittleEndian.PutUint32(base[0x31:0x35], uint32(e.Unit.Mode))
	}
	binary.LittleEndian.PutUint32(base[0x35:0x39], uint32(e.Threat))
	w.bytes(base[:])

	switch e.Kind {
	case 0:
		w.i32(e.Owner)
		w.cityRef(e.CityID, e.Owner)
		w.i32(e.Unit.Job)
		w.u8(uint8(e.Unit.Level))
		w.i32(e.Unit.Exp)
		w.i32(e.Unit.LastShot)
		w.i32(e.Unit.Workplace)
		w.i32(e.Unit.Target)
	case 1:
		w.i32(e.Owner)
		w.cityRef(e.CityID, e.Owner)
		w.i32(e.BuildingState)
		w.i32(e.Door)
		w.i32(e.Workers)
		for _, v := range e.Stock {
			w.i32(v)
		}
		w.u32List(e.Occupants)
		w.u32List(e.EntryQueue)
		w.u32List(e.WorkerList)
		w.u32List(e.Wanted)
		w.u32List(e.Pickup)
		w.i32(e.Resident)
	case 2:
		rawGuarded := uint8(0)
		rawStanding := uint8(0)
		rawRemovable := uint8(0)
		if len(e.Raw.FirstTail) >= 3 {
			rawGuarded = e.Raw.FirstTail[0]
			rawStanding = e.Raw.FirstTail[1]
			rawRemovable = e.Raw.FirstTail[2]
		}
		w.u8(boolByte(e.Resource.Guarded, rawGuarded))
		w.u8(boolByte(e.Resource.Standing, rawStanding))
		w.u8(boolByte(e.Resource.Removable, rawRemovable))
		w.i32(e.Resource.Capacity)
		w.i32(e.Resource.U58)
		w.i32(e.Resource.Reserved)
	default:
		w.bytes(e.Raw.FirstTail)
	}
}

func boolByte(v bool, orig uint8) uint8 {
	if v {
		if orig != 0 {
			return orig
		}
		return 1
	}
	return 0
}

func (w *byteWriter) writeTerritory(t *Territory) {
	w.u32(uint32(len(t.Regions)))
	for _, r := range t.Regions {
		w.u32(r.ID)
		w.u32(r.Faction)
		if r.Drawn {
			w.u8(1)
		} else {
			w.u8(0)
		}
		w.u32(r.Width)
		w.u32(uint32(len(r.Border)))
		for _, pt := range r.Border {
			w.i32(pt[0])
			w.i32(pt[1])
		}
		w.u32(uint32(len(r.Discs)))
		for _, d := range r.Discs {
			w.i32(d[0])
			w.i32(d[1])
			w.i32(d[2])
		}
	}
	w.u32(uint32(len(t.Map)))
	w.bytes(t.Map)
}

// Marshal serializes one task record as the scheduler writer does: the
// generic header, the child reference and record, then the payload.
func (r *TaskRecord) Marshal() []byte {
	w := &byteWriter{}
	w.writeTaskRecord(r)
	return w.b
}
