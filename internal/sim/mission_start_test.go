package sim

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

type missionTestAssets struct {
	tiles   *assets.GlobalTiles
	odb     *assets.ODB
	idb     map[int32]*assets.InfoTable
	weapons *assets.WDB
	texts   *assets.TextTable
	dataDir string
	saveDir string
}

func loadMissionTestAssets(t *testing.T) missionTestAssets {
	t.Helper()
	ref := testdata.EN()
	dataDir := filepath.Join(ref, "Data")
	saveDir := filepath.Join(ref, "Savegames")
	if _, err := os.Stat(dataDir); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dataDir, "dv.odb"))
	if err != nil {
		t.Fatalf("LoadODB: %v", err)
	}
	tiles, err := assets.LoadGlobalTiles(dataDir)
	if err != nil {
		t.Fatalf("LoadGlobalTiles: %v", err)
	}
	idb := map[int32]*assets.InfoTable{}
	for id, faction := range []string{"Amazons", "Pimons", "Sajiki"} {
		it, err := assets.LoadInfoTable(filepath.Join(dataDir, faction, "DV.idb"))
		if err != nil {
			t.Fatalf("LoadInfoTable %s: %v", faction, err)
		}
		idb[int32(id)] = it
	}
	wdb, err := assets.LoadWDB(filepath.Join(dataDir, "dv.wdb"))
	if err != nil {
		t.Fatalf("LoadWDB: %v", err)
	}
	tdb, err := assets.LoadTextTable(filepath.Join(dataDir, "DV.tdb"))
	if err != nil {
		t.Fatalf("LoadTextTable: %v", err)
	}
	return missionTestAssets{
		tiles:   tiles,
		odb:     odb,
		idb:     idb,
		weapons: wdb,
		texts:   tdb,
		dataDir: dataDir,
		saveDir: saveDir,
	}
}

func marshalReloadCheck(t *testing.T, w *World, odb *assets.ODB) *assets.Savegame {
	t.Helper()
	raw, err := w.Marshal()
	if err != nil {
		t.Fatalf("World.Marshal: %v", err)
	}
	p := filepath.Join(t.TempDir(), "test.sav")
	if err := os.WriteFile(p, raw, 0644); err != nil {
		t.Fatal(err)
	}
	reloaded, err := assets.LoadSavegameODB(p, odb)
	if err != nil {
		t.Fatalf("LoadSavegameODB(Marshal): %v", err)
	}
	if err := reloaded.DecodeErr(); err != nil {
		t.Fatalf("reloaded DecodeErr: %v", err)
	}
	return reloaded
}

