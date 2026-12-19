package assets

import (
	"fmt"
	"io"
	"os"
)

// Savegame is the readable part of a save file: its header, the terrain grid,
// the map dimension, and the live entities recovered from the body.
type Savegame struct {
	Name    string
	Version uint32
	// Mission is the .mdb record id this save belongs to (globals +0x0C,
	// *), in the file CampaignFiles[Campaign].
	Mission uint32
	// Campaign is the .mdb file index (globals +0x08).
	Campaign uint32
	// LocalFaction is the local human player's faction (globals +0x00).
	// Globals +0x04 is = LocalFaction + 3 (the panel icon layer) in
	// every save.
	LocalFaction int32
	// CameraX/CameraY is the camera cell (session globals +0x10/+0x14, from
	// +0x24/+0x28): its terrain vertex sits on the view centre. The
	// sub-tile scroll is not saved; a loaded view starts with none.
	CameraX, CameraY int
	// Slots is the entity record count.
	Slots uint32
	// EntityCount is the first word after the player/city-id table, which
	// is the scheduler's ring slot +0x2C (Scheduler.Slot); kept for the
	// existing header checks.
	EntityCount uint32
	// N is the world dimension from the map header: 256 normally, 128 for a
	// "small" world. It is not always 256.
	N int

	// Cells is N*N entries, row-major.
	Cells []Cell
	// Entities holds one entry per 16-byte slot-table record. The ID field is
	// authoritative (ids can be sparse), so use EntityByID to look one up.
	Entities []Entity
	// Players holds the decoded live player blocks and their owned cities.
	Players []PlayerState
	// NextCityID is the counter read after the scheduler block: the id the original
	// gives the next founded city (city +0x24 = counter++). It equals
	// the number of cities ever founded, not the player count
	// (SAVEGAME.044..048: three players, four cities, 4).
	NextCityID uint32
	// Ticks is body[0]: the scheduler run loop increments it once per 95
	// ms tick.
	Ticks uint32
	// Scheduler is the saved task ring.
	Scheduler SchedulerState
	// Relations is the diplomacy list, read by the exact body walk.
	Relations Relations
	// Clusters are the five global 0x0C-byte lists the original saves
	// after the entity bodies, three u32 each: (resource classes 7/8),
	// (13), (9).
	Clusters [5][][3]int32
	// Territory is the region state the original saves after the
	// cluster lists.
	Territory Territory
	// Raw holds unmodeled/stack-padded bytes captured on load so Marshal
	// round-trips unchanged saves byte-for-byte.
	Raw SaveRaw

	bodyErr    error // why the exact body walk failed, if it did
	playersErr error // why the scheduler/player blocks failed to decode

	// RoleTable is the object table whose content-pack objects give the
	// custom slots their roles; the simulation sets it with its tables.
	// Nil without: every slot is its own role.
	RoleTable *ODB
}

// SlotFinished reports whether the first entity in a city's building-slot
// list is a finished building, the tests of the bank (slot 49), the
// research (slots 46/47) and the Town hall (slot 40) apply to the list head
// (+0xB8 + slot*0x0C).
//
// Content packs: the head of the role union (RoleTable).
func (s *Savegame) SlotFinished(c *CityState, slot int) bool {
	if s == nil || c == nil {
		return false
	}
	id, ok := s.RoleTable.RoleHead(c, slot)
	if !ok {
		return false
	}
	e, ok := s.EntityByID(id)
	return ok && e.Finished()
}

// PanelCity is the city the original shows panels for: player +0x258, but
// only while it is founded (+0x34) and its first Town hall (slot 40, +0x298)
// is finished. Otherwise the panel falls back to the "no city" state.
func (s *Savegame) PanelCity(p *PlayerState) (*CityState, bool) {
	c, ok := p.ActiveCity()
	if !ok || !c.Founded || !s.SlotFinished(c, SlotTownHall) {
		return nil, false
	}
	return c, true
}

// SlotTownHall, SlotLaboratory and SlotLibrary are dv.odb building slots
// checked by the original.
const (
	SlotTownHall   = 40 // 0x28
	SlotLaboratory = 46 // 0x2E
	SlotLibrary    = 47 // 0x2F
)

// PlayerByID returns the decoded live player with the given slot id, if present.
func (s *Savegame) PlayerByID(id int) (*PlayerState, bool) {
	if s == nil {
		return nil, false
	}
	for i := range s.Players {
		if int(s.Players[i].ID) == id {
			return &s.Players[i], true
		}
	}
	return nil, false
}

// Cell is one 8-byte terrain cell.
type Cell struct {
	// Entity is the id occupying this cell, or 0xFFFF for none.
	Entity uint16
	// Fog packs visibility and exploration: the high byte is nonzero when the
	// cell is currently visible, bit 0x02 marks it explored, and bits 0x40/0x80
	// mark player objects/static objects. Use FogVisible/FogExplored.
	Fog uint16
	// Height is the cell's elevation, read as a u16 by the renderer's
	// shading pass.
	Height uint16
	// Packed is `(tileIndex << 8) | shade`. The engine reads the high byte as
	// a global tile index into the concatenated .os tile list, and the low byte
	// as a per-cell brightness (see Shade).
	Packed uint16
}

