package assets

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

// PlayerState is one live player block.
type PlayerState struct {
	ID      int32
	Field14 int32 // +0x14
	Gold    int32 // +0x1C
	Name    string
	AI      bool
	// Out is the inverse of the live flag +0x0C (saved as one byte after
	// +0x260): set when the player loses its last city; the original
	// then returns at once for it.
	Out bool
	// ActiveCityID is the id (+0x24) of the city at player +0x258, written
	// by the original; -1 if none. Resolve it with ActiveCity.
	ActiveCityID int32
	Cities       []*CityState
	EntityIDs    []uint32
	Research     [30]ResearchEntry
	Diplomacy    [3][2]uint8
	// UsedNames is the set +0x248 (count +0x254): the city name indices
	// the original has handed out, ascending.
	UsedNames  []uint32
	SlotArrayA [62]uint32
	SlotArrayB [62]uint32
	Raw        PlayerRaw
	// CustomResearch extends Research to the content packs' research ids (>=
	// CustomResearchBase). Not in the save (the pack sidecar holds it); nil
	// without packs. Use ResearchOf/ResearchRef.
	CustomResearch map[int32]*ResearchEntry
}

// CustomResearchBase and CustomSlotBase are the first content-pack research
// id and object slot.
const (
	CustomResearchBase = 256
	CustomSlotBase     = 256
)

// ResearchOf is research entry id: the saved entry for an original id, the
// extension's for a pack id (zero until started); false for any other id.
func (p *PlayerState) ResearchOf(id int32) (ResearchEntry, bool) {
	switch {
	case id >= 0 && int(id) < len(p.Research):
		return p.Research[id], true
	case id >= CustomResearchBase:
		if e := p.CustomResearch[id]; e != nil {
			return *e, true
		}
		return ResearchEntry{}, true
	}
	return ResearchEntry{}, false
}

// ResearchRef is the writable entry id (created for a pack id); nil for an
// id without one.
func (p *PlayerState) ResearchRef(id int32) *ResearchEntry {
	switch {
	case id >= 0 && int(id) < len(p.Research):
		return &p.Research[id]
	case id >= CustomResearchBase:
		e := p.CustomResearch[id]
		if e == nil {
			if p.CustomResearch == nil {
				p.CustomResearch = map[int32]*ResearchEntry{}
			}
			e = &ResearchEntry{}
			p.CustomResearch[id] = e
		}
		return e
	}
	return nil
}

// Earning is the gold scripts paid through a city in one scheduler tick.
type Earning struct {
	Tick uint32
	Gold int32
}

// ResearchEntry is one 5-byte entry (+0x34 f32 progress, +0x3C u8 flag).
type ResearchEntry struct {
	Progress float32
	Flag     uint8
}

