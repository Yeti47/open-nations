package sim

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestCellShadeMatchesAllSaves(t *testing.T) {
	savesDir := testdata.EN("Savegames")
	paths, err := filepath.Glob(filepath.Join(savesDir, "SAVEGAME.*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Skip("original savegames not present")
	}

	var totalCells int
	for _, path := range paths {
		s, err := assets.LoadSavegame(path)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(path), err)
		}
		mask := s.N - 1
		for y := 0; y < s.N; y++ {
			ym := ((y - 1) & mask) * s.N
			yp := ((y + 1) & mask) * s.N
			y0 := y * s.N
			for x := 0; x < s.N; x++ {
				hUp := s.Cells[ym+x].Height
				hRight := s.Cells[y0+((x+1)&mask)].Height
				hDown := s.Cells[yp+x].Height
				hLeft := s.Cells[y0+((x-1)&mask)].Height
				got := CellShade(hUp, hRight, hDown, hLeft)
				want := s.Cells[y0+x].Shade()
				if got != want {
					t.Fatalf("%s (%d,%d): CellShade=%d, want %d (h=%d,%d,%d,%d)",
						filepath.Base(path), x, y, got, want, hUp, hRight, hDown, hLeft)
				}
				totalCells++
			}
		}
	}
	t.Logf("verified CellShade on %d cells across %d saves (0 mismatches)", totalCells, len(paths))
}

