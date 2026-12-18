package sim

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func TestDemolishBuilding071(t *testing.T) {
	sg, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(sg, testTiles(t))
	w.SetResearchTables(tables, odb)

	var target uint16
	var owner int32
	for _, e := range sg.Entities {
		if e.Active && e.Kind == 1 && e.Slot != slotTownHall && e.BuildingState == assets.BuildingFinished {
			target, owner = e.ID, e.Owner
			break
		}
	}
	if target == 0 {
		t.Fatal("no non-townhall finished building found")
	}
	if w.DemolishBuilding(target, owner+1) {
		t.Fatal("DemolishBuilding succeeded for wrong owner")
	}
	if !w.DemolishBuilding(target, owner) {
		t.Fatal("DemolishBuilding failed")
	}
	b := w.entity(target)
	if b == nil || b.Active || b.Anim.Group != 0 {
		t.Fatalf("after demolish start: %+v, want inactive and Anim.Group=0", b)
	}
	if w.collapses[target] == nil {
		t.Fatal("expected collapse task 0x25")
	}
	for i := 0; i < 600 && w.collapses[target] != nil; i++ {
		w.Update(TickSeconds)
	}
	b = w.entity(target)
	if w.collapses[target] != nil || b == nil || b.Active || b.HasArt {
		t.Fatalf("building %d did not finish collapsing: collapse=%v entity=%+v", target, w.collapses[target] != nil, b)
	}
}

func TestRepairBuilding071(t *testing.T) {
	sg, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(sg, testTiles(t))
	w.SetResearchTables(tables, odb)

	var target uint16
	var owner int32
	for _, e := range sg.Entities {
		if e.Active && e.Kind == 1 && e.BuildingState == assets.BuildingFinished {
			target, owner = e.ID, e.Owner
			break
		}
	}
	if target == 0 {
		t.Fatal("no finished building found")
	}
	if w.RepairBuilding(target, owner) {
		t.Fatal("RepairBuilding succeeded at full HP")
	}
	b := w.entity(target)
	obj, _ := odb.At(b.Layer, b.Slot)
	b.HP = obj.MaxHP - 20
	if !w.RepairBuilding(target, owner) {
		t.Fatal("RepairBuilding failed on damaged building")
	}
	p, c, _ := w.ownerCity(b)
	d := w.dispatchers[cityKey{p.ID, c.ID}]
	if d == nil || len(d.requests) == 0 {
		t.Fatal("expected Master-builder request in dispatcher")
	}
	last := d.requests[len(d.requests)-1]
	if last != [2]int32{slotBuilder, int32(target)} {
		t.Fatalf("last request = %v, want [%d %d]", last, slotBuilder, target)
	}
}

func TestDeactivateBuildingResidentInsideAndOutside(t *testing.T) {
	sg, tables, odb := researchFixture(t, "SAVEGAME.037")
	w := NewWorld(sg, testTiles(t))
	w.SetResearchTables(tables, odb)

	b := w.entity(1400)
	if b == nil || b.Resident != 1376 || b.BuildingState != assets.BuildingFinished {
		t.Fatal("037: Maggot culturing 1400 with resident 1376 expected")
	}
	if !w.DeactivateBuilding(1400, b.Owner) {
		t.Fatal("DeactivateBuilding failed for staffed building")
	}
	if !w.BuildingDeactivating(1400) {
		t.Fatal("expected BuildingDeactivating while resident is leaving")
	}
	for i := 0; i < 200 && w.entity(1400).BuildingState != assets.BuildingInactive; i++ {
		w.Update(TickSeconds)
	}
	b = w.entity(1400)
	if b.BuildingState != assets.BuildingInactive || b.Resident != -1 {
		t.Fatalf("after resident exit: state=%d resident=%d, want inactive/-1", b.BuildingState, b.Resident)
	}

	// Test outside-resident branch directly (e.g. resident outside with an active task).
	var outsideBuilding uint16
	var outsideOwner int32
	var outsideRes uint16
	for _, e := range sg.Entities {
		if !e.Active || e.Kind != 1 || e.BuildingState != assets.BuildingFinished {
			continue
		}
		obj, ok := odb.At(e.Layer, e.Slot)
		if !ok || obj.Slot == slotTownHall || obj.ResidentSlot == -1 || e.Resident == -1 {
			continue
		}
		if e.ID != 1400 {
			outsideBuilding = e.ID
			outsideOwner = e.Owner
			outsideRes = uint16(e.Resident)
			break
		}
	}
	if outsideBuilding == 0 {
		t.Skip("no second staffed building in 037")
	}
	b2 := w.entity(outsideBuilding)
	b2.Occupants = nil
	if !w.DeactivateBuilding(outsideBuilding, outsideOwner) {
		t.Fatal("DeactivateBuilding failed for outside-resident branch")
	}
	if b2.BuildingState != assets.BuildingInactive || b2.Resident != -1 {
		t.Fatalf("outside branch: state=%d resident=%d, want inactive/-1", b2.BuildingState, b2.Resident)
	}
	if r := w.entity(outsideRes); r != nil && r.Unit.Task != -1 {
		t.Fatalf("resident %d task = %d, want -1", outsideRes, r.Unit.Task)
	}
}

