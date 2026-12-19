package main

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestWeaponSound: an armed building plays the shot sound of a unit with
// its weapon, its own faction's first, else a unit whose weapon has the
// same role (a pack weapon extending the battle bow sounds like the
// Archer's bow).
func TestWeaponSound(t *testing.T) {
	odb, err := assets.LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	wdb, err := assets.LoadWDB(testdata.EN("Data", "dv.wdb"))
	if err != nil {
		t.Fatal(err)
	}
	wdb.Weapons[128] = &assets.Weapon{ID: 128, Class: assets.WeaponRanged, Projectile: 10, Range: 6, Speed: 1000, Reload: 30, Custom: true, Role: 3}
	g := &game{odb: odb, weapons: wdb}
	archer, _ := odb.At(0, 29)
	if s := g.weaponSound(0, 3); s != archer.Variant || s <= 0 {
		t.Fatalf("battle bow: sound %d, want the Archer's %d", s, archer.Variant)
	}
	if s := g.weaponSound(0, 128); s != archer.Variant {
		t.Fatalf("pack bow (role 3): sound %d, want %d", s, archer.Variant)
	}
	if s := g.weaponSound(0, 99); s != 0 {
		t.Fatalf("unknown weapon: sound %d", s)
	}
}
