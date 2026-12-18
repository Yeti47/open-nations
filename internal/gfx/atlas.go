package gfx

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
)

const (
	// atlasSize is a 2048x2048 RGBA texture. Each tile occupies a 66x66 slot:
	// the 64x64 tile art plus a one-pixel replicated border so that linear
	// filtering at fractional zoom never samples a neighbouring tile.
	atlasSize = 2048
	tileSize  = 64
	pad       = 1
	slotSize  = tileSize + 2*pad
	maxSlots  = (atlasSize / slotSize) * (atlasSize / slotSize)

	// Water animates once per second through four frames. Each frame has the
	// four wasser variants and its own transition set (steps by 4, wrapping
	// at 16).
	waterFrames   = 4
	waterVariants = 4
)

// transitionMasks maps each tile of transition1..4.os, in file order, to the
// 2x2 water mask it paints. The mask table at stores four 0/1 bytes per tile;
// the original replaces each 1 with the water-set id and permutes the bytes
// into the runtime key order. Decoded, that order is:
//
//	bit 0 = (x,y), bit 1 = (x,y+1), bit 2 = (x+1,y), bit 3 = (x+1,y+1)
//
// which is exactly the blend-key/corner order. The 14 values cover every mixed
// block (1..14); all-land (0) and all-water (15) never use a shore tile.
var transitionMasks = [14]uint8{12, 10, 3, 5, 8, 2, 1, 4, 14, 11, 7, 13, 6, 9}

// atlasSlot is the top-left pixel of a padded 66x66 slot in the atlas
// (130x130 when the art is upscaled ×2).
type atlasSlot struct{ x, y int }

// uv returns the texture coordinates of the 64x64 tile's outer corners. These
// are the diamond's four vertices: the CPU compositor maps texture (0,0) to the
// top vertex, (w,0) to the right, (w,h) to the bottom and (0,h) to the left
// (internal/engine.Canvas.BlitDiamond). The original engine draws the same
// square texture projected onto the diamond.
func (s atlasSlot) uv() (u0, v0, u1, v1 float32) {
	return s.uvScaled(1)
}

// uvScaled is uv for an atlas whose tiles are scaled by k.
func (s atlasSlot) uvScaled(k int) (u0, v0, u1, v1 float32) {
	t := tileSize * k
	return float32(s.x + pad), float32(s.y + pad),
		float32(s.x + pad + t), float32(s.y + pad + t)
}

// terrainAtlas caches base tiles by global index and 2x2 transitions by the
// four terrain-type bytes, mirroring the original's map key. It also holds the
// four water animation frames and their prebaked shore sets.
type terrainAtlas struct {
	tiles *assets.GlobalTiles
	img   *ebiten.Image
	// k is the texture scale (1 = original art; 2 with the upscale
	// enhancement): tiles are uploaded k·64 px wide into k·2048² px.
	k      int
	scaler func(pix []byte, w, h, k int) []byte
	// shorePix keeps the transition1..4.os art so a rescale can upload it
	// again ([frame][mask]).
	shorePix [waterFrames][16][]byte

	base   map[int]atlasSlot
	blends map[[4]int]atlasSlot

	// waterTiles is [frame][variant]; frame 0 reuses the base global tiles.
	waterTiles [waterFrames][waterVariants]atlasSlot
	// waterShore is [frame][2x2 water mask]; masks 0 and 15 are unused.
	waterShore [waterFrames][16]atlasSlot
	// waterIndex is the tile array index to blend for [frame][variant].
	waterIndex [waterFrames][waterVariants]int
	waterFirst int
	waterType  int
	hasWater   bool

	used int
	x, y int
}

func newTerrainAtlas(tiles *assets.GlobalTiles) *terrainAtlas {
	return newTerrainAtlasScaled(tiles, 1, nil)
}