// CityState is one 0x5D4-byte city block.
type CityState struct {
	// ID is city +0x24, from the original's id table. It is the key the
	// original use for city references.
	ID            int32
	X, Y, Z       int32
	OwnerPlayerID int32
	Name          string
	// Founded is the u8 at +0x34 (set at founding). The original only shows the
	// active city's panels while it is set.
	Founded        bool
	CityFlag       int32 // +0x38: the reference count (units, buildings, tasks)
	MotivationRate int32 // +0x3C: "Motivation" slider, % of income (0..100)
	ResearchRate   int32 // +0x40: "Research" slider, % of income (0..100)
	Residents      int32 // +0x44
	// Population is +0x48: changed together with the residents +0x44 (+1,
	// the training conversion -1/+1); equal to it in every saved city.
	Population int32
	// Finished is +0x4C: buildings finished (adds 1) and Constructing
	// +0x50 the sites under construction (adds 1 subtracts 1).
	Finished, Constructing int32
	// Requirements is +0x4BC (count +0x4C0): the wish thresholds,
	// sorted ascending by Residents. The original wishes for a slot
	// once the residents reach its threshold.
	Requirements   []WishRequirement
	StorageCap     int32 // +0x54
	ActiveResearch int32 // +0x58 (-1 if none)
	// ResearchTaskID is +0x14: the scheduler id of the running
	// TaskResearch, -1 when none. The original creates it and the
	// original clear it.
	ResearchTaskID int32
	// TaskRefs are the task ids the original saves for city +0x04 (job
	// dispatcher), +0x0C (motivation), +0x08 (job dispatch, type 3), +0x10
	// (food), +0x18, +0x1C and +0x20, -1 for none.
	TaskRefs [7]int32
	// ResearchAccrued is the f32 at +0x74: research amounts added by the
	// original since the last income tick, which charges 4.0x it and
	// resets it to 0.
	ResearchAccrued float32
	// MotivationSpent is +0x78: the original sets it when motivation < 100
	// and income != 0, i.e. when the motivation money is actually spent.
	MotivationSpent int32
	// JobRotation is +0x5C4..+0x5D0: how often the job dispatcher started
	// with list 0..3. The first three choose the starting list and are
	// reset together; list 3's count is never read.
	JobRotation [4]int32
	NameIndex   int32     // +0x7C
	Resources   [11]int32 // +0x88..+0xB0
	// Training is +0x39C: the queued training orders per unit slot
	// (+1, the 0x12 completion and destructor -1).
	Training      [62]int32
	BuildingSlots [62][]uint32
	// CustomSlots and CustomTraining extend BuildingSlots and Training to
	// the content packs' custom slots (>= 62). They are not in the save
	// (the pack sidecar holds them) and are nil without packs. Use
	// Slot/SetSlot/AddToSlot and TrainingAt/AddTraining.
	CustomSlots    map[int][]uint32
	CustomTraining map[int]int32
	// Earnings is the gold sim scripts paid through the city (earn), one
	// entry per scheduler tick (Savegame.Ticks), oldest first. Like the
	// custom slots it is not in the save (the sidecar holds it) and nil
	// until a script earns here; the finances panel shows the last income
	// period's sum while it is not empty.
	Earnings []Earning
	// +0x494..+0x4A0 are the original's cached results. Only the city
	// statistics panel recomputes them, so saved values may be stale; use
	// sim.CityFinance for current figures.
	Income          int32 // +0x494 ("Income")
	MotivationMoney int32 // +0x498 ("- Motivation money")
	ResearchMoney   int32 // +0x49C ("- Research money")
	StandingCharges int32 // +0x4A0 ("- Standing charges" adds .odb +0xD4)
	// Motivation is +0x4A4..+0x4B4: criminal %, food supply %, crowding %, an
	// initial-100 field, and overall motivation.
	Motivation    [5]int32
	TradeSettings [9][6]int32 // +0x4EC..+0x5C0
	ResidentList  []uint32    // +0x4E8
	// Wishes is the +0x4C4 slot set (count +0x4D0): the residents'
	// unfulfilled wishes, building slots or dv.odb layer-6 resource slots,
	// shown by the motivation panel and feeding the crowding metric.
	Wishes []uint32
	// TransformRate is +0x5C, the depot panel's "transform into food"
	// slider in percent (case 5 copies it into the panel event).
	TransformRate int32
	// FoodProduction is the f32 at +0x70 (the needs panel's "Food
	// production:" prints it with %5.1f).
	FoodProduction float32
	// FoodProduced is +0x60, the food delivered since the last food tick,
	// and FoodProducedPrev +0x64 the previous period's; the type-1 task
	// shifts them and sets +0x70 = (sum) * 0.5.
	FoodProduced     int32
	FoodProducedPrev int32
	// TransformAcc (+0x68) accumulates raw material (resource 0) delivered
	// to the city; the original turns each full TransformPer (+0x6C, 0 =
	// off) into two food.
	TransformAcc, TransformPer float32
}

// WishRequirement is one 12-byte +0x4BC entry: building slot (.odb
// +0xA8), residents threshold (.odb +0x128, x2.2 each time one of the
// slot finishes) and .odb +0x12C (x2.2 with it).
type WishRequirement struct {
	Slot, Residents, MinResidents int32
}

