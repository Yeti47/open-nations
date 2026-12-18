package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Territory: one region per city on the half-resolution owner map. The
// state lives in save.Territory, so it is what the save holds and what
// a reload sees.

// region returns the region of a city id ([id]), nil if none.
func (w *World) region(id uint32) *assets.TerritoryRegion {
	t := &w.save.Territory
	for i := range t.Regions {
		if t.Regions[i].ID == id {
			return &t.Regions[i]
		}
	}
	return nil
}

// regionFor: the city's region, created on first use (drawn 0, width
// N/2) at the end. The faction is set by the caller.
func (w *World) regionFor(id uint32) *assets.TerritoryRegion {
	if r := w.region(id); r != nil {
		return r
	}
	t := &w.save.Territory
	half := w.n() / 2
	if len(t.Map) != half*half {
		t.Map = make([]byte, half*half)
		for i := range t.Map {
			t.Map[i] = assets.MapUnclaimed
		}
	}
	t.Regions = append(t.Regions, assets.TerritoryRegion{ID: id, Width: uint32(half)})
	return &t.Regions[len(t.Regions)-1]
}

// borderColour: the faction's border mark bits.
var borderColour = [3]uint16{0x04, 0x08, 0x0C}

const (
	borderMark = 0x40 // grid byte +2: a border mark (kept by the erase)
	borderBits = 0x0C // grid byte +2: the mark's faction colour
)

// growTerritory is event 0x55 with +0x1F = 1: the city's region takes
// the faction and the disc the original, is refilled and gets its
// border marks.
func (w *World) growTerritory(city uint32, faction uint32, x, y, r int) {
	rg := w.regionFor(city)
	rg.Faction = faction
	rg.Discs = append(rg.Discs, [3]int32{int32(x >> 1), int32(y >> 1), int32((r - 2) >> 1)})
	w.fillRegion(rg, false)
	if !rg.Drawn {
		w.markBorders(rg, true)
	}
}

// shrinkTerritory is event 0x55 with +0x1F = 0, posted by every destroyed
// building (second call) with its city and cell: the city's region
// (created by if missing) loses its first disc centred on (x/2, y/2), is
// cleared and refilled, every region is refilled in list order, and a
// region left without discs is deleted (drawn marks erased, table entry
// cleared).
func (w *World) shrinkTerritory(city uint32, x, y int) {
	rg := w.regionFor(city)
	for i, d := range rg.Discs {
		if d[0] == int32(x/2) && d[1] == int32(y/2) {
			rg.Discs = append(rg.Discs[:i:i], rg.Discs[i+1:]...)
			break
		}
	}
	w.fillRegion(rg, true)
	t := &w.save.Territory
	for i := range t.Regions {
		w.fillRegion(&t.Regions[i], false)
	}
	if len(rg.Discs) != 0 {
		return
	}
	delete(w.regionAreas, city)
	if rg.Drawn {
		w.markBorders(rg, false)
	}
	for i := range t.Regions {
		if t.Regions[i].ID == city {
			t.Regions = append(t.Regions[:i:i], t.Regions[i+1:]...)
			break
		}
	}
}

// markBorders draws or erases the region's border marks on grid byte +2
// of cell (2x, 2y): the colour bits 0x0C are replaced by the faction's
// (none when erasing), 0x40 is set either way.
func (w *World) markBorders(rg *assets.TerritoryRegion, draw bool) {
	n := w.n()
	col := uint16(0)
	if draw && int(rg.Faction) < len(borderColour) {
		col = borderColour[rg.Faction]
	}
	for _, b := range rg.Border {
		c := &w.save.Cells[wrap(int(b[1])<<1, n)*n+wrap(int(b[0])<<1, n)]
		c.Fog = c.Fog&^borderBits | col | borderMark
	}
	rg.Drawn = draw
}