// newTerrainAtlasScaled is the atlas with every tile scaled by k through
// scaler (k = 1: the original art, scaler unused).
func newTerrainAtlasScaled(tiles *assets.GlobalTiles, k int, scaler func(pix []byte, w, h, k int) []byte) *terrainAtlas {
	if k < 1 || scaler == nil {
		k = 1
	}
	a := &terrainAtlas{
		tiles:     tiles,
		k:         k,
		scaler:    scaler,
		img:       ebiten.NewImage(atlasSize*k, atlasSize*k),
		base:      map[int]atlasSlot{},
		blends:    map[[4]int]atlasSlot{},
		waterType: tiles.WaterTerrainType(),
	}
	// Preload the base tile art so the first frame never has to upload.
	for i := range tiles.Tiles {
		a.baseSlot(i)
	}
	return a
}

// padTile copies a 64x64 RGBA tile into a 66x66 slot with a replicated border.
func padTile(pix []byte) []byte {
	return padTileSize(pix, tileSize)
}

// padTileSize copies a t×t RGBA tile into a (t+2)² slot with a replicated
// border.
func padTileSize(pix []byte, t int) []byte {
	slot := t + 2*pad
	out := make([]byte, slot*slot*4)
	rowBytes := t * 4
	for y := 0; y < t; y++ {
		src := pix[y*rowBytes : (y+1)*rowBytes]
		dst := out[(y+pad)*slot*4:]
		copy(dst[pad*4:], src)
		copy(dst[:pad*4], src[:4])
		copy(dst[(pad+t)*4:], src[rowBytes-4:])
	}
	// Top and bottom borders replicate the first and last rows.
	first := out[pad*slot*4:]
	copy(out[:pad*slot*4], first[:pad*slot*4])
	last := out[(pad+t-1)*slot*4:]
	copy(out[(pad+t)*slot*4:], last[:pad*slot*4])
	return out
}

// add uploads one 64x64 RGBA tile and returns its slot. It returns false when
// the atlas is full. A scaled atlas scales the tile first and pads it after,
// so the replicated border matches the scaled edge.
func (a *terrainAtlas) add(pix []byte) (atlasSlot, bool) {
	if a.used >= maxSlots || len(pix) < tileSize*tileSize*4 {
		return atlasSlot{}, false
	}
	t, size := tileSize*a.k, atlasSize*a.k
	slot := t + 2*pad
	if a.x+slot > size {
		a.x = 0
		a.y += slot
	}
	if a.y+slot > size {
		return atlasSlot{}, false
	}
	s := atlasSlot{x: a.x, y: a.y}
	sub := a.img.SubImage(image.Rect(s.x, s.y, s.x+slot, s.y+slot)).(*ebiten.Image)
	sub.WritePixels(a.slotPixels(pix))
	a.x += slot
	a.used++
	return s, true
}

// slotPixels is the padded slot for one 64x64 tile: at texture scale k the
// tile (a generated blend included, blended at 64 px) is scaled first and
// padded after, so the replicated border repeats the scaled edge.
func (a *terrainAtlas) slotPixels(pix []byte) []byte {
	if a.k <= 1 {
		return padTile(pix)
	}
	pix = a.scaler(pix[:tileSize*tileSize*4], tileSize, tileSize, a.k) // [enhancement] upscale
	return padTileSize(pix, tileSize*a.k)
}

// uv is the slot's tile corners in this atlas's texels.
func (a *terrainAtlas) uv(s atlasSlot) (u0, v0, u1, v1 float32) {
	return s.uvScaled(a.k)
}

