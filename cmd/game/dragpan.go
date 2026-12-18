package main

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// dragPan is the drag_pan enhancement's state: the middle mouse button,
// which the original does not handle (its mouse inventory has no
// 0x207..0x209), grabs the map, and the map's edges stop scrolling.
type dragPan struct {
	active bool
	x, y   int // device cursor at the last step
}

// updateDragPan grabs the map on a middle press inside the map area and,
// while the button is held, moves the camera with the cursor. The grab
// keeps going when the cursor leaves the map; it ends on release.
func (g *game) updateDragPan() {
	if !g.enh.DragPan || !ebiten.IsMouseButtonPressed(ebiten.MouseButtonMiddle) {
		g.pan.active = false
		return
	}
	cx, cy := ebiten.CursorPosition()
	if !g.pan.active {
		if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonMiddle) && g.mouseIn &&
			g.mouseX < g.layout.MapWidth() { // [enhancement] drag_pan
			g.pan = dragPan{active: true, x: cx, y: cy}
			g.scrollVX, g.scrollVY = 0, 0
		}
		return
	}
	g.panCamera(cx-g.pan.x, cy-g.pan.y)
	g.pan.x, g.pan.y = cx, cy
}

// panCamera moves the camera by a cursor move of (dx, dy) device pixels so
// that the world point under the cursor stays under it: one device pixel
// is 1/(transform scale · zoom) world pixels, in the base layout and in the
// wide view alike.
func (g *game) panCamera(dx, dy int) {
	k := g.transform.Scale * g.zoom
	if k <= 0 {
		return
	}
	g.camX -= float64(dx) / k
	g.camY -= float64(dy) / k
}

// edgeScroll is the edge-scroll direction for updateCamera: the map's
// two-pixel border (and the full client edges with the original's "Scroll
// in menu" setting), or nothing while drag_pan replaces it.
func (g *game) edgeScroll() (int, int) {
	if g.enh.DragPan {
		return 0, 0 // [enhancement] drag_pan
	}
	edgeX, edgeY := edgeScrollInLayout(g.mouseIn, g.mouseX, g.mouseY, g.leftDown || g.rightDown, g.layout)
	if g.scrollInMenu && g.mouseIn && g.mouseX >= g.layout.MapWidth() && !g.leftDown && !g.rightDown {
		// The original uses the full client edges when menu scrolling is on.
		if g.mouseX >= g.layout.Width()-2 {
			edgeX = 4
		}
		if g.mouseY < 2 {
			edgeY = -4
		} else if g.mouseY >= g.layout.Height()-2 {
			edgeY = 4
		}
	}
	return edgeX, edgeY
}