// TileIndex is the global .os tile index drawn on this cell (0..180).
func (c Cell) TileIndex() int { return int(c.Packed >> 8) }

// Shade is the low byte of the packed word: a per-cell brightness the terrain
// draw pass applies to the tile. Measured across saves it spans exactly
// 128..239, with 128 (neutral) dominating. It is not a tile variant.
func (c Cell) Shade() byte { return byte(c.Packed & 0xFF) }

// FogVisible reports whether the cell is currently in sight. The fog word's
// high byte is a nonzero visibility level; the engine's terrain pass collapses
// it to the 0x100 bit before choosing full/half/zero brightness.
func (c Cell) FogVisible() bool { return c.Fog>>8 != 0 }

// FogExplored reports whether the cell has been explored. An explored cell
// that is not currently visible is drawn at half brightness.
func (c Cell) FogExplored() bool { return c.Fog&0x02 != 0 }

// FogLookup supplies a runtime viewer's fog at a wrapped map coordinate.
// A nil lookup uses the save's local plane.
type FogLookup func(x, y int) uint16

// FogCell returns a cell with the requested visibility and its shared flags.
func (s *Savegame) FogCell(x, y int, view FogLookup) Cell {
	c := s.At(x, y)
	if view != nil {
		const fogMask = 0xFF02
		c.Fog = (c.Fog &^ fogMask) | (view(x, y) & fogMask)
	}
	return c
}

// FogFactor is the renderer's brightness multiplier for the cell: 1 when
// visible, 0.5 when explored but out of sight, 0 when never seen.
func (c Cell) FogFactor() float64 {
	switch {
	case c.FogVisible():
		return 1
	case c.FogExplored():
		return 0.5
	default:
		return 0
	}
}

// KindDetached marks a pool entry whose first object the original saved as -1:
// only the display object remains (e.g. a felled tree still on screen).
const KindDetached = 0xFF

// EmptyEntity marks a cell with nothing on it.
const EmptyEntity = 0xFFFF

// Entity is one live object from a save's body.
//
// The 16-byte slot table gives an id, its kind and a sub-state. The entity's
// second record (the 192-byte record for a 1x1 object) stores its tile position
// and, at the end, a (layer, slot) pair into the .odb/dv.od object grid. In the
// shipped saves all kind-2 objects are 1x1 and their records are exactly 192
// bytes; kind-0/1 objects (units/buildings) have longer records and are found by
// their position instead.
type Entity struct {
	ID uint16
	// Kind is the slot-table kind: 0 = unit, 1 = building, 2 =
	// decoration/animal, KindDetached = the first (gameplay) object is gone
	// and only the second (display) object remains.
	Kind uint8
	Sub  uint8 // second-object class: 1 = static, 2 = unit, 3 = animal

	// X and Y are the anchor cell stored in the entity record. For a 1x1
	// object that is its cell; for a building it is the footprint's bottom
	// (south-east) cell, which is where the sprite's base rests.
	X, Y int
	// Z is the terrain height stored with the position triple (+0x3E/+0x46).
	// It matches the anchor cell's +4 height for grid-placed entities.
	Z int
	// W and H are the footprint in cells, derived from the cells whose Entity
	// id is this entity. They are 1x1 when the entity is indoors or unplaced.
	W, H int
	// Layer and Slot address the .odb/dv.od object grid, and so resolve to a
	// sprite path. HasArt is false when no record could be matched (for
	// example a unit inside a building, which has no grid cell of its own).
	Layer, Slot int
	// Direction is the 0..7 facing stored in the second-object record (+0xDC).
	// Frame is the saved MG animation frame: the low byte of the second-object
	// +0x0D field (object +0x1E4). Both are meaningful for unit/animal sprites.
	Direction, Frame uint8
	// Anim is the display object's animation state (body walk only).
	Anim   Anim
	HasArt bool

	// BodyDecoded is set when the exact sequential body walk (walkBodies)
	// succeeded; Owner, CityID and BuildingState are only meaningful then.
	BodyDecoded bool
	// Owner is the owning player id (first-object +0x4C) and CityID the
	// city +0x24 id of first-object +0x50; -1 for none and for kind 2.
	Owner, CityID int32
	// BuildingState is kind-1 first-object +0xB0 (BuildingInactive,
	// BuildingConstructing, BuildingFinished); -1 for other kinds.
	BuildingState int32
	// Active is first-object +0x34; the original emits 0x3D when a
	// selected entity has +0x34 == 0.
	Active bool
	// DisplayActive is second-object +0x1FD (record +0x24): the original
	// gates selected-building/trader menu buttons on it.
	DisplayActive bool
	// AmbientMS is second-object +0x208 (record +0x3A), the display's
	// ambience interval in ms: rand() % 25000 + 5000, re-drawn each time
	// it elapses ("Animation layers").
	AmbientMS int32
	// HP is first-object +0x44 (57-byte base offset 45): a building's
	// condition, compared with .odb +0xAC by the original.
	HP int32
	// Threat is first-object +0x20 (57-byte base offset 53), the threat
	// class the original derives from the slot: 0 fighters, 1 civilians,
	// 2 the rest.
	Threat int32
	// Cargo (+0x38) and Load (+0x3C) are what a unit carries: a resource
	// slot and an amount; base offsets 4 and 8.
	Cargo, Load int32
	// Door is kind-1 +0xAC (increments it when a unit leaves) and Workers
	// kind-1 +0xB4, the workers filled by the original up to .odb +0xB4.
	Door, Workers int32
	// Stock is kind-1 +0x7C: the building's own resource stock, used instead
	// of the city's unless .odb +0xB8 & 1 and the building is finished.
	Stock [11]int32
	// EntryQueue (+0x64), WorkerList (+0xBC), Wanted (+0xC8) and Pickup
	// (+0xD0) are the kind-1 lists: units queuing to enter, workers,
	// resources wanted (posted with job-list-1/2 entries) and resources
	// waiting to be collected.
	EntryQueue, WorkerList, Wanted, Pickup []uint32
	// Occupants is kind-1 first-object +0x58: entity ids of units inside
	// the building, read by the original.
	Occupants []uint32
	// Resident is kind-1 +0xA8, the registered resident's entity id (-1 =
	// none): the original sets it for .odb +0xB8 & 4 buildings and the
	// original admits only it into a finished building of its slot.
	Resident int32
	// Unit holds kind-0 first-object fields; zero for other kinds.
	Unit UnitState
	// Resource holds kind-2 first-object fields; zero for other kinds.
	Resource ResourceState
	// OriginX/OriginY are display object +0xB8/+0xBC (record +0x2A/+0x2E),
	// an extra sprite offset the original subtracts with the dv.od hotspot.
	OriginX, OriginY int
	// Raw holds the record's raw bytes as the original wrote them, for byte-identical
	// round-tripping.
	Raw EntityRaw
}

