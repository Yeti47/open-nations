package assets

import "fmt"

// wdbRecordSize is the dv.wdb record size.
const wdbRecordSize = 116

// Weapon classes (.wdb +0x04)
const (
	WeaponMelee  = 1
	WeaponRanged = 2
	WeaponHeal   = 3
	WeaponBomb   = 4
)

// Weapon is one dv.wdb record. Field roles: +0x14
// is the range in cells, +0x1C the projectile speed, +0x20 the reload in
// ticks.
type Weapon struct {
	ID         int32
	Class      int32
	Projectile int32 // +0x08, -1 = none (melee, heal, bomb)
	DamageMin  int32 // +0x0C
	DamageMax  int32 // +0x10
	Range      int32 // +0x14, 0 = melee
	Speed      int32 // +0x1C
	Reload     int32 // +0x20
	HitChance  int32 // +0x24, percent
	Name       string
	// Custom marks a content pack's new weapon (ids 128..255) and Role
	// the original weapon id it behaves as.
	Custom bool
	Role   int32
}

// BehavesAs is the original weapon id the weapon behaves as.
func (w *Weapon) BehavesAs() int32 {
	if w.Custom {
		return w.Role
	}
	return w.ID
}

// WDB is the weapon table indexed by weapon id.
type WDB struct{ Weapons map[int32]*Weapon }

// LoadWDB parses dv.wdb: 21 records of 116 bytes keyed by their first u32.
func LoadWDB(path string) (*WDB, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if len(b)%wdbRecordSize != 0 {
		return nil, fmt.Errorf("%s: size %d is not a multiple of %d", path, len(b), wdbRecordSize)
	}
	t := &WDB{Weapons: map[int32]*Weapon{}}
	for off := 0; off < len(b); off += wdbRecordSize {
		w := &Weapon{
			ID:         int32(u32At(b, off)),
			Class:      int32(u32At(b, off+0x04)),
			Projectile: int32(u32At(b, off+0x08)),
			DamageMin:  int32(u32At(b, off+0x0C)),
			DamageMax:  int32(u32At(b, off+0x10)),
			Range:      int32(u32At(b, off+0x14)),
			Speed:      int32(u32At(b, off+0x1C)),
			Reload:     int32(u32At(b, off+0x20)),
			HitChance:  int32(u32At(b, off+0x24)),
			Name:       fixedString(b[off+0x34 : off+wdbRecordSize]),
		}
		if w.ID < 0 || w.ID > 255 {
			return nil, fmt.Errorf("%s: weapon id %d", path, w.ID)
		}
		t.Weapons[w.ID] = w
	}
	return t, nil
}

// Weapon returns the record for id (-1 or unknown: nil, an unarmed unit).
func (t *WDB) Weapon(id int32) *Weapon {
	if t == nil {
		return nil
	}
	return t.Weapons[id]
}

// Clone is a deep copy of the table (content packs merge into a copy).
func (t *WDB) Clone() *WDB {
	if t == nil {
		return nil
	}
	c := &WDB{Weapons: make(map[int32]*Weapon, len(t.Weapons))}
	for id, w := range t.Weapons {
		cp := *w
		c.Weapons[id] = &cp
	}
	return c
}
