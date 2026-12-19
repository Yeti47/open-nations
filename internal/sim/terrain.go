package sim

import (
	"fmt"
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Seeded mission terrain generator ("Terrain generator"): the original.

const (
	terrainClasses    = 11 // land classes 0..10 + water class 11
	terrainShoreClass = 10 // weg.os slot in TileSetOrder
	heightSnow        = 250
	heightForest      = 200
	heightHill        = 130
	lakeMaxSpan       = 20 // max height span in lake r+1 box
	shadeMin          = 128
	shadeMax          = 0xEF // 239
)

// CellShade computes a cell's shade byte from its four cardinal neighbours'
// heights (h(x,y-1), h(x+1,y), h(x,y+1), h(x-1,y)). The float32 casts match
// the original's 32-bit intermediate results.
func CellShade(hUp, hRight, hDown, hLeft uint16) byte {
	a := float64(int32(hLeft) - int32(hRight))
	b := float64(int32(hDown) - int32(hUp))

	// float64(...) around each product keeps arm64 from fusing it
	// (lockstep); amd64 never fuses, so the x87 match is unchanged.
	l1 := math.Sqrt(float64(a*a) + 1024.0)
	v1x := float32(-32.0 / l1)
	v1z := a / l1

	l2 := math.Sqrt(float64(b*b) + 1024.0)
	v2y := float32(-32.0 / l2)

	nx := float32(-float64(v2y) * v1z)
	nz := float64(v2y) * float64(v1x)

	s2 := float32(math.Sqrt(2.0))
	lx := 1.0 / float64(s2)
	lx32 := float32(lx)

	v := int(float64((float64(lx*nz)+float64(float64(lx32)*float64(nx)))*320.0) - 64.0)
	if v < shadeMin {
		return shadeMin
	}
	if v >= 0xF0 {
		return shadeMax
	}
	return byte(v)
}

// ReshadeTerrain recomputes the shade byte of every cell in cells from its
// four cardinal neighbours' heights (shade sweep), preserving the tile index
// in the high byte of Packed.
func ReshadeTerrain(cells []assets.Cell, log2Size uint32) {
	n := 1 << log2Size
	mask := n - 1
	for y := 0; y < n; y++ {
		ym := ((y - 1) & mask) << log2Size
		yp := ((y + 1) & mask) << log2Size
		y0 := y << log2Size
		for x := 0; x < n; x++ {
			hUp := cells[ym|x].Height
			hRight := cells[y0|((x+1)&mask)].Height
			hDown := cells[yp|x].Height
			hLeft := cells[y0|((x-1)&mask)].Height
			shade := uint16(CellShade(hUp, hRight, hDown, hLeft))
			cells[y0|x].Packed = (cells[y0|x].Packed & 0xFF00) | shade
		}
	}
}

// InitTerrainCells allocates and initializes an N×N cell grid as the original
// does before terrain generation.
func InitTerrainCells(log2Size uint32) []assets.Cell {
	n := 1 << log2Size
	cells := make([]assets.Cell, n*n)
	for i := range cells {
		cells[i] = assets.Cell{Entity: 0xFFFF, Packed: 0x0007}
	}
	return cells
}

// GenerateTerrain runs the terrain generator to produce the N×N cell grid
// (N = 1<<log2Size) and returns the resulting cells and the post-generation
// msvcRand state so mission start can continue the same RNG stream.
func GenerateTerrain(log2Size uint32, seed int32, tiles *assets.GlobalTiles) ([]assets.Cell, uint32, error) {
	if log2Size < 4 || log2Size > 10 {
		return nil, 0, fmt.Errorf("terrain log2Size %d out of range [4, 10]", log2Size)
	}
	if tiles == nil || len(tiles.Ranges) < terrainClasses+1 {
		return nil, 0, fmt.Errorf("terrain generation requires %d global tile ranges", terrainClasses+1)
	}

	n := 1 << log2Size
	mask := n - 1
	cells := InitTerrainCells(log2Size)
	classes := make([]byte, n*n)
	rng := msvcRand{state: uint32(seed)} // The original

	generateHills(cells, classes, log2Size, &rng)

	lakes := (n >> 6) * (n >> 6)
	for i := 0; i < lakes; i++ {
		r := int(rng.next())%3 + 2
		var lx, ly int
		var level uint16
		for {
			lx = int(rng.next()) & mask
			ly = int(rng.next()) & mask
			level = lakeLevel(cells, classes, log2Size, lx, ly, r)
			if level != 0 {
				break
			}
		}
		carveLake(cells, classes, log2Size, lx, ly, r, level, &rng)
	}

	applyTerrainTiles(cells, classes, log2Size, tiles, &rng)
	ReshadeTerrain(cells, log2Size)
	return cells, rng.state, nil
}

// generateHills: resets heights to 0, seeds base class 8|parity, and deposits
// (N/16)^2 hill chains.
func generateHills(cells []assets.Cell, classes []byte, log2Size uint32, rng *msvcRand) {
	n := 1 << log2Size
	mask := n - 1
	for i := range cells {
		cells[i].Height = 0
		classes[i] = byte(((i>>log2Size)&i)&1) | 8
	}

	chains := (n >> 4) * (n >> 4)
	for c := 0; c < chains; c++ {
		cx := int(rng.next()) & mask
		cy := int(rng.next()) & mask
		length := int(rng.next()) & 7
		r := int(rng.next()) & 0x1F
		parity := classes[((cy&mask)<<log2Size)|(cx&mask)] & 1

		for step := 0; step < length; step++ {
			r6 := r * 6
			for dy := -r6; dy <= r6; dy++ {
				row := ((cy + dy) & mask) << log2Size
				dy2 := dy * dy
				for dx := -r6; dx <= r6; dx++ {
					d2 := dx*dx + dy2
					var bump int
					if d2 < 64 {
						bump = r*2 - ((d2 * r) >> 6)
					} else {
						bump = (r << 6) / d2
					}
					if bump == 0 {
						continue
					}
					idx := row | ((cx + dx) & mask)
					cells[idx].Height = uint16(int(cells[idx].Height) + (bump*4)/5)
					h := int(cells[idx].Height)
					var cls byte
					switch {
					case h > heightSnow:
						cls = 2
					case h > heightForest:
						cls = 4
					case h > heightHill:
						cls = 6
					}
					if cls != classes[idx]&0xFE {
						classes[idx] = parity + cls
					}
				}
			}
			cx += int(rng.next())%(r|1) - (r >> 1)
			cy += int(rng.next())%(r|1) - (r >> 1)
			r = (r - 15) + int(rng.next())%31
			if r >= 32 {
				r = 31
			} else if r < 0 {
				r = 0
			}
		}
	}
}

// lakeLevel: checks the (r+1) box around (lx, ly) for water, heights above
// heightSnow, or height span > lakeMaxSpan; returns minimum height or 0 to
// reject.
func lakeLevel(cells []assets.Cell, classes []byte, log2Size uint32, lx, ly, r int) uint16 {
	mask := (1 << log2Size) - 1
	r1 := r + 1
	mn, mx := 0x7FFF, 0
	for dy := -r1; dy <= r1; dy++ {
		row := ((ly + dy) & mask) << log2Size
		for dx := -r1; dx <= r1; dx++ {
			idx := row | ((lx + dx) & mask)
			h := int(cells[idx].Height)
			if h < mn {
				mn = h
			}
			if h > mx {
				mx = h
			}
			if h > heightSnow || classes[idx] == terrainClasses {
				return 0
			}
		}
	}
	if mx-mn > lakeMaxSpan {
		return 0
	}
	return uint16(mn)
}

// carveLake: flattens the (r+1) disc to level, sets water inside r (with coin
// flip on dx==r or dy==r), and marks adjacent land within r+5 as shore class 10.
func carveLake(cells []assets.Cell, classes []byte, log2Size uint32, lx, ly, r int, level uint16, rng *msvcRand) {
	mask := (1 << log2Size) - 1
	r1 := r + 1
	r1sq := r1 * r1
	r2 := r * r
	for dy := -r1; dy <= r1; dy++ {
		row := ((ly + dy) & mask) << log2Size
		dy2 := dy * dy
		for dx := -r1; dx <= r1; dx++ {
			d2 := dx*dx + dy2
			if d2 > r1sq {
				continue
			}
			idx := row | ((lx + dx) & mask)
			cells[idx].Height = level
			if d2 <= r2 && ((dx != r && dy != r) || rng.next()&1 != 0) {
				classes[idx] = terrainClasses
			}
		}
	}

	r5 := r + 5
	for dy := -r5; dy <= r5; dy++ {
		y := (ly + dy) & mask
		row := y << log2Size
		for dx := -r5; dx <= r5; dx++ {
			x := (lx + dx) & mask
			idx := row | x
			if classes[idx] == terrainClasses {
				continue
			}
			if touchesClass(classes, log2Size, x, y, terrainClasses) {
				classes[idx] = terrainShoreClass
			}
		}
	}
}

func touchesClass(classes []byte, log2Size uint32, x, y int, target byte) bool {
	mask := (1 << log2Size) - 1
	for ny := -1; ny <= 1; ny++ {
		row := ((y + ny) & mask) << log2Size
		for nx := -1; nx <= 1; nx++ {
			if ny == 0 && nx == 0 {
				continue
			}
			if classes[row|((x+nx)&mask)] == target {
				return true
			}
		}
	}
	return false
}

// applyTerrainTiles: maps each cell's terrain class to a global tile index
// via the .os WeightTable.
func applyTerrainTiles(cells []assets.Cell, classes []byte, log2Size uint32, tiles *assets.GlobalTiles, rng *msvcRand) {
	n := 1 << log2Size
	for y := 0; y < n; y++ {
		row := y << log2Size
		for x := 0; x < n; x++ {
			idx := row | x
			v := rng.next() & 0xFF
			c := classes[idx]
			rngEntry := &tiles.Ranges[c]
			tileIdx := byte(rngEntry.First) + rngEntry.WeightTable[v]
			cells[idx].Packed = uint16(tileIdx) << 8
		}
	}
}

// flattenBuildingTerrain ports the original's Kind-1 branch: averages the heights
// of the 1-cell border ring around the (Cols+2)×(Rows+2) box anchored at (x+1,
// y+1), levels that box to the average height, stamps non-road cells with weg.os
// (rand() % (wegCount-1)) + Fog |= 0x41, reshades the (Cols+4)×(Rows+4) enclosing
// box, and sets Fog |= 0x80 on (x, y).
func (w *World) flattenBuildingTerrain(x, y int, obj assets.ODBObject) {
	n := w.n()
	if n == 0 || len(w.save.Cells) < n*n {
		return
	}
	px, py := x+1, y+1
	rows, cols := obj.Rows+2, obj.Cols+2
	if rows <= 0 || cols <= 0 {
		return
	}
	sum, cnt := 0, 0
	for dx := 0; dx > -cols; dx-- {
		cx := wrap(px+dx, n)
		for dy := 0; dy > -rows; dy-- {
			if dx == 0 || dy == 0 || dx == 1-cols || dy == 1-rows {
				cy := wrap(py+dy, n)
				sum += int(w.save.Cells[cy*n+cx].Height)
				cnt++
			}
		}
	}
	avg := uint16(sum / cnt)

	wegFirst, wegCount := w.tiles.RoadTiles()
	for dx := 0; dx > -cols; dx-- {
		cx := wrap(px+dx, n)
		for dy := 0; dy > -rows; dy-- {
			cy := wrap(py+dy, n)
			c := &w.save.Cells[cy*n+cx]
			c.Height = avg
			if wegCount > 1 {
				ti := c.TileIndex()
				if ti < wegFirst || ti >= wegFirst+wegCount {
					tile := wegFirst + int(w.rng.next())%(wegCount-1)
					c.Packed = (c.Packed & 0x00FF) | (uint16(tile) << 8)
					c.Fog |= 0x41
				}
			}
		}
	}

	for dx := 1; dx >= -cols; dx-- {
		cx := wrap(px+dx, n)
		xm := wrap(cx-1, n)
		xp := wrap(cx+1, n)
		for dy := 1; dy >= -rows; dy-- {
			cy := wrap(py+dy, n)
			ym := wrap(cy-1, n)
			yp := wrap(cy+1, n)
			hUp := w.save.Cells[ym*n+cx].Height
			hRight := w.save.Cells[cy*n+xp].Height
			hDown := w.save.Cells[yp*n+cx].Height
			hLeft := w.save.Cells[cy*n+xm].Height
			shade := uint16(CellShade(hUp, hRight, hDown, hLeft))
			c := &w.save.Cells[cy*n+cx]
			c.Packed = (c.Packed & 0xFF00) | shade
		}
	}
	w.save.Cells[wrap(y, n)*n+wrap(x, n)].Fog |= fogAnchor
}

// applyRoadWear ports the original's Kind-0 footstep road wear: every
// Kind-0 unit rolls rand() % 10 == 0 first, then mobile unit slots
// (Transporter 9, Hunter 0x11, Woodcutter 0x13, Miner 0x1B, Trader 0x1C,
// Soldiers 0x1D..0x24) below height 250 wear a non-road tile into weg.os
// (Fog |= 0x41).
func (w *World) applyRoadWear(e *assets.Entity, x, y int) {
	if e == nil || e.Kind != 0 {
		return
	}
	wegFirst, wegCount := w.tiles.RoadTiles()
	if wegCount <= 1 {
		return
	}
	if w.rng.next()%10 != 0 {
		return
	}
	switch r := w.roleOf(e); {
	case r == SlotTransporter || r == slotHunter || r == 0x13 || r == 0x1B || r == slotTrader:
	case r >= patrolFirst && r <= patrolLast:
	default:
		return
	}
	n := w.n()
	c := &w.save.Cells[wrap(y, n)*n+wrap(x, n)]
	if int(c.Height) >= heightSnow {
		return
	}
	ti := c.TileIndex()
	if ti < wegFirst || ti >= wegFirst+wegCount {
		tile := wegFirst + int(w.rng.next())%(wegCount-1)
		c.Packed = (c.Packed & 0x00FF) | (uint16(tile) << 8)
		c.Fog |= 0x41
	}
}
