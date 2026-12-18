package ui

import (
	"image"
	"image/color"
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
)

// PickRectangle normalizes an inclusive drag rectangle and applies the
// original two-pixel selection padding. The returned rectangle is half-open.
func PickRectangle(x0, y0, x1, y1 int) image.Rectangle {
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	if y1 < y0 {
		y0, y1 = y1, y0
	}
	return image.Rect(x0-2, y0-2, x1+3, y1+3)
}

// SelectionFrameColor is the drag frame's pen, RGB(185,185,185)
// (0xB9B9B9), as the 16-bit 5-6-5 surface shows it: (189,186,189).
var SelectionFrameColor = func() color.RGBA {
	r, g, b := gfx.Unpack565(gfx.Pack565(0xB9, 0xB9, 0xB9, 0xFF))
	return color.RGBA{r, g, b, 0xFF}
}()

// selectionFrameMin: the frame shows once the drag spans more than 5
// pixels on either axis.
const selectionFrameMin = 5

// SelectionFrame is the left-drag frame draws over the map while the button
// is down (viewport +0x38; start +0x40/+0x44, current +0x48/+0x4C): a
// 1-pixel pen through MoveTo(x0,y0) and LineTo (x1,y0), (x1,y1), (x0,y1),
// (x0,y0), so both corner pixels are on the outline. It returns the
// outline's four 1-pixel edges (half-open rectangles) and false below the
// threshold.
func SelectionFrame(x0, y0, x1, y1 int) ([4]image.Rectangle, bool) {
	dx, dy := x1-x0, y1-y0
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dx <= selectionFrameMin && dy <= selectionFrameMin {
		return [4]image.Rectangle{}, false
	}
	if x1 < x0 {
		x0, x1 = x1, x0
	}
	if y1 < y0 {
		y0, y1 = y1, y0
	}
	return [4]image.Rectangle{
		image.Rect(x0, y0, x1+1, y0+1), // top
		image.Rect(x0, y1, x1+1, y1+1), // bottom
		image.Rect(x0, y0, x0+1, y1+1), // left
		image.Rect(x1, y0, x1+1, y1+1), // right
	}, true
}

// ClickDrag reports the original left-release click threshold.
func ClickDrag(x0, y0, x1, y1 int) bool {
	w, h := x1-x0, y1-y0
	if w < 0 {
		w = -w
	}
	if h < 0 {
		h = -h
	}
	return w <= 3 && h <= 3
}

// CommandDrag reports the original right-release command threshold.
func CommandDrag(x0, y0, x1, y1 int) bool {
	w, h := x1-x0, y1-y0
	if w < 0 {
		w = -w
	}
	if h < 0 {
		h = -h
	}
	return w <= 9 && h <= 9
}

