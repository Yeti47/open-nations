// Package gfx is the GPU viewport renderer used by the interactive client.
//
// It mirrors the original engine's terrain pipeline rather than the CPU
// compositor in internal/engine: the original builds a vertex buffer for the
// visible cells only, the original draws four-vertex textured quads with
// per-vertex shade/fog colours, and the original caches the 2x2 transition
// textures keyed by the four terrain-type bytes. Here the same data becomes
// Ebiten triangles; the CPU never composes a whole board.
//
// This follows the original's pass, not a look-alike: keep its data flow
// when changing the renderer.
package gfx

import "math"

// TileStep is the isometric step between cell centres. The engine's scales at
// S=64 are H= and V=0x2C0000, so a tile diamond is 64 pixels wide and 44
// high: half-width 32, half-height 22. This is the same ratio the
// minimap/camera height conversion uses ((height-128)/44 rows).
const (
	TileStepX = 32
	TileStepY = 22
)

// TileCenter returns the world-pixel centre of tile (x, y):
// screen x = (y-x)*32, screen y = (x+y)*22.
func TileCenter(x, y int) (float64, float64) {
	return float64(y-x) * TileStepX, float64(x+y) * TileStepY
}

// WorldToTile converts a world pixel to fractional tile coordinates.
func WorldToTile(wx, wy float64) (float64, float64) {
	a := wx / TileStepX // y - x
	b := wy / TileStepY // x + y
	return (b - a) / 2, (b + a) / 2
}

// WorldToCell returns the integer cell whose centre is nearest to a world
// point. TileCentre/WorldToTile use centre-based coordinates, so picking must
// round the fractional cell coordinates rather than floor them (which would
// select the north-west cell through most of a diamond).
func WorldToCell(wx, wy float64) (int, int) {
	tx, ty := WorldToTile(wx, wy)
	return int(math.Floor(tx + 0.5)), int(math.Floor(ty + 0.5))
}

// FlatHeight is the baseline cell height (the raw byte 128 on flat ground). The
// original places each vertex at its own cell height relative to the camera
// rectangle, which depends only on the camera's world offset (moves it by tile
// and 1/64 remainder); it does not read the camera cell's height. Subtracting
// this fixed baseline keeps flat terrain where it was. Subtracting the camera
// cell's height instead, as an earlier port did, shifted the whole view by that
// cell's height whenever the camera crossed a cell boundary, which showed as a
// 1-2 px vertical jump while panning sideways. Nothing here reads the camera
// cell's height.
const FlatHeight = 128

// ScreenToWorld maps a screen pixel to world pixels for a camera whose centre
// is (camX, camY) and a zoom factor.
func ScreenToWorld(sx, sy, camX, camY, zoom float64, viewW, viewH int) (float64, float64) {
	return camX + (sx-float64(viewW)/2)/zoom, camY + (sy-float64(viewH)/2)/zoom
}

// VisibleTiles returns the inclusive tile range that can touch the viewport,
// with a one-tile margin for the diamond overhang.
func VisibleTiles(camX, camY, zoom float64, viewW, viewH int) (minX, minY, maxX, maxY int) {
	if zoom <= 0 {
		zoom = 1
	}
	minTX, minTY := math.Inf(1), math.Inf(1)
	maxTX, maxTY := math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float64{
		{0, 0}, {float64(viewW), 0}, {0, float64(viewH)}, {float64(viewW), float64(viewH)},
	} {
		wx, wy := ScreenToWorld(p[0], p[1], camX, camY, zoom, viewW, viewH)
		tx, ty := WorldToTile(wx, wy)
		minTX = math.Min(minTX, tx)
		maxTX = math.Max(maxTX, tx)
		minTY = math.Min(minTY, ty)
		maxTY = math.Max(maxTY, ty)
	}
	// Margin covers the diamond half-extent and rounding.
	return int(math.Floor(minTX)) - 2, int(math.Floor(minTY)) - 2,
		int(math.Ceil(maxTX)) + 2, int(math.Ceil(maxTY)) + 2
}

// NoWrapZoom is the smallest zoom at which a viewW x viewH view of an n x
// n toroidal world shows no part of it twice (wide view). The world
// repeats by the lattice of the projected periods (±n·TileStepX,
// n·TileStepY); the shortest vectors are (±a, ±b), (2a, 0) and (0, 2b)
// with a = n·TileStepX, b = n·TileStepY, scaled by the zoom. A copy is
// visible when one of them fits inside the view (|x| < W and |y| < H), so
// the view needs 2a·z ≥ W, 2b·z ≥ H and (a·z ≥ W or b·z ≥ H).
func NoWrapZoom(n, viewW, viewH int) float64 {
	if n <= 0 || viewW <= 0 || viewH <= 0 {
		return 0
	}
	a, b := float64(n)*TileStepX, float64(n)*TileStepY
	w, h := float64(viewW), float64(viewH)
	return max(w/(2*a), h/(2*b), min(w/a, h/b))
}
