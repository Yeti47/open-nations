package sim

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// Custom slots of the offices records below (one counter across layers).
const (
	testClerk  = 256
	testOffice = 257
)

// withOffice is odb plus the offices pack's records for faction layer:
// a standalone Scholar clone (the Clerk) and a standalone Bank clone (the
// Office) whose resident is the Clerk.
func withOffice(odb *assets.ODB, layer int) *assets.ODB {
	recs := odb.Objects()
	scholar, _ := odb.At(layer, slotScholar)
	bank, _ := odb.At(layer, SlotBank)
	clerk := scholar
	clerk.Slot, clerk.Custom, clerk.Role, clerk.Extends, clerk.Standalone = testClerk, true, slotScholar, slotScholar, true
	clerk.Upkeep, clerk.Name = 30, "Clerk"
	office := bank
	office.Slot, office.Custom, office.Role, office.Extends, office.Standalone = testOffice, true, SlotBank, SlotBank, true
	office.ResidentSlot, office.ResearchID, office.Rows, office.Cols = testClerk, -1, 2, 2
	office.DoorDX, office.DoorDY, office.MaxHP, office.Upkeep, office.Name = 1, -1, 300, 2, "Office"
	return assets.NewODB(append(recs, clerk, office))
}

// officeWorld finds a save with a founded active city that has a finished
// Town hall and no Bank, loads it with the offices records of its owner's
// faction and places an Office near the Town hall.
func officeWorld(t *testing.T) (w *World, p *assets.PlayerState, c *assets.CityState, office uint16) {
	t.Helper()
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("SAVEGAME.%03d", i)
		if _, err := os.Stat(filepath.Join(testdata.EN(), "Savegames", name)); err != nil {
			continue
		}
		s, tables, odb := researchFixture(t, name)
		for pi := range s.Players {
			p := &s.Players[pi]
			c, ok := p.ActiveCity()
			if !ok || !c.Founded || !s.SlotFinished(c, assets.SlotTownHall) || len(c.Slot(SlotBank)) != 0 {
				continue
			}
			th, _ := s.EntityByID(uint16(c.Slot(assets.SlotTownHall)[0]))
			w := NewWorld(s, testTiles(t))
			w.SetResearchTables(tables, withOffice(odb, int(p.ID)))
			for _, d := range rings(14) {
				if id, ok := w.PlaceBuilding(int(p.ID), testOffice, th.X+d.X, th.Y+d.Y); ok {
					return w, p, c, id
				}
			}
		}
	}
	t.Skip("no save with a Town hall, no Bank and room for an Office")
	return nil, nil, nil, 0
}

// TestPackResidentStaffsOffice: a pack building whose resident is a
// standalone pack unit asks for that unit when its site completes; the
// dispatcher sends the Clerk, not a closer Scholar, and the Office becomes
// finished with the Clerk inside. The standalone Office is not the city's
// Bank (no x1.5 income), and the Clerk is no Scholar for other buildings.
func TestPackResidentStaffsOffice(t *testing.T) {
	w, p, c, id := officeWorld(t)
	office := w.entity(id)
	obj, _ := w.object(office.Layer, office.Slot)
	if q := w.sites[id]; q != nil {
		w.completeOrder(q, office, obj)
	} else {
		t.Fatal("the placed Office has no construction queue")
	}
	office = w.entity(id)
	if office.BuildingState != assets.BuildingInactive {
		t.Fatalf("completed Office state %d, want inactive until its resident comes", office.BuildingState)
	}
	charges := c.StandingCharges

	// A Scholar right at the door, the Clerk farther away.
	spawnNear := func(slot, from int) uint16 {
		for _, d := range rings(16)[from:] {
			if u, ok := w.ScriptSpawnUnit(p.ID, c.ID, slot, office.X+d.X, office.Y+d.Y); ok {
				return u
			}
		}
		t.Fatalf("no cell for slot %d", slot)
		return 0
	}
	scholar := spawnNear(slotScholar, 9)
	clerk := spawnNear(testClerk, 120)
	income := PeekFinance(w.save, p, c).Income // the spawned units are residents
	for _, u := range w.roleList(c, slotScholar) {
		if uint16(u) == clerk {
			t.Fatal("the standalone Clerk is in the city's Scholar list")
		}
	}
	lab, _ := w.object(int(p.ID), assets.SlotLaboratory)
	if w.isResident(testClerk, lab) || !w.isResident(testClerk, obj) || w.isResident(slotScholar, obj) {
		t.Fatal("isResident: the Clerk must fill only the Office, the Scholar only its own buildings")
	}

	for i := 0; i < 4000; i++ {
		w.Step()
		if b := w.entity(id); b.BuildingState == assets.BuildingFinished {
			break
		}
	}
	office = w.entity(id)
	if office.BuildingState != assets.BuildingFinished {
		t.Fatalf("Office state %d after 4000 ticks, occupants %v", office.BuildingState, office.Occupants)
	}
	inside := map[uint32]bool{}
	for _, o := range office.Occupants {
		inside[o] = true
	}
	if !inside[uint32(clerk)] || inside[uint32(scholar)] {
		t.Fatalf("occupants %v: want the Clerk %d, not the Scholar %d", office.Occupants, clerk, scholar)
	}
	if got := c.StandingCharges; got != charges+obj.Upkeep {
		t.Errorf("standing charges %d, want %d + %d", got, charges, obj.Upkeep)
	}
	if got := PeekFinance(w.save, p, c).Income; got != income {
		t.Errorf("income %d with the Office, %d before: a standalone Bank clone counted as the Bank", got, income)
	}
}

// TestPackUniqueFlag: the Office inherits the Bank's one-per-city flag,
// counted on its own (it is standalone), and a pack's unique: false
// (clearing the flag) lets a city place a second one.
func TestPackUniqueFlag(t *testing.T) {
	w, p, c, _ := officeWorld(t)
	if s := w.BuildStatus(p, c, SlotBank); s == BuildUnique {
		t.Error("a standalone Office blocks the city's Bank")
	}
	obj, _ := w.object(int(p.ID), testOffice)
	if obj.Flags&assets.FlagUnique == 0 {
		t.Skip("the Bank is not unique in this install")
	}
	if s := w.BuildStatus(p, c, testOffice); s != BuildUnique {
		t.Fatalf("second unique Office: status %d, want %d", s, BuildUnique)
	}
	recs := w.roles.Objects()
	for i := range recs {
		if recs[i].Slot == testOffice {
			recs[i].Flags &^= assets.FlagUnique
		}
	}
	w.SetResearchTables(w.idb, assets.NewODB(recs))
	if s := w.BuildStatus(p, c, testOffice); s == BuildUnique {
		t.Fatal("unique: false still refuses a second Office")
	}
	th, _ := w.save.EntityByID(uint16(c.Slot(assets.SlotTownHall)[0]))
	for _, d := range rings(20) {
		if _, ok := w.PlaceBuilding(int(p.ID), testOffice, th.X+d.X, th.Y+d.Y); ok {
			if n := len(c.Slot(testOffice)); n != 2 {
				t.Fatalf("%d Offices listed, want 2", n)
			}
			return
		}
	}
	t.Fatal("no cell for a second Office")
}

// rings lists the offsets of square rings 0..n around a cell, ring by ring.
func rings(n int) []Point {
	out := []Point{{0, 0}}
	for r := 1; r <= n; r++ {
		for dx := -r; dx <= r; dx++ {
			for dy := -r; dy <= r; dy++ {
				if max(dx, -dx, dy, -dy) == r {
					out = append(out, Point{dx, dy})
				}
			}
		}
	}
	return out
}