// ScreenCell resolves a map-viewport point to wrapped cell coordinates the way
// the original does. The picker builds its own lattice of per-cell vertices,
// each lifted by its own cell's height - 128, from the camera's whole cell
// only: unlike the renderer it ignores the sub-tile scroll. Scanning half-rows
// top to bottom and records left to right, it keeps the last quad containing
// the point and returns that quad's right-hand record.
//
// The original camera is a cell plus a sub-tile remainder: the cell moves in
// (-1,+1)/(+1,+1) steps, keeping the parity of x+y, and the remainder spans
// [0, 2*TileStepX) x [0, 2*TileStepY) world pixels. The port's continuous
// camera is split the same way, using the parity of the saved camera cell.
// Verified with six right-click orders in the original.
func ScreenCell(s *assets.Savegame, sx, sy int, camX, camY, zoom float64,
	viewW, viewH int) (int, int, bool) {
	if s == nil || s.N <= 0 || zoom <= 0 || viewW <= 0 || viewH <= 0 {
		return 0, 0, false
	}
	scale := int(math.Round(zoom * 64)) // S
	if scale <= 0 {
		scale = 64
	}
	hFix := scale << 16             // H
	vFix := (scale * 0x2C0000) / 64 // V
	cx0, cy0 := cameraCell(camX, camY, (s.CameraX+s.CameraY)&1)

	// the original's grid: n records per half-row, m half-rows.
	n := (viewW*0x10000)/hFix + 4
	m := ((viewH*0x10000)/vFix)*2 + 0x20
	n2 := n &^ 1
	firstX := cx0 + n>>1 - m>>2
	firstY := cy0 - n>>1 - m>>2
	ly0 := -(m >> 1)
	centreX, centreY := viewW/2, viewH/2
	// vertex returns the screen position of record (h, i) and its cell.
	vertex := func(h, i int) (int, int, int, int) {
		j := h >> 1
		var x, y, lx int
		if h&1 == 0 {
			x, y, lx = firstX+j-i, firstY+j+i, -n2+1+2*i
		} else {
			x, y, lx = firstX+j+1-i, firstY+j+i, -n2+2*i
		}
		ly := ly0 + h
		lift := (int(s.At(x, y).Height) - 128) * (hFix >> 6) >> 16
		px := (lx*hFix)>>17 + centreX
		py := (ly*vFix)>>17 - lift + centreY
		return px, py, x, y
	}
	found := false
	var bx, by int
	fx, fy := float64(sx), float64(sy)
	for h := 0; h+2 < m; h++ {
		off := h & 1
		for i := 0; i+1 < n2; i++ {
			lxp, lyp, _, _ := vertex(h+1, i)
			rxp, ryp, rx, ry := vertex(h+1, i+1)
			txp, typ, _, _ := vertex(h, i+off)
			bxp, byp, _, _ := vertex(h+2, i+off)
			quad := [4][2]float64{
				{float64(lxp), float64(lyp)}, {float64(txp), float64(typ)},
				{float64(rxp), float64(ryp)}, {float64(bxp), float64(byp)},
			}
			if pointInQuad(fx, fy, quad) {
				bx, by, found = rx, ry, true
			}
		}
	}
	if !found {
		return 0, 0, false
	}
	return wrapCell(bx, s.N), wrapCell(by, s.N), true
}

// cameraCell splits a continuous camera position into the original's whole
// camera cell, of the given x+y parity, and a non-negative sub-tile remainder.
func cameraCell(camX, camY float64, parity int) (int, int) {
	// TileCenter(x,y) = ((y-x)*TileStepX, (x+y)*TileStepY); u = y-x, v = x+y,
	// both stepping by 2 and sharing the parity.
	u := parity + 2*int(math.Floor((camX/gfx.TileStepX-float64(parity))/2))
	v := parity + 2*int(math.Floor((camY/gfx.TileStepY-float64(parity))/2))
	return (v - u) / 2, (u + v) / 2
}

func wrapCell(v, n int) int {
	v %= n
	if v < 0 {
		v += n
	}
	return v
}

func pointInQuad(px, py float64, q [4][2]float64) bool {
	inside := false
	for i, j := 0, 3; i < 4; j, i = i, i+1 {
		yi, yj := q[i][1], q[j][1]
		if (yi > py) != (yj > py) &&
			px < (q[j][0]-q[i][0])*(py-yi)/(yj-yi)+q[i][0] {
			inside = !inside
		}
	}
	return inside
}

// EntityAtScreenCell resolves the terrain cell under a map-viewport point and
// returns its stable entity. Savegame.At supplies the original toroidal wrap.
// With fog enabled, objects on never-seen cells stay hidden; explored objects
// remain selectable just as they remain visible in the renderer.
func EntityAtScreenCell(s *assets.Savegame, sx, sy int, camX, camY, zoom float64,
	viewW, viewH int, fog bool) (assets.Entity, bool) {
	x, y, ok := ScreenCell(s, sx, sy, camX, camY, zoom, viewW, viewH)
	if !ok {
		return assets.Entity{}, false
	}
	c := s.At(x, y)
	if c.Entity == assets.EmptyEntity || (fog && !c.FogVisible() && !c.FogExplored()) {
		return assets.Entity{}, false
	}
	return s.EntityByID(c.Entity)
}
