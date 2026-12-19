package gfx

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
)

// shadeDiv is the value that maps a cell shade to full brightness.
const shadeDiv = 174

var black = color.RGBA{A: 255}

// Renderer draws the visible viewport directly, cell by cell, as textured
// triangles. There is no precomposed board and therefore no prefetch: panning
// only changes the camera.
type Renderer struct {
	tiles *assets.GlobalTiles
	atlas *terrainAtlas

	// waterType is the terrain type shared by the four wasser1 water variants.
	// appendedWaterBase is the first of the four re-loaded water sets' type ids
	// (assigns 11..14); both count as water for shore masks.
	waterType int

	props map[string]*ebiten.Image
	// marks are the territory border marks by colour (border.go).
	marks    [3]engine.SpriteAt
	selected map[uint16]bool
	// drawn holds the entities the last Draw placed in the view (the
	// objects places, which's ambience).
	drawn      map[uint16]bool
	verts      []ebiten.Vertex
	idx        []uint32
	waterFrame int
	animClock  float64

	// Scratch grids reused between frames (one cell of border each side).
	tileIdx []int
	types   []int
	shades  []int
	heights []int
	fogs    []int

	fog       bool
	fogView   assets.FogLookup
	lastCells int

	// texScale is the upscale enhancement's texture factor (1 = the
	// original art); scaler enlarges CPU pixels by it.
	texScale int
	scalerID string
	scaler   func(pix []byte, w, h, k int) []byte
	// prewarmed is the save last passed to Prewarm, prewarmed again after
	// a rescale.
	prewarmed *assets.Savegame
}

// NewRenderer builds the terrain atlas and uploads the base tile art.
func NewRenderer(tiles *assets.GlobalTiles) *Renderer {
	return &Renderer{
		tiles:     tiles,
		atlas:     newTerrainAtlas(tiles),
		waterType: tiles.WaterTerrainType(),
		props:     map[string]*ebiten.Image{},
		drawn:     map[uint16]bool{},
		texScale:  1,
	}
}

// SetTextureScale is the upscale enhancement: map art (terrain, sprites,
// building layers) is enlarged by k with scaler before upload. Picking and
// placement keep the source sizes. k = 1 is the original art. id names the
// scaler: a change of either rebuilds the textures, the same pair is a
// no-op.
func (r *Renderer) SetTextureScale(k int, id string, scaler func(pix []byte, w, h, k int) []byte) {
	if k < 1 || scaler == nil {
		k, id, scaler = 1, "", nil
	}
	if k == r.texScale && (k == 1 || id == r.scalerID) {
		return
	}
	r.texScale, r.scalerID, r.scaler = k, id, scaler // [enhancement] upscale
	r.dropProps()
	old := r.atlas
	r.atlas = old.rescaled(k, scaler)
	old.img.Deallocate()
	if r.prewarmed != nil {
		r.atlas.prewarm(r.prewarmed)
	}
}

// dropProps releases every cached sprite image; anything drawn later is
// rebuilt at the current texture scale. Never keep a propImage result
// across a call.
func (r *Renderer) dropProps() {
	for key, img := range r.props {
		img.Deallocate()
		delete(r.props, key)
	}
}

// TextureScale is the current texture factor (1 = the original art).
func (r *Renderer) TextureScale() int { return r.texScale }

// filterFor is the filter for drawing a texture at ratio screen pixels per
// texel: nearest at a whole magnification, linear otherwise (minifying, or
// the wide view's fractional scales). With the original art and layout the
// ratio is the zoom (≤ 1), which is the original rule ("linear below 1").
func filterFor(ratio float64) ebiten.Filter {
	if ratio >= 1 && ratio == math.Trunc(ratio) {
		return ebiten.FilterNearest
	}
	return ebiten.FilterLinear
}

// upscaled enlarges sprite pixels by the texture scale.
func (r *Renderer) upscaled(pix []byte, w, h int) ([]byte, int, int) {
	if r.texScale <= 1 {
		return pix, w, h
	}
	k := r.texScale // [enhancement] upscale
	return r.scaler(pix, w, h, k), w * k, h * k
}

// Drawn reports whether the last Draw placed entity id in the view.
func (r *Renderer) Drawn(id uint16) bool { return r.drawn[id] }

// LoadWaterSets uploads the four water animation frames and their prebaked
// transition1..4.os shore sets. Without them the renderer uses frame-0 water
// art and generated blends.
func (r *Renderer) LoadWaterSets(dir string) error {
	return r.atlas.loadWaterSets(dir)
}

