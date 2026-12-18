package assets

import "fmt"

// OS is a terrain tile set (.os).
type OS struct {
	Tiles []Tile
	// WeightTable is the 256-entry cumulative tile frequency lookup table built
	// at +0x10 by the original from each tile's +0x20 Weight.
	WeightTable [256]byte
}

// Tile is one 64x64 terrain tile.
type Tile struct {
	Width  int
	Height int
	// Weight is the tile-variant frequency weight used by the original to build
	// OS.WeightTable (255 for land, 100 for water/road, 32 for rare tiles) —
	// +0x20.
	Weight uint32
	// Pix is RGBA, row-major, top-down.
	Pix []byte
}

// LoadOS parses a .os file. Layout: an 8-byte header, then per tile a
// 36-byte descriptor (16-byte GUID, width, height, two words, weight)
// followed by uncompressed BGRA pixels.
func LoadOS(path string) (*OS, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	count, err := mustU32(b, 4, "tile count")
	if err != nil {
		return nil, err
	}

	off := 8
	os := &OS{Tiles: make([]Tile, 0, count)}
	for i := 0; i < int(count); i++ {
		if off+36 > len(b) {
			return nil, fmt.Errorf("%s: tile %d descriptor out of range at 0x%x", path, i, off)
		}
		w, _ := u32(b, off+0x10)
		h, _ := u32(b, off+0x14)
		weight, _ := u32(b, off+0x20)
		if w == 0 || h == 0 || w > 4096 || h > 4096 {
			return nil, fmt.Errorf("%s: tile %d implausible size %dx%d", path, i, w, h)
		}
		n := int(w) * int(h) * 4
		pix := b[off+36:]
		if len(pix) < n {
			return nil, fmt.Errorf("%s: tile %d pixels truncated (%d/%d)", path, i, len(pix), n)
		}
		rgba := make([]byte, n)
		bgraToRGBA(rgba, pix[:n], false)
		for k := 3; k < n; k += 4 {
			rgba[k] = 0xff // terrain is opaque; the alpha byte is unused
		}
		os.Tiles = append(os.Tiles, Tile{
			Width:  int(w),
			Height: int(h),
			Weight: weight,
			Pix:    rgba,
		})
		off += 36 + n
	}
	if off != len(b) {
		return nil, fmt.Errorf("%s: tile walk ended at %d of %d bytes", path, off, len(b))
	}
	var total int
	for _, t := range os.Tiles {
		total += int(t.Weight)
	}
	if total > 0 {
		cum, prev := 0, 0
		for i, t := range os.Tiles {
			cum += int(t.Weight)
			next := (cum * 256) / total
			for j := prev; j < next && j < len(os.WeightTable); j++ {
				os.WeightTable[j] = byte(i)
			}
			prev = next
		}
	}
	return os, nil
}
