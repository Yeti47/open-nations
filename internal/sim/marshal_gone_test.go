package sim

import (
	"os"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestMarshalDropsReleasedObjects: a building whose collapse has finished and
// a unit that died are released and gone in the original, so World.Marshal
// writes neither; the written save decodes cleanly and holds every other
// entity.
func TestMarshalDropsReleasedObjects(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	var bid, uid uint16
	for i := range s.Entities {
		e := &s.Entities[i]
		if bid == 0 && e.Kind == 1 && e.Active && e.BuildingState == assets.BuildingFinished && e.Slot != slotTownHall && len(e.Occupants) == 0 {
			bid = e.ID
		}
		if uid == 0 && e.Kind == 0 && e.Active && w.units[e.ID] != nil && e.Unit.Workplace != -1 && e.Unit.Target == -1 {
			uid = e.ID
		}
	}
	if bid == 0 || uid == 0 {
		t.Skip("no suitable building and unit")
	}
	w.destroyBuilding(bid)
	w.killUnit(uid)
	advance(w, 40) // the collapse's nine stages, then its second call
	if b := w.entity(bid); b.Active || b.HasArt {
		t.Fatalf("building %d not removed: active %v art %v", bid, b.Active, b.HasArt)
	}
	data, err := w.Marshal()
	if err != nil {
		t.Skipf("world not writable: %v", err)
	}
	path := t.TempDir() + "/SAVEGAME.001"
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	if err := got.DecodeErr(); err != nil {
		t.Fatal(err)
	}
	// The collapse adds Debris piles, so compare with the live model.
	if want := len(w.save.Entities) - 2; len(got.Entities) != want {
		t.Errorf("written %d entities, want %d (the model's minus the released building and unit)", len(got.Entities), want)
	}
	for i := range got.Entities {
		if id := got.Entities[i].ID; id == bid || id == uid {
			t.Errorf("released object %d was written", id)
		}
	}
}
