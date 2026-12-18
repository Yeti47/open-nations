package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// avgColor returns the mean RGB of a tile, ignoring fully transparent pixels.
func avgColor(t *Tile) (r, g, b int) {
	var n, sr, sg, sb int
	for i := 0; i+3 < len(t.Pix); i += 4 {
		if t.Pix[i+3] == 0 {
			continue
		}
		sr += int(t.Pix[i])
		sg += int(t.Pix[i+1])
		sb += int(t.Pix[i+2])
		n++
	}
	if n == 0 {
		return 0, 0, 0
	}
	return sr / n, sg / n, sb / n
}

// neighbourRoughness measures how different horizontally adjacent cells look
// when each cell is replaced by its tile's average colour. Terrain is spatially
// coherent, so a correct tile ordering yields a low score; a wrong one
// scrambles the colours and the score rises.
func neighbourRoughness(s *Savegame, tiles *GlobalTiles) (float64, int) {
	col := make([][3]int, len(tiles.Tiles))
	for i := range tiles.Tiles {
		r, g, b := avgColor(&tiles.Tiles[i])
		col[i] = [3]int{r, g, b}
	}
	var sum, n int
	for y := 0; y < s.N; y++ {
		for x := 0; x+1 < s.N; x++ {
			a, b := s.At(x, y), s.At(x+1, y)
			ia, ib := a.TileIndex(), b.TileIndex()
			if ia < 0 || ia >= len(col) || ib < 0 || ib >= len(col) {
				continue
			}
			ca, cb := col[ia], col[ib]
			sum += abs(ca[0]-cb[0]) + abs(ca[1]-cb[1]) + abs(ca[2]-cb[2])
			n++
		}
	}
	if n == 0 {
		return 0, 0
	}
	return float64(sum) / float64(n), n
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TestTileOrderIsCoherent validates the load order in TileSetOrder: with the
// right order adjacent cells pick visually similar tiles, with a shuffled
// order they do not.
func TestTileOrderIsCoherent(t *testing.T) {
	dataDir := dataDir(t)
	saves := testdata.EN("Savegames")
	s, err := LoadSavegame(filepath.Join(saves, "SAVEGAME.078"))
	if err != nil {
		t.Fatal(err)
	}
	glob, err := LoadGlobalTiles(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	want, n := neighbourRoughness(s, glob)
	if n == 0 {
		t.Fatal("no comparable cells")
	}

	// Baseline: shuffle the tile list deterministically, keeping the same
	// multiset of colours but breaking the index->terrain correspondence.
	shuffled := &GlobalTiles{Tiles: make([]Tile, len(glob.Tiles))}
	copy(shuffled.Tiles, glob.Tiles)
	for i := range shuffled.Tiles {
		j := (i*7919 + 13) % len(shuffled.Tiles)
		shuffled.Tiles[i], shuffled.Tiles[j] = shuffled.Tiles[j], shuffled.Tiles[i]
	}
	got, _ := neighbourRoughness(s, shuffled)

	t.Logf("neighbour roughness: order=%v shuffled=%v over %d pairs", want, got, n)
	if got <= want*1.5 {
		t.Fatalf("tile order is not coherent: real %v vs shuffled %v", want, got)
	}
}

func TestGlobalTilesCoverIndices(t *testing.T) {
	dir := dataDir(t)
	g, err := LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The engine's 12-entry table sums to exactly 181 tiles, which is the
	// space every savegame's tile index addresses (0..180).
	if len(g.Tiles) != 181 {
		t.Fatalf("global tiles = %d, want 181", len(g.Tiles))
	}
	// The largest tile index seen in any save must fit in the space.
	saves := testdata.EN("Savegames")
	s, err := LoadSavegame(filepath.Join(saves, "SAVEGAME.078"))
	if err != nil {
		t.Fatal(err)
	}
	max := 0
	for _, c := range s.Cells {
		if ti := c.TileIndex(); ti > max {
			max = ti
		}
	}
	if max >= len(g.Tiles) {
		t.Fatalf("save uses tile %d but only %d global tiles exist", max, len(g.Tiles))
	}
	name, local, _ := g.Source(max)
	t.Logf("%d global tiles; save max index %d = %s tile %d", len(g.Tiles), max, name, local)
}

func TestWaterTerrainType(t *testing.T) {
	dir := dataDir(t)
	g, err := LoadGlobalTiles(dir)
	if err != nil {
		t.Skip(err)
	}
	if got := g.WaterTerrainType(); got != 11 {
		t.Fatalf("water type = %d, want 11 (explicit wasser1 re-load)", got)
	}
	if first, count := g.WaterTiles(); first != 177 || count != 4 {
		t.Fatalf("water range = %d+%d, want 177+4", first, count)
	}
	for i := 177; i <= 180; i++ {
		if got := g.TerrainType(i); got != 11 {
			t.Fatalf("tile %d type = %d, want 11", i, got)
		}
	}
	if got := g.TerrainType(168); got != 0 {
		t.Fatalf("first weg tile type = %d, want 0", got)
	}
}
