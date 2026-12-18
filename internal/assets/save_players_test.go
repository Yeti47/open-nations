package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestSavegamePlayersAndCities(t *testing.T) {
	dir := saveDir(t)
	odb, err := LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}

	paths, err := filepath.Glob(filepath.Join(dir, "SAVEGAME.*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			s, err := LoadSavegameODB(path, odb)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Players) == 0 {
				t.Fatalf("%s: decoded 0 players", path)
			}
			// is the next city id: above every live city's +0x24.
			for _, p := range s.Players {
				for _, c := range p.Cities {
					if uint32(c.ID) >= s.NextCityID {
						t.Fatalf("%s: city id %d >= next city id %d", path, c.ID, s.NextCityID)
					}
				}
			}
		})
	}

	// Pin known values in SAVEGAME.000 (Amazons, Joyshire).
	s0, err := LoadSavegameODB(filepath.Join(dir, "SAVEGAME.000"), odb)
	if err != nil {
		t.Fatal(err)
	}
	p0, ok := s0.PlayerByID(0)
	if !ok {
		t.Fatalf("SAVEGAME.000: player 0 not found")
	}
	if p0.Name != "Spieler" || p0.Gold != 300 || len(p0.Cities) != 1 {
		t.Fatalf("SAVEGAME.000 player 0 = %+v", p0)
	}
	c0 := p0.Cities[0]
	if c0.Name != "Joyshire" || c0.Residents != 17 || c0.StorageCap != 25 || c0.ActiveResearch != -1 {
		t.Fatalf("SAVEGAME.000 city 0 = name=%q res=%d cap=%d research=%d",
			c0.Name, c0.Residents, c0.StorageCap, c0.ActiveResearch)
	}
	if !c0.HasBuildingSlot(40) {
		t.Fatalf("SAVEGAME.000 Joyshire missing Town hall in slot 40")
	}
	info, err := LoadInfoTable(testdata.EN("Data", "Amazons", "DV.idb"))
	if err != nil {
		t.Fatal(err)
	}
	if !p0.ResearchDone(0, info) || p0.ResearchDone(8, info) {
		t.Fatalf("SAVEGAME.000 research 0/8 done = %v/%v, want true/false",
			p0.ResearchDone(0, info), p0.ResearchDone(8, info))
	}

	// Pin known values in SAVEGAME.097 (Pimons, player 1 gold 321, 1 city).
	s97, err := LoadSavegameODB(filepath.Join(dir, "SAVEGAME.097"), odb)
	if err != nil {
		t.Fatal(err)
	}
	p1, ok := s97.PlayerByID(1)
	if !ok {
		t.Fatalf("SAVEGAME.097: player 1 not found")
	}
	if p1.Gold != 321 || len(p1.Cities) != 1 {
		t.Fatalf("SAVEGAME.097 player 1 gold=%d cities=%d, want 321/1", p1.Gold, len(p1.Cities))
	}
	if p1.Cities[0].Residents != 4 || p1.Cities[0].StorageCap != 25 {
		t.Fatalf("SAVEGAME.097 city 0 residents=%d cap=%d, want 4/25",
			p1.Cities[0].Residents, p1.Cities[0].StorageCap)
	}
}