// SetWaterFrame selects the water animation frame (0..3). The original advances
// one frame per second.
func (r *Renderer) SetWaterFrame(f int) {
	if f < 0 {
		f = 0
	}
	r.waterFrame = f % waterFrames
}

// SetAnimationClock sets the elapsed seconds used to advance MG unit/animal
// frames from their saved phase. The original computes
// (now-start)*speed/1000 + startFrame.
func (r *Renderer) SetAnimationClock(seconds float64) {
	r.animClock = seconds
}

// SetFog controls whether the save's fog of war is applied.
func (r *Renderer) SetFog(on bool) { r.fog = on }

// SetFogView selects runtime visibility for terrain, sprites and picking.
func (r *Renderer) SetFogView(view assets.FogLookup) { r.fogView = view }

// SetSelected sets the entity IDs that should be drawn with the original
// selected-object blue tint (ShadeLift).
func (r *Renderer) SetSelected(ids []uint16) {
	if len(ids) == 0 {
		r.selected = nil
		return
	}
	m := make(map[uint16]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	r.selected = m
}

// AtlasStats reports the transition atlas occupancy.
func (r *Renderer) AtlasStats() string { return r.atlas.String() }

// Prewarm uploads every transition texture the save can use, so panning does
// not create samples mid-frame.
func (r *Renderer) Prewarm(s *assets.Savegame) {
	if s != nil {
		r.atlas.prewarm(s)
		r.prewarmed = s
	}
}

// Stats is for -debug output.
func (r *Renderer) Stats() string {
	return fmt.Sprintf("%d cells, %s", r.lastCells, r.atlas)
}

func fogLevel(c assets.Cell) int {
	switch {
	case c.FogVisible():
		return 255
	case c.FogExplored():
		return 127
	default:
		return 0
	}
}

// diamondUV returns the texture coordinates of a tile's four diamond vertices,
// in draw order: top, right, bottom, left. The CPU compositor maps the tile
// square's corners to those vertices (u = w/2 + dx + 2dy, v = h/2 - dx + 2dy),
// so these are exactly (u0,v0), (u1,v0), (u1,v1), (u0,v1).
func diamondUV(u0, v0, u1, v1 float32) (top, right, bottom, left [2]float32) {
	return [2]float32{u0, v0}, [2]float32{u1, v0},
		[2]float32{u1, v1}, [2]float32{u0, v1}
}

func growInts(s []int, n int) []int {
	if cap(s) >= n {
		return s[:n]
	}
	return make([]int, n)
}

// waterMask orders four water flags into the transition-set mask. Bit 0 is the
// cell itself, bit 1 is (x,y+1), bit 2 is (x+1,y), bit 3 is (x+1,y+1) — the
// same order as the blend key and the transition tile's four corners.
func waterMask(w0, w1, w2, w3 bool) uint8 {
	var m uint8
	if w0 {
		m |= 1
	}
	if w1 {
		m |= 2
	}
	if w2 {
		m |= 4
	}
	if w3 {
		m |= 8
	}
	return m
}

// roadTerrainType is the terrain type of weg.os (type id 0). The prebaked
// transition1..4.os tiles are keyed with 0 for the land side, i.e. they are
// road/water shore tiles; grass/water edges use the generated blend instead.
const roadTerrainType = 0

// isWaterType reports whether a terrain type is one of the water variants.
// The original stamps the four water sets with ids 11..14; the save's global
// water tiles are the wasser1 re-load (11).
func isWaterType(ty, waterType int) bool {
	return ty == waterType || (ty >= 11 && ty <= 14)
}

// shoreMask returns the 2x2 water mask and whether the block qualifies for a
// prebaked transition tile. Those keys use 0 for land (weg.os) and 11..14 for
// water, so every dry cell must be the road type. Grass/water blocks have no
// prebaked entry and keep the generated bilinear blend.
func shoreMask(ty0, ty1, ty2, ty3, waterType int) (uint8, bool) {
	w0 := isWaterType(ty0, waterType)
	w1 := isWaterType(ty1, waterType)
	w2 := isWaterType(ty2, waterType)
	w3 := isWaterType(ty3, waterType)
	m := waterMask(w0, w1, w2, w3)
	road := (w0 || ty0 == roadTerrainType) && (w1 || ty1 == roadTerrainType) &&
		(w2 || ty2 == roadTerrainType) && (w3 || ty3 == roadTerrainType)
	return m, m != 0 && m != 15 && road
}

// Draw fills dst black and draws the visible toroidal cells and props.
func (r *Renderer) Draw(dst *ebiten.Image, s *assets.Savegame, props []engine.SpriteAt,
	camX, camY, zoom float64) {
	b := dst.Bounds()
	w, h := b.Dx(), b.Dy()
	dst.Fill(black)
	if s == nil || w <= 0 || h <= 0 || zoom <= 0 {
		return
	}

	minX, minY, maxX, maxY := VisibleTiles(camX, camY, zoom, w, h)
	// Height displacement can pull cells into view from outside the flat
	// viewport. The shipped saves span under 500 height units, i.e. at most
	// ~12 rows of 44 pixels; 16 rows covers it with margin.
	const heightRows = 16
	minX -= heightRows
	minY -= heightRows
	maxX += heightRows
	maxY += heightRows
	// A sanity cap for absurd windows; the per-cell cull below skips anything
	// off-screen, but the grid allocation is proportional to the bounding box.
	if maxX-minX > 2048 {
		maxX = minX + 2048
	}
	if maxY-minY > 2048 {
		maxY = minY + 2048
	}

	// One-cell border for vertex averages and the 2x2 blend block.
	ox, oy := minX-1, minY-1
	gw, gh := maxX-minX+3, maxY-minY+3
	n := gw * gh
	r.tileIdx = growInts(r.tileIdx, n)
	r.types = growInts(r.types, n)
	r.shades = growInts(r.shades, n)
	r.heights = growInts(r.heights, n)
	r.fogs = growInts(r.fogs, n)
	tileIdx, types, shades, heights, fogv := r.tileIdx, r.types, r.shades, r.heights, r.fogs
	for j := 0; j < gh; j++ {
		for i := 0; i < gw; i++ {
			c := s.At(ox+i, oy+j)
			k := j*gw + i
			tileIdx[k] = c.TileIndex()
			types[k] = r.tiles.TerrainType(tileIdx[k])
			shades[k] = int(c.Shade())
			heights[k] = int(c.Height)
			if r.fog {
				if r.fogView != nil {
					c.Fog = r.fogView(ox+i, oy+j)
				}
				fogv[k] = fogLevel(c)
			} else {
				fogv[k] = 255
			}
		}
	}

	r.verts = r.verts[:0]
	r.idx = r.idx[:0]
	r.lastCells = 0

	xz := float32(TileStepX * zoom)
	yz := float32(TileStepY * zoom)
	// The original displaces each terrain vertex by its own (height-128). It
	// reads no camera-cell height, so the baseline is fixed (FlatHeight).
	camH := FlatHeight
	heightMargin := float32(1024 * zoom)

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			i, j := x-minX+1, y-minY+1
			k := j*gw + i
			// The original builds one vertex per cell and the original colours
			// each quad vertex with its own cell's shade, height and fog
			// (engine.QuadCorners): top (x,y) = k, right (x,y+1) = k+gw,
			// bottom (x+1,y+1) = k+gw+1, left (x+1,y) = k+1. The quad is drawn
			// unless all four corners are unseen, so fog edges fade across it.
			kT, kR, kB, kL := k, k+gw, k+gw+1, k+1
			fT, fR, fB, fL := fogv[kT], fogv[kR], fogv[kB], fogv[kL]
			if fT == 0 && fR == 0 && fB == 0 && fL == 0 {
				continue
			}
			t0, t1, t2, t3 := tileIdx[k], tileIdx[k+gw], tileIdx[k+1], tileIdx[k+gw+1]
			var slot atlasSlot
			ty0, ty1, ty2, ty3 := types[k], types[k+gw], types[k+1], types[k+gw+1]
			mask, shore := shoreMask(ty0, ty1, ty2, ty3, r.waterType)
			frame := 0
			if r.atlas.hasWater {
				frame = r.waterFrame
			}
			switch {
			case r.atlas.hasWater && shore:
				slot = r.atlas.waterShore[frame][mask]
			case ty0 == ty1 && ty0 == ty2 && ty0 == ty3:
				if r.atlas.hasWater && isWaterType(ty0, r.waterType) {
					slot = r.atlas.waterTiles[frame][r.atlas.waterVariant(t0)]
				} else {
					slot = r.atlas.baseSlot(t0)
				}
			default:
				bt := [4]int{ty0, ty1, ty2, ty3}
				bi := [4]int{t0, t1, t2, t3}
				if frame > 0 {
					for i := 0; i < 4; i++ {
						if isWaterType(bt[i], r.waterType) {
							bt[i] = 11 + frame
							bi[i] = r.atlas.frameTile(frame, bi[i])
						}
					}
				}
				slot = r.atlas.blendSlot(bt, bi[0], bi[1], bi[2], bi[3])
			}
			u0, v0, u1, v1 := r.atlas.uv(slot)
			uvT, uvR, uvB, uvL := diamondUV(u0, v0, u1, v1)

			shT, shR, shB, shL := shades[kT], shades[kR], shades[kB], shades[kL]
			hT := float32(heights[kT]-camH) * float32(zoom)
			hR := float32(heights[kR]-camH) * float32(zoom)
			hB := float32(heights[kB]-camH) * float32(zoom)
			hL := float32(heights[kL]-camH) * float32(zoom)
			const fogScale = 1.0 / (255 * shadeDiv)
			vT := float32(shT*fT) * fogScale
			vR := float32(shR*fR) * fogScale
			vB := float32(shB*fB) * fogScale
			vL := float32(shL*fL) * fogScale

			// The original puts each cell's vertex on its own lattice point,
			// TileCenter(cell); the quad whose top vertex is (x,y) is therefore
			// centred half a tile (one lattice row) below TileCenter(x,y),
			// which is where the original anchors (x,y)'s objects.
			cx, cy := TileCenter(x, y)
			cy += TileStepY
			sx := float32((cx-camX)*zoom + float64(w)/2)
			sy := float32((cy-camY)*zoom + float64(h)/2)
			// The tile-space bounding box includes cells whose diamonds are
			// entirely off-screen; skip them before building vertices.
			if sx+xz < 0 || sx-xz > float32(w) ||
				sy+yz+heightMargin < 0 || sy-yz-heightMargin > float32(h) {
				continue
			}

			base := uint32(len(r.verts))
			r.verts = append(r.verts,
				ebiten.Vertex{DstX: sx, DstY: sy - yz - hT, SrcX: uvT[0], SrcY: uvT[1], ColorR: vT, ColorG: vT, ColorB: vT, ColorA: 1},
				ebiten.Vertex{DstX: sx + xz, DstY: sy - hR, SrcX: uvR[0], SrcY: uvR[1], ColorR: vR, ColorG: vR, ColorB: vR, ColorA: 1},
				ebiten.Vertex{DstX: sx, DstY: sy + yz - hB, SrcX: uvB[0], SrcY: uvB[1], ColorR: vB, ColorG: vB, ColorB: vB, ColorA: 1},
				ebiten.Vertex{DstX: sx - xz, DstY: sy - hL, SrcX: uvL[0], SrcY: uvL[1], ColorR: vL, ColorG: vL, ColorB: vL, ColorA: 1},
			)
			r.idx = append(r.idx, base, base+1, base+2, base, base+2, base+3)
			r.lastCells++
		}
	}
	if len(r.idx) > 0 {
		filter := filterFor(zoom / float64(r.atlas.k))
		dst.DrawTriangles32(r.verts, r.idx, r.atlas.img,
			&ebiten.DrawTrianglesOptions{Filter: filter})
	}
	// The original draws the queued border marks after the terrain and
	// before the object list.
	r.drawBorderMarks(dst, s, camX, camY, zoom, w, h)
	clear(r.drawn)
	r.drawProps(dst, s, props, camX, camY, zoom, w, h, r.fog)
}