// Finished reports whether the entity is a building in state 2 (+0xB0 == 2).
func (e Entity) Finished() bool {
	return e.BodyDecoded && e.Kind == 1 && e.BuildingState == BuildingFinished
}

// LiveEntity is a compact view used by the renderer.
type LiveEntity struct {
	ID          uint16
	Kind, Sub   uint8
	X, Y, Z     int
	W, H        int
	Layer, Slot int
	Direction   uint8
	Frame       uint8
	// OriginX/OriginY are display object +0xB8/+0xBC.
	OriginX, OriginY int
	// Constructing is a decoded building whose display shows set 0 (+0xE0,
	// the saved Anim.Group): the construction site's BU0 stage Frame
	// rather than the finished set 1 ("Building display sets"). Undecoded
	// buildings draw set 1.
	Constructing bool
	Anim         Anim
	Standing     bool
}

// LiveEntities returns the entities with a resolved object record.
func (s *Savegame) LiveEntities() []LiveEntity {
	out := make([]LiveEntity, 0, len(s.Entities))
	for _, e := range s.Entities {
		if !e.HasArt {
			continue
		}
		out = append(out, LiveEntity{
			ID: e.ID, Kind: e.Kind, Sub: e.Sub,
			X: e.X, Y: e.Y, Z: e.Z, W: e.W, H: e.H,
			Layer: e.Layer, Slot: e.Slot,
			Direction: e.Direction, Frame: e.Frame,
			OriginX: e.OriginX, OriginY: e.OriginY,
			Constructing: e.Kind == 1 && e.BodyDecoded && e.Anim.Group == 0,
			Anim:         e.Anim,
			Standing:     e.Resource.Standing,
		})
	}
	return out
}

// EntityByID returns the slot-table entry with the given id.
func (s *Savegame) EntityByID(id uint16) (Entity, bool) {
	for i := range s.Entities {
		if s.Entities[i].ID == id {
			return s.Entities[i], true
		}
	}
	return Entity{}, false
}

// LoadSaveName reads only the header and save title from path (for save/load list
// without decoding the terrain grid or scheduler).
func LoadSaveName(path string) (string, error) {
	f, err := os.Open(ResolvePath(path))
	if err != nil {
		return "", err
	}
	defer f.Close()
	var buf [512]byte
	n, err := io.ReadAtLeast(f, buf[:], 16)
	if err != nil && err != io.ErrUnexpectedEOF {
		return "", err
	}
	b := buf[:n]
	magic, err := mustU32(b, 0, "magic")
	if err != nil {
		return "", err
	}
	if magic != 0x44565347 {
		return "", fmt.Errorf("%s: not a savegame (magic %#x)", path, magic)
	}
	version, _ := u32(b, 4)
	if version < 0x68 || version > 0x6A {
		return "", fmt.Errorf("%s: unsupported version %d", path, version)
	}
	if _, ok := u16(b, 12); !ok {
		return "", fmt.Errorf("%s: name length out of range", path)
	}
	return cstring(b, 14)
}