func TestStartMissionCampaignPlayersAndRing(t *testing.T) {
	a := loadMissionTestAssets(t)
	if _, err := os.Stat(a.saveDir); err != nil {
		t.Skipf("original savegames not present (%v)", err)
	}

	saveNames := []string{
		"SAVEGAME.000",
		"SAVEGAME.095",
		"SAVEGAME.001",
		"SAVEGAME.066",
		"SAVEGAME.065",
		"SAVEGAME.064",
		"SAVEGAME.036",
	}
	for _, name := range saveNames {
		name := name
		t.Run(name, func(t *testing.T) {
			want, err := assets.LoadSavegameODB(filepath.Join(a.saveDir, name), a.odb)
			if err != nil {
				t.Fatalf("load %s: %v", name, err)
			}
			mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, assets.CampaignFiles[want.Campaign]))
			if err != nil {
				t.Fatalf("LoadMDB: %v", err)
			}
			ms, ok := mdb.ByID(want.Mission)
			if !ok {
				t.Fatalf("mission %d not found in %s", want.Mission, assets.CampaignFiles[want.Campaign])
			}

			w, err := StartMission(MissionOptions{
				Campaign:     want.Campaign,
				Mission:      *ms,
				LocalFaction: want.LocalFaction,
				Tiles:        a.tiles,
				ODB:          a.odb,
				IDB:          a.idb,
				Weapons:      a.weapons,
				Texts:        a.texts,
			})
			if err != nil {
				t.Fatalf("StartMission: %v", err)
			}

			if len(w.save.Players) != len(want.Players) {
				t.Fatalf("player count = %d, want %d", len(w.save.Players), len(want.Players))
			}
			for i := range want.Players {
				gp := &w.save.Players[i]
				wp := &want.Players[i]
				if gp.ID != wp.ID || gp.AI != wp.AI || gp.Name != wp.Name {
					t.Errorf("player %d meta = (%d,%v,%q), want (%d,%v,%q)", i, gp.ID, gp.AI, gp.Name, wp.ID, wp.AI, wp.Name)
				}
				if gp.Diplomacy != ([3][2]uint8{{1, 1}, {1, 1}, {1, 1}}) {
					t.Errorf("player %d initial diplomacy = %v, want all 1", gp.ID, gp.Diplomacy)
				}
				if !wp.AI && gp.Diplomacy != wp.Diplomacy {
					t.Errorf("player %d diplomacy = %v, want %v", gp.ID, gp.Diplomacy, wp.Diplomacy)
				}
				if gp.SlotArrayA != wp.SlotArrayA {
					t.Errorf("player %d SlotArrayA differs from %s", gp.ID, name)
				}
				activeRes := map[int32]bool{}
				for _, c := range wp.Cities {
					if c.ActiveResearch >= 0 {
						activeRes[c.ActiveResearch] = true
					}
				}
				for r := range gp.Research {
					if activeRes[int32(r)] {
						continue
					}
					if gp.Research[r] != wp.Research[r] {
						t.Errorf("player %d Research[%d] = %+v, want %+v", gp.ID, r, gp.Research[r], wp.Research[r])
					}
				}
				wantGold := ms.Factions[gp.ID].Gold
				if wantGold < 0 {
					wantGold = 0
				}
				if gp.Gold != wantGold {
					t.Errorf("player %d initial gold = %d, want %d", gp.ID, gp.Gold, wantGold)
				}
			}

			// Verify initial ring task IDs and buckets before stepping.
			findTask := func(typ int32, player int32) (int32, int, bool) {
				for b := range w.sched.buckets {
					for _, tk := range w.sched.buckets[b] {
						if tk.Type != typ {
							continue
						}
						if player < 0 {
							return tk.ID, b, true
						}
						if typ == TaskAIController {
							if ctl := w.controllers[player]; ctl != nil && ctl.task == tk {
								return tk.ID, b, true
							}
							continue
						}
						for _, pt := range w.playerTasks[player] {
							if pt == tk {
								return tk.ID, b, true
							}
						}
					}
				}
				return -1, -1, false
			}
			if id, b, ok := findTask(TaskRespawn, -1); !ok || id != 0 || b != 299 {
				t.Errorf("task 0x37 = (id=%d, b=%d, ok=%v), want (0, 299, true)", id, b, ok)
			}
			if id, b, ok := findTask(assets.TaskAutosave, -1); !ok || id != 1 || b != 1 {
				t.Errorf("task 0x39 = (id=%d, b=%d, ok=%v), want (1, 1, true)", id, b, ok)
			}

			// Marshal round-trip at tick 0 (while 0x39 is still on the ring).
			reloaded0 := marshalReloadCheck(t, w, a.odb)
			if len(reloaded0.Scheduler.Tasks) != len(w.sched.buckets[1])+len(w.sched.buckets[10])+len(w.sched.buckets[50])+len(w.sched.buckets[299]) {
				t.Fatalf("unexpected reloaded task count %d at tick 0", len(reloaded0.Scheduler.Tasks))
			}

			// Step the ring to want.Ticks and verify 0x37, 0x2C, 0x2D, 0x2F buckets match.
			for w.GameTicks() < want.Ticks {
				w.sched.Step()
			}
			if _, _, ok := findTask(assets.TaskAutosave, -1); ok {
				t.Errorf("task 0x39 still on ring after tick 1")
			}
			checkBucket := func(typ, player int32) {
				st, wok := want.Scheduler.TaskFor(typ, player)
				if !wok {
					return
				}
				_, gb, gok := w.sched.TaskBucket(typ, player, w.playerTasks[player])
				if !gok {
					// TaskPlayer2D is not in playerTasks; search buckets directly via Save payload.
					for b := range w.sched.buckets {
						for _, tk := range w.sched.buckets[b] {
							if tk.Type != typ || tk.Save == nil {
								continue
							}
							var rec assets.TaskRecord
							tk.Save(&rec)
							if len(rec.Payload) >= 4 && int32(rec.U32(0)) == player {
								gb, gok = b, true
								break
							}
						}
					}
				}
				if !gok || gb != st.Bucket {
					t.Errorf("tick %d type 0x%02X player %d: bucket=%d (ok=%v), want %d", want.Ticks, typ, player, gb, gok, st.Bucket)
				}
			}
			if st, ok := want.Scheduler.TaskFor(TaskRespawn, -1); ok {
				if _, gb, gok := findTask(TaskRespawn, -1); !gok || gb != st.Bucket {
					t.Errorf("tick %d type 0x37: bucket=%d (ok=%v), want %d", want.Ticks, gb, gok, st.Bucket)
				}
			}
			for _, p := range want.Players {
				checkBucket(assets.TaskIncome, p.ID)
				if !p.AI {
					checkBucket(assets.TaskPlayer2D, p.ID)
					checkBucket(assets.TaskPlayer2F, p.ID)
				}
			}
			if name == "SAVEGAME.001" {
				// Faction 2 locks slot 42 (Embassy, default ResearchID 4) -> reassigned to 30 (unresearchable).
				o42, ok := w.object(2, 42)
				if !ok || o42.ResearchID != int32(a.idb[2].Len()) {
					t.Errorf("faction 2 locked slot 42 ResearchID = %d (ok=%v), want %d", o42.ResearchID, ok, a.idb[2].Len())
				}
				if p2, ok := w.save.PlayerByID(2); !ok || !p2.ResearchDone(4, a.idb[2]) {
					t.Errorf("faction 2 research 4 not marked done by locked building 42")
				}
			}

			marshalReloadCheck(t, w, a.odb)
		})
	}
}

