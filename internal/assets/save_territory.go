package assets

// Territory is the saved region state: one region per city and the
// half-resolution owner map.
type Territory struct {
	Regions []TerritoryRegion
	// Map has one byte per 2×2 cells, (N/2)² row-major (x + (N/2)·y):
	// the owning region id, 0xFF when unclaimed.
	Map []byte
}

// TerritoryRegion is one 0x2C-byte region.
type TerritoryRegion struct {
	ID      uint32 // +0x00: the city id
	Faction uint32 // +0x04
	Drawn   bool   // +0x08: the border marks are on the grid
	Width   uint32 // +0x0C: N/2
	// Border is the list +0x10 of half-resolution border cells.
	Border [][2]int32
	// Discs is the list +0x1C: (x/2, y/2, r/2) per grown disc.
	Discs [][3]int32
}

// MapUnclaimed is the territory map byte of a half-cell no region owns.
const MapUnclaimed = 0xFF

// readTerritory reads the original's block.
func readTerritory(c *byteCursor) (Territory, error) {
	var t Territory
	n, err := c.u32()
	if err != nil {
		return t, err
	}
	for i := uint32(0); i < n; i++ {
		var r TerritoryRegion
		if r.ID, err = c.u32(); err != nil {
			return t, err
		}
		if r.Faction, err = c.u32(); err != nil {
			return t, err
		}
		d, err := c.u8()
		if err != nil {
			return t, err
		}
		r.Drawn = d != 0
		if r.Width, err = c.u32(); err != nil {
			return t, err
		}
		nb, err := c.u32()
		if err != nil {
			return t, err
		}
		r.Border = make([][2]int32, nb)
		for k := range r.Border {
			for j := range r.Border[k] {
				v, err := c.u32()
				if err != nil {
					return t, err
				}
				r.Border[k][j] = int32(v)
			}
		}
		nd, err := c.u32()
		if err != nil {
			return t, err
		}
		r.Discs = make([][3]int32, nd)
		for k := range r.Discs {
			for j := range r.Discs[k] {
				v, err := c.u32()
				if err != nil {
					return t, err
				}
				r.Discs[k][j] = int32(v)
			}
		}
		t.Regions = append(t.Regions, r)
	}
	sz, err := c.u32()
	if err != nil {
		return t, err
	}
	if sz > uint32(len(c.b)-c.off) {
		return t, c.skip(int(sz))
	}
	t.Map = append([]byte(nil), c.b[c.off:c.off+int(sz)]...)
	return t, c.skip(int(sz))
}
