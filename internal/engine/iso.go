package engine

import (
	"sort"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TileStep is the isometric step per tile. The .os tiles are 64x64 with the
// painted diamond centred, so neighbouring tiles advance half a tile
// horizontally and a quarter vertically.
type TileStep struct{ X, Y int }

// DefaultStep is the engine's 64x44 isometric step (H/V from).
var DefaultStep = TileStep{X: 32, Y: 22}

// Scene is a composed isometric board.
type Scene struct {
	Canvas *Canvas
}

// ComposeIso draws a cols x rows diamond of tiles taken from set, cycling
// through the tile list, then draws sprites on top in depth order.
//
// Sprites are placed at tile coordinates (tx, ty) with their pixel art centred
// on the tile, which is how the engine anchors buildings.
func ComposeIso(cols, rows int, set *assets.OS, sprites []SpriteAt, step TileStep, margin int) *Scene {
	if step.X == 0 || step.Y == 0 {
		step = DefaultStep
	}
	var tileW, tileH int
	if len(set.Tiles) > 0 {
		tileW, tileH = set.Tiles[0].Width, set.Tiles[0].Height
	}
	w := (cols+rows)*step.X + tileW + margin*2
	h := (cols+rows)*step.Y + tileH + margin*2
	c := NewCanvasFilled(w, h, 24, 26, 32, 255) // dark backdrop

	originX := margin + cols*step.X
	originY := margin

	type item struct {
		depth  int
		draw   func()
		x0, y0 int
	}
	var items []item

	for ty := 0; ty < rows; ty++ {
		for tx := 0; tx < cols; tx++ {
			t := set.Tiles[(tx+ty*cols)%len(set.Tiles)]
			x := originX + (ty-tx)*step.X
			y := originY + (tx+ty)*step.Y
			tile := t
			items = append(items, item{
				depth: (tx + ty) * 4,
				x0:    x,
				y0:    y,
				draw: func() {
					c.Blit(x, y, tile.Width, tile.Height, tile.Pix)
				},
			})
		}
	}

	for _, s := range sprites {
		x := originX + (s.TX-s.TY)*step.X
		y := originY + (s.TX+s.TY)*step.Y
		// Anchor art so its bottom-centre sits on the tile centre.
		px := x + tileW/2 - s.W/2
		py := y + tileH/2 - s.H
		spr := s
		items = append(items, item{
			depth: (s.TX+s.TY)*4 + 2,
			x0:    px,
			y0:    py,
			draw: func() {
				if spr.Dim {
					c.BlitDim(px, py, spr.W, spr.H, spr.Pix)
				} else {
					c.Blit(px, py, spr.W, spr.H, spr.Pix)
				}
			},
		})
	}

	sort.SliceStable(items, func(i, j int) bool { return items[i].depth < items[j].depth })
	for _, it := range items {
		it.draw()
	}

	return &Scene{Canvas: c}
}

// SpriteAt is a sprite to place on the iso board at tile coordinates.
type SpriteAt struct {
	TX, TY int
	// FracX/FracY are the fractional tile offset toward the next step, in tile
	// units. The live movement sim sets them while a unit walks; static props
	// leave them zero.
	FracX, FracY float64
	FracZ        float64
	W, H         int
	Pix          []byte
	// EntityID and EntityKind associate a live save prop with its stable grid
	// id for selection and command routing. HasEntity is false for mission-only
	// placements; entity id 0 is valid, so the id alone cannot mark presence.
	EntityID   uint16
	EntityKind uint8
	HasEntity  bool
	// Name is the dv.gd entry name when known. The GPU renderer caches one
	// texture per (name, frame).
	Name string
	// Frame is the animation frame selected from an MG sprite; static props
	// leave it 0.
	Frame int
	// Frames is the full cropped animation for MG sprites, shared by every
	// instance of the same name; nil for static props.
	Frames [][]byte
	// Speed is the animation frame rate from .odb +0x04 (0 = static/default).
	Speed int
	// Layers are a finished building's further dv.od layers (door, work,
	// ambience), drawn over Pix in order at their own Frame, which the
	// caller sets.
	Layers []SpriteLayer
	// HotX/HotY is the pixel of the sprite placed on the object's ground
	// anchor (dv.od hotspot + display +0xB8/+0xBC, relative to the cropped
	// art). Without HasHot the art's bottom-centre is used (fallback for
	// sprites with no dv.od geometry).
	HotX, HotY int
	HasHot     bool
	// Dim draws the sprite at half brightness, for an explored but currently
	// unseen cell. The renderer's fog of war sets it; other callers leave it
	// false.
	Dim bool
}

// ComposeSavegameFog renders a window of a savegame's terrain grid as
// isometric diamonds. When fog is true, visible cells keep their colour,
// explored-but-unseen cells are halved and never-seen cells are black.
func ComposeSavegameFog(s *assets.Savegame, tiles *assets.GlobalTiles,
	tx0, ty0, cols, rows int, step TileStep, margin int, fog bool) *Scene {
	if step.X == 0 || step.Y == 0 {
		step = DefaultStep
	}
	var tileW, tileH int
	if len(tiles.Tiles) > 0 {
		tileW, tileH = tiles.Tiles[0].Width, tiles.Tiles[0].Height
	}
	w := (cols+rows)*step.X + tileW + margin*2
	h := (cols+rows)*step.Y + tileH + margin*2
	c := NewCanvasFilled(w, h, 24, 26, 32, 255)

	originX := margin + cols*step.X
	originY := margin + step.Y

	// Painter's algorithm: draw back-to-front along the diagonal.
	for sum := 0; sum <= (rows-1)+(cols-1); sum++ {
		for ty := 0; ty < rows; ty++ {
			tx := sum - ty
			if tx < 0 || tx >= cols {
				continue
			}
			cell := s.At(tx0+tx, ty0+ty)
			t, ok := tiles.Tile(cell.TileIndex())
			if !ok {
				continue
			}
			cx := originX + (ty-tx)*step.X
			cy := originY + (tx+ty)*step.Y
			if fog {
				f := fogLevel(cell)
				if f == 0 {
					c.FillDiamond(cx, cy, step.X, step.Y, 0, 0, 0, 255)
				} else {
					c.BlitDiamondShade(cx, cy, step.X, step.Y, t.Width, t.Height, t.Pix,
						f, f, f, f, 255)
				}
			} else {
				c.BlitDiamond(cx, cy, step.X, step.Y, t.Width, t.Height, t.Pix)
			}
		}
	}
	return &Scene{Canvas: c}
}

// ComposeSavegameShadedFog renders a savegame window as diamonds with Gouraud
// lighting from the per-cell shade byte. Each quad vertex takes its own corner
// cell's shade and fog (QuadCorners) and the surface interpolates between
// them, which is the original's per-vertex colour.
//
// The shade byte is a height-derived hillshade: flat ground sits near 174,
// downslopes darken toward 128 and upslopes brighten toward 239. It is the
// engine's own terrain relief, so no geometric displacement is needed (and the
// engine does none — its vertex Y carries no height). shadeDiv maps a shade byte
// to full brightness; use the flat-ground value (174) so level terrain keeps its
// natural colour, or 0 to disable shading.
//
// props are unit/building sprites placed at world tile coordinates; they are
// drawn on top of the terrain in depth order. When fog is true, each vertex
// shade is multiplied by its own corner cell's fog level, so the hillshade
// survives and fog edges fade across one quad.
func ComposeSavegameShadedFog(s *assets.Savegame, tiles *assets.GlobalTiles,
	props []SpriteAt, tx0, ty0, cols, rows int, step TileStep, margin int,
	shadeDiv int, fog bool) *Scene {
	if step.X == 0 || step.Y == 0 {
		step = DefaultStep
	}
	var tileW, tileH int
	if len(tiles.Tiles) > 0 {
		tileW, tileH = tiles.Tiles[0].Width, tiles.Tiles[0].Height
	}
	// Room above the board for tall building sprites (none when props is empty,
	// so an unpropped render is pixel-identical to the smooth path).
	top := 0
	for _, p := range props {
		if p.H > top {
			top = p.H
		}
	}
	w := (cols+rows)*step.X + tileW + margin*2
	h := (cols+rows)*step.Y + tileH + margin*2 + top
	c := NewCanvasFilled(w, h, 24, 26, 32, 255)

	originX := margin + cols*step.X
	originY := margin + step.Y + top
	bc := newBlendCache(tiles)
	cellTile := func(x, y int) int { return s.At(tx0+x, ty0+y).TileIndex() }
	shadeOf := func(x, y int) int { return int(s.At(tx0+x, ty0+y).Shade()) }

	for sum := 0; sum <= (rows-1)+(cols-1); sum++ {
		for ty := 0; ty < rows; ty++ {
			tx := sum - ty
			if tx < 0 || tx >= cols {
				continue
			}
			// Screen order top-left, top-right, bottom-left, bottom-right. With
			// the iso x-axis running (ty-tx), (tx,ty+1) is the diamond's
			// top-right corner and (tx+1,ty) its bottom-left.
			k := blendKey{
				cellTile(tx, ty), cellTile(tx, ty+1),
				cellTile(tx+1, ty), cellTile(tx+1, ty+1),
			}
			pix := bc.get(k)
			cx := originX + (ty-tx)*step.X
			cy := originY + (tx+ty)*step.Y + step.Y // quad centre, see Smooth
			// Each vertex takes its own corner cell's shade (QuadCorners). With
			// screen x = (ty-tx)*step, right is (tx,ty+1) and left (tx+1,ty).
			var sh [4]int
			for i, d := range QuadCorners {
				sh[i] = shadeOf(tx+d[0], ty+d[1])
			}
			shT, shR, shB, shL := sh[0], sh[1], sh[2], sh[3]
			if fog {
				fT, fR, fB, fL := vertexFog(s, tx0+tx, ty0+ty)
				if fT == 0 && fR == 0 && fB == 0 && fL == 0 {
					c.FillDiamond(cx, cy, step.X, step.Y, 0, 0, 0, 255)
					continue
				}
				if shadeDiv == 0 {
					// No hillshade: the vertex values are the fog multipliers.
					c.BlitDiamondShade(cx, cy, step.X, step.Y, tileW, tileH, pix,
						fT, fR, fB, fL, 255)
					continue
				}
				shT, shR, shB, shL = shT*fT/255, shR*fR/255, shB*fB/255, shL*fL/255
			}
			c.BlitDiamondShade(cx, cy, step.X, step.Y, tileW, tileH, pix,
				shT, shR, shB, shL, shadeDiv)
		}
	}

	// Props (units/buildings) on top, back-to-front so nearer ones overlap.
	// The world wraps, so a prop near the seam is drawn again on the other
	// side of the window.
	drawProps(c, props, originX, originY, tx0, ty0, cols, rows, step, s.N)
	return &Scene{Canvas: c}
}

// mod returns a non-negative remainder, for toroidal coordinates.
func mod(a, n int) int {
	m := a % n
	if m < 0 {
		m += n
	}
	return m
}

// drawProps blits sprites anchored to world tiles, skipping those outside the
// window and drawing them in painter's order by (tx+ty). Each sprite's dv.od
// hotspot sits on the object's ground anchor (bottom-centre without one).
func drawProps(c *Canvas, props []SpriteAt, originX, originY, tx0, ty0, cols, rows int, step TileStep, n int) {
	visible := make([]SpriteAt, 0, len(props))
	for _, p := range props {
		if n <= 0 {
			if p.TX < tx0 || p.TX >= tx0+cols || p.TY < ty0 || p.TY >= ty0+rows {
				continue
			}
			visible = append(visible, p)
			continue
		}
		// Shift into the window's copy of the torus, then repeat every N cells
		// when the window is larger than the world.
		baseX := tx0 + mod(p.TX-tx0, n)
		baseY := ty0 + mod(p.TY-ty0, n)
		for x := baseX; x < tx0+cols; x += n {
			for y := baseY; y < ty0+rows; y += n {
				q := p
				q.TX, q.TY = x, y
				visible = append(visible, q)
			}
		}
	}
	sort.SliceStable(visible, func(i, j int) bool {
		return (visible[i].TX + visible[i].TY) < (visible[j].TX + visible[j].TY)
	})
	for _, p := range visible {
		tx, ty := p.TX-tx0, p.TY-ty0
		cx := originX + (ty-tx)*step.X
		cy := originY + (tx+ty)*step.Y
		// The original anchors an object one lattice row below its cell's
		// vertex; the original puts the sprite's hotspot there.
		ax, ay := cx, cy+step.Y
		x, y := ax-p.W/2, ay-p.H
		if p.HasHot {
			x, y = ax-p.HotX, ay-p.HotY
		}
		if p.Dim {
			c.BlitDim(x, y, p.W, p.H, p.Pix)
		} else {
			c.Blit(x, y, p.W, p.H, p.Pix)
		}
		// A building's further layers, in record order.
		for _, l := range p.Layers {
			if pix := l.Pix(); pix != nil {
				if p.Dim {
					c.BlitDim(x+l.DX, y+l.DY, l.W, l.H, pix)
				} else {
					c.Blit(x+l.DX, y+l.DY, l.W, l.H, pix)
				}
			}
		}
	}
}

// ComposeSavegameSmoothFog renders a savegame window with the engine's smooth
// terrain transitions. Each cell is drawn as an isometric diamond whose texture
// is the bilinear blend of the 2x2 block of cells rooted at it, so both texture
// variants and terrain types fade into their neighbours instead of forming a
// quilt.
//
// Diamonds tile edge-to-edge, so the full tile texture is visible in every cell.
// When fog is true, the blend texture is dimmed per cell: full for visible
// cells, half for explored ones and black for cells never seen.
func ComposeSavegameSmoothFog(s *assets.Savegame, tiles *assets.GlobalTiles,
	tx0, ty0, cols, rows int, step TileStep, margin int, fog bool) *Scene {
	if step.X == 0 || step.Y == 0 {
		step = DefaultStep
	}
	var tileW, tileH int
	if len(tiles.Tiles) > 0 {
		tileW, tileH = tiles.Tiles[0].Width, tiles.Tiles[0].Height
	}
	w := (cols+rows)*step.X + tileW + margin*2
	h := (cols+rows)*step.Y + tileH + margin*2
	c := NewCanvasFilled(w, h, 24, 26, 32, 255)

	originX := margin + cols*step.X
	originY := margin + step.Y
	bc := newBlendCache(tiles)
	cellTile := func(x, y int) int { return s.At(tx0+x, ty0+y).TileIndex() }

	// Painter's algorithm back-to-front along the diagonal.
	for sum := 0; sum <= (rows-1)+(cols-1); sum++ {
		for ty := 0; ty < rows; ty++ {
			tx := sum - ty
			if tx < 0 || tx >= cols {
				continue
			}
			// Screen order top-left, top-right, bottom-left, bottom-right. With
			// the iso x-axis running (ty-tx), (tx,ty+1) is the diamond's
			// top-right corner and (tx+1,ty) its bottom-left.
			k := blendKey{
				cellTile(tx, ty), cellTile(tx, ty+1),
				cellTile(tx+1, ty), cellTile(tx+1, ty+1),
			}
			pix := bc.get(k)
			// The quad whose top vertex is (tx,ty) is centred one lattice row
			// below that vertex.
			cx := originX + (ty-tx)*step.X
			cy := originY + (tx+ty)*step.Y + step.Y
			if fog {
				fT, fR, fB, fL := vertexFog(s, tx0+tx, ty0+ty)
				if fT == 0 && fR == 0 && fB == 0 && fL == 0 {
					c.FillDiamond(cx, cy, step.X, step.Y, 0, 0, 0, 255)
				} else {
					c.BlitDiamondShade(cx, cy, step.X, step.Y, tileW, tileH, pix,
						fT, fR, fB, fL, 255)
				}
			} else {
				c.BlitDiamond(cx, cy, step.X, step.Y, tileW, tileH, pix)
			}
		}
	}
	return &Scene{Canvas: c}
}

// QuadCorners are the cells at the top, right, bottom and left vertices of the
// terrain quad the port draws for cell (x,y). The original builds one lattice
// vertex per cell and the original draws each quad between four of them; the
// quad keyed by the 2x2 block (x..x+1, y..y+1) has (x,y) at the top, (x,y+1)
// right, (x+1,y+1) bottom and (x+1,y) left (screen x = (y-x)*32). Every vertex
// carries exactly its own cell's shade, height and fog; nothing is averaged.
var QuadCorners = [4][2]int{{0, 0}, {0, 1}, {1, 1}, {1, 0}}

// vertexFog returns the fog brightness of the quad's vertices (top, right,
// bottom, left): each corner cell's own level, as the original colours them.
func vertexFog(s *assets.Savegame, x, y int) (int, int, int, int) {
	var f [4]int
	for i, d := range QuadCorners {
		f[i] = fogLevel(s.At(x+d[0], y+d[1]))
	}
	return f[0], f[1], f[2], f[3]
}

// fogLevel maps a cell's fog word to the renderer's brightness: 255 when
// visible, 127 when explored but out of sight and 0 when never seen. The
// original terrain pass tests bit 0x100 (a nonzero visibility high byte) first
// and the explored bit 0x02 second.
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
