package main

import (
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/ui"
)

// Opt-in enhancements. With the zero enhance.Set nothing here changes
// the game: syncLayout keeps the chosen 800/1024 layout and the renderer
// keeps the original art.

// syncLayout applies the wide view for the current window size: the
// logical client follows the window at the UI scale, and the renderer's
// texture scale follows it when upscaling is on. A window smaller than
// 1024x768 keeps the base layout.
func (g *game) syncLayout() {
	l := g.baseLayout
	if g.enh.WideView {
		if wide, ok := ui.WideLayout(g.wideArgs()); ok { // [enhancement] wide_view
			l = wide
		}
	}
	if l != g.layout {
		g.layout = l
		g.dropFrames()
		g.minimapDirty = true
	}
	g.zoom = g.clampWideZoom(g.zoom)
	if g.renderer != nil {
		// A no-op while the factor is unchanged.
		sc := g.enh.ActiveScaler()
		g.renderer.SetTextureScale(g.enh.TextureScale(l.Scale()), sc.ID, sc.Scale)
	}
}

// clampWideZoom keeps the wide view from showing the toroidal world twice:
// a view much larger than the original's 832x768 would, at S = 16, cover
// more than one period of the map. The zoom is raised to the smallest S
// (in 1/64 steps) at which no copy is visible, never above S = 64. The
// original view never reaches that limit (gfx.TestNoWrapZoom), so the
// base layout is not clamped.
func (g *game) clampWideZoom(zoom float64) float64 {
	if !g.layout.Wide() || g.save == nil {
		return zoom
	}
	limit := gfx.NoWrapZoom(g.save.N, g.layout.MapWidth(), g.layout.Height()) // [enhancement] wide_view
	minZoom := min(math.Ceil(limit*64)/64, 1)
	return max(zoom, minZoom)
}

// wideArgs is screenSize (device pixels in the wide view) with the stored
// UI scale percent, the arguments of ui.WideLayout.
func (g *game) wideArgs() (int, int, int) {
	w, h := screenSize()
	return w, h, g.enh.Scale
}

// dropFrames releases the frames sized for the old layout.
func (g *game) dropFrames() {
	for _, img := range []**ebiten.Image{&g.frame, &g.mapHi} {
		if *img != nil {
			(*img).Deallocate()
			*img = nil
		}
	}
}

// mapTarget is where the map is drawn and at which zoom: the logical
// frame's map area normally, a window-resolution image at zoom·s in the
// wide view. The projection is linear in the zoom, so the wide image is
// the logical map scaled by s and picking stays logical.
func (g *game) mapTarget(mapFrame *ebiten.Image) (*ebiten.Image, float64) {
	if !g.layout.Wide() {
		return mapFrame, g.zoom
	}
	s := g.layout.Scale() // [enhancement] wide_view
	w := int(math.Ceil(float64(g.layout.MapWidth()) * s))
	h := int(math.Ceil(float64(g.layout.Height()) * s))
	if g.mapHi == nil || g.mapHi.Bounds().Dx() != w || g.mapHi.Bounds().Dy() != h {
		if g.mapHi != nil {
			g.mapHi.Deallocate()
		}
		g.mapHi = ebiten.NewImage(w, h)
	}
	return g.mapHi, g.zoom * s
}

// frameFilter is the filter for scaling the logical frame to the window:
// nearest as before, linear at the wide view's fractional scales.
func frameFilter(l ui.Layout, scale float64) ebiten.Filter {
	if l.Wide() && scale != math.Trunc(scale) {
		return ebiten.FilterLinear // [enhancement] wide_view
	}
	return ebiten.FilterNearest
}

// deviceLayout is ebiten's Layout: the screen is the window's size, in
// device pixels while the wide view is on, so a HiDPI display gets its
// native resolution instead of a scaled-up frame.
func deviceLayout(outsideW, outsideH int, wide bool) (int, int) {
	if wide {
		if m := ebiten.Monitor(); m != nil {
			if f := m.DeviceScaleFactor(); f > 1 { // [enhancement] wide_view
				outsideW = int(math.Ceil(float64(outsideW) * f))
				outsideH = int(math.Ceil(float64(outsideH) * f))
			}
		}
	}
	setScreenSize(outsideW, outsideH)
	return outsideW, outsideH
}

// setFullscreen applies the fullscreen enhancement: full screen at the
// monitor's native resolution, or back to the window.
func setFullscreen(on bool) {
	if on != ebiten.IsFullscreen() {
		ebiten.SetFullscreen(on) // [enhancement] fullscreen
	}
}

// toggleFullscreen is F11 (unbound in the original): it flips the
// fullscreen enhancement and stores it like the menu does.
func (a *app) toggleFullscreen() {
	if a.cfg == nil || !inpututil.IsKeyJustPressed(ebiten.KeyF11) {
		return
	}
	e := a.cfg.enh
	e.Fullscreen = !e.Fullscreen // [enhancement] fullscreen
	a.storeEnhancements(e)
}