// HasBuildingSlot reports whether any building is listed in the given .odb slot.
func (c *CityState) HasBuildingSlot(slot int) bool { return len(c.Slot(slot)) > 0 }

// Slot is the city's list of objects stored under slot (+0xB8 + slot*0x0C,
// or the custom-slot extension), nil for a slot it has none of.
func (c *CityState) Slot(slot int) []uint32 {
	switch {
	case slot >= 0 && slot < len(c.BuildingSlots):
		return c.BuildingSlots[slot]
	case slot >= len(c.BuildingSlots):
		return c.CustomSlots[slot]
	}
	return nil
}

// SetSlot replaces the list stored under slot. A negative slot is ignored.
func (c *CityState) SetSlot(slot int, list []uint32) {
	switch {
	case slot >= 0 && slot < len(c.BuildingSlots):
		c.BuildingSlots[slot] = list
	case slot >= len(c.BuildingSlots):
		if len(list) == 0 {
			delete(c.CustomSlots, slot)
			return
		}
		if c.CustomSlots == nil {
			c.CustomSlots = map[int][]uint32{}
		}
		c.CustomSlots[slot] = list
	}
}

// AddToSlot appends id to the list stored under slot.
func (c *CityState) AddToSlot(slot int, id uint32) { c.SetSlot(slot, append(c.Slot(slot), id)) }

// CustomSlotIDs are the custom slots the city stores objects under, in
// ascending order.
func (c *CityState) CustomSlotIDs() []int {
	out := make([]int, 0, len(c.CustomSlots))
	for s := range c.CustomSlots {
		out = append(out, s)
	}
	sort.Ints(out)
	return out
}

// TrainingAt is the queued training orders of slot (+0x39C or the
// extension).
func (c *CityState) TrainingAt(slot int) int32 {
	switch {
	case slot >= 0 && slot < len(c.Training):
		return c.Training[slot]
	case slot >= len(c.Training):
		return c.CustomTraining[slot]
	}
	return 0
}

// AddTraining adds d to slot's queued training orders.
func (c *CityState) AddTraining(slot int, d int32) {
	switch {
	case slot >= 0 && slot < len(c.Training):
		c.Training[slot] += d
	case slot >= len(c.Training):
		if c.CustomTraining == nil {
			c.CustomTraining = map[int]int32{}
		}
		if c.CustomTraining[slot] += d; c.CustomTraining[slot] == 0 {
			delete(c.CustomTraining, slot)
		}
	}
}

// BuildingStock5 returns the first 5 resource stocks checked by the original.
func (c *CityState) BuildingStock5() [5]uint32 {
	var out [5]uint32
	for i := 0; i < 5; i++ {
		if c.Resources[i] > 0 {
			out[i] = uint32(c.Resources[i])
		}
	}
	return out
}

// CityByID returns the player's city with the given +0x24 id (lookup through
// the owner's +0x234 list).
func (p *PlayerState) CityByID(id int32) (*CityState, bool) {
	if p == nil || id == -1 {
		return nil, false
	}
	for i := range p.Cities {
		if p.Cities[i].ID == id {
			return p.Cities[i], true
		}
	}
	return nil, false
}

// ActiveCity resolves player +0x258, the city the right-hand panels show.
func (p *PlayerState) ActiveCity() (*CityState, bool) {
	if p == nil {
		return nil, false
	}
	return p.CityByID(p.ActiveCityID)
}

// ResearchDone reports whether research entry id is unlocked against infoTable.
// Matches the original: unlocked when id < 0 or progress >= info.Cost.
func (p *PlayerState) ResearchDone(id int32, info *InfoTable) bool {
	if id < 0 {
		return true
	}
	e, has := p.ResearchOf(id)
	if !has || info == nil {
		return false
	}
	rec, ok := info.At(uint32(id))
	if !ok {
		return false
	}
	return e.Progress >= float32(rec.Cost)
}

