package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestWDB decodes dv.wdb and checks the documented field roles: melee has
// range/speed 0, ranged weapons have range 5..8 and speed 700..1200, every
// record has a reload and hit chance, and every weapon an object names
// exists.
func TestWDB(t *testing.T) {
	ref := testdata.EN("Data")
	w, err := LoadWDB(filepath.Join(ref, "dv.wdb"))
	if err != nil {
		t.Skipf("dv.wdb not present (%v)", err)
	}
	if len(w.Weapons) != 21 {
		t.Fatalf("%d weapons", len(w.Weapons))
	}
	for id, wp := range w.Weapons {
		if wp.Reload < 10 || wp.Reload > 100 || wp.HitChance < 70 || wp.HitChance > 100 || wp.DamageMin > wp.DamageMax {
			t.Errorf("weapon %d %+v", id, wp)
		}
		switch wp.Class {
		case WeaponRanged:
			if wp.Range < 5 || wp.Range > 8 || wp.Speed < 700 || wp.Speed > 1200 {
				t.Errorf("ranged weapon %d %+v", id, wp)
			}
		default:
			if wp.Range != 0 || wp.Speed != 0 {
				t.Errorf("non-ranged weapon %d %+v", id, wp)
			}
		}
	}
	if w.Weapon(9).Name != "Katapult" || w.Weapon(-1) != nil {
		t.Errorf("lookup: %+v", w.Weapon(9))
	}
	odb, err := LoadODB(filepath.Join(ref, "dv.odb"))
	if err != nil {
		t.Skip(err)
	}
	armed := 0
	for _, o := range odb.Objects() {
		if o.Weapon >= 0 {
			armed++
			if w.Weapon(o.Weapon) == nil {
				t.Errorf("%s names unknown weapon %d", o.Name, o.Weapon)
			}
		}
	}
	t.Logf("%d objects name a weapon", armed)
}
