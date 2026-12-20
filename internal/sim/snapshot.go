package sim

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/Yeti47/open-nations/internal/assets"
)

// The rejoin snapshot: the World as a save (World.Marshal) plus the unsaved
// simulation state every peer shares. At a rejoin every peer replaces its
// World with LoadSnapshot of the same bytes, so the save's load artefacts
// (unsaved rand() state, planner arrays, retarget flags, the id free list, …)
// reach every peer alike.

var snapshotMagic = [4]byte{'O', 'N', 'S', '1'}

// ErrSnapshot reports an undecodable snapshot.
var ErrSnapshot = errors.New("sim: malformed snapshot")

// Snapshot writes the World for a rejoin.
func (w *World) Snapshot() ([]byte, error) {
	save, err := w.Marshal()
	if err != nil {
		return nil, err
	}
	b := append([]byte(nil), snapshotMagic[:]...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(save)))
	b = append(b, save...)
	b = binary.LittleEndian.AppendUint64(b, uint64(w.tick))
	b = binary.LittleEndian.AppendUint64(b, math.Float64bits(w.periodAdj))
	b = binary.LittleEndian.AppendUint32(b, uint32(int32(w.speedMS)))
	b = binary.LittleEndian.AppendUint32(b, w.rng.state)
	net := byte(0)
	if w.network {
		net = 1
	}
	b = append(b, net)
	players := make([]int32, 0, len(w.netResult))
	for p := range w.netResult {
		players = append(players, p)
	}
	sort.Slice(players, func(i, j int) bool { return players[i] < players[j] })
	b = append(b, byte(len(players)))
	for _, p := range players {
		b = binary.LittleEndian.AppendUint32(b, uint32(p))
		b = binary.LittleEndian.AppendUint32(b, uint32(int32(w.netResult[p])))
	}
	for _, plane := range w.fog {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(plane)))
		for _, v := range plane {
			b = binary.LittleEndian.AppendUint16(b, v)
		}
	}
	// Optional trailing blocks, each a tag and its data.
	if custom := appendCustomData(nil, w.save); len(custom) != 0 {
		b = append(b, snapCustomTag[:]...)
		b = append(b, custom...)
	}
	if earn := appendEarnings(nil, w.save); len(earn) != 0 { // [enhancement] sim_scripts
		b = append(b, snapEarningsTag[:]...)
		b = append(b, earn...)
	}
	if w.scripts != nil { // [enhancement] sim_scripts
		st := w.scripts.State()
		b = append(b, snapScriptTag[:]...)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(st)))
		b = append(b, st...)
	}
	return b, nil
}

// Snapshot trailing block tags.
var (
	snapCustomTag = [4]byte{'C', 'U', 'S', '1'} // content packs' custom-slot data
	snapScriptTag = [4]byte{'S', 'C', 'R', '1'} // sim script state
	// snapEarningsTag is the cities' script earnings (CityState.Earnings).
	snapEarningsTag = [4]byte{'E', 'R', 'N', '1'}
)

// appendEarnings appends the cities' script earnings: a count, then per
// city owner, id, entry count and (tick, gold) pairs, in player and city
// order. Nothing when no city has any.
func appendEarnings(b []byte, s *assets.Savegame) []byte {
	n := 0
	for i := range s.Players {
		for _, c := range s.Players[i].Cities {
			if c != nil && len(c.Earnings) != 0 {
				n++
			}
		}
	}
	if n == 0 {
		return b
	}
	b = binary.LittleEndian.AppendUint32(b, uint32(n))
	for i := range s.Players {
		p := &s.Players[i]
		for _, c := range p.Cities {
			if c == nil || len(c.Earnings) == 0 {
				continue
			}
			b = binary.LittleEndian.AppendUint32(b, uint32(p.ID))
			b = binary.LittleEndian.AppendUint32(b, uint32(c.ID))
			b = binary.LittleEndian.AppendUint32(b, uint32(len(c.Earnings)))
			for _, e := range c.Earnings {
				b = binary.LittleEndian.AppendUint32(b, e.Tick)
				b = binary.LittleEndian.AppendUint32(b, uint32(e.Gold))
			}
		}
	}
	return b
}

