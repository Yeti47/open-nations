package sim

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestTowerFireRestores checks the saved 0x1C of 064/065: every
// garrisoned out-post holds one and its Archers stay idle while no
// hostile is in range.
func TestTowerFireRestores(t *testing.T) {
	for name, want := range map[string]int{"SAVEGAME.064": 4, "SAVEGAME.065": 1} {
		w := attackedWorld(t, name)
		if len(w.towers) != want {
			t.Fatalf("%s: %d tower fires, want %d", name, len(w.towers), want)
		}
		for i := 0; i < 100; i++ {
			w.Update(TickSeconds)
		}
		if len(w.towers) != want || len(w.towerShots) != 0 {
			t.Errorf("%s: %d tower fires, %d shots after 100 ticks", name, len(w.towers), len(w.towerShots))
		}
	}
}

// towerTarget puts a unit of another faction on a free cell the tower's
// Archers reach and returns it.
func towerTarget(t *testing.T, w *World, tower uint16) uint16 {
	t.Helper()
	b := w.entity(tower)
	archer := w.entity(uint16(b.Occupants[0]))
	wp := w.weaponOf(archer)
	if wp == nil {
		t.Fatal("archer without weapon")
	}
	var target uint16
	for _, id := range w.order {
		if e := w.entity(id); e != nil && e.Kind == 0 && e.Layer != b.Layer && e.Slot != slotDiplomat {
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
	for d := 6; d <= 9; d++ {
		for _, p := range []Point{{b.X + d, b.Y}, {b.X - d, b.Y}, {b.X, b.Y + d}, {b.X, b.Y - d}} {
			p = Point{wrap(p.X, n), wrap(p.Y, n)}
			if w.cellAt(p.X, p.Y).Entity != assets.EmptyEntity || w.cellFlags(p.X, p.Y)&pathMask != 0 {
				continue
			}
			old := wrap(e.Y, n)*n + wrap(e.X, n)
			w.save.Cells[old].Entity, w.occ[old] = assets.EmptyEntity, assets.EmptyEntity
			e.X, e.Y, u.X, u.Y = p.X, p.Y, p.X, p.Y
			w.save.Cells[p.Y*n+p.X].Entity, w.occ[p.Y*n+p.X] = target, target
			if !w.lineOfFire(wp, Point{b.X, b.Y}, e, true, towerBonus(wp)) {
				continue
			}
			return target
		}
	}
	t.Fatal("no free cell in the tower's reach")
	return 0
}

// TestTowerFiresOnIntruder: a foreign unit (relation none) next to a
// garrisoned out-post of 064 (its neighbour 1018 reaches it too) is shot
// at from inside within the 0x1C's
// 20-tick period; the shooter stays hidden, and a save written mid-shot
// reloads with the 0x1B and writes the same file again.
func TestTowerFiresOnIntruder(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.064")
	const tower = 1015
	target := towerTarget(t, w, tower)
	var shooter uint16
	for i := 0; i < 2*towerFireDelay+5 && shooter == 0; i++ {
		w.Update(TickSeconds)
		for u, ts := range w.towerShots {
			if ts.target == target {
				shooter = u
			}
		}
	}
	if shooter == 0 {
		t.Fatal("no tower shot started")
	}
	s := w.entity(shooter)
	if w.towers[uint16(s.Unit.Target)] == nil || w.units[shooter] != nil || s.Unit.Task != w.towerShots[shooter].task.ID {
		t.Fatalf("shooter %d: in %d, mover %v, task %d", shooter, s.Unit.Target, w.units[shooter] != nil, s.Unit.Task)
	}
	before := w.combatOf(shooter).lastShot
	for i := 0; i < 60 && w.combatOf(shooter).lastShot == before; i++ {
		w.Update(TickSeconds)
	}
	if w.combatOf(shooter).lastShot == before {
		t.Fatal("the shooter never fired")
	}
	if len(w.towerShots) == 0 {
		t.Skip("target out of reach after the first shot")
	}
	b, err := w.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "SAVEGAME.TWR")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	_, tables, odb := researchFixture(t, "SAVEGAME.064")
	again, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	w2 := NewWorld(again, testTiles(t))
	w2.SetResearchTables(tables, odb)
	w2.SetWeapons(loadWeapons(t))
	if len(w2.towerShots) != len(w.towerShots) || w2.towers[tower] == nil {
		t.Errorf("reloaded %d tower shots (want %d), tower fire %v", len(w2.towerShots), len(w.towerShots), w2.towers[tower] != nil)
	}
	b2, err := w2.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, b2) {
		t.Errorf("reloaded save writes differently (first diff 0x%x)", firstDiff(b, b2))
	}
}
