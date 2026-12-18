package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestDragPanKeepsGrabPoint: after a middle-drag step the world point that
// was under the cursor is under it again, in the base layout stretched to
// a window and in the wide view at a fractional scale.
func TestDragPanKeepsGrabPoint(t *testing.T) {
	base, _ := ui.LayoutForWidth(1024)
	wide, ok := ui.WideLayout(2560, 1440, 0)
	if !ok {
		t.Fatal("no wide layout")
	}
	for _, tc := range []struct {
		l            ui.Layout
		hostW, hostH int
		zoom         float64
	}{
		{base, 1536, 1152, 1}, // window 1.5x the logical client
		{base, 1024, 768, 0.5},
		{wide, 2560, 1440, 0.75}, // s = 1.875
	} {
		g := &game{layout: tc.l, zoom: tc.zoom, camX: 1234.5, camY: -321}
		g.transform = tc.l.Transform(tc.hostW, tc.hostH)
		vw, vh := tc.l.MapWidth(), tc.l.Height()
		px, py := 300.0, 200.0 // logical cursor at the grab
		wx, wy := gfx.ScreenToWorld(px, py, g.camX, g.camY, g.zoom, vw, vh)
		dx, dy := 57, -23 // device pixels
		g.panCamera(dx, dy)
		s := g.transform.Scale
		wx2, wy2 := gfx.ScreenToWorld(px+float64(dx)/s, py+float64(dy)/s, g.camX, g.camY, g.zoom, vw, vh)
		if math.Abs(wx2-wx) > 1e-9 || math.Abs(wy2-wy) > 1e-9 {
			t.Errorf("scale %v zoom %v: grab point moved (%v,%v) -> (%v,%v)", s, tc.zoom, wx, wy, wx2, wy2)
		}
	}
}

// TestDragPanStopsEdgeScroll: with drag_pan the map edges (and the "Scroll
// in menu" client edges) no longer scroll; without it they do.
func TestDragPanStopsEdgeScroll(t *testing.T) {
	l, _ := ui.LayoutForWidth(1024)
	g := &game{layout: l, mouseIn: true, mouseX: 0, mouseY: 0}
	if dx, dy := g.edgeScroll(); dx != -4 || dy != -4 {
		t.Fatalf("original edge scroll = (%d,%d), want (-4,-4)", dx, dy)
	}
	g.scrollInMenu, g.mouseX = true, l.Width()-1
	if dx, _ := g.edgeScroll(); dx != 4 {
		t.Fatalf("menu-edge scroll = %d, want 4", dx)
	}
	g.enh = enhance.Set{DragPan: true}
	for _, p := range [][2]int{{0, 0}, {l.Width() - 1, 0}, {l.MapWidth() - 1, l.Height() - 1}} {
		g.mouseX, g.mouseY = p[0], p[1]
		if dx, dy := g.edgeScroll(); dx != 0 || dy != 0 {
			t.Errorf("drag_pan at %v: edge scroll (%d,%d)", p, dx, dy)
		}
	}
}

// TestDragPanInControlSettings: the option is on Control > Enhancements
// (like the graphics ones on Graphics > Enhancements), on neither the
// original's Control screen nor under Graphics, and is stored like the
// other enhancements.
func TestDragPanInControlSettings(t *testing.T) {
	paused := &game{}
	a := &app{cfg: &sessionConfig{portPath: filepath.Join(t.TempDir(), "port.json")}, paused: paused}
	buttons := func(screen ui.MenuScreenID) map[ui.MenuButtonID]bool {
		st := &ui.MenuState{Screen: screen, ReturnScreen: ui.MenuMain, HoverRow: -1, Enhance: a.cfg.enh}
		ids := map[ui.MenuButtonID]bool{}
		for _, b := range ui.BuildMenuLayout(nil, st).Buttons {
			ids[b.ID] = true
		}
		return ids
	}
	for _, s := range []ui.MenuScreenID{ui.MenuControlSettings, ui.MenuGraphicsSettings, ui.MenuEnhancements} {
		if buttons(s)[ui.BtnEnhanceDragPan] {
			t.Fatalf("screen %v offers drag panning directly", s)
		}
	}
	if !buttons(ui.MenuControlSettings)[ui.BtnControlEnhancements] {
		t.Fatal("Control screen has no Enhancements button")
	}
	a.menu = &ui.MenuState{Screen: ui.MenuControlSettings, ReturnScreen: ui.MenuMain, HoverRow: -1}
	press := func(b ui.MenuButtonID) {
		t.Helper()
		if err := a.triggerMenuButton(b); err != nil {
			t.Fatal(err)
		}
	}
	press(ui.BtnControlEnhancements)
	if a.menu.Screen != ui.MenuControlEnhancements || !buttons(ui.MenuControlEnhancements)[ui.BtnEnhanceDragPan] {
		t.Fatalf("screen %v, want Control > Enhancements with the drag button", a.menu.Screen)
	}
	press(ui.BtnEnhanceDragPan)
	if !a.cfg.enh.DragPan || !paused.enh.DragPan {
		t.Fatalf("cfg %+v paused %+v", a.cfg.enh, paused.enh)
	}
	if got := loadPortSettings(a.cfg.portPath).Enhancements; !got.DragPan {
		t.Fatalf("port.json %+v", got)
	}
	press(ui.BtnBack)
	if a.menu.Screen != ui.MenuControlSettings {
		t.Fatalf("Back went to %v, want Control", a.menu.Screen)
	}
}
