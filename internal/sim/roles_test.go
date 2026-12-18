package sim

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/pack"
)

// cloneODB is odb plus content-pack clones: each pair is (custom slot,
// the original slot of layer 0 it extends).
func cloneODB(t *testing.T, odb *assets.ODB, clones ...[2]int) *assets.ODB {
	t.Helper()
	recs := odb.Objects()
	for _, c := range clones {
		base, ok := odb.At(0, c[1])
		if !ok {
			t.Fatalf("no object 0/%d", c[1])
		}
		o := base
		o.Slot, o.Custom, o.Role, o.Extends, o.Name = c[0], true, c[1], c[1], "Clone"
		recs = append(recs, o)
	}
	return assets.NewODB(recs)
}

// TestCloneBehavesLikeBase: a pack's Storehouse and Transporter clones are
// stored under their own slots but counted, fetched and dispatched as
// their roles; the World saves, the sidecar data restores the custom-slot
// lists, the reloaded save decodes the custom-slot entities, and the
// World keeps running with them.
func TestCloneBehavesLikeBase(t *testing.T) {
	const bigStore, porter = 256, 257
	s, tables, odb := researchFixture(t, "SAVEGAME.095")
	odb = cloneODB(t, odb, [2]int{bigStore, slotStorehouse}, [2]int{porter, SlotTransporter})
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, _ := s.PlayerByID(0)
	c, ok := p.ActiveCity()
	if !ok {
		t.Fatal("095: no active city")
	}

	if w.role(bigStore) != slotStorehouse || w.role(porter) != SlotTransporter || w.role(slotStorehouse) != slotStorehouse {
		t.Fatal("roles")
	}
	stores := w.roleCount(c, slotStorehouse)
	th := w.entity(uint16(c.BuildingSlots[slotTownHall][0]))
	at, ok := w.spiralSearch(Point{th.X, th.Y}, 14, func(x, y int) bool { return !w.PlacementBlocked(0, bigStore, x, y) })
	if !ok {
		t.Fatal("no free cell for the clone")
	}
	site, ok := w.PlaceBuilding(0, bigStore, at.X, at.Y)
	if !ok {
		t.Fatal("PlaceBuilding refused the clone")
	}
	if !slices.Contains(c.Slot(bigStore), uint32(site)) || slices.Contains(c.BuildingSlots[slotStorehouse], uint32(site)) {
		t.Errorf("stored under %v / %v", c.Slot(bigStore), c.BuildingSlots[slotStorehouse])
	}
	if w.roleCount(c, slotStorehouse) != stores+1 || !slices.Contains(w.roleList(c, slotStorehouse), uint32(site)) {
		t.Errorf("role union of the Storehouse misses the clone")
	}

	// A Transporter becomes a porter (as a training conversion would).
	trs := c.BuildingSlots[SlotTransporter]
	if len(trs) == 0 {
		t.Fatal("no Transporter")
	}
	unit := uint16(trs[len(trs)-1])
	idle := IdleTransporters(s, p, c)
	w.convert(unit, porter)
	if u := w.entity(unit); u.Slot != porter || w.roleOf(u) != SlotTransporter {
		t.Fatalf("convert: slot %d", u.Slot)
	}
	if !slices.Contains(c.Slot(porter), uint32(unit)) || w.roleCount(c, SlotTransporter) != len(trs) {
		t.Errorf("porter storage %v, union %d of %d", c.Slot(porter), w.roleCount(c, SlotTransporter), len(trs))
	}
	if got := IdleTransporters(s, p, c); got != idle {
		t.Errorf("idle Transporters %d, was %d", got, idle)
	}

	for range 300 {
		w.Update(0.095)
	}

	b, err := w.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	ext := pack.CaptureExtension(w.Savegame())
	if ext == nil {
		t.Fatal("no extension data")
	}
	s2, err := assets.ParseSavegameODB("clone", b, odb)
	if err != nil {
		t.Fatal(err)
	}
	if err := ext.Apply(s2); err != nil {
		t.Fatal(err)
	}
	p2, _ := s2.PlayerByID(0)
	c2, _ := p2.CityByID(c.ID)
	if !slices.Equal(c2.Slot(porter), c.Slot(porter)) || !slices.Equal(c2.Slot(bigStore), c.Slot(bigStore)) {
		t.Errorf("custom lists %v %v, want %v %v", c2.Slot(porter), c2.Slot(bigStore), c.Slot(porter), c.Slot(bigStore))
	}
	if e, ok := s2.EntityByID(unit); !ok || e.Slot != porter || !e.BodyDecoded {
		t.Errorf("reloaded porter %+v", e)
	}
	w2 := NewWorld(s2, testTiles(t))
	w2.SetResearchTables(tables, odb)
	for range 300 {
		w2.Update(0.095)
	}
	if b2, err := w2.Marshal(); err != nil || len(b2) == 0 {
		t.Errorf("reloaded world does not save: %v", err)
	}
}