type byteCursor struct {
	b   []byte
	off int
	// overrides, when set, collects task +0x04 by task id for every task
	// record the scheduler walk passes, nested child tasks included.
	overrides map[int32]int32
	// dispatch receives the payload of the last type-0 task record walked;
	// a nested record's payload precedes its parent's, so after a top-level
	// record it holds that record's own payload.
	dispatch DispatcherState
	// cur is the task record being walked; nested child records attach to
	// it (TaskRecord.Child).
	cur  *TaskRecord
	last *TaskRecord
	// ai receives the payload of the last 0x33 record walked.
	ai AIEconomyState
	// aiCtl, aiPlan, aiMil and aiWave receive the last 0x30, 0x32, 0x34
	// and 0x35 payloads (save_ai.go).
	aiCtl  AIControllerState
	aiPlan AIPlannerState
	aiMil  AIMilitaryState
	aiWave AIWaveState
}

// TaskRecord is one saved task record: its type, id (nested children: from
// the parent's child reference; top-level: set by parseScheduler), the
// type-specific payload after the generic header, and its child task.
type TaskRecord struct {
	ID, Type int32
	Override int32
	Dead     bool
	// Success is +0x19, the success byte a parent reads from a child.
	Success bool
	// Order is +0x08, set on a player-order task.
	Order   bool
	Payload []byte
	Child   *TaskRecord

	payloadOff int
}

// U32 returns payload word at byte offset off (0 past the end).
func (r *TaskRecord) U32(off int) uint32 {
	if r == nil || off+4 > len(r.Payload) {
		return 0
	}
	return u32At(r.Payload, off)
}

func (c *byteCursor) skip(n int) error {
	if n < 0 || c.off+n > len(c.b) {
		return fmt.Errorf("skip %d at 0x%x out of range (len 0x%x)", n, c.off, len(c.b))
	}
	c.off += n
	return nil
}

func (c *byteCursor) u8() (uint8, error) {
	if c.off+1 > len(c.b) {
		return 0, fmt.Errorf("u8 at 0x%x out of range", c.off)
	}
	v := c.b[c.off]
	c.off++
	return v, nil
}

func (c *byteCursor) u16() (uint16, error) {
	if c.off+2 > len(c.b) {
		return 0, fmt.Errorf("u16 at 0x%x out of range", c.off)
	}
	v := binary.LittleEndian.Uint16(c.b[c.off : c.off+2])
	c.off += 2
	return v, nil
}

func (c *byteCursor) u32() (uint32, error) {
	if c.off+4 > len(c.b) {
		return 0, fmt.Errorf("u32 at 0x%x out of range", c.off)
	}
	v := binary.LittleEndian.Uint32(c.b[c.off : c.off+4])
	c.off += 4
	return v, nil
}

func (c *byteCursor) i32() (int32, error) {
	v, err := c.u32()
	return int32(v), err
}

func (c *byteCursor) f32() (float32, error) {
	v, err := c.u32()
	return math.Float32frombits(v), err
}

func (c *byteCursor) lenString() (string, error) {
	n, err := c.u16()
	if err != nil {
		return "", err
	}
	if c.off+int(n) > len(c.b) {
		return "", fmt.Errorf("string len %d at 0x%x out of range", n, c.off)
	}
	raw := c.b[c.off : c.off+int(n)]
	c.off += int(n)
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	return string(raw), nil
}

func (c *byteCursor) u32List() ([]uint32, error) {
	cnt, err := c.u32()
	if err != nil {
		return nil, err
	}
	if cnt > 100000 || c.off+int(cnt)*4 > len(c.b) {
		return nil, fmt.Errorf("u32 list count %d at 0x%x out of range", cnt, c.off)
	}
	out := make([]uint32, cnt)
	for i := range out {
		out[i], _ = c.u32()
	}
	return out, nil
}

func (c *byteCursor) skipC190() (int32, error) {
	a, err := c.i32()
	if err != nil {
		return -1, err
	}
	if a == -1 {
		return -1, nil
	}
	if _, err := c.i32(); err != nil {
		return -1, err
	}
	return a, nil
}

