package engine

import "github.com/Yeti47/open-nations/internal/assets"

// blendKey identifies a 2x2 block of tiles by their global indices. The engine
// caches generated transition tiles by the four terrain-type bytes (keys its
// std:map the same way); we key by tile index, which is finer but equally
// correct and avoids re-blending identical blocks.
type blendKey [4]int

// blendCache memoises bilinear transition tiles.
type blendCache struct {
	tiles *assets.GlobalTiles
	m     map[blendKey][]byte
	w, h  int
}

func newBlendCache(tiles *assets.GlobalTiles) *blendCache {
	w, h := 64, 64
	if len(tiles.Tiles) > 0 {
		w, h = tiles.Tiles[0].Width, tiles.Tiles[0].Height
	}
	return &blendCache{tiles: tiles, m: make(map[blendKey][]byte), w: w, h: h}
}

// tile fetches a tile's pixels, falling back to the first tile for an
// out-of-range index (map edges).
func (bc *blendCache) tile(i int) []byte {
	if t, ok := bc.tiles.Tile(i); ok {
		return t.Pix
	}
	if len(bc.tiles.Tiles) > 0 {
		return bc.tiles.Tiles[0].Pix
	}
	return make([]byte, bc.w*bc.h*4)
}

// get returns the pixels to draw for a 2x2 block of tiles, ordered
// [top-left, top-right, bottom-left, bottom-right].
//
// A block whose four tiles share a terrain type draws the plain tile, so the
// interior of a region keeps its crisp texture. Only blocks that straddle a
// terrain-type boundary are bilinearly blended, which fades the boundary. This
// matches the engine's fast path (skip the blend when the four tiles' type
// bytes are equal).
func (bc *blendCache) get(k blendKey) []byte {
	if p, ok := bc.m[k]; ok {
		return p
	}
	t0 := bc.tiles.TerrainType(k[0])
	if t0 >= 0 && t0 == bc.tiles.TerrainType(k[1]) &&
		t0 == bc.tiles.TerrainType(k[2]) && t0 == bc.tiles.TerrainType(k[3]) {
		p := bc.tile(k[0])
		bc.m[k] = p
		return p
	}
	p := bc.bilinear(k)
	bc.m[k] = p
	return p
}

// BlendPixels returns the bilinear 2x2 transition tile for the four global tile
// indices, ordered [top-left, top-right, bottom-left, bottom-right]. Unlike the
// internal tile-index-keyed cache, this always blends; the GPU renderer uses it
// to build the type-keyed transition atlas the original engine caches.
func BlendPixels(tiles *assets.GlobalTiles, a, b, c, d int) []byte {
	w, h := 64, 64
	if len(tiles.Tiles) > 0 {
		w, h = tiles.Tiles[0].Width, tiles.Tiles[0].Height
	}
	bc := &blendCache{tiles: tiles, w: w, h: h}
	return bc.bilinear(blendKey{a, b, c, d})
}

// bilinear mixes four tiles with the weights the engine uses: top-left
// (w-1-x)(h-1-y), top-right x(h-1-y), bottom-left (w-1-x)y, bottom-right xy.
// The result is a smooth gradient across the block.
func (bc *blendCache) bilinear(k blendKey) []byte {
	w, h := bc.w, bc.h
	a, b, c, d := bc.tile(k[0]), bc.tile(k[1]), bc.tile(k[2]), bc.tile(k[3])
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		wy0 := h - 1 - y
		wy1 := y
		for x := 0; x < w; x++ {
			wx0 := w - 1 - x
			wx1 := x
			w0 := wx0 * wy0
			w1 := wx1 * wy0
			w2 := wx0 * wy1
			w3 := wx1 * wy1
			tot := w0 + w1 + w2 + w3
			if tot == 0 {
				tot = 1
			}
			si := (y*w + x) * 4
			for ch := 0; ch < 3; ch++ {
				v := int(a[si+ch])*w0 + int(b[si+ch])*w1 +
					int(c[si+ch])*w2 + int(d[si+ch])*w3
				out[si+ch] = byte(v / tot)
			}
			out[si+3] = 0xff
		}
	}
	return out
}
