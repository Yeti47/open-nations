package gfx

import (
	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
)

// Territory border marks (class).
//
// The original queues every drawn vertex whose grid byte +2 has border bits
// 0x0C and that is visible (0x100), or any such vertex while MAGICEYE
// clears the fog gate & 8; the original then draws the faction's mark,
// layer 7 slot 0x0E + colour (BULLET\VE\GRENZEAZ/PI/SA), with its content's
// top-left corner on the vertex, after the terrain and before the objects.
// The mark surfaces are rescaled with the zoom, so they are S/64 of their
// art size.

// BorderMarkSlot is the dv.od layer-7 slot of colour 0 (builds).
const (
	BorderMarkLayer = 7
	BorderMarkSlot  = 0x0E
	borderBits      = 0x0C
)

// BorderMark is one queued mark: the colour (bits >> 2) - 1 and the screen
// position of the cell's vertex, where the mark's top-left corner goes.
type BorderMark struct {
	Colour int
	TX, TY int
	X, Y   float64
}

// borderColour returns the mark colour for a cell's vertex flag, or -1 when
// the original queues nothing. fogGate is & 8 (fog applied).
func borderColour(c assets.Cell, fogGate bool) int {
	bits := c.Fog & borderBits
	if bits == 0 || (fogGate && !c.FogVisible()) {
		return -1
	}
	return int(bits>>2) - 1
}

// BorderMarks returns the marks the original queues for the view, in its
// row order. view is the local player's visibility (nil = the save's grid);
// fog false is MAGICEYE.
func BorderMarks(s *assets.Savegame, view assets.FogLookup, fog bool,
	camX, camY, zoom float64, viewW, viewH int) []BorderMark {
	if s == nil || s.N <= 0 || zoom <= 0 || viewW <= 0 || viewH <= 0 {
		return nil
	}
	minX, minY, maxX, maxY := VisibleTiles(camX, camY, zoom, viewW, viewH)
	const heightRows = 16 // as Draw: displaced cells from outside the flat view
	minX, minY, maxX, maxY = minX-heightRows, minY-heightRows, maxX+heightRows, maxY+heightRows
	if maxX-minX > 2048 {
		maxX = minX + 2048
	}
	if maxY-minY > 2048 {
		maxY = minY + 2048
	}
	// The largest mark is 19x18 at S=64; anything starting further out is
	// off the view.
	margin := 64 * zoom
	var out []BorderMark
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			c := s.FogCell(x, y, view)
			col := borderColour(c, fog)
			if col < 0 {
				continue
			}
			cx, cy := TileCenter(x, y)
			sx := (cx-camX)*zoom + float64(viewW)/2
			sy := (cy-camY)*zoom + float64(viewH)/2 - float64(int(c.Height)-FlatHeight)*zoom
			if sx < -margin || sx > float64(viewW) || sy < -margin || sy > float64(viewH) {
				continue
			}
			out = append(out, BorderMark{Colour: col, TX: x, TY: y, X: sx, Y: sy})
		}
	}
	return out
}

// SetBorderMarks keeps the three mark sprites (layer 7 slots 0x0E..0x10,
// already cropped to their content, as frame bounds are). Without them no
// marks are drawn. The images come from the prop cache at draw time, so a
// texture-scale change (which drops the cache) rebuilds them.
func (r *Renderer) SetBorderMarks(sprites [3]engine.SpriteAt) {
	for i, sp := range sprites {
		if sp.W <= 0 || sp.H <= 0 || len(sp.Pix) < sp.W*sp.H*4 {
			sp = engine.SpriteAt{}
		}
		r.marks[i] = sp
	}
}

// markImages resolves the mark images at the current texture scale.
func (r *Renderer) markImages() (imgs [3]*ebiten.Image, ok bool) {
	for i, sp := range r.marks {
		if sp.W > 0 {
			imgs[i] = r.propImage(sp, -1, false)
			ok = true
		}
	}
	return imgs, ok
}

func (r *Renderer) drawBorderMarks(dst *ebiten.Image, s *assets.Savegame, camX, camY, zoom float64, w, h int) {
	imgs, ok := r.markImages()
	if !ok {
		return
	}
	for _, m := range BorderMarks(s, r.fogView, r.fog, camX, camY, zoom, w, h) {
		img := imgs[m.Colour]
		if img == nil {
			continue
		}
		// An upscaled image is drawn back at the art's size times the zoom.
		sx := zoom * float64(r.marks[m.Colour].W) / float64(img.Bounds().Dx())
		op := &ebiten.DrawImageOptions{Filter: filterFor(sx)}
		op.GeoM.Scale(sx, sx)
		op.GeoM.Translate(m.X, m.Y)
		dst.DrawImage(img, op)
	}
}