func (c *byteCursor) skipD560() error {
	cnt, err := c.u32()
	if err != nil {
		return err
	}
	return c.skip(int(cnt)*12 + 5)
}

func (c *byteCursor) skip4AD0() error {
	if err := c.skip(16); err != nil {
		return err
	}
	cnt, err := c.u32()
	if err != nil {
		return err
	}
	return c.skip(int(cnt) * 8)
}

func (c *byteCursor) skipSchedHdr() error {
	if err := c.skip(7); err != nil {
		return err
	}
	cid, err := c.i32()
	if err != nil {
		return err
	}
	if cid != -1 {
		ctype, err := c.i32()
		if err != nil {
			return err
		}
		if c.overrides != nil && c.off+4 <= len(c.b) {
			c.overrides[cid] = int32(u32At(c.b, c.off))
		}
		parent := c.cur
		if err := c.skipSchedTask(ctype); err != nil {
			return err
		}
		if parent != nil {
			parent.Child = c.last
			parent.Child.ID = cid
		}
		c.cur = parent
	}
	if c.cur != nil {
		c.cur.payloadOff = c.off
	}
	return nil
}

// skipSchedTask walks one task record and leaves it in c.last.
func (c *byteCursor) skipSchedTask(t int32) error {
	start := c.off
	rec := &TaskRecord{Type: t, ID: -1, payloadOff: -1}
	if start+5 <= len(c.b) {
		rec.Override = int32(u32At(c.b, start))
		rec.Dead = c.b[start+4] != 0
		if start+6 <= len(c.b) {
			rec.Success = c.b[start+5] != 0
		}
		if start+7 <= len(c.b) {
			rec.Order = c.b[start+6] != 0
		}
	}
	parent := c.cur
	c.cur = rec
	err := c.skipSchedBody(t)
	c.cur = parent
	if err != nil {
		return err
	}
	if rec.payloadOff >= 0 && rec.payloadOff <= c.off {
		rec.Payload = c.b[rec.payloadOff:c.off]
	}
	c.last = rec
	return nil
}

