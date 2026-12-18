package assets

import "fmt"

// TileSetOrder is the order the engine loads .os files in, and therefore the
// order in which their tiles are concatenated into the global tile index space
// that a savegame cell's high byte addresses.
//
// The order is the 11-entry index table (= 11), which selects from the filename
// pointer table, followed by an explicit re-load of wasser1.os. Several entries
// repeat, so the same tile set appears more than once in the flat array. These
// tiles sum to exactly 181, which is why every savegame's tile index falls in
// 0..180. wasser2..4 and the transition sets are loaded afterwards for blending
// but are not part of this index space.
var TileSetOrder = []string{
	"wiese.os",     // [3]
	"gelbgras.os",  // [6]
	"schnee.os",    // [1]
	"rock.os",      // [2]
	"waldboden.os", // [4]
	"waldboden.os", // [4]  (repeated in the engine's table)
	"gruenwald.os", // [5]
	"waldboden.os", // [4]
	"gelbgras.os",  // [6]
	"gruenwald.os", // [5]
	"weg.os",       // [0]
	"wasser1.os",   // [8]
}

// GlobalTiles is the concatenation of every .os tile in load order.
type GlobalTiles struct {
	// Tiles is indexed by the global tile index stored in a savegame cell.
	Tiles []Tile
	// Ranges records which file each run of tiles came from.
	Ranges []TileRange
}

// TileRange maps a span of global indices onto one file.
type TileRange struct {
	File        string
	First       int // first global index
	Count       int
	WeightTable [256]byte
}

// LoadGlobalTiles loads every .os file in dir in engine order and concatenates
// their tiles.
func LoadGlobalTiles(dir string) (*GlobalTiles, error) {
	g := &GlobalTiles{}
	for _, name := range TileSetOrder {
		set, err := LoadOS(dir + "/" + name)
		if err != nil {
			return nil, fmt.Errorf("global tiles: %w", err)
		}
		first := len(g.Tiles)
		g.Tiles = append(g.Tiles, set.Tiles...)
		g.Ranges = append(g.Ranges, TileRange{
			File:        name,
			First:       first,
			Count:       len(set.Tiles),
			WeightTable: set.WeightTable,
		})
	}
	return g, nil
}

// Tile returns the tile at a global index.
func (g *GlobalTiles) Tile(i int) (*Tile, bool) {
	if i < 0 || i >= len(g.Tiles) {
		return nil, false
	}
	return &g.Tiles[i], true
}

// TerrainType returns the terrain-type id of a global tile. The engine stamps
// each tile descriptor's first byte with the id of the .os set it came from, and
// the terrain draw pass only blends a 2x2 block of cells when their tiles' type
// bytes differ. Repeated copies of the same file share one type, so this keys
// off the source file, not the load slot.
func (g *GlobalTiles) TerrainType(i int) int {
	file, _, ok := g.Source(i)
	if !ok {
		return -1
	}
	return terrainTypeID[file]
}

// WaterTerrainType is the terrain type of the four water variants in the global
// tile space (wasser1.os, indices 177..180). Those tiles come from the explicit
// wasser1 re-load, which the original stamps with id 11, not the distinct-file
// slot 7. The transition sets use the same 11..14 ids for water frames.
func (g *GlobalTiles) WaterTerrainType() int { return terrainTypeID["wasser1.os"] }

// WaterTiles returns the first global index and count of the wasser1 variants.
// The four tiles are one animation frame's variants; frames 1..3 live in the
// separately loaded wasser2..4.os sets.
func (g *GlobalTiles) WaterTiles() (first, count int) {
	return g.tilesByFile("wasser1.os")
}

// RoadTiles returns the first global index and count of weg.os.
func (g *GlobalTiles) RoadTiles() (first, count int) {
	return g.tilesByFile("weg.os")
}

func (g *GlobalTiles) tilesByFile(name string) (first, count int) {
	if g == nil {
		return 0, 0
	}
	for _, r := range g.Ranges {
		if r.File == name {
			return r.First, r.Count
		}
	}
	return 0, 0
}

// terrainTypeID maps each .os file to the set id the engine assigns it. The
// seven base files take ids 0..6 in pointer-table order. The four water sets
// are explicit re-loads stamped 11..14 by the original; the global 181-tile
// array uses wasser1's re-load (11) and never the distinct-file slots 7..10.
var terrainTypeID = map[string]int{
	"weg.os":       0,
	"schnee.os":    1,
	"rock.os":      2,
	"wiese.os":     3,
	"waldboden.os": 4,
	"gruenwald.os": 5,
	"gelbgras.os":  6,
	"wasser1.os":   11,
	"wasser2.os":   12,
	"wasser3.os":   13,
	"wasser4.os":   14,
}

// Source reports which file and local index a global tile came from.
func (g *GlobalTiles) Source(i int) (string, int, bool) {
	for _, r := range g.Ranges {
		if i >= r.First && i < r.First+r.Count {
			return r.File, i - r.First, true
		}
	}
	return "", 0, false
}