func (s *Scheduler) TaskBucket(typ, player int32, owned []*Task) (int32, int, bool) {
	for b := range s.buckets {
		for _, tk := range s.buckets[b] {
			if tk.Type != typ {
				continue
			}
			for _, pt := range owned {
				if pt == tk {
					return tk.ID, b, true
				}
			}
		}
	}
	return -1, -1, false
}

func TestStartMissionInfinite(t *testing.T) {
	a := loadMissionTestAssets(t)
	mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, "Infinite.mdb"))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		missionID uint32
		mapSize   uint32
		wantLocal int32
	}{
		{"Infinite256_Local1", 1, 8, 1},
		{"Infinite128_Local2", 2, 7, 2},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			ms, ok := mdb.ByID(tc.missionID)
			if !ok {
				t.Fatalf("mission %d not found", tc.missionID)
			}
			w, err := StartMission(MissionOptions{
				Campaign:        4,
				Mission:         *ms,
				LocalFaction:    -1,
				MapSize:         tc.mapSize,
				Seed:            12345,
				ClusterSeed:     42,
				ResourceDensity: 1,
				TechLevel:       0,
				WealthLevel:     0,
				Tiles:           a.tiles,
				ODB:             a.odb,
				IDB:             a.idb,
				Weapons:         a.weapons,
				Texts:           a.texts,
			})
			if err != nil {
				t.Fatalf("StartMission: %v", err)
			}
			if w.save.LocalFaction != tc.wantLocal {
				t.Fatalf("LocalFaction = %d, want %d", w.save.LocalFaction, tc.wantLocal)
			}
			for c := 0; c < 4; c++ {
				if len(w.save.Clusters[c]) == 0 {
					t.Errorf("Clusters[%d] is empty", c)
				}
			}

			var trees, bushes, stones, animals int
			for i := range w.save.Entities {
				e := &w.save.Entities[i]
				if e.Kind != 2 {
					continue
				}
				o, ok := w.object(e.Layer, e.Slot)
				if !ok {
					t.Fatalf("missing ODB for resource (%d,%d)", e.Layer, e.Slot)
				}
				switch o.Class {
				case classTree:
					trees++
					if e.Anim.Group != treeStanding || e.Anim.Base != treeStanding || !e.Resource.Standing || !e.Resource.Removable || e.Load != e.Resource.Capacity || e.Resource.Task != -1 {
						t.Fatalf("bad tree %d: anim=%+v res=%+v load=%d", e.ID, e.Anim, e.Resource, e.Load)
					}
				case classBush:
					bushes++
					if e.Resource.Standing || e.Resource.Removable || e.Load != e.Resource.Capacity || e.Resource.Task != -1 {
						t.Fatalf("bad bush %d: res=%+v load=%d", e.ID, e.Resource, e.Load)
					}
				case classStone:
					stones++
					if e.Resource.Standing || !e.Resource.Removable || e.Load != e.Resource.Capacity || e.Resource.Task != -1 {
						t.Fatalf("bad stone %d: res=%+v load=%d", e.ID, e.Resource, e.Load)
					}
				case classAnimal:
					animals++
					if !e.Resource.Guarded || !e.Resource.Removable || e.Resource.Standing || e.Resource.Task < 0 || w.animals[e.ID] == nil || w.units[e.ID] == nil {
						t.Fatalf("bad animal %d: res=%+v animalTask=%v unit=%v", e.ID, e.Resource, w.animals[e.ID] != nil, w.units[e.ID] != nil)
					}
				}
			}
			if trees == 0 || bushes == 0 || stones == 0 || animals == 0 {
				t.Fatalf("expected all resource classes > 0, got trees=%d bushes=%d stones=%d animals=%d", trees, bushes, stones, animals)
			}

			// Verify AI players and human player state.
			for i := range w.save.Players {
				p := &w.save.Players[i]
				if p.Gold != 300 {
					t.Errorf("player %d gold = %d, want 300", p.ID, p.Gold)
				}
				if p.AI {
					if len(p.Cities) != 1 || p.ActiveCityID != p.Cities[0].ID {
						t.Fatalf("AI player %d cities=%d active=%d", p.ID, len(p.Cities), p.ActiveCityID)
					}
					c := p.Cities[0]
					if !c.Founded || c.StorageCap != 25 || c.Residents != 4 || c.Population != 4 {
						t.Errorf("AI city %d state = founded:%v cap:%d res:%d pop:%d", c.ID, c.Founded, c.StorageCap, c.Residents, c.Population)
					}
					wantStock := [9]int32{15, 15, 15, 15, 15, 15}
					if [9]int32(c.Resources[:9]) != wantStock {
						t.Errorf("AI city %d resources = %v, want %v", c.ID, c.Resources[:9], wantStock)
					}
					thID := uint16(c.BuildingSlots[slotTownHall][0])
					th := w.entity(thID)
					if th == nil || th.BuildingState != assets.BuildingFinished || th.Anim.Group != buildingFinishedSet || th.Workers != 3 || len(th.WorkerList) != 4 || len(th.Occupants) != 1 {
						t.Fatalf("AI Town hall %d = %+v", thID, th)
					}
					if w.entity(uint16(th.Occupants[0])).Slot != slotFounder {
						t.Errorf("AI Town hall occupant slot = %d, want founder", w.entity(uint16(th.Occupants[0])).Slot)
					}
					ctl := w.controllers[p.ID]
					if ctl == nil || len(ctl.helpers) != 3 {
						t.Fatalf("AI controller %d = %+v", p.ID, ctl)
					}
				} else {
					if p.ActiveCityID != -1 || len(p.Cities) != 0 {
						t.Errorf("human player %d active=%d cities=%d", p.ID, p.ActiveCityID, len(p.Cities))
					}
					if p.SlotArrayA[39] != 4 || p.SlotArrayA[44] != 13 || p.SlotArrayA[46] != 2 || p.SlotArrayA[48] != 9 {
						t.Errorf("human SlotArrayA unexpected: %v", p.SlotArrayA[37:])
					}
					var founders int
					for _, e := range w.save.Entities {
						if e.Kind == 0 && e.Owner == p.ID && e.Slot == slotFounder && e.HasArt && w.units[e.ID] != nil {
							founders++
						}
					}
					if founders != 1 {
						t.Errorf("human outdoor founders = %d, want 1", founders)
					}
				}
			}

			marshalReloadCheck(t, w, a.odb)

			for step := 0; step < 50; step++ {
				w.Update(TickSeconds)
			}
			marshalReloadCheck(t, w, a.odb)
		})
	}
}