func (c *byteCursor) skipSchedBody(t int32) error {
	switch t {
	case 0:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		var d DispatcherState
		var err error
		if d.City, err = c.skipC190(); err != nil {
			return err
		}
		cnt, err := c.u32()
		if err != nil {
			return err
		}
		if c.off+int(cnt)*8 > len(c.b) {
			return fmt.Errorf("dispatcher requests: %d past end", cnt)
		}
		for i := 0; i < int(cnt); i++ {
			d.Requests = append(d.Requests, [2]int32{int32(u32At(c.b, c.off)), int32(u32At(c.b, c.off+4))})
			c.off += 8
		}
		for i := 0; i < 4; i++ {
			if d.Jobs[i], err = c.u32List(); err != nil {
				return err
			}
		}
		c.dispatch = d
		return nil
	case 1, 2, 46:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if _, err := c.skipC190(); err != nil {
			return err
		}
		return c.skip(4)
	case 3:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		_, err := c.skipC190()
		return err
	case 5:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(32)
	case 6:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(28); err != nil {
			return err
		}
		return c.skipD560()
	case 7, 42:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(16)
	case 8:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(24); err != nil {
			return err
		}
		return c.skipD560()
	case 9, 14, 23, 30:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(12)
	case 10, 25, 28, 34, 40, 60:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(8)
	case 11:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(14)
	case 12:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(45)
	case 13, 31:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(17)
	case 15:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(16); err != nil {
			return err
		}
		cnt, err := c.u32()
		if err != nil {
			return err
		}
		return c.skip(int(cnt)*16 + 37)
	case 17:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(8); err != nil {
			return err
		}
		cnt, err := c.u32()
		if err != nil {
			return err
		}
		for i := uint32(0); i < cnt; i++ {
			if err := c.skip4AD0(); err != nil {
				return err
			}
		}
		if err := c.skip(13); err != nil {
			return err
		}
		if _, err := c.u32List(); err != nil {
			return err
		}
		return c.skip(12)
	case 18, 19:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(8); err != nil {
			return err
		}
		cnt, err := c.u32()
		if err != nil {
			return err
		}
		for i := uint32(0); i < cnt; i++ {
			if err := c.skip4AD0(); err != nil {
				return err
			}
		}
		return c.skip(13)
	case 21, 26:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(16)
	case 27:
		// (tower shot): shooter +0x1C, parent +0x20, building id +0x24,
		// bonus +0x28, target +0x2C. No shipped save holds one.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(20)
	case 22:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(29)
	case 29:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(13)
	case 32:
		// (unit errand): entity +0x1C, task +0x20, four city references
		// (+0x24, +0x28, +0x30, +0x2C), u32 +0x34.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(8); err != nil {
			return err
		}
		for i := 0; i < 4; i++ {
			if _, err := c.skipC190(); err != nil {
				return err
			}
		}
		return c.skip(4)
	case 33:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(33)
	case 24:
		// (special unit action): entity +0x1C, task, entities
		// +0x24/+0x28, u32 +0x2C.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(20)
	case 56:
		// (timed message sequence): entity +0x1C, task +0x20, +0x24,
		// +0x28, +0x2C, entity +0x30.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(24)
	case 39:
		// (a unit's current order): entity +0x1C, task, 8 bytes +0x84,
		// 0x60 bytes +0x24.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(4 + 4 + 8 + 0x60)
	case 36, 43:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(20)
	case 37: // TaskCollapse (0x25): entity, parent, stages, state, occupant id list
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(16); err != nil {
			return err
		}
		cnt, err := c.u32()
		if err != nil {
			return err
		}
		return c.skip(int(cnt) * 4)
	case 44, 45, 47:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(4)
	case 48:
		return c.readAIController()
	case TaskAIHelperStub:
		// generic header and controller task id (+0x1C).
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(4)
	case 50:
		return c.readAIPlanner()
	case TaskAIEconomy:
		// header, +0x1C list, city reference, u32 +0x24 wood, +0x28
		// stone, +0x2C, +0x30 food, phase +0x34 (writes 8 bytes), then
		// the Miner, Woodcutter, Transporter and Hunter lists
		// (+0x3C/+0x48/+0x54/+0x60) as entity ids.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(4); err != nil {
			return err
		}
		var a AIEconomyState
		var err error
		if a.City, err = c.skipC190(); err != nil {
			return err
		}
		if a.City != -1 {
			a.Player = int32(u32At(c.b, c.off-4))
		}
		for _, f := range []*int32{&a.Wood, &a.Stone, &a.Field2C, &a.Food} {
			v, err := c.u32()
			if err != nil {
				return err
			}
			*f = int32(v)
		}
		if c.off+8 > len(c.b) {
			return fmt.Errorf("0x33 phase past end")
		}
		a.Phase = int32(c.b[c.off])
		c.off += 8
		for i := range a.Lists {
			if a.Lists[i], err = c.u32List(); err != nil {
				return err
			}
		}
		c.ai = a
		return nil
	case 52:
		return c.readAIMilitary()
	case 38:
		// entity +0x1C, task +0x20, entity +0x30, 12 bytes +0x24, u8
		// +0x34.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		return c.skip(25)
	case 53:
		return c.readAIWave()
	case 54:
		// (AI unit task): task +0x1C, 12 bytes +0x20, city reference
		// +0x2C, entity +0x30.
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		if err := c.skip(16); err != nil {
			return err
		}
		if _, err := c.skipC190(); err != nil {
			return err
		}
		return c.skip(4)
	case 55:
		if err := c.skipSchedHdr(); err != nil {
			return err
		}
		cnt, err := c.u32()
		if err != nil {
			return err
		}
		return c.skip(int(cnt) * 0x18)
	case TaskAutosave:
		return c.skipSchedHdr()
	default:
		return fmt.Errorf("unknown scheduler task type %d", t)
	}
}