// rescaled builds the same atlas at texture scale k: the base tiles, the
// water frames and their shore sets are uploaded again, blends are
// regenerated on demand (and by prewarm). The receiver is left unchanged;
// the caller deallocates it.
func (a *terrainAtlas) rescaled(k int, scaler func(pix []byte, w, h, k int) []byte) *terrainAtlas {
	na := newTerrainAtlasScaled(a.tiles, k, scaler)
	if !a.hasWater {
		return na
	}
	na.waterFirst, na.waterIndex, na.shorePix = a.waterFirst, a.waterIndex, a.shorePix
	for f := 0; f < waterFrames; f++ {
		for v := 0; v < waterVariants; v++ {
			if f == 0 {
				na.waterTiles[f][v] = na.baseSlot(a.waterIndex[f][v])
				continue
			}
			slot, ok := na.add(a.tiles.Tiles[a.waterIndex[f][v]].Pix)
			if !ok {
				return na // atlas full: frame-0 water only
			}
			na.waterTiles[f][v] = slot
		}
		for _, mask := range transitionMasks {
			slot, ok := na.add(a.shorePix[f][mask])
			if !ok {
				return na
			}
			na.waterShore[f][mask] = slot
		}
	}
	na.hasWater = true
	return na
}

func (a *terrainAtlas) baseSlot(i int) atlasSlot {
	if s, ok := a.base[i]; ok {
		return s
	}
	t, ok := a.tiles.Tile(i)
	if !ok {
		if len(a.tiles.Tiles) == 0 {
			return atlasSlot{}
		}
		t = &a.tiles.Tiles[0]
	}
	s, ok := a.add(t.Pix)
	if !ok {
		return atlasSlot{}
	}
	a.base[i] = s
	return s
}

// blendSlot returns the transition texture for a terrain-type key. The texture
// is generated once from the first cell seen with that type combination, which
// is exactly how the original keys its std:map.
func (a *terrainAtlas) blendSlot(key [4]int, t0, t1, t2, t3 int) atlasSlot {
	if s, ok := a.blends[key]; ok {
		return s
	}
	pix := engine.BlendPixels(a.tiles, t0, t1, t2, t3)
	s, ok := a.add(pix)
	if !ok {
		// Atlas full: fall back to the plain top-left tile.
		return a.baseSlot(t0)
	}
	a.blends[key] = s
	return s
}

// waterVariant maps a global water tile index to its 0..3 variant. Only called
// for tiles whose terrain type is water.
func (a *terrainAtlas) waterVariant(t int) int {
	v := t - a.waterFirst
	if v >= 0 && v < waterVariants {
		return v
	}
	return 0
}

// frameTile returns the tile array index holding a water cell's art for the
// given animation frame. Frame 0 is the base global tile; frames 1..3 are the
// appended wasser2..4 tiles.
func (a *terrainAtlas) frameTile(frame, t int) int {
	return a.waterIndex[frame][a.waterVariant(t)]
}

// prewarm uploads every transition texture used by a save, so panning and
// water animation do not generate/upload new tiles mid-frame.
func (a *terrainAtlas) prewarm(s *assets.Savegame) {
	a.prewarmFrame(s, 0)
	if a.hasWater {
		for f := 1; f < waterFrames; f++ {
			a.prewarmFrame(s, f)
		}
	}
}

// prewarmFrame generates the blends for one water frame. Frame 0 is the static
// save's own types; later frames substitute 11+frame for water and use that
// frame's water art. Road/water blocks are skipped because the shore set is
// drawn instead.
func (a *terrainAtlas) prewarmFrame(s *assets.Savegame, frame int) {
	n := s.N
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			t0 := s.At(x, y).TileIndex()
			t1 := s.At(x, y+1).TileIndex()
			t2 := s.At(x+1, y).TileIndex()
			t3 := s.At(x+1, y+1).TileIndex()
			ty0 := a.tiles.TerrainType(t0)
			ty1 := a.tiles.TerrainType(t1)
			ty2 := a.tiles.TerrainType(t2)
			ty3 := a.tiles.TerrainType(t3)
			if frame > 0 && !isWaterType(ty0, a.waterType) && !isWaterType(ty1, a.waterType) &&
				!isWaterType(ty2, a.waterType) && !isWaterType(ty3, a.waterType) {
				continue
			}
			if _, ok := shoreMask(ty0, ty1, ty2, ty3, a.waterType); ok {
				continue
			}
			bt := [4]int{ty0, ty1, ty2, ty3}
			bi := [4]int{t0, t1, t2, t3}
			if frame > 0 {
				for i := 0; i < 4; i++ {
					if isWaterType(bt[i], a.waterType) {
						bt[i] = 11 + frame
						bi[i] = a.frameTile(frame, bi[i])
					}
				}
			}
			if bt[0] == bt[1] && bt[0] == bt[2] && bt[0] == bt[3] {
				continue
			}
			if _, ok := a.blends[bt]; ok {
				continue
			}
			a.blendSlot(bt, bi[0], bi[1], bi[2], bi[3])
		}
	}
}