// LoadSavegame parses the header, globals, terrain grid and body entity table
// of a save file. Without an .odb the entity kind is not cross-checked when
// matching the longer unit/building records by position; prefer
// LoadSavegameODB when the object table is available.
func LoadSavegame(path string) (*Savegame, error) {
	return LoadSavegameODB(path, nil)
}

// LoadSavegameODB parses a save and, when odb is non-nil, requires an entity
// record's (layer, slot) to name an object of the entity's kind. That
// disambiguates a building from a unit standing inside it (both records carry
// the same tile position).
func LoadSavegameODB(path string, odb *ODB) (*Savegame, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return ParseSavegameODB(path, b, odb)
}

// ParseSavegameODB parses a save held in memory (a network
// snapshot); path names it in errors.
func ParseSavegameODB(path string, b []byte, odb *ODB) (*Savegame, error) {
	magic, err := mustU32(b, 0, "magic")
	if err != nil {
		return nil, err
	}
	if magic != 0x44565347 { // "GSVD"
		return nil, fmt.Errorf("%s: not a savegame (magic %#x)", path, magic)
	}
	version, _ := u32(b, 4)
	if version < 0x68 || version > 0x6A {
		return nil, fmt.Errorf("%s: unsupported version %d", path, version)
	}
	nameLen, ok := u16(b, 12)
	if !ok {
		return nil, fmt.Errorf("%s: name length out of range", path)
	}
	name, err := cstring(b, 14)
	if err != nil {
		return nil, fmt.Errorf("%s: save name: %w", path, err)
	}

	// 28 bytes of session globals follow the name.
	g := 14 + int(nameLen)
	mission, err := mustU32(b, g+0x0C, "mission id")
	if err != nil {
		return nil, err
	}
	campaign, err := mustU32(b, g+0x08, "campaign")
	if err != nil {
		return nil, err
	}

	// Map section follows the 24 bytes of globals: three words,
	// then N*N cells of 8 bytes.
	mh := g + 24
	n, err := mustU32(b, mh+4, "map dimension")
	if err != nil {
		return nil, err
	}
	if n != 128 && n != 256 && n != 512 {
		return nil, fmt.Errorf("%s: implausible map dimension %d", path, n)
	}
	gridStart := mh + 12
	size := int(n) * int(n) * 8
	if gridStart+size > len(b) {
		return nil, fmt.Errorf("%s: grid truncated", path)
	}

	slots, err := mustU32(b, 8, "slot count")
	if err != nil {
		return nil, err
	}

	local, _ := u32(b, g)
	camX, _ := u32(b, g+0x10)
	camY, _ := u32(b, g+0x14)
	s := &Savegame{
		Name:    name,
		Version: version,
		Mission: mission, Campaign: campaign, LocalFaction: int32(local),
		CameraX: int(int32(camX)),
		CameraY: int(int32(camY)),
		Slots:   slots,
		N:       int(n),
		Cells:   make([]Cell, 0, int(n)*int(n)),
	}
	for i := 0; i < int(n)*int(n); i++ {
		off := gridStart + i*8
		e, _ := u16(b, off)
		f, _ := u16(b, off+2)
		h, _ := u16(b, off+4)
		pk, _ := u16(b, off+6)
		s.Cells = append(s.Cells, Cell{Entity: e, Fog: f, Height: h, Packed: pk})
	}
	if err := s.loadBody(b, gridStart+size, odb); err != nil {
		return nil, fmt.Errorf("%s: body: %w", path, err)
	}
	return s, nil
}