// decodePlayersAndCities parses the original scheduler, and the original
// player / the original city blocks, returning the byte offset immediately
// after all player blocks (start of minimap). liveCities holds each live
// player's city ids; they come from the same +0x234 list the original
// walks, so they align by index.
func decodePlayersAndCities(b []byte, schedOff int, liveCities [][]int32) ([]PlayerState, SchedulerState, uint32, map[int32][]byte, int, error) {
	c := &byteCursor{b: b, off: schedOff}
	sched, taskRaw, err := parseScheduler(c)
	if err != nil {
		return nil, sched, 0, nil, schedOff, err
	}
	players, nextCity, off, err := decodePlayers(c, liveCities)
	return players, sched, nextCity, taskRaw, off, err
}

func decodePlayers(c *byteCursor, liveCities [][]int32) ([]PlayerState, uint32, int, error) {
	schedOff := c.off
	nextCity, err := c.u32()
	if err != nil {
		return nil, 0, schedOff, err
	}
	players := make([]PlayerState, 0, len(liveCities))
	for _, cityIDs := range liveCities {
		ncities := len(cityIDs)
		var ps PlayerState
		// +0x18, +0x10, +0x1C, +0x20, +0x24
		if ps.Raw.Field18, err = c.u32(); err != nil {
			return nil, 0, schedOff, err
		}
		if ps.ID, err = c.i32(); err != nil {
			return nil, 0, schedOff, err
		}
		if ps.Gold, err = c.i32(); err != nil {
			return nil, 0, schedOff, err
		}
		if ps.Raw.Field20, err = c.u32(); err != nil {
			return nil, 0, schedOff, err
		}
		if ps.Raw.Field24, err = c.u32(); err != nil {
			return nil, 0, schedOff, err
		}
		for i := range ps.SlotArrayA {
			if ps.SlotArrayA[i], err = c.u32(); err != nil {
				return nil, 0, schedOff, err
			}
		}
		if ps.Field14, err = c.i32(); err != nil {
			return nil, 0, schedOff, err
		}
		if ps.Name, err = c.lenString(); err != nil {
			return nil, 0, schedOff, err
		}
		if c.off+16 > len(c.b) {
			return nil, 0, schedOff, fmt.Errorf("player tail16 out of range")
		}
		copy(ps.Raw.Tail16[:], c.b[c.off:c.off+16])
		c.off += 16
		ai, err := c.u8()
		if err != nil {
			return nil, 0, schedOff, err
		}
		ps.AI = ai != 0
		live, err := c.u8() // +0x0C
		if err != nil {
			return nil, 0, schedOff, err
		}
		ps.Out = live == 0
		ps.Cities = make([]*CityState, ncities)
		for ci := 0; ci < ncities; ci++ {
			cs, err := decodeCity(c)
			if err != nil {
				return nil, 0, schedOff, err
			}
			cs.ID = cityIDs[ci]
			ps.Cities[ci] = &cs
		}
		if ps.EntityIDs, err = c.u32List(); err != nil {
			return nil, 0, schedOff, err
		}
		if ps.ActiveCityID, err = c.skipC190(); err != nil {
			return nil, 0, schedOff, err
		}
		for i := range ps.SlotArrayB {
			if ps.SlotArrayB[i], err = c.u32(); err != nil {
				return nil, 0, schedOff, err
			}
		}
		for i := range ps.Research {
			if ps.Research[i].Progress, err = c.f32(); err != nil {
				return nil, 0, schedOff, err
			}
			if ps.Research[i].Flag, err = c.u8(); err != nil {
				return nil, 0, schedOff, err
			}
		}
		for i := range ps.Diplomacy {
			if ps.Diplomacy[i][0], err = c.u8(); err != nil {
				return nil, 0, schedOff, err
			}
			if ps.Diplomacy[i][1], err = c.u8(); err != nil {
				return nil, 0, schedOff, err
			}
		}
		if ps.UsedNames, err = c.u32List(); err != nil {
			return nil, 0, schedOff, err
		}
		players = append(players, ps)
	}
	return players, nextCity, c.off, nil
}