func TestGenerateTerrainMatchesCampaignSaves(t *testing.T) {
	dataDir := testdata.EN("Data")
	savesDir := testdata.EN("Savegames")
	if _, err := os.Stat(savesDir); err != nil {
		t.Skip("original savegames not present")
	}

	tiles, err := assets.LoadGlobalTiles(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		save                  string
		wantHDiff, wantSDiff  int
		wantTDiff             int
		checkExactDiffCounts  bool
		checkDVMBuildingBoxes bool
	}{
		{save: "SAVEGAME.000", wantHDiff: 102, wantSDiff: 167, wantTDiff: 115, checkExactDiffCounts: true, checkDVMBuildingBoxes: true},
		{save: "SAVEGAME.095", wantHDiff: 102, wantSDiff: 167, wantTDiff: 114, checkExactDiffCounts: true},
		{save: "SAVEGAME.099", wantHDiff: 102, wantSDiff: 167, wantTDiff: 116, checkExactDiffCounts: true},
		{save: "SAVEGAME.001"},
		{save: "SAVEGAME.066"},
		{save: "SAVEGAME.065"},
		{save: "SAVEGAME.064"},
		{save: "SAVEGAME.036"},
	}

	type genKey struct {
		size uint32
		seed int32
	}
	cache := make(map[genKey][]assets.Cell)

	for _, tc := range cases {
		s, err := assets.LoadSavegame(filepath.Join(savesDir, tc.save))
		if err != nil {
			t.Fatalf("%s: %v", tc.save, err)
		}
		if int(s.Campaign) >= len(assets.CampaignFiles) {
			t.Fatalf("%s: invalid campaign %d", tc.save, s.Campaign)
		}
		mdb, err := assets.LoadMDB(filepath.Join(dataDir, assets.CampaignFiles[s.Campaign]))
		if err != nil {
			t.Fatalf("%s: %v", tc.save, err)
		}
		ms, ok := mdb.ByID(s.Mission)
		if !ok {
			t.Fatalf("%s: mission %d not found in %s", tc.save, s.Mission, assets.CampaignFiles[s.Campaign])
		}
		if 1<<ms.MapSize != s.N {
			t.Fatalf("%s: 1<<MapSize = %d, want %d", tc.save, 1<<ms.MapSize, s.N)
		}

		key := genKey{size: ms.MapSize, seed: ms.Seed}
		gen, ok := cache[key]
		if !ok {
			var err error
			gen, _, err = GenerateTerrain(ms.MapSize, ms.Seed, tiles)
			if err != nil {
				t.Fatalf("%s: GenerateTerrain: %v", tc.save, err)
			}
			cache[key] = gen
		}

		mask := s.N - 1
		var hDiff, sDiff, tDiff int
		var buildings []Point
		if tc.checkDVMBuildingBoxes && ms.MapFile != "" {
			dvm, err := assets.LoadDVM(filepath.Join(dataDir, ms.MapFile))
			if err != nil {
				t.Fatalf("%s: %v", tc.save, err)
			}
			for _, rec := range dvm.Records {
				if rec.Type == 1 {
					buildings = append(buildings, Point{X: int(rec.X), Y: int(rec.Y)})
				}
			}
		}

		for y := 0; y < s.N; y++ {
			ym := ((y - 1) & mask) * s.N
			yp := ((y + 1) & mask) * s.N
			y0 := y * s.N
			for x := 0; x < s.N; x++ {
				idx := y0 + x
				sc := s.Cells[idx]
				gc := gen[idx]

				if gc.Height != sc.Height {
					hDiff++
					if tc.checkDVMBuildingBoxes {
						nearBuilding := false
						for _, b := range buildings {
							dx := abs(x - b.X)
							if dx > s.N/2 {
								dx = s.N - dx
							}
							dy := abs(y - b.Y)
							if dy > s.N/2 {
								dy = s.N - dy
							}
							if dx <= 3 && dy <= 3 {
								nearBuilding = true
								break
							}
						}
						if !nearBuilding {
							t.Fatalf("%s (%d,%d): height diff (%d vs %d) outside any .dvm building footprint",
								tc.save, x, y, gc.Height, sc.Height)
						}
					}
				}

				if gc.TileIndex() != sc.TileIndex() {
					tDiff++
					if tt := tiles.TerrainType(sc.TileIndex()); tt != 0 {
						t.Fatalf("%s (%d,%d): non-road tile diff: gen=%d save=%d (terrainType=%d)",
							tc.save, x, y, gc.TileIndex(), sc.TileIndex(), tt)
					}
				}

				if gc.Shade() != sc.Shade() {
					sDiff++
					xm := (x - 1) & mask
					xp := (x + 1) & mask
					neighborHeightDiff := gen[ym+x].Height != s.Cells[ym+x].Height ||
						gen[y0+xp].Height != s.Cells[y0+xp].Height ||
						gen[yp+x].Height != s.Cells[yp+x].Height ||
						gen[y0+xm].Height != s.Cells[y0+xm].Height
					if !neighborHeightDiff {
						t.Fatalf("%s (%d,%d): unprompted shade diff (%d vs %d) with matching cardinal neighbour heights",
							tc.save, x, y, gc.Shade(), sc.Shade())
					}
				}
			}
		}

		if tc.checkExactDiffCounts {
			if hDiff != tc.wantHDiff || sDiff != tc.wantSDiff || tDiff != tc.wantTDiff {
				t.Fatalf("%s: diffs (h=%d, s=%d, t=%d), want (%d, %d, %d)",
					tc.save, hDiff, sDiff, tDiff, tc.wantHDiff, tc.wantSDiff, tc.wantTDiff)
			}
		}
		t.Logf("%s (seed=%d N=%d tick=%d): hDiff=%d sDiff=%d tDiff=%d (0 non-road, 0 stray shade)",
			tc.save, ms.Seed, s.N, s.Ticks, hDiff, sDiff, tDiff)
	}
}

func TestGenerateTerrainSize9(t *testing.T) {
	dataDir := testdata.EN("Data")
	if _, err := os.Stat(dataDir); err != nil {
		t.Skip("original data not present")
	}
	tiles, err := assets.LoadGlobalTiles(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	cells, _, err := GenerateTerrain(9, 21553, tiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 512*512 {
		t.Fatalf("len(cells) = %d, want %d", len(cells), 512*512)
	}
	for i, c := range cells {
		if ti := c.TileIndex(); ti < 0 || ti >= len(tiles.Tiles) {
			t.Fatalf("cell %d tileIndex=%d out of [0,%d)", i, ti, len(tiles.Tiles))
		}
		if sh := c.Shade(); sh < shadeMin || sh > shadeMax {
			t.Fatalf("cell %d shade=%d out of [%d,%d]", i, sh, shadeMin, shadeMax)
		}
	}
}
