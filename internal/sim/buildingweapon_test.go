package sim

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// armedLookouts is dv.odb with a battle bow (weapon 3) on every faction's
// Look-out tower, as the armed_towers pack sets it.
func armedLookouts(odb *assets.ODB) *assets.ODB {
	recs := odb.Objects()
	for i := range recs {
		if recs[i].Layer <= 2 && recs[i].Slot == slotLookout {
			recs[i].Weapon = 3
		}
	}
	return assets.NewODB(recs)
}

// lookoutWorld finds a save with a finished Look-out tower and loads it
// with the given table; it returns the tower.
func lookoutWorld(t *testing.T, arm bool) (*World, uint16, string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("SAVEGAME.%03d", i)
		if _, err := os.Stat(filepath.Join(testdata.EN(), "Savegames", name)); err != nil {
			continue
		}
		s, tables, odb := researchFixture(t, name)
		for _, e := range s.Entities {
			if !e.Active || e.Kind != 1 || e.Slot != slotLookout || e.BuildingState != assets.BuildingFinished {
				continue
			}
			if arm {
				odb = armedLookouts(odb)
			}
			w := NewWorld(s, testTiles(t))
			w.SetResearchTables(tables, odb)
			w.SetWeapons(loadWeapons(t))
			return w, e.ID, name
		}
	}
	t.Skip("no save with a finished Look-out tower")
	return nil, 0, ""
}

// placeForeign moves a foreign unit onto a free cell the tower reaches.
func placeForeign(t *testing.T, w *World, tower uint16) uint16 {
	t.Helper()
	b := w.entity(tower)
	wp := w.weaponOf(b)
	var target uint16
	for _, id := range w.order {
		if e := w.entity(id); e != nil && e.Kind == 0 && e.Layer != b.Layer && e.Layer <= 2 && e.Slot != slotDiplomat {
			target = id
			break
		}
	}
	if target == 0 {
		t.Fatal("no foreign unit")
	}
	w.retire(target)
	n := w.n()
	e, u := w.entity(target), w.units[target]
	for d := 3; d <= 9; d++ {
		for _, p := range []Point{{b.X + d, b.Y}, {b.X - d, b.Y}, {b.X, b.Y + d}, {b.X, b.Y - d}} {
			p = Point{wrap(p.X, n), wrap(p.Y, n)}
			if w.cellAt(p.X, p.Y).Entity != assets.EmptyEntity || w.cellFlags(p.X, p.Y)&pathMask != 0 {
				continue
			}
			old := wrap(e.Y, n)*n + wrap(e.X, n)
			w.save.Cells[old].Entity, w.occ[old] = assets.EmptyEntity, assets.EmptyEntity
			e.X, e.Y, u.X, u.Y = p.X, p.Y, p.X, p.Y
			w.save.Cells[p.Y*n+p.X].Entity, w.occ[p.Y*n+p.X] = target, target
			if wp == nil || w.lineOfFire(wp, Point{b.X, b.Y}, e, true, towerBonus(wp)) {
				return target
			}
		}
	}
	t.Fatal("no free cell in the tower's reach")
	return 0
}

// TestArmedBuildingShoots: a Look-out tower with a pack bow gets its tower
// fire on the first step and shoots a foreign unit (relation none) in
// reach, which loses HP; a save written while the shot runs reloads and
// writes the same file. Without the pack the tower never fires.
func TestArmedBuildingShoots(t *testing.T) {
	w, tower, name := lookoutWorld(t, true)
	target := placeForeign(t, w, tower)
	sh := 0
	w.OnBuildingShot = func(b uint16, weapon int32) {
		if b == tower && weapon == 3 {
			sh++
		}
	}
	hp := w.entity(target).HP
	w.Update(TickSeconds)
	if w.towers[tower] == nil {
		t.Fatalf("%s: tower %d has no tower fire after the first step", name, tower)
	}
	for i := 0; i < 400 && (sh == 0 || w.entity(target).HP == hp); i++ {
		w.Update(TickSeconds)
	}
	if sh == 0 {
		t.Fatalf("%s: tower %d never fired", name, tower)
	}
	if e := w.entity(target); e.Active && e.HP >= hp {
		t.Fatalf("%s: the target kept its HP %d", name, e.HP)
	}
	for i := 0; i < 100 && w.towerShots[tower] == nil && w.entity(target).Active; i++ {
		w.Update(TickSeconds)
	}
	t.Logf("%s: tower %d, target %d HP %d -> %d, %d shots", name, tower, target, hp, w.entity(target).HP, sh)
	if w.towerShots[tower] == nil {
		t.Logf("no shot running to save (the target is gone)")
	} else {
		b, err := w.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "SAVEGAME.ARM")
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		_, tables, odb := researchFixture(t, name)
		odb = armedLookouts(odb)
		again, err := assets.LoadSavegameODB(path, odb)
		if err != nil {
			t.Fatal(err)
		}
		w2 := NewWorld(again, testTiles(t))
		w2.SetResearchTables(tables, odb)
		w2.SetWeapons(loadWeapons(t))
		if w2.towerShots[tower] == nil || w2.towers[tower] == nil {
			t.Errorf("reloaded: tower shot %v, tower fire %v", w2.towerShots[tower] != nil, w2.towers[tower] != nil)
		}
		b2, err := w2.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, b2) {
			t.Errorf("reloaded save writes differently (first diff 0x%x)", firstDiff(b, b2))
		}
	}

	plain, tower2, _ := lookoutWorld(t, false)
	placeForeign(t, plain, tower2)
	for i := 0; i < 100; i++ {
		plain.Update(TickSeconds)
	}
	if plain.towers[tower2] != nil || plain.towerShots[tower2] != nil {
		t.Fatal("an unarmed Look-out tower fires")
	}
}
