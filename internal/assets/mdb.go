package assets

import (
	"fmt"
	"strings"
)

// missionStride is the .mdb record size.
const missionStride = 0xF18

// MDB is a mission database (.mdb).
type MDB struct {
	// Records are in file order; address them by ID, not by position.
	Records []Mission
	byID    map[uint32]int
}

// Mission is one 3,864-byte record.
type Mission struct {
	ID uint32

	// Name sits at +0x04 and is NUL-terminated with no padding.
	Name string
	// Briefing is the fixed-offset text at +0x44. It often starts with one or
	// more spaces, so consumers should trim before display.
	Briefing string
	// Objective and German are the further text fields.
	Objective string
	German    string

	// MapFile is the .dvm name at +0xA08. Endless/skirmish records leave it
	// empty, which is not an error.
	MapFile string

	// Players holds the per-player setup blocks that fit inside the record.
	// The stride is 0x154 and only two blocks fit before the text fields
	// begins, so a mission with more players stores them beyond its own
	// record — a quirk of the editor.
	Players []PlayerSetup

	// Conditions are the ten 0x14-byte slots at +0xA54 that the mission
	// check 0x2D tests.
	Conditions [MissionConditions]MissionCondition

	// Seed is +0xA48: terrain seed (-1 random, -2 none).
	Seed int32
	// MapSize is +0xA4C: log2 of map side (7 = 128, 8 = 256, 9 = 512).
	MapSize uint32
	// Factions are the three faction slots at +0xB1C + 0x154*k.
	Factions [3]MissionFaction
}

// MissionFaction is one 0x154-byte faction slot at +0xB1C +
// 0x154*k.
type MissionFaction struct {
	Present         bool        // +0x00 (+0xB1C): faction takes part
	AI              bool        // +0x04 (+0xB20): computer player
	AIParam         uint32      // +0x08 (+0xB24): AI parameter + 1
	Gold            int32       // +0x0C (+0xB28): starting gold
	Relations       [3]int32    // +0x10 (+0xB2C): initial diplomatic relations with faction 0..2
	StartStock      [2][9]int32 // +0x1C (+0xB38): 1st/2nd city starting resources 0..8
	Tech            uint32      // +0x64 (+0xB80).idb tech level
	LockedBuildings [3]uint32   // +0x68 (+0xB84): locked building slots
	LockedUnits     [3]uint32   // +0x74 (+0xB90): locked unit slots
	ResearchFlags   [30]uint32  // +0x80 (+0xB9C): pre-researched .idb flags
}

// MissionConditions is the number of condition slots in a record.
const MissionConditions = 10

// MissionCondition is one slot: +0x00 test type (0 empty), +0x04 loss
// flag, +0x08/+0x0C/+0x10 the parameters a, b, c.
type MissionCondition struct {
	Type    int32
	Lose    bool
	A, B, C int32
}

// CampaignFiles: the .mdb file of each campaign index (save globals
// +0x08).
var CampaignFiles = [...]string{"Amazons.mdb", "Pimmons.mdb", "Sajikis.mdb", "Tutorials.mdb", "Infinite.mdb"}

// PlayerSetup is one 0x154-byte per-player block at +0xB80.
type PlayerSetup struct {
	// Tech is the .idb technology level: entries whose id <= Tech are enabled.
	Tech uint32
	// Protos are starting-object prototype ids (0 = none).
	Protos [3]uint32
	// Flags are per-.idb-entry enable bits; zero in every shipped mission.
	Flags [30]uint32
}

// LoadMDB parses a mission database. cmd/game uses the save's record for
// the mission check 0x2D (its conditions); the rest is format coverage.
func LoadMDB(path string) (*MDB, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if len(b)%missionStride != 0 {
		return nil, fmt.Errorf("%s: size %d is not a multiple of %d",
			path, len(b), missionStride)
	}
	n := len(b) / missionStride
	m := &MDB{
		Records: make([]Mission, 0, n),
		byID:    make(map[uint32]int, n),
	}
	for i := 0; i < n; i++ {
		rec := b[i*missionStride : (i+1)*missionStride]
		var ms Mission
		ms.ID, _ = u32(rec, 0x00)
		ms.Name, _ = fieldString(rec, 0x04)
		ms.Briefing, _ = fieldString(rec, 0x44)
		ms.Objective, _ = fieldString(rec, 0x167)
		ms.German, _ = fieldString(rec, 0x1F3)
		ms.MapFile, _ = fieldString(rec, 0xA08)

		for p := 0; 0xB80+p*0x154+0x154 <= len(rec); p++ {
			base := 0xB80 + p*0x154
			var ps PlayerSetup
			ps.Tech, _ = u32(rec, base)
			for k := 0; k < 3; k++ {
				ps.Protos[k], _ = u32(rec, base+4+4*k)
			}
			for k := 0; k < 30; k++ {
				ps.Flags[k], _ = u32(rec, base+0x1C+4*k)
			}
			ms.Players = append(ms.Players, ps)
		}

		for k := range ms.Conditions {
			o := 0xA54 + 0x14*k
			t, _ := u32(rec, o)
			lose, _ := u32(rec, o+4)
			a, _ := u32(rec, o+8)
			bb, _ := u32(rec, o+12)
			c, _ := u32(rec, o+16)
			ms.Conditions[k] = MissionCondition{Type: int32(t), Lose: lose != 0, A: int32(a), B: int32(bb), C: int32(c)}
		}

		seed, _ := u32(rec, 0xA48)
		ms.Seed = int32(seed)
		ms.MapSize, _ = u32(rec, 0xA4C)
		for k := range ms.Factions {
			o := 0xB1C + 0x154*k
			pres, _ := u32(rec, o)
			ai, _ := u32(rec, o+4)
			param, _ := u32(rec, o+8)
			gold, _ := u32(rec, o+0x0C)
			f := MissionFaction{
				Present: pres != 0,
				AI:      ai != 0,
				AIParam: param,
				Gold:    int32(gold),
				Tech:    u32At(rec, o+0x64),
			}
			for r := 0; r < 3; r++ {
				f.Relations[r] = int32(u32At(rec, o+0x10+r*4))
			}
			for r := 0; r < 9; r++ {
				f.StartStock[0][r] = int32(u32At(rec, o+0x1C+r*8))
				f.StartStock[1][r] = int32(u32At(rec, o+0x1C+r*8+4))
			}
			for j := 0; j < 3; j++ {
				f.LockedBuildings[j] = u32At(rec, o+0x68+j*4)
				f.LockedUnits[j] = u32At(rec, o+0x74+j*4)
			}
			for j := 0; j < 30; j++ {
				f.ResearchFlags[j] = u32At(rec, o+0x80+j*4)
			}
			ms.Factions[k] = f
		}

		m.byID[ms.ID] = len(m.Records)
		m.Records = append(m.Records, ms)
	}
	return m, nil
}

// ByID returns the mission with the given id (the value a savegame stores).
func (m *MDB) ByID(id uint32) (*Mission, bool) {
	i, ok := m.byID[id]
	if !ok {
		return nil, false
	}
	return &m.Records[i], true
}

// fieldString reads a NUL-terminated string inside a fixed-offset field and
// trims surrounding whitespace, since the text fields are space-padded.
func fieldString(rec []byte, off int) (string, error) {
	if off < 0 || off >= len(rec) {
		return "", fmt.Errorf("field offset 0x%x out of range", off)
	}
	s, err := cstring(rec, off)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(s), nil
}