// TestSnapshotCarriesCustomData: the rejoin snapshot restores the
// custom-slot lists, training counts and pack research.
func TestSnapshotCarriesCustomData(t *testing.T) {
	const porter = 257
	s, tables, odb := researchFixture(t, "SAVEGAME.095")
	odb = cloneODB(t, odb, [2]int{porter, SlotTransporter})
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	p, _ := s.PlayerByID(0)
	c, _ := p.ActiveCity()
	unit := uint16(c.BuildingSlots[SlotTransporter][0])
	w.convert(unit, porter)
	c.AddTraining(porter, 2)
	*p.ResearchRef(260) = assets.ResearchEntry{Flag: 1, Progress: 12.5}
	snap, err := w.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	w2, err := LoadSnapshot(snap, SnapshotEnv{Tiles: testTiles(t), ODB: odb, IDB: tables})
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := w2.Savegame().PlayerByID(0)
	c2, _ := p2.CityByID(c.ID)
	if !slices.Equal(c2.Slot(porter), []uint32{uint32(unit)}) || c2.TrainingAt(porter) != 2 {
		t.Errorf("city %v %d", c2.Slot(porter), c2.TrainingAt(porter))
	}
	if e, _ := p2.ResearchOf(260); e.Flag != 1 || e.Progress != 12.5 {
		t.Errorf("research %+v", e)
	}
}

// TestRoleRouting is the census guard: the simulation, the UI and cmd/game
// compare no slot against a named slot and fetch no city list by a fixed
// index outside the reviewed sites, so a pack object behaves as its role.
// New code must use World.role / roleList, ODBObject.BehavesAs, ODB.Role
// or a CityState accessor.
func TestRoleRouting(t *testing.T) {
	compare := regexp.MustCompile(`\.Slot\s*(==|!=|<=|>=|<|>)\s*(slot[A-Z]\w*|Slot[A-Z]\w*|patrol\w+|tower\w+|0x[0-9A-Fa-f]+)\b|switch\s+\w+\.Slot\s*\{`)
	fetch := regexp.MustCompile(`BuildingSlots\[`)
	// Reviewed: mission placement creates original objects only, a new
	// city's own Town-hall site, and resources (never cloned).
	allowed := map[string]int{
		"dvm_place.go":     4, // .dvm units and the new city's Town hall
		"mission_start.go": 2, // the new AI city's Town hall
		"founding.go":      1, // the new city's own site
		"combat.go":        1, // the animal carcass sound (resources)
		"orders.go":        2, // the workable resource 26 (resources)
	}
	var files []string
	for _, dir := range []string{".", "../ui", "../../cmd/game"} {
		m, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		files = append(files, m...)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for i, line := range strings.Split(string(b), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if compare.MatchString(code) || fetch.MatchString(code) {
				n++
				if allowed[f] == 0 {
					t.Errorf("%s:%d: slot keyed without a role: %s", f, i+1, strings.TrimSpace(code))
				}
			}
		}
		if allowed[f] != 0 && n != allowed[f] {
			t.Errorf("%s: %d reviewed slot sites, the guard expects %d (review and update)", f, n, allowed[f])
		}
	}
}