func TestStartMissionInfiniteOptions(t *testing.T) {
	a := loadMissionTestAssets(t)
	mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, "Infinite.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	ms, ok := mdb.ByID(0)
	if !ok {
		t.Fatal("Infinite mission 0 not found")
	}

	wealthCases := []struct {
		wealth    int
		tech      int
		wantGold  int32
		wantStock int32
		wantDone  int32
	}{
		{0, 0, 300, 15, -1},
		{1, 1, 3000, 20, 12},
		{2, 2, 10000, 25, 20},
	}
	for _, tc := range wealthCases {
		w, err := StartMission(MissionOptions{
			Campaign:    4,
			Mission:     *ms,
			MapSize:     7,
			Seed:        100,
			ClusterSeed: 100,
			TechLevel:   tc.tech,
			WealthLevel: tc.wealth,
			Tiles:       a.tiles,
			ODB:         a.odb,
			IDB:         a.idb,
			Weapons:     a.weapons,
			Texts:       a.texts,
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := range w.save.Players {
			p := &w.save.Players[i]
			if p.Gold != tc.wantGold {
				t.Errorf("wealth=%d player %d gold=%d, want %d", tc.wealth, p.ID, p.Gold, tc.wantGold)
			}
			if p.AI && p.Cities[0].Resources[0] != tc.wantStock {
				t.Errorf("wealth=%d AI stock[0]=%d, want %d", tc.wealth, p.Cities[0].Resources[0], tc.wantStock)
			}
			info := a.idb[p.ID]
			if tc.wantDone >= 0 {
				if !p.ResearchDone(tc.wantDone, info) || p.ResearchDone(tc.wantDone+1, info) {
					t.Errorf("tech=%d player %d research %d/%d = %v/%v", tc.tech, p.ID, tc.wantDone, tc.wantDone+1,
						p.ResearchDone(tc.wantDone, info), p.ResearchDone(tc.wantDone+1, info))
				}
			} else if p.ResearchDone(0, info) {
				t.Errorf("tech=0 player %d research 0 should not be done", p.ID)
			}
		}
	}

	// Seed -2 skips GenerateTerrain and leaves InitTerrainCells flat except
	// where AI Town halls flatten and pave their (Cols+2)×(Rows+2) site box.
	flat := *ms
	flat.Seed = -2
	w, err := StartMission(MissionOptions{
		Campaign: 4,
		Mission:  flat,
		MapSize:  7,
		Tiles:    a.tiles,
		ODB:      a.odb,
		IDB:      a.idb,
		Weapons:  a.weapons,
		Texts:    a.texts,
	})
	if err != nil {
		t.Fatal(err)
	}
	var paved int
	wegFirst, wegCount := a.tiles.RoadTiles()
	for i, c := range w.save.Cells {
		if c.Height != 0 {
			t.Fatalf("seed -2 cell %d height=%d, want 0", i, c.Height)
		}
		if c.Packed == 0x0007 || c.Packed == 162 {
			continue
		}
		ti := c.TileIndex()
		if ti < wegFirst || ti >= wegFirst+wegCount-1 || c.Shade() != 162 {
			t.Fatalf("seed -2 cell %d = %+v, want Packed=0x0007 or flattened road (shade 162)", i, c)
		}
		paved++
	}
	if paved == 0 {
		t.Fatal("seed -2 expected AI Town hall terrain flattening")
	}
}

func TestStartMissionLocksAndFlags(t *testing.T) {
	a := loadMissionTestAssets(t)
	tut, err := assets.LoadMDB(filepath.Join(a.dataDir, "Tutorials.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	t3, ok := tut.ByID(3)
	if !ok {
		t.Fatal("Tutorials mission 3 not found")
	}
	w, err := StartMission(MissionOptions{
		Campaign:     3,
		Mission:      *t3,
		LocalFaction: -1,
		Tiles:        a.tiles,
		ODB:          a.odb,
		IDB:          a.idb,
		Weapons:      a.weapons,
		Texts:        a.texts,
	})
	if err != nil {
		t.Fatalf("StartMission(Tutorials 3): %v", err)
	}

	// Faction 0 (AI, Tech=4, LockedBuildings[0]=48 Marketplace whose ResearchID=9 > Tech).
	o48, ok := w.object(0, 48)
	if !ok || o48.ResearchID != int32(a.idb[0].Len()) {
		t.Fatalf("faction 0 locked slot 48 ResearchID = %d (ok=%v), want %d", o48.ResearchID, ok, a.idb[0].Len())
	}
	p0, ok := w.save.PlayerByID(0)
	if !ok {
		t.Fatal("player 0 missing")
	}
	if p0.Research[9].Flag != 1 || !p0.ResearchDone(9, a.idb[0]) || p0.ResearchDone(8, a.idb[0]) {
		t.Fatalf("faction 0 research 8/9 = %+v / %+v", p0.Research[8], p0.Research[9])
	}

	// Faction 1 (human, Tech=3, ResearchFlags set at 5, 7, 8, 10).
	p1, ok := w.save.PlayerByID(1)
	if !ok {
		t.Fatal("player 1 missing")
	}
	for id := int32(0); id <= 3; id++ {
		if p1.Research[id].Flag != 1 || !p1.ResearchDone(id, a.idb[1]) {
			t.Errorf("faction 1 tech research %d = %+v, want Flag=1 and Done", id, p1.Research[id])
		}
	}
	for _, id := range []int32{5, 7, 8, 10} {
		if p1.Research[id].Flag != 0 || !p1.ResearchDone(id, a.idb[1]) {
			t.Errorf("faction 1 flagged research %d = %+v, want Flag=0 and Done", id, p1.Research[id])
		}
	}
	for _, id := range []int32{4, 6, 9} {
		if p1.ResearchDone(id, a.idb[1]) {
			t.Errorf("faction 1 research %d should not be done: %+v", id, p1.Research[id])
		}
	}
}

func TestStartMissionDVMMatchesCampaignSaves(t *testing.T) {
	a := loadMissionTestAssets(t)
	if _, err := os.Stat(a.saveDir); err != nil {
		t.Skipf("original savegames not present (%v)", err)
	}

	cases := []struct {
		save           string
		noPostBuild    bool // no buildings placed between tick 0 and save tick
		maxUnitPosDiff int  // checked when >= 0
	}{
		{save: "SAVEGAME.000", noPostBuild: true, maxUnitPosDiff: 1},
		{save: "SAVEGAME.095", noPostBuild: true, maxUnitPosDiff: 0},
		{save: "SAVEGAME.099", noPostBuild: true, maxUnitPosDiff: 4},
		{save: "SAVEGAME.001", noPostBuild: true, maxUnitPosDiff: 15},
		{save: "SAVEGAME.066", maxUnitPosDiff: -1},
		{save: "SAVEGAME.065", maxUnitPosDiff: -1},
		{save: "SAVEGAME.064", maxUnitPosDiff: -1},
		{save: "SAVEGAME.036", maxUnitPosDiff: -1},
	}
	for _, tc := range cases {
		tc := tc
		name := tc.save
		t.Run(name, func(t *testing.T) {
			want, err := assets.LoadSavegameODB(filepath.Join(a.saveDir, name), a.odb)
			if err != nil {
				t.Fatalf("load %s: %v", name, err)
			}
			mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, assets.CampaignFiles[want.Campaign]))
			if err != nil {
				t.Fatalf("LoadMDB: %v", err)
			}
			ms, ok := mdb.ByID(want.Mission)
			if !ok {
				t.Fatalf("mission %d not found", want.Mission)
			}
			dvm, err := assets.LoadDVM(filepath.Join(a.dataDir, ms.MapFile))
			if err != nil {
				t.Fatalf("LoadDVM %s: %v", ms.MapFile, err)
			}

			w, err := StartMission(MissionOptions{
				Campaign:     want.Campaign,
				Mission:      *ms,
				LocalFaction: want.LocalFaction,
				Tiles:        a.tiles,
				DVM:          dvm,
				ODB:          a.odb,
				IDB:          a.idb,
				Weapons:      a.weapons,
				Texts:        a.texts,
			})
			if err != nil {
				t.Fatalf("StartMission: %v", err)
			}
			// Re-seed runtime rand() deterministically after setup (the original calls srand(time(0)) here).
			w.Seed(1)

			// 1. Relations and clusters match the save.
			if len(w.save.Relations.Pairs) != len(want.Relations.Pairs) {
				t.Fatalf("relations pairs = %d, want %d", len(w.save.Relations.Pairs), len(want.Relations.Pairs))
			}
			for _, pr := range want.Relations.Pairs {
				if got := w.save.Relations.Relation(pr.A, pr.B); got != pr.State {
					t.Errorf("relation(%d,%d) = %d, want %d", pr.A, pr.B, got, pr.State)
				}
			}
			for ci := range want.Clusters {
				if len(w.save.Clusters[ci]) != len(want.Clusters[ci]) {
					t.Errorf("Clusters[%d] len = %d, want %d", ci, len(w.save.Clusters[ci]), len(want.Clusters[ci]))
				}
			}

			// 2. Terrain heights, shades, and road paving.
			var hDiff, sDiff, tDiff, nonRoadTDiff int
			for i := range want.Cells {
				gc, sc := w.save.Cells[i], want.Cells[i]
				if gc.Height != sc.Height {
					hDiff++
				}
				if gc.Shade() != sc.Shade() {
					sDiff++
				}
				if gc.TileIndex() != sc.TileIndex() {
					tDiff++
					if a.tiles.TerrainType(sc.TileIndex()) != 0 && a.tiles.TerrainType(gc.TileIndex()) != 0 {
						nonRoadTDiff++
					}
				}
			}
			if nonRoadTDiff != 0 {
				t.Errorf("%s: %d non-road tile diffs", name, nonRoadTDiff)
			}
			if tc.noPostBuild {
				if hDiff != 0 || sDiff != 0 {
					t.Errorf("%s: hDiff=%d sDiff=%d, want 0/0", name, hDiff, sDiff)
				}
				if w.save.CameraX != want.CameraX || w.save.CameraY != want.CameraY {
					t.Errorf("%s: camera=(%d,%d), want (%d,%d)", name, w.save.CameraX, w.save.CameraY, want.CameraX, want.CameraY)
				}
			}

			// Every .dvm-placed building matches its entity ID, slot, cell, owner, and city at tick 0.
			dvmBldCount := 0
			for _, r := range dvm.Records {
				if r.Type == 1 && r.Subtype != 6 {
					dvmBldCount++
				}
			}
			var initBldMatched int
			for _, ge := range w.save.Entities {
				if ge.Kind != 1 {
					continue
				}
				we, ok := want.EntityByID(ge.ID)
				if !ok || we.Kind != 1 || we.Slot != ge.Slot || we.X != ge.X || we.Y != ge.Y || we.Owner != ge.Owner || we.CityID != ge.CityID {
					t.Errorf("%s tick 0 building %d mismatch: got=(slot=%d,%d,%d,own=%d,city=%d) want=%+v (ok=%v)",
						name, ge.ID, ge.Slot, ge.X, ge.Y, ge.Owner, ge.CityID, we, ok)
					continue
				}
				initBldMatched++
			}
			if initBldMatched != dvmBldCount {
				t.Errorf("%s: matched %d .dvm buildings, want %d", name, initBldMatched, dvmBldCount)
			}

			// 3. Marshal round-trip at tick 0 before stepping.
			marshalReloadCheck(t, w, a.odb)

			// 4. Replay to want.Ticks and compare buildings, cities, stocks, units.
			for w.GameTicks() < want.Ticks {
				w.Update(TickSeconds)
			}

			var bldDiff, unitPosDiff, unitMiss int
			for _, we := range want.Entities {
				if !we.BodyDecoded || !we.Active {
					continue
				}
				ge := w.entity(we.ID)
				switch we.Kind {
				case 1:
					if ge == nil || ge.Kind != 1 || ge.Slot != we.Slot || ge.X != we.X || ge.Y != we.Y || ge.Owner != we.Owner || ge.CityID != we.CityID {
						bldDiff++
						if tc.noPostBuild {
							t.Errorf("building %d mismatch: got=%+v want=%+v", we.ID, ge, we)
						}
					}
				case 0:
					if ge == nil {
						unitMiss++
					} else if ge.Slot != we.Slot || ge.Owner != we.Owner || ge.CityID != we.CityID {
						if tc.noPostBuild {
							t.Errorf("unit %d meta mismatch: got=(slot=%d owner=%d city=%d) want=(%d,%d,%d)",
								we.ID, ge.Slot, ge.Owner, ge.CityID, we.Slot, we.Owner, we.CityID)
						}
					} else if ge.X != we.X || ge.Y != we.Y || ge.Unit.Target != we.Unit.Target || ge.Unit.Workplace != we.Unit.Workplace {
						unitPosDiff++
					}
				}
			}
			if tc.noPostBuild && (bldDiff != 0 || unitMiss != 0) {
				t.Errorf("%s: bldDiff=%d unitMiss=%d", name, bldDiff, unitMiss)
			}
			if tc.maxUnitPosDiff >= 0 && unitPosDiff > tc.maxUnitPosDiff {
				t.Errorf("%s: unitPosDiff=%d > max %d", name, unitPosDiff, tc.maxUnitPosDiff)
			}

			for i := range want.Players {
				gp, _ := w.save.PlayerByID(int(want.Players[i].ID))
				wp := &want.Players[i]
				if len(gp.Cities) != len(wp.Cities) {
					t.Errorf("player %d cities = %d, want %d", wp.ID, len(gp.Cities), len(wp.Cities))
					continue
				}
				for ci, wc := range wp.Cities {
					gc := gp.Cities[ci]
					if gc.ID != wc.ID || gc.X != wc.X || gc.Y != wc.Y || gc.Name != wc.Name || gc.StorageCap != wc.StorageCap {
						t.Errorf("city %d meta mismatch: got=(%d,%d,%q,cap=%d) want=(%d,%d,%q,cap=%d)",
							wc.ID, gc.X, gc.Y, gc.Name, gc.StorageCap, wc.X, wc.Y, wc.Name, wc.StorageCap)
					}
					if tc.noPostBuild && [9]int32(gc.Resources[:9]) != [9]int32(wc.Resources[:9]) {
						t.Errorf("city %d stock at tick %d: got=%v want=%v", wc.ID, want.Ticks, gc.Resources[:9], wc.Resources[:9])
					}
				}
			}
			t.Logf("%s (tick=%d): hDiff=%d sDiff=%d tDiff=%d dvmBld=%d bldDiff=%d unitMiss=%d unitPosDiff=%d",
				name, want.Ticks, hDiff, sDiff, tDiff, initBldMatched, bldDiff, unitMiss, unitPosDiff)
			marshalReloadCheck(t, w, a.odb)
		})
	}
}