// String is for -debug output.
func (a *terrainAtlas) String() string {
	shore := 0
	if a.hasWater {
		shore = waterFrames * len(transitionMasks)
	}
	return fmt.Sprintf("atlas %d/%d (base %d, blends %d, shore %d)",
		a.used, maxSlots, len(a.base), len(a.blends), shore)
}

// loadWaterSets installs the four water animation frames: wasser1..4 (four
// variants each) and the matching transition1..4.os shore set. Frame 0 reuses
// the global wasser1 tiles already in the base atlas. A missing or malformed
// set is not fatal: the renderer falls back to frame-0 art and generated blends.
func (a *terrainAtlas) loadWaterSets(dir string) error {
	first, count := a.tiles.WaterTiles()
	if count != waterVariants {
		return fmt.Errorf("wasser1.os: %d water tiles, want %d", count, waterVariants)
	}
	a.waterFirst = first
	for v := 0; v < waterVariants; v++ {
		a.waterTiles[0][v] = a.baseSlot(first + v)
		a.waterIndex[0][v] = first + v
	}

	for f := 1; f < waterFrames; f++ {
		name := fmt.Sprintf("wasser%d.os", f+1)
		set, err := assets.LoadOS(dir + "/" + name)
		if err != nil {
			return err
		}
		if len(set.Tiles) != waterVariants {
			return fmt.Errorf("%s: %d tiles, want %d", name, len(set.Tiles), waterVariants)
		}
		for v, t := range set.Tiles {
			if t.Width != tileSize || t.Height != tileSize {
				return fmt.Errorf("%s: tile %d is %dx%d, want %dx%d",
					name, v, t.Width, t.Height, tileSize, tileSize)
			}
			// Append the frame art so BlendPixels can use it by index; it is
			// not part of the save's 0..180 global tile space.
			idx := len(a.tiles.Tiles)
			a.tiles.Tiles = append(a.tiles.Tiles, t)
			a.waterIndex[f][v] = idx
			slot, ok := a.add(t.Pix)
			if !ok {
				return fmt.Errorf("%s: atlas full", name)
			}
			a.waterTiles[f][v] = slot
		}
	}

	for f := 0; f < waterFrames; f++ {
		name := fmt.Sprintf("transition%d.os", f+1)
		set, err := assets.LoadOS(dir + "/" + name)
		if err != nil {
			return err
		}
		if len(set.Tiles) != len(transitionMasks) {
			return fmt.Errorf("%s: %d tiles, want %d", name, len(set.Tiles), len(transitionMasks))
		}
		for i, t := range set.Tiles {
			if t.Width != tileSize || t.Height != tileSize {
				return fmt.Errorf("%s: tile %d is %dx%d, want %dx%d",
					name, i, t.Width, t.Height, tileSize, tileSize)
			}
			mask := transitionMasks[i]
			a.shorePix[f][mask] = t.Pix
			slot, ok := a.add(t.Pix)
			if !ok {
				return fmt.Errorf("%s: atlas full", name)
			}
			a.waterShore[f][mask] = slot
		}
	}
	a.hasWater = true
	return nil
}