// loadBody parses the post-grid section: the 16-byte slot table, the player
// slots, the entity record array and the longer unit/building records.
func (s *Savegame) loadBody(b []byte, bodyOff int, odb *ODB) error {
	if bodyOff+8 > len(b) {
		return fmt.Errorf("truncated at body head")
	}
	// body[0] and the word precede the slot table. Their roles are still
	// unknown; they are not needed to locate the records. Each pool entry: its
	// id and kind, or a lone -1 when the first object is gone, then the
	// original(second object): id and sub-state. The original read it back the
	// same way, so a detached entry is 12 bytes instead of 16.
	byID := make(map[uint16]int, s.Slots)
	s.Entities = make([]Entity, 0, s.Slots)
	off := bodyOff + 8
	for i := 0; i < int(s.Slots); i++ {
		id, ok := u32(b, off)
		if !ok {
			return fmt.Errorf("slot table truncated at %d", i)
		}
		kind := uint32(KindDetached)
		if id != 0xFFFFFFFF {
			if kind, ok = u32(b, off+4); !ok {
				return fmt.Errorf("slot table truncated at %d", i)
			}
			off += 8
		} else {
			off += 4
		}
		id2, ok1 := u32(b, off)
		sub, ok2 := u32(b, off+4)
		if !ok1 || !ok2 {
			return fmt.Errorf("slot table truncated at %d", i)
		}
		off += 8
		if id != 0xFFFFFFFF && id2 != id {
			return fmt.Errorf("slot %d: id %d repeated as %d", i, id, id2)
		}
		if id2 > 0xFFFF {
			return fmt.Errorf("slot %d: id %d out of range", i, id2)
		}
		e := Entity{ID: uint16(id2), Kind: uint8(kind), Sub: uint8(sub), W: 1, H: 1,
			Owner: -1, CityID: -1, BuildingState: -1}
		byID[e.ID] = len(s.Entities)
		s.Entities = append(s.Entities, e)
	}

	// Player slots follow the table: a count, then each live player's city
	// list. The scheduler block, and the interleaved player/city blocks
	// follow.
	pOff := off
	players, ok := u32(b, pOff)
	if !ok {
		return fmt.Errorf("player count out of range")
	}
	pOff += 4
	var liveCities [][]int32
	for i := uint32(0); i < players; i++ {
		id, ok := u32(b, pOff)
		if !ok {
			return fmt.Errorf("player slot %d out of range", i)
		}
		pOff += 4
		if id == 0xFFFFFFFF {
			continue
		}
		cities, ok := u32(b, pOff)
		if !ok {
			return fmt.Errorf("player %d city count out of range", id)
		}
		pOff += 4
		if pOff+int(cities)*4 > len(b) {
			return fmt.Errorf("player %d city list truncated", id)
		}
		ids := make([]int32, cities)
		for k := range ids {
			ids[k] = int32(u32At(b, pOff+4*k))
		}
		liveCities = append(liveCities, ids)
		pOff += int(cities) * 4
	}
	if ec, ok := u32(b, pOff); ok {
		// Preserved for compatibility with existing body-header checks; the
		// (the next city id) sits after the scheduler block.
		s.EntityCount = ec
	}
	s.Ticks = u32At(b, bodyOff)
	s.Raw.BodyWord = u32At(b, bodyOff+4)
	s.Raw.PlayerSlotCnt = players
	bodiesOff := -1
	if decodedPlayers, sched, liveCount, taskRaw, afterPlayers, err := decodePlayersAndCities(b, pOff, liveCities); err == nil {
		s.Players = decodedPlayers
		s.Scheduler = sched
		s.NextCityID = liveCount
		s.Raw.TaskRaw = taskRaw
		pOff = afterPlayers
		bodiesOff = afterPlayers
	} else {
		s.playersErr = err
		pOff += 4
	}
	if pOff > len(b) {
		return fmt.Errorf("player state offset out of range")
	}

	// Map the terrain grid's entity ids to their cells. cellID is row-major
	// and -1 for empty; entityCells is needed for footprints and for finding
	// the longer unit/building records by position.
	cellID := make([]int32, s.N*s.N)
	for i := range cellID {
		cellID[i] = -1
	}
	entityCells := make(map[uint16][][2]int, len(s.Entities))
	for y := 0; y < s.N; y++ {
		for x := 0; x < s.N; x++ {
			e := s.Cells[y*s.N+x].Entity
			if e == EmptyEntity {
				continue
			}
			cellID[y*s.N+x] = int32(e)
			entityCells[e] = append(entityCells[e], [2]int{x, y})
		}
	}
	for id, cells := range entityCells {
		i, ok := byID[id]
		if !ok {
			continue
		}
		xs, ys := make([]int, len(cells)), make([]int, len(cells))
		for k, c := range cells {
			xs[k], ys[k] = c[0], c[1]
		}
		_, s.Entities[i].W = WrapExtent(xs, s.N)
		_, s.Entities[i].H = WrapExtent(ys, s.N)
	}

	// The decoration/animal records are the run of 1x1 kind-2 entities. Each
	// is exactly 192 bytes at this point in the save, and its record position
	// is the cell the grid assigns to that entity. Locate the longest such run.
	src := &entitySource{
		b: b, n: s.N, cellID: cellID, byID: byID, odb: odb,
		kind: func(id uint16) uint8 {
			if i, ok := byID[id]; ok {
				return s.Entities[i].Kind
			}
			return 0xFF
		},
	}
	start, ok := src.findRun(pOff)
	if !ok {
		s.decodeBodies(b, bodiesOff, odb)
		return nil // grid and slot table are still usable
	}
	last := src.walkRun(start, s.Entities, byID)
	tail := start + 192*(last+1)

	// Match the longer kind-0/1 records by their stored tile position. The
	// index is built once; each candidate is validated against the fixed
	// second-record layout (position, list count, layer/slot) and optionally
	// against the .odb kind.
	positions := make(map[int][]int, len(b)/16)
	for off := tail; off+8 <= len(b); off++ {
		x, y := int(u32At(b, off)), int(u32At(b, off+4))
		if x < 0 || x >= s.N || y < 0 || y >= s.N {
			continue
		}
		positions[y*s.N+x] = append(positions[y*s.N+x], off)
	}
	for i := range s.Entities {
		e := &s.Entities[i]
		if e.HasArt || (e.Kind != 0 && e.Kind != 1) {
			continue
		}
		for _, c := range entityCells[e.ID] {
			found := false
			for _, off := range positions[c[1]*s.N+c[0]] {
				rec, ok := src.recordAt(off - 62)
				if !ok || rec.id != e.ID {
					continue
				}
				if odb != nil {
					obj, ok := odb.At(rec.layer, rec.slot)
					if !ok || obj.Kind != int(e.Kind) {
						continue
					}
				}
				e.X, e.Y, e.Z = rec.x, rec.y, rec.z
				e.Layer, e.Slot, e.HasArt = rec.layer, rec.slot, true
				e.Direction, e.Frame = rec.direction, rec.frame
				found = true
				break
			}
			if found {
				break
			}
		}
	}
	s.decodeBodies(b, bodiesOff, odb)
	return nil
}