// DrawOverlay draws sprites over an already drawn map frame with the same
// anchoring as the props (the placement ghost).
func (r *Renderer) DrawOverlay(dst *ebiten.Image, s *assets.Savegame, sprites []engine.SpriteAt,
	camX, camY, zoom float64) {
	b := dst.Bounds()
	r.drawProps(dst, s, sprites, camX, camY, zoom, b.Dx(), b.Dy(), false)
}

func (r *Renderer) propImage(p engine.SpriteAt, frame int, tinted bool) *ebiten.Image {
	key := ""
	if p.Name != "" {
		if tinted {
			key = fmt.Sprintf("%s#%d#sel", p.Name, frame)
		} else {
			key = fmt.Sprintf("%s#%d", p.Name, frame)
		}
		if img, ok := r.props[key]; ok {
			return img
		}
	}
	pix := p.Pix
	if frame >= 0 && frame < len(p.Frames) {
		pix = p.Frames[frame]
	}
	if tinted {
		pix = ApplySelectionTintNRGBA(pix)
	}
	pix, w, h := r.upscaled(pix, p.W, p.H)
	img := ebiten.NewImageFromImage(&image.NRGBA{
		Pix:    pix,
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	})
	if key != "" {
		r.props[key] = img
	}
	return img
}

// layerImage is propImage for a building layer's current frame, cached
// per (layer name, frame).
func (r *Renderer) layerImage(l engine.SpriteLayer, tinted bool) *ebiten.Image {
	f := l.Frame
	if f < 0 || f >= len(l.Frames) {
		f = 0
	}
	key := fmt.Sprintf("%s#L%d", l.Name, f)
	if tinted {
		key += "#sel"
	}
	if img, ok := r.props[key]; ok {
		return img
	}
	pix := l.Frames[f]
	if tinted {
		pix = ApplySelectionTintNRGBA(pix)
	}
	pix, w, h := r.upscaled(pix, l.W, l.H)
	img := ebiten.NewImageFromImage(&image.NRGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
	r.props[key] = img
	return img
}

type propDraw struct {
	img        *ebiten.Image
	x, y, w, h float64
	tx, ty     int
	dim        bool
	entityID   uint16
	entityKind uint8
	hasEntity  bool
	pix        []byte
	sourceW    int
	sourceH    int
}

// EntityHit identifies a drawn live entity whose coverage mask intersects a
// picking rectangle. Kind is the save slot-table kind (0 unit, 1 building,
// 2 decoration/animal).
type EntityHit struct {
	ID   uint16
	Kind uint8
}

func (r *Renderer) propDraws(s *assets.Savegame, props []engine.SpriteAt,
	camX, camY, zoom float64, viewW, viewH int, applyFog bool) []propDraw {
	if len(props) == 0 || s == nil || s.N <= 0 || zoom <= 0 || viewW <= 0 || viewH <= 0 {
		return nil
	}
	n := s.N
	camH := FlatHeight
	ctx, cty := WorldToTile(camX, camY)
	list := make([]propDraw, 0, 64)
	for _, p := range props {
		if applyFog {
			c := s.FogCell(p.TX, p.TY, r.fogView)
			if !c.FogVisible() && !c.FogExplored() {
				continue
			}
			p.Dim = !c.FogVisible()
		}
		// Choose the wrapped copy nearest the camera, then also try the
		// neighbours when the view spans more than one world copy.
		bx := p.TX + int(math.Round((ctx-float64(p.TX))/float64(n)))*n
		by := p.TY + int(math.Round((cty-float64(p.TY))/float64(n)))*n
		frame := p.Frame
		if p.Speed > 0 && len(p.Frames) > 1 {
			frame = (p.Frame + int(r.animClock*float64(p.Speed))) % len(p.Frames)
		}
		tinted := p.HasEntity && r.selected[p.EntityID]
		img := r.propImage(p, frame, tinted)
		if img == nil {
			continue
		}
		pix := p.Pix
		if frame >= 0 && frame < len(p.Frames) {
			pix = p.Frames[frame]
		}
		for _, dx := range [3]int{-n, 0, n} {
			for _, dy := range [3]int{-n, 0, n} {
				tx, ty := bx+dx, by+dy
				cx, cy := TileCenter(tx, ty)
				// Interpolate along the tile-step axes, not screen x/y.
				cx += (p.FracY - p.FracX) * TileStepX
				cy += (p.FracX + p.FracY) * TileStepY
				sx := (cx-camX)*zoom + float64(viewW)/2
				sy := (cy-camY)*zoom + float64(viewH)/2
				// The original anchors an object one lattice row below its
				// cell's vertex, lifted by its height; the original puts the
				// sprite's hotspot there. FracZ interpolates a walking unit
				// across a slope.
				hgt := float64(int(s.At(tx, ty).Height)-camH) + p.FracZ
				ax, ay := sx, sy+TileStepY*zoom-hgt*zoom
				gx := ax - float64(p.W)*zoom/2
				gy := ay - float64(p.H)*zoom
				if p.HasHot {
					gx, gy = ax-float64(p.HotX)*zoom, ay-float64(p.HotY)*zoom
				}
				if gx > float64(viewW) || gy > float64(viewH)+1024*zoom ||
					gx+float64(p.W)*zoom < 0 || gy+float64(p.H)*zoom < -1024*zoom {
					continue
				}
				list = append(list, propDraw{img: img, x: gx, y: gy,
					w: float64(p.W) * zoom, h: float64(p.H) * zoom, tx: tx, ty: ty, dim: p.Dim,
					entityID: p.EntityID, entityKind: p.EntityKind, hasEntity: p.HasEntity,
					pix: pix, sourceW: p.W, sourceH: p.H})
				// A building's further layers follow it at the same tile, so
				// the stable sort keeps them over it in record order; drawn
				// source-over they equal the original's composite.
				for _, l := range p.Layers {
					lp := l.Pix()
					if lp == nil {
						continue
					}
					li := r.layerImage(l, tinted)
					list = append(list, propDraw{img: li,
						x: gx + float64(l.DX)*zoom, y: gy + float64(l.DY)*zoom,
						w: float64(l.W) * zoom, h: float64(l.H) * zoom, tx: tx, ty: ty, dim: p.Dim,
						entityID: p.EntityID, entityKind: p.EntityKind, hasEntity: p.HasEntity,
						pix: lp, sourceW: l.W, sourceH: l.H})
				}
			}
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].tx+list[i].ty < list[j].tx+list[j].ty
	})
	return list
}

