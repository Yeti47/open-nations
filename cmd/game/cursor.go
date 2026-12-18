package main

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

const (
	cursorDefault = 0
	cursorArmed   = 1
	cursorPatrol  = 5
)

type gameCursor struct {
	bitmap *ebiten.Image
	hot    image.Point
}

func makeGameCursors(source [6]assets.Cursor) [6]gameCursor {
	var out [6]gameCursor
	for i, c := range source {
		if c.Image != nil {
			out[i] = gameCursor{bitmap: ebiten.NewImageFromImage(c.Image), hot: c.Hotspot}
		}
	}
	return out
}

// cursorIndex picks the map cursor for the pointer.
//
// Only the viewport requests a contextual cursor; outside it the
// interface uses the default art.
func (g *game) cursorIndex(onMap bool) int {
	if !onMap || g.rename != nil || g.endText != "" {
		// [deviation] The port gives the panel and modal dialogs the default
		// cursor; Win32 retains the last installed cursor outside the map.
		return cursorDefault
	}
	if g.patrolMode {
		return cursorPatrol
	}
	if len(g.selection) == 0 || g.selection[0].Layer != g.player {
		return cursorDefault
	}
	for _, e := range g.selection {
		if r := g.odb.Role(e.Slot); e.Kind == 0 && e.Layer == g.player && (r == 0x11 || r == 0x1A || r >= 0x1D && r <= 0x24) {
			return cursorArmed
		}
	}
	return cursorDefault
}

func (g *game) cursorAt() (gameCursor, bool) {
	if !g.mouseIn || !ebiten.IsFocused() {
		return gameCursor{}, false
	}
	onMap := g.mouseX < g.layout.MapWidth()
	if onMap && g.place != nil { // the placement ghost replaces the cursor
		return gameCursor{}, true
	}
	c := g.cursors[g.cursorIndex(onMap)]
	return c, c.bitmap != nil
}

func (g *game) updateCursor() {
	_, hidden := g.cursorAt()
	mode := ebiten.CursorModeVisible
	if hidden {
		mode = ebiten.CursorModeHidden
	}
	if ebiten.CursorMode() != mode {
		ebiten.SetCursorMode(mode)
	}
}

func (g *game) drawCursor() {
	c, _ := g.cursorAt()
	if c.bitmap == nil {
		return
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(g.mouseX-c.hot.X), float64(g.mouseY-c.hot.Y))
	g.frame.DrawImage(c.bitmap, op)
}
