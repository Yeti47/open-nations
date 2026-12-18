package sim

import (
	"bytes"
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func TestPerPlayerFogLifecycle(t *testing.T) {
	s := &assets.Savegame{N: 32, Cells: make([]assets.Cell, 32*32),
		Raw: assets.SaveRaw{Minimap: assets.MinimapState{Side: 8, Cells: make([]byte, 2*8*8)}}}
	for i := range s.Cells {
		s.Cells[i] = assets.Cell{Entity: assets.EmptyEntity, Height: 128}
	}
	s.Cells[0].Fog = 0x4D01 // local viewer count and unrelated road flag
	before := slices.Clone(s.Cells)
	s.Entities = []assets.Entity{
		{ID: 1, Kind: 0, Layer: 1, Slot: SlotTransporter, X: 0, Y: 0, Active: true, HasArt: true},
		{ID: 2, Kind: 0, Layer: 1, Slot: SlotTransporter, X: 0, Y: 31, Active: true, HasArt: true},
		{ID: 3, Kind: 0, Layer: 2, Slot: SlotTransporter, X: 15, Y: 15, Active: true,
			Unit: assets.UnitState{Workplace: -1, Target: -1, Task: -1}}, // indoors
		{ID: 4, Kind: 1, Layer: 1, Slot: slotTownHall, X: 20, Y: 20, Active: true, HasArt: true, BuildingState: assets.BuildingConstructing},
	}
	for _, e := range s.Entities {
		if e.HasArt {
			s.Cells[e.Y*s.N+e.X].Entity = e.ID
		}
	}
	w := NewWorld(s, nil)
	_, _, odb := researchFixture(t, "SAVEGAME.034")
	w.SetResearchTables(nil, odb)
	w.SetResearchTables(nil, odb) // attaching the same table twice is not another reveal
	if got := w.FogAt(1, -1, 0); got != 0x202 {
		t.Fatalf("wrapped foreign overlap = %#x, want 0x202", got)
	}
	if w.FogAt(2, 15, 15) != 0 || w.FogAt(1, 20, 20) != 0 || w.FogAt(0, 0, 0) != 0x4D00 {
		t.Fatal("indoor unit, site or foreign plane changed the wrong fog")
	}
	w.hop(w.Unit(1), Point{1, 0}, 1, 0)
	if got := w.FogAt(1, 0, 0); got != 0x202 {
		t.Fatalf("hop left %x at the overlap", got)
	}
	w.hide(1)
	if got := w.FogAt(1, 0, 0); got != 0x102 {
		t.Fatalf("first hide left %#x in the overlap", got)
	}
	w.hide(2)
	if got := w.FogAt(1, 0, 0); got != fogExplored {
		t.Fatalf("last hide left %#x, want explored-only", got)
	}
	w.place(3, Point{15, 15}, 128)
	if w.FogAt(2, 15, 15) != 0x102 || w.FogAt(1, 15, 15) != 0 {
		t.Fatal("leaving a building did not reveal only the unit owner's plane")
	}
	if w.placementFlagsFor(2, 15, 15, 1, 1, -1, cellHidden) != 0 ||
		w.placementFlagsFor(0, 15, 15, 1, 1, -1, cellHidden) != cellHidden {
		t.Fatal("placement visibility did not use the acting faction")
	}
	w.killUnit(3)
	if got := w.FogAt(2, 15, 15); got != fogExplored {
		t.Fatalf("death left fog %#x, want explored-only", got)
	}
	for i, c := range s.Cells {
		if c.Fog&fogMask != before[i].Fog&fogMask || c.Fog&1 != before[i].Fog&1 {
			t.Fatalf("foreign sight changed the saved local visibility or roads at cell %d", i)
		}
	}
	if !bytes.Equal(s.Raw.Minimap.Cells, make([]byte, 2*8*8)) {
		t.Fatal("foreign sight changed the saved minimap")
	}
}

func TestForeignRelationFog(t *testing.T) {
	_, _, odb := researchFixture(t, "SAVEGAME.034")
	s := &assets.Savegame{N: 64, Cells: make([]assets.Cell, 64*64),
		Relations: assets.Relations{Pairs: []assets.Relation{{A: 0, B: 1}, {A: 0, B: 2}, {A: 1, B: 2}}},
		Entities: []assets.Entity{
			{ID: 1, Kind: 1, Layer: 1, Slot: slotMarket, X: 8, Y: 8, Active: true, HasArt: true, BuildingState: assets.BuildingFinished, DisplayActive: true},
			{ID: 2, Kind: 1, Layer: 2, Slot: slotEmbassy, X: 40, Y: 40, Active: true, HasArt: true, BuildingState: assets.BuildingFinished, DisplayActive: true},
		}}
	w := NewWorld(s, nil)
	w.SetResearchTables(nil, odb)
	check := func(viewer, x, y int, want uint16) {
		t.Helper()
		if got := w.FogAt(viewer, x, y); got != want {
			t.Fatalf("viewer %d (%d,%d): %#x, want %#x", viewer, x, y, got, want)
		}
	}
	check(1, 8, 8, 0x102)
	check(2, 40, 40, 0x102)
	check(1, 40, 40, 0)
	check(2, 8, 8, 0)
	w.setRelation(1, 2, 1)
	check(1, 40, 40, 0x102)
	check(2, 8, 8, 0)
	w.setRelation(2, 1, 3)
	w.setRelation(1, 2, 3)
	check(1, 40, 40, 0x102)
	check(2, 8, 8, 0x102)
	w.deactivateDisplay(w.entity(1))
	check(1, 8, 8, fogExplored)
	check(2, 8, 8, fogExplored)
	w.activateDisplay(1)
	w.setRelation(1, 2, 0)
	check(1, 8, 8, 0x102)
	check(2, 8, 8, fogExplored)
	check(1, 40, 40, fogExplored)
	check(0, 8, 8, 0)
	check(0, 40, 40, 0)
}

func TestRestoredFogKeepsLocalSave(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.031")
	w := NewWorld(s, testTiles(t))
	before, err := w.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	w.SetResearchTables(tables, odb)
	after, err := w.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("seeding private planes changed the serialized save")
	}
	seen := false
	for _, e := range s.Entities {
		if e.Kind == 0 && e.HasArt && e.Active && int32(e.Layer) != s.LocalFaction {
			if o, ok := odb.At(e.Layer, e.Slot); ok && o.Radius > 0 {
				seen = true
				if w.FogAt(e.Layer, e.X, e.Y)>>8 == 0 {
					t.Fatalf("outdoor foreign unit %d has no sight after reload", e.ID)
				}
			}
		}
	}
	if !seen {
		t.Fatal("SAVEGAME.031 has no foreign viewer fixture")
	}
}