func (r *Renderer) drawProps(dst *ebiten.Image, s *assets.Savegame, props []engine.SpriteAt,
	camX, camY, zoom float64, viewW, viewH int, applyFog bool) {
	for _, p := range r.propDraws(s, props, camX, camY, zoom, viewW, viewH, applyFog) {
		if p.hasEntity {
			r.drawn[p.entityID] = true
		}
		sx := p.w / float64(p.img.Bounds().Dx())
		op := &ebiten.DrawImageOptions{Filter: filterFor(sx)}
		op.GeoM.Scale(sx, p.h/float64(p.img.Bounds().Dy()))
		op.GeoM.Translate(p.x, p.y)
		if p.dim {
			op.ColorScale.Scale(0.5, 0.5, 0.5, 1)
		}
		dst.DrawImage(p.img, op)
	}
}

// propMaskHit applies the original's coverage rule: only source mask pixels
// greater than 0xC0 count. rect is a half-open destination rectangle that
// already includes the original's two-pixel click/drag padding.
func propMaskHit(p propDraw, rect image.Rectangle) bool {
	if p.w <= 0 || p.h <= 0 || p.sourceW <= 0 || p.sourceH <= 0 {
		return false
	}
	x0 := maxInt(rect.Min.X, int(math.Floor(p.x)))
	y0 := maxInt(rect.Min.Y, int(math.Floor(p.y)))
	x1 := minInt(rect.Max.X, int(math.Ceil(p.x+p.w)))
	y1 := minInt(rect.Max.Y, int(math.Ceil(p.y+p.h)))
	for y := y0; y < y1; y++ {
		sy := int((float64(y) - p.y) * float64(p.sourceH) / p.h)
		if sy < 0 || sy >= p.sourceH {
			continue
		}
		for x := x0; x < x1; x++ {
			sx := int((float64(x) - p.x) * float64(p.sourceW) / p.w)
			if sx < 0 || sx >= p.sourceW {
				continue
			}
			i := (sy*p.sourceW + sx) * 4
			if i+3 < len(p.pix) && p.pix[i+3] > 0xC0 {
				return true
			}
		}
	}
	return false
}

// EntityHits returns drawn entities in painter order, deduplicated across
// toroidal copies. Callers selecting a single topmost object use the last hit;
// drag selection and right-click priority can consume the whole list.
func (r *Renderer) EntityHits(s *assets.Savegame, props []engine.SpriteAt,
	camX, camY, zoom float64, viewW, viewH int, rect image.Rectangle) []EntityHit {
	list := r.propDraws(s, props, camX, camY, zoom, viewW, viewH, r.fog)
	hits := make([]EntityHit, 0, 4)
	seen := make(map[EntityHit]bool)
	for _, p := range list {
		if !p.hasEntity {
			continue
		}
		hit := EntityHit{ID: p.entityID, Kind: p.entityKind}
		if seen[hit] || !propMaskHit(p, rect) {
			continue
		}
		seen[hit] = true
		hits = append(hits, hit)
	}
	return hits
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