// fillRegion: drawn marks are erased first (and redrawn at the end);
// with clear the region's bytes are released; every disc claims its
// unclaimed half-cells (i, j in [-r, r), i² + j² < r²), then the box
// around the discs is cleaned (a claimed half-cell without a
// horizontal or without a vertical neighbour of the region is
// released, rows outer) and the border list rebuilt (claimed
// half-cells with a 4-neighbour outside the region).
func (w *World) fillRegion(rg *assets.TerritoryRegion, clear bool) {
	m := w.save.Territory.Map
	half := int(rg.Width)
	if half <= 0 || len(m) != half*half {
		return
	}
	id := byte(rg.ID)
	drawn := rg.Drawn
	if drawn {
		w.markBorders(rg, false)
	}
	if clear {
		for i, v := range m {
			if v == id {
				m[i] = assets.MapUnclaimed
			}
		}
	}
	defer func() {
		if drawn {
			w.markBorders(rg, true)
		}
	}()
	rg.Border = rg.Border[:0]
	if len(rg.Discs) == 0 {
		return
	}
	if w.regionAreas == nil {
		w.regionAreas = map[uint32]int32{}
	}
	minX, maxX, minY, maxY := 0xFFFF, 0, 0xFFFF, 0
	for _, d := range rg.Discs {
		r := int(d[2])
		for j := -r; j < r; j++ {
			for i := -r; i < r; i++ {
				if i*i+j*j >= r*r {
					continue
				}
				x, y := wrap(int(d[0])+i, half), wrap(int(d[1])+j, half)
				if m[y*half+x] == assets.MapUnclaimed {
					m[y*half+x] = id
					w.regionAreas[rg.ID]++
				}
				minX, maxX = min(minX, x), max(maxX, x)
				minY, maxY = min(minY, y), max(maxY, y)
			}
		}
	}
	if maxX < minX || maxY < minY {
		return
	}
	at := func(x, y int) bool { return m[wrap(y, half)*half+wrap(x, half)] == id }
	for y := minY - 1; y <= maxY+1; y++ {
		for x := minX - 1; x <= maxX+1; x++ {
			if !at(x, y) {
				continue
			}
			if (!at(x+1, y) && !at(x-1, y)) || (!at(x, y+1) && !at(x, y-1)) {
				m[wrap(y, half)*half+wrap(x, half)] = assets.MapUnclaimed
				w.regionAreas[rg.ID]--
				continue
			}
			if !at(x+1, y) || !at(x-1, y) || !at(x, y+1) || !at(x, y-1) {
				rg.Border = append(rg.Border, [2]int32{int32(wrap(x, half)), int32(wrap(y, half))})
			}
		}
	}
}

// territoryAt: the region owning the cell's half-cell, nil when
// unclaimed.
func (w *World) territoryAt(x, y int) *assets.TerritoryRegion {
	m := w.save.Territory.Map
	half := w.n() / 2
	if half <= 0 || len(m) != half*half {
		return nil
	}
	v := m[wrap(y>>1, half)*half+wrap(x>>1, half)]
	if v == assets.MapUnclaimed {
		return nil
	}
	return w.region(uint32(v))
}

// inTerritory: whether a region other than except (-1 none) owns the
// corner half-cells (all four, or any with any set).
func (w *World) inTerritory(x, y, h, wd int, any bool, except int64) bool {
	for i := range w.save.Territory.Regions {
		rg := &w.save.Territory.Regions[i]
		if int64(rg.ID) != except && w.ownsCorners(rg, x, y, h, wd, any) {
			return true
		}
	}
	return false
}

// ownsCorners: the region owns the half-cells (x/2, y/2), (x/2 - w/2,
// y/2), (x/2 - w/2, y/2 - h/2) and (x/2, y/2 - h/2): all four, or one of
// them with any.
func (w *World) ownsCorners(rg *assets.TerritoryRegion, x, y, h, wd int, any bool) bool {
	m := w.save.Territory.Map
	half := int(rg.Width)
	if half <= 0 || len(m) != half*half {
		return false
	}
	x0, y0 := wrap(wrap(x, w.n())>>1, half), wrap(wrap(y, w.n())>>1, half)
	x1, y1 := wrap(x0-(wd>>1), half), wrap(y0-(h>>1), half)
	id := byte(rg.ID)
	hits := 0
	for _, c := range [4][2]int{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} {
		if m[c[1]*half+c[0]] == id {
			hits++
		}
	}
	return hits == 4 || (any && hits > 0)
}