func decodeCity(c *byteCursor) (CityState, error) {
	var cs CityState
	var err error
	if cs.X, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.Y, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.Z, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.OwnerPlayerID, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.Name, err = c.lenString(); err != nil {
		return cs, err
	}
	if cs.CityFlag, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.MotivationRate, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.ResearchRate, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.Residents, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.StorageCap, err = c.i32(); err != nil {
		return cs, err
	}
	for i := range cs.Resources {
		if cs.Resources[i], err = c.i32(); err != nil {
			return cs, err
		}
	}
	for i := range cs.BuildingSlots {
		if cs.BuildingSlots[i], err = c.u32List(); err != nil {
			return cs, err
		}
	}
	if cs.Income, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.MotivationMoney, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.ResearchMoney, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.StandingCharges, err = c.i32(); err != nil {
		return cs, err
	}
	// +0x4C0 count, +0x4BC wish requirements (12 bytes each).
	ic, err := c.u32()
	if err != nil {
		return cs, err
	}
	if ic > 1024 {
		return cs, fmt.Errorf("city requirements: count %d", ic)
	}
	cs.Requirements = make([]WishRequirement, ic)
	for k := range cs.Requirements {
		r := &cs.Requirements[k]
		for _, f := range []*int32{&r.Slot, &r.Residents, &r.MinResidents} {
			if *f, err = c.i32(); err != nil {
				return cs, err
			}
		}
	}
	// 7 * the original task refs (+0x04, +0x0C, +0x08, +0x10, +0x18, +0x1C,
	// +0x20) + 62 * u32 (+0x39C), then u8 +0x34.
	for k := range cs.TaskRefs {
		if cs.TaskRefs[k], err = c.i32(); err != nil {
			return cs, err
		}
	}
	for k := range cs.Training {
		if cs.Training[k], err = c.i32(); err != nil {
			return cs, err
		}
	}
	founded, err := c.u8()
	if err != nil {
		return cs, err
	}
	cs.Founded = founded != 0
	for r := range cs.TradeSettings {
		for k := range cs.TradeSettings[r] {
			if cs.TradeSettings[r][k], err = c.i32(); err != nil {
				return cs, err
			}
		}
	}
	// +0x48, +0x4C, +0x50, then the +0x14 task reference.
	for _, f := range []*int32{&cs.Population, &cs.Finished, &cs.Constructing} {
		if *f, err = c.i32(); err != nil {
			return cs, err
		}
	}
	if cs.ResearchTaskID, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.ActiveResearch, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.Wishes, err = c.u32List(); err != nil { // +0x4D0 / +0x4C4
		return cs, err
	}
	for i := range cs.Motivation {
		if cs.Motivation[i], err = c.i32(); err != nil {
			return cs, err
		}
	}
	// +0x5C, +0x60, +0x64, +0x68, +0x6C, +0x70, +0x7C
	if cs.TransformRate, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.FoodProduced, err = c.i32(); err != nil { // +0x60
		return cs, err
	}
	if cs.FoodProducedPrev, err = c.i32(); err != nil { // +0x64
		return cs, err
	}
	if cs.TransformAcc, err = c.f32(); err != nil { // +0x68
		return cs, err
	}
	if cs.TransformPer, err = c.f32(); err != nil { // +0x6C
		return cs, err
	}
	if cs.FoodProduction, err = c.f32(); err != nil {
		return cs, err
	}
	if cs.NameIndex, err = c.i32(); err != nil {
		return cs, err
	}
	if cs.ResidentList, err = c.u32List(); err != nil {
		return cs, err
	}
	if cs.ResearchAccrued, err = c.f32(); err != nil { // +0x74
		return cs, err
	}
	if cs.MotivationSpent, err = c.i32(); err != nil {
		return cs, err
	}
	for k := range cs.JobRotation { // +0x5C4..+0x5D0
		if cs.JobRotation[k], err = c.i32(); err != nil {
			return cs, err
		}
	}
	return cs, nil
}