// readEarnings reads appendEarnings' block into s.
func readEarnings(r *bytes.Reader, s *assets.Savegame) error {
	u32 := func() (uint32, bool) {
		var v uint32
		return v, binary.Read(r, binary.LittleEndian, &v) == nil
	}
	n, ok := u32()
	if !ok {
		return ErrSnapshot
	}
	for range n {
		owner, ok1 := u32()
		cid, ok2 := u32()
		m, ok3 := u32()
		if !ok1 || !ok2 || !ok3 || int64(m)*8 > int64(r.Len()) {
			return ErrSnapshot
		}
		p, found := s.PlayerByID(int(int32(owner)))
		if !found {
			return ErrSnapshot
		}
		c, found := p.CityByID(int32(cid))
		if !found {
			return ErrSnapshot
		}
		c.Earnings = make([]assets.Earning, m)
		for i := range c.Earnings {
			t, _ := u32()
			g, _ := u32()
			c.Earnings[i] = assets.Earning{Tick: t, Gold: int32(g)}
		}
	}
	return nil
}

// appendCustomData appends the content packs' custom-slot data the save
// cannot hold (the sidecar's cities and players), as an optional trailing
// block; nothing without it. Order is by player, city, then ascending slot
// or research id.
func appendCustomData(b []byte, s *assets.Savegame) []byte {
	u32 := func(v uint32) { b = binary.LittleEndian.AppendUint32(b, v) }
	type cityRef struct {
		owner int32
		c     *assets.CityState
	}
	var cities []cityRef
	var players []*assets.PlayerState
	for i := range s.Players {
		p := &s.Players[i]
		for _, c := range p.Cities {
			if c != nil && len(c.CustomSlots)+len(c.CustomTraining) != 0 {
				cities = append(cities, cityRef{p.ID, c})
			}
		}
		if len(p.CustomResearch) != 0 {
			players = append(players, p)
		}
	}
	if len(cities)+len(players) == 0 {
		return b
	}
	u32(uint32(len(cities)))
	for _, cr := range cities {
		u32(uint32(cr.owner))
		u32(uint32(cr.c.ID))
		slots := cr.c.CustomSlotIDs()
		u32(uint32(len(slots)))
		for _, s := range slots {
			u32(uint32(s))
			l := cr.c.Slot(s)
			u32(uint32(len(l)))
			for _, id := range l {
				u32(id)
			}
		}
		train := make([]int, 0, len(cr.c.CustomTraining))
		for s := range cr.c.CustomTraining {
			train = append(train, s)
		}
		sort.Ints(train)
		u32(uint32(len(train)))
		for _, s := range train {
			u32(uint32(s))
			u32(uint32(cr.c.CustomTraining[s]))
		}
	}
	u32(uint32(len(players)))
	for _, p := range players {
		ids := make([]int32, 0, len(p.CustomResearch))
		for id := range p.CustomResearch {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		u32(uint32(p.ID))
		u32(uint32(len(ids)))
		for _, id := range ids {
			e := p.CustomResearch[id]
			u32(uint32(id))
			b = append(b, e.Flag)
			u32(math.Float32bits(e.Progress))
		}
	}
	return b
}

// readCustomData decodes appendCustomData's block into s.
func readCustomData(r *bytes.Reader, s *assets.Savegame) error {
	u32 := func() (uint32, bool) {
		var v uint32
		return v, binary.Read(r, binary.LittleEndian, &v) == nil
	}
	n, ok := u32()
	if !ok {
		return ErrSnapshot
	}
	for range n {
		owner, ok1 := u32()
		cid, ok2 := u32()
		ns, ok3 := u32()
		if !ok1 || !ok2 || !ok3 {
			return ErrSnapshot
		}
		p, found := s.PlayerByID(int(int32(owner)))
		if !found {
			return ErrSnapshot
		}
		c, found := p.CityByID(int32(cid))
		if !found {
			return ErrSnapshot
		}
		for range ns {
			slot, ok1 := u32()
			m, ok2 := u32()
			if !ok1 || !ok2 || int64(m)*4 > int64(r.Len()) {
				return ErrSnapshot
			}
			l := make([]uint32, m)
			if binary.Read(r, binary.LittleEndian, l) != nil {
				return ErrSnapshot
			}
			c.SetSlot(int(slot), l)
		}
		nt, ok := u32()
		if !ok {
			return ErrSnapshot
		}
		for range nt {
			slot, ok1 := u32()
			v, ok2 := u32()
			if !ok1 || !ok2 {
				return ErrSnapshot
			}
			c.AddTraining(int(slot), int32(v))
		}
	}
	np, ok := u32()
	if !ok {
		return ErrSnapshot
	}
	for range np {
		pid, ok1 := u32()
		m, ok2 := u32()
		if !ok1 || !ok2 {
			return ErrSnapshot
		}
		p, found := s.PlayerByID(int(int32(pid)))
		if !found {
			return ErrSnapshot
		}
		for range m {
			id, ok1 := u32()
			flag, err := r.ReadByte()
			prog, ok2 := u32()
			if !ok1 || err != nil || !ok2 {
				return ErrSnapshot
			}
			e := p.ResearchRef(int32(id))
			if e == nil {
				return ErrSnapshot
			}
			*e = assets.ResearchEntry{Flag: flag, Progress: math.Float32frombits(prog)}
		}
	}
	return nil
}

// SnapshotEnv is the game data a World loaded from a snapshot needs, as a
// loaded save gets it (cmd/game newGame).
type SnapshotEnv struct {
	Tiles   *assets.GlobalTiles
	ODB     *assets.ODB
	IDB     map[int32]*assets.InfoTable
	Weapons *assets.WDB
	Texts   *assets.TextTable
	Mission *assets.Mission // the mission record (Infinite.mdb's reference faction's)
}

// LoadSnapshot builds the World a Snapshot wrote.
func LoadSnapshot(data []byte, env SnapshotEnv) (*World, error) {
	r := bytes.NewReader(data)
	var magic [4]byte
	var n uint32
	if _, err := r.Read(magic[:]); err != nil || magic != snapshotMagic {
		return nil, ErrSnapshot
	}
	if binary.Read(r, binary.LittleEndian, &n) != nil || int64(n) > int64(r.Len()) {
		return nil, ErrSnapshot
	}
	save := make([]byte, n)
	if _, err := r.Read(save); err != nil {
		return nil, ErrSnapshot
	}
	var ext struct {
		Tick      int64
		PeriodAdj uint64
		SpeedMS   int32
		RNG       uint32
		Network   uint8
		Results   uint8
	}
	if binary.Read(r, binary.LittleEndian, &ext) != nil {
		return nil, ErrSnapshot
	}
	results := map[int32]int{}
	for range ext.Results {
		var pr [2]int32
		if binary.Read(r, binary.LittleEndian, &pr) != nil {
			return nil, ErrSnapshot
		}
		results[pr[0]] = int(pr[1])
	}
	var fog [3][]uint16
	for i := range fog {
		var m uint32
		if binary.Read(r, binary.LittleEndian, &m) != nil || int64(m)*2 > int64(r.Len()) {
			return nil, ErrSnapshot
		}
		if m > 0 {
			fog[i] = make([]uint16, m)
			if binary.Read(r, binary.LittleEndian, fog[i]) != nil {
				return nil, ErrSnapshot
			}
		}
	}
	sg, err := assets.ParseSavegameODB("snapshot", save, env.ODB)
	if err != nil {
		return nil, fmt.Errorf("sim: snapshot: %w", err)
	}
	var scriptState []byte
	for r.Len() != 0 {
		var tag [4]byte
		if _, err := r.Read(tag[:]); err != nil {
			return nil, ErrSnapshot
		}
		switch tag {
		case snapCustomTag:
			if err := readCustomData(r, sg); err != nil {
				return nil, ErrSnapshot
			}
		case snapEarningsTag:
			if err := readEarnings(r, sg); err != nil {
				return nil, ErrSnapshot
			}
		case snapScriptTag:
			var m uint32
			if binary.Read(r, binary.LittleEndian, &m) != nil || int64(m) > int64(r.Len()) {
				return nil, ErrSnapshot
			}
			scriptState = make([]byte, m)
			if _, err := r.Read(scriptState); m > 0 && err != nil {
				return nil, ErrSnapshot
			}
		default:
			return nil, ErrSnapshot
		}
	}
	w := NewWorld(sg, env.Tiles)
	w.scriptPending = scriptState
	var lookup ObjectLookup
	if env.ODB != nil {
		lookup = env.ODB
	}
	w.SetResearchTables(env.IDB, lookup)
	w.SetWeapons(env.Weapons)
	w.SetTexts(env.Texts)
	w.SetMission(env.Mission)
	w.tick = ext.Tick
	w.periodAdj = math.Float64frombits(ext.PeriodAdj)
	w.speedMS = int(ext.SpeedMS)
	w.setPeriod()
	w.rng.state = ext.RNG
	w.network = ext.Network != 0
	if len(results) > 0 {
		w.netResult = results
	}
	// A loaded unit walks at the default cost until its .odb step costs
	// are set (cmd/game initSim does it for a loaded save); the snapshot's
	// peers must agree, headless or not.
	if env.ODB != nil {
		for _, id := range w.order {
			if e := w.entity(id); e != nil {
				if obj, ok := env.ODB.At(e.Layer, e.Slot); ok && obj.StepCost[0] > 0 {
					w.SetStepCost(id, obj.StepCost)
				}
			}
		}
	}
	n2 := sg.N * sg.N
	for i, plane := range fog {
		if plane != nil && len(plane) != n2 {
			return nil, ErrSnapshot
		}
		w.fog[i] = plane
	}
	return w, nil
}

// TakeOver is CmdAITakeover: a human whose seat was dropped for good
// becomes an AI player as the original makes one: the AI flag +0x260,
// the controller 0x30 (with the mission's faction record) and, per
// founded city, the AI tasks 0x32/0x33/0x34 (the city constructor's AI branch) with the AI
// research rate, queued at once under a finished Town hall and else at
// its completion. The human city tasks stay, as on 071's AI-flagged
// player 0.
// [deviation] The original has no AI takeover (its clients drop out).
func (w *World) TakeOver(player int32) bool {
	p, ok := w.save.PlayerByID(int(player))
	if !ok || p.AI || p.Out {
		return false
	}
	var f assets.MissionFaction
	if w.mission != nil && int(player) < len(w.mission.Factions) {
		f = w.mission.Factions[player]
	}
	p.AI = true
	if w.controllers[p.ID] == nil {
		w.initAIController(p, f)
	}
	for _, c := range p.Cities {
		if !c.Founded || w.cityAI[c.ID] != nil || w.planners[c] != nil {
			continue
		}
		c.ResearchRate = aiResearchRate
		w.newCityAI(p, c)
		if w.townHallFinished(c) {
			w.startCityAI(p, c)
		}
	}
	return true
}

// townHallFinished reports whether the city's Town hall is built (state 2).
func (w *World) townHallFinished(c *assets.CityState) bool {
	for _, id := range w.roleList(c, slotTownHall) {
		if b := w.entity(uint16(id)); b != nil && b.BuildingState == 2 {
			return true
		}
	}
	return false
}