// decodeBodies runs the exact body walk from the end of the player blocks and,
// if it reaches EOF and agrees with the position-matched records, fills in
// owner, city and building state. A failure leaves BodyDecoded false; the
// renderer does not depend on it.
func (s *Savegame) decodeBodies(b []byte, off int, odb *ODB) {
	if off < 0 {
		s.bodyErr = fmt.Errorf("player blocks not decoded: %v", s.playersErr)
		return
	}
	kinds := make([]uint8, len(s.Entities))
	for i, e := range s.Entities {
		kinds[i] = e.Kind
	}
	recs, err := walkBodies(b, off, kinds, &s.Relations, &s.Clusters, &s.Territory, &s.Raw)
	if err == nil {
		err = s.applyBodies(recs, odb)
	}
	s.bodyErr = err
}

// entitySource carries the byte buffer and lookup tables used to validate an
// entity record at a candidate offset.
type entitySource struct {
	b      []byte
	n      int
	cellID []int32
	byID   map[uint16]int
	kind   func(uint16) uint8
	odb    *ODB // optional: reject pairs that name no object
}

// entRecord is the decoded fixed part of a second-object record.
type entRecord struct {
	id          uint16
	x, y, z     int
	layer, slot int
	n           int
	direction   uint8
	frame       uint8
}

// recordAt validates the second-object record at off: a sane list count, a
// tile position that the grid assigns to a known entity, the same position in
// the entity's first-object record, and a layer/slot inside the 8x62 object
// grid. findRun additionally restricts candidates to kind-2 entities, which is
// what makes the 192-byte decoration run unambiguous.
func (src *entitySource) recordAt(off int) (entRecord, bool) {
	if off < 0 || off+121 > len(src.b) {
		return entRecord{}, false
	}
	n := int(u32At(src.b, off+108))
	if n < 0 || n > 4096 {
		return entRecord{}, false
	}
	end := off + 120 + 4*n
	if end > len(src.b) {
		return entRecord{}, false
	}
	x := int(u32At(src.b, off+62))
	y := int(u32At(src.b, off+66))
	z := int(u32At(src.b, off+70))
	if x < 0 || x >= src.n || y < 0 || y >= src.n {
		return entRecord{}, false
	}
	id := src.cellID[y*src.n+x]
	if id < 0 || id > 0xFFFF {
		return entRecord{}, false
	}
	if _, ok := src.byID[uint16(id)]; !ok {
		return entRecord{}, false
	}
	// The first-object record repeats the position at +21 after its 120-byte
	// companion. This is the strongest possible alignment check.
	fp := off + 120 + 4*n + 21
	if fp+8 > len(src.b) {
		return entRecord{}, false
	}
	if int(u32At(src.b, fp)) != x || int(u32At(src.b, fp+4)) != y {
		return entRecord{}, false
	}
	layer := int(u32At(src.b, end-8))
	slot := int(u32At(src.b, end-4))
	if !gridSlot(src.odb, layer, slot) {
		return entRecord{}, false
	}
	// Units/animals store facing at second-object +0xDC. The saved animation
	// frame is the low byte of the 8-byte +0x0D field (object +0x1E4); the
	// other seven bytes are stale stack data.
	direction := uint8(src.b[off+4])
	if direction > 7 {
		direction = 0
	}
	frame := uint8(src.b[off+13])
	// (0,0) is the null object: a run of zero bytes otherwise looks like a
	// very plausible record and would defeat the array search.
	if layer == 0 && slot == 0 {
		return entRecord{}, false
	}
	if src.odb != nil {
		if _, ok := src.odb.At(layer, slot); !ok {
			return entRecord{}, false
		}
	}
	return entRecord{id: uint16(id), x: x, y: y, z: z, layer: layer, slot: slot, n: n,
		direction: direction, frame: frame}, true
}