func TestToggleConstructionPause071(t *testing.T) {
	sg, tables, odb := researchFixture(t, "SAVEGAME.071")
	w := NewWorld(sg, testTiles(t))
	w.SetResearchTables(tables, odb)

	var siteID uint16
	var owner int32
	for _, e := range sg.Entities {
		if e.Active && e.Kind == 1 && e.BuildingState == assets.BuildingConstructing {
			if st, ok := w.ConstructionInfo(e.ID); ok && !st.Paused {
				siteID, owner = e.ID, e.Owner
				break
			}
		}
	}
	if siteID == 0 {
		t.Fatal("no active construction site found")
	}
	site := w.entity(siteID)
	p, c, _ := w.ownerCity(site)
	q := w.sites[siteID]
	// Seed a builder and a wanted delivery job to test cleanup on pause.
	if len(q.builders) == 0 {
		for _, u := range sg.Entities {
			if u.Active && u.Kind == 0 && u.Owner == owner && u.Slot == slotBuilder {
				w.StartBuild(u.ID, siteID)
				break
			}
		}
	}
	site.Wanted = []uint32{1}
	w.postJob(site, 1, 1)

	if !w.ToggleConstructionPause(siteID, owner) {
		t.Fatal("ToggleConstructionPause (pause) failed")
	}
	st, ok := w.ConstructionInfo(siteID)
	if !ok || !st.Paused {
		t.Fatalf("after pause: ConstructionInfo = (%+v, %v), want Paused=true", st, ok)
	}
	if len(q.builders) != 0 || len(site.Wanted) != 0 {
		t.Fatalf("after pause: builders=%d wanted=%d, want 0/0", len(q.builders), len(site.Wanted))
	}
	if d := w.dispatchers[cityKey{p.ID, c.ID}]; d != nil {
		for k, list := range d.jobs {
			for _, id := range list {
				if id == uint32(siteID) {
					t.Fatalf("job list %d still contains paused site %d", k, siteID)
				}
			}
		}
	}

	if !w.ToggleConstructionPause(siteID, owner) {
		t.Fatal("ToggleConstructionPause (resume) failed")
	}
	st, ok = w.ConstructionInfo(siteID)
	if !ok || st.Paused {
		t.Fatalf("after resume: ConstructionInfo = (%+v, %v), want Paused=false", st, ok)
	}
	if len(site.Wanted) == 0 {
		t.Fatal("expected resume to re-post missing wanted resources")
	}
	d := w.dispatchers[cityKey{p.ID, c.ID}]
	if d == nil || len(d.requests) == 0 {
		t.Fatal("expected resume to post Master-builder request")
	}
}

func TestRenameCity000(t *testing.T) {
	sg, tables, odb := researchFixture(t, "SAVEGAME.000")
	w := NewWorld(sg, testTiles(t))
	w.SetResearchTables(tables, odb)

	var thID, otherID uint16
	var owner int32
	for _, e := range sg.Entities {
		if !e.Active || e.Kind != 1 || e.BuildingState == assets.BuildingConstructing {
			continue
		}
		if e.Slot == slotTownHall && thID == 0 {
			thID, owner = e.ID, e.Owner
		} else if e.Slot != slotTownHall && e.Owner == owner && otherID == 0 {
			otherID = e.ID
		}
	}
	if thID == 0 || otherID == 0 {
		t.Fatalf("missing test buildings: th=%d other=%d", thID, otherID)
	}
	if w.RenameCity(thID, owner+1, "BadOwner") {
		t.Fatal("RenameCity succeeded for wrong owner")
	}
	if w.RenameCity(otherID, owner, "NotTownHall") {
		t.Fatal("RenameCity succeeded on non-Town-hall building")
	}

	refreshes := 0
	w.OnPanelRefresh = func(int32) { refreshes++ }
	_, c, _ := w.ownerCity(w.entity(thID))
	origName := c.Name

	// Empty name keeps the existing city name.
	if !w.RenameCity(thID, owner, "") || c.Name != origName {
		t.Fatalf("empty RenameCity changed name %q -> %q", origName, c.Name)
	}
	// Longer than 12 bytes truncates to MaxCityNameLen.
	if !w.RenameCity(thID, owner, "VeryLongCityName") || c.Name != "VeryLongCity" {
		t.Fatalf("RenameCity = %q, want %q", c.Name, "VeryLongCity")
	}
	if refreshes != 2 {
		t.Fatalf("OnPanelRefresh count = %d, want 2", refreshes)
	}
	raw, err := w.Marshal()
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	savePath := filepath.Join(t.TempDir(), "SAVEGAME.OUT")
	if err := os.WriteFile(savePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatalf("LoadSavegameODB: %v", err)
	}
	th2, _ := reloaded.EntityByID(thID)
	var gotName string
	for _, pl := range reloaded.Players {
		if pl.ID == th2.Owner {
			for _, ci := range pl.Cities {
				if ci.ID == c.ID {
					gotName = ci.Name
				}
			}
		}
	}
	if gotName != "VeryLongCity" {
		t.Fatalf("reloaded city name = %q, want %q", gotName, "VeryLongCity")
	}
}