// findRun returns the start of the longest consecutive 192-byte run of valid
// decoration records at or after bodyOff. It walks backwards at the end so a
// leading record whose entity id is no longer in the grid is not lost.
func (src *entitySource) findRun(bodyOff int) (int, bool) {
	bestLen, bestStart := 0, -1
	for off := bodyOff; off+200 <= len(src.b); off++ {
		rec, ok := src.recordAt(off)
		if !ok || src.kind(rec.id) != 2 {
			continue
		}
		l := 1
		for {
			o := off + 192*l
			if o+200 > len(src.b) {
				break
			}
			next, ok := src.recordAt(o)
			if !ok || src.kind(next.id) != 2 {
				break
			}
			l++
		}
		if l > bestLen {
			bestLen, bestStart = l, off
		}
		// The run's other record starts are suffixes; skip them. A short
		// run is not skipped: it may be a false positive inside the player
		// block sitting just before the real array.
		if l >= 8 {
			off += 192*l - 1
		}
	}
	if bestLen < 8 {
		return 0, false
	}
	for bestStart-192 >= bodyOff {
		rec, ok := src.recordAt(bestStart - 192)
		if !ok || src.kind(rec.id) != 2 {
			break
		}
		bestStart -= 192
	}
	return bestStart, true
}

// walkRun follows the decoration run. Records are written in entity-id order,
// but ids can be retired (so the stream shifts by a few) and an unplaced
// object can store (0,0) as its position. We therefore assign a record to the
// cell's owner only when that entity is at (or within a few slots after) the
// current position in the table; a stale (0,0) record cannot steal entity 0.
// It returns the index of the last valid record.
func (src *entitySource) walkRun(start int, ents []Entity, byID map[uint16]int) int {
	last, misses := -1, 0
	for i := 0; ; i++ {
		off := start + 192*i
		if off+200 > len(src.b) {
			break
		}
		rec, ok := src.recordAt(off)
		if ok && src.kind(rec.id) == 2 {
			idx, ok := byID[rec.id]
			if ok && absInt(idx-i) <= 4 && !ents[idx].HasArt {
				e := &ents[idx]
				e.X, e.Y, e.Z = rec.x, rec.y, rec.z
				e.Layer, e.Slot, e.HasArt = rec.layer, rec.slot, true
				e.Direction, e.Frame = rec.direction, rec.frame
			}
			last, misses = i, 0
			continue
		}
		misses++
		if misses >= 8 {
			break
		}
	}
	return last
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// u32At reads a little-endian u32 without bounds checks; callers validate.
func u32At(b []byte, off int) uint32 {
	return uint32(b[off]) | uint32(b[off+1])<<8 | uint32(b[off+2])<<16 | uint32(b[off+3])<<24
}

// Focus returns the bounding box (x, y, w, h) of the part of the map the player
// has seen. It prefers currently visible cells, then explored cells, then cells
// holding an entity, and falls back to the whole world.
func (s *Savegame) Focus() (x, y, w, h int) {
	boxes := []func(Cell) bool{
		func(c Cell) bool { return c.FogVisible() },
		func(c Cell) bool { return c.FogExplored() },
		func(c Cell) bool { return c.Entity != EmptyEntity },
	}
	for _, keep := range boxes {
		minX, minY, maxX, maxY := s.N, s.N, -1, -1
		for yy := 0; yy < s.N; yy++ {
			for xx := 0; xx < s.N; xx++ {
				if !keep(s.Cells[yy*s.N+xx]) {
					continue
				}
				if xx < minX {
					minX = xx
				}
				if xx > maxX {
					maxX = xx
				}
				if yy < minY {
					minY = yy
				}
				if yy > maxY {
					maxY = yy
				}
			}
		}
		if maxX >= 0 {
			return minX, minY, maxX - minX + 1, maxY - minY + 1
		}
	}
	return 0, 0, s.N, s.N
}

// CenterWindow returns the top-left cell of a cols x rows window centred on
// Focus, clamped to the map. It is used when the requested window is entirely
// unexplored, so a save does not open on a black board.
func (s *Savegame) CenterWindow(cols, rows int) (int, int) {
	fx, fy, fw, fh := s.Focus()
	x := fx + fw/2 - cols/2
	y := fy + fh/2 - rows/2
	if x+cols > s.N {
		x = s.N - cols
	}
	if y+rows > s.N {
		y = s.N - rows
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return x, y
}

// FocusWindow returns a window covering Focus plus a margin, clamped to
// [minSize,maxSize] and to the map. It is the default view for the interactive
// client: large enough to pan across the whole explored area, small enough not
// to allocate a full 256x256 board.
func (s *Savegame) FocusWindow(margin, minSize, maxSize int) (x, y, cols, rows int) {
	fx, fy, fw, fh := s.Focus()
	cols, rows = fw+2*margin, fh+2*margin
	if cols < minSize {
		cols = minSize
	}
	if rows < minSize {
		rows = minSize
	}
	if maxSize > 0 {
		if cols > maxSize {
			cols = maxSize
		}
		if rows > maxSize {
			rows = maxSize
		}
	}
	if cols > s.N {
		cols = s.N
	}
	if rows > s.N {
		rows = s.N
	}
	x = fx + fw/2 - cols/2
	y = fy + fh/2 - rows/2
	if x+cols > s.N {
		x = s.N - cols
	}
	if y+rows > s.N {
		y = s.N - rows
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return x, y, cols, rows
}

// FogInWindow reports whether any cell in the window is visible or explored.
func (s *Savegame) FogInWindow(x0, y0, cols, rows int) bool {
	for yy := 0; yy < rows; yy++ {
		for xx := 0; xx < cols; xx++ {
			c := s.At(x0+xx, y0+yy)
			if c.FogVisible() || c.FogExplored() {
				return true
			}
		}
	}
	return false
}

// At returns the cell at (x, y). The world wraps in both axes (the original
// map is seamless, with no outer border), so coordinates outside 0..N-1 are
// reduced modulo N.
func (s *Savegame) At(x, y int) Cell {
	if s.N <= 0 {
		return Cell{Entity: EmptyEntity}
	}
	x %= s.N
	if x < 0 {
		x += s.N
	}
	y %= s.N
	if y < 0 {
		y += s.N
	}
	return s.Cells[y*s.N+x]
}

// TerrainCount reports how many distinct tile indices the map uses.
func (s *Savegame) TerrainCount() int {
	seen := make(map[int]struct{}, 512)
	for _, c := range s.Cells {
		seen[c.TileIndex()] = struct{}{}
	}
	return len(seen)
}

// NextEntityID is the id the original gives a new object after a load: the
// head of the id table's free list, which the original builds ascending and
// the loader prunes of every saved id, i.e. the lowest id not in use. ok is
// false when all 0xFFFF ids are taken.
func (s *Savegame) NextEntityID() (uint16, bool) {
	used := make(map[uint16]bool, len(s.Entities))
	for i := range s.Entities {
		used[s.Entities[i].ID] = true
	}
	for id := 0; id < 0xFFFF; id++ {
		if !used[uint16(id)] {
			return uint16(id), true
		}
	}
	return 0, false
}

// AddEntity appends a newly created object to the save model.
func (s *Savegame) AddEntity(e Entity) *Entity {
	s.Entities = append(s.Entities, e)
	return &s.Entities[len(s.Entities)-1]
}

// WrapExtent returns the last coordinate and the size of the shortest run
// on a ring of n cells that covers every value in vs. The world is
// toroidal, so a footprint may straddle the seam (SAVEGAME.064's Place of
// pupation 1006 covers rows 255 and 0: size 2, last row 0).
func WrapExtent(vs []int, n int) (last, size int) {
	if len(vs) == 0 {
		return -1, 0
	}
	seen := make([]bool, n)
	for _, v := range vs {
		seen[((v%n)+n)%n] = true
	}
	var u []int
	for v, ok := range seen {
		if ok {
			u = append(u, v)
		}
	}
	// The largest gap between neighbours (the seam gap included) is left
	// out; the run ends just before it.
	last, gap := u[len(u)-1], u[0]+n-u[len(u)-1]
	for k := 0; k+1 < len(u); k++ {
		if g := u[k+1] - u[k]; g > gap {
			last, gap = u[k], g
		}
	}
	return last, n - gap + 1
}

// Anim is a display object's animation state (second-object record):
// Group (+0xE0) picks one of the dv.od record's five animation sets (0
// MG walk, 2 WO work, 3 ID idle, 4 CA carry), Base (+0x84) is the set a
// finished one-shot returns to, and Playing (+0x1F1) marks a one-shot
// (event 0x19) with Repeats (+0x1F8) left.
type Anim struct {
	Group, Base int32
	Playing     bool
	Repeats     int32
}

// Relations: a u32 at +0 and the list +0x08 of faction pairs (saves +0,
// the count +0x0C and each 12-byte node).
type Relations struct {
	Head  uint32
	Pairs []Relation
}

// Relation is one node: two factions (.odb +0xA0) and their state, which
// the diplomacy event 0x5B overwrites with its kind (1..3; 0 before any
// treaty, 3 the alliance and the Diplomat's mission read).
type Relation struct {
	A, B, State int32
}

// Relation returns the state of the pair (a, b) in either order, or -1
// when the list has no such pair (the search).
func (r *Relations) Relation(a, b int32) int32 {
	for _, p := range r.Pairs {
		if p.A == a && p.B == b || p.A == b && p.B == a {
			return p.State
		}
	}
	return -1
}

// DecodeErr reports why the scheduler/player blocks or the exact body walk
// failed to decode (nil when the whole file was decoded). The loader
// tolerates both failures for read-only use, but a save rebuilt from such
// a load would lose the undecoded state.
func (s *Savegame) DecodeErr() error {
	if s.playersErr != nil {
		return fmt.Errorf("player blocks not decoded: %v", s.playersErr)
	}
	return s.bodyErr
}
