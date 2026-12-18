package gfx

import (
	"math"
	"testing"
)

func TestProjectionRoundTrip(t *testing.T) {
	cx, cy := TileCenter(10, 20)
	if cx != 320 || cy != 660 {
		t.Fatalf("TileCenter(10,20) = (%v,%v), want (320,660)", cx, cy)
	}
	wx, wy := ScreenToWorld(320, 240, cx, cy, 1, 640, 480)
	if math.Abs(wx-cx) > 1e-9 || math.Abs(wy-cy) > 1e-9 {
		t.Fatalf("centre round trip = (%v,%v), want (%v,%v)", wx, wy, cx, cy)
	}
	wx, wy = ScreenToWorld(640, 480, cx, cy, 2, 640, 480)
	if wx != cx+160 || wy != cy+120 {
		t.Fatalf("bottom-right maps to (%v,%v), want (%v,%v)", wx, wy, cx+160, cy+120)
	}
	tx, ty := WorldToTile(cx, cy)
	if math.Abs(tx-10) > 1e-9 || math.Abs(ty-20) > 1e-9 {
		t.Fatalf("WorldToTile = (%v,%v), want (10,20)", tx, ty)
	}
}

func TestWorldToCellUsesDiamondCentres(t *testing.T) {
	cx, cy := TileCenter(10, 20)
	for _, p := range [][2]float64{{cx, cy}, {cx, cy - 15}, {cx, cy + 15}, {cx - 31, cy}, {cx + 31, cy}} {
		x, y := WorldToCell(p[0], p[1])
		if x != 10 || y != 20 {
			t.Errorf("WorldToCell(%v,%v) = (%d,%d), want (10,20)", p[0], p[1], x, y)
		}
	}
	x, y := WorldToCell(cx, cy-TileStepY-2)
	if x != 9 || y != 19 {
		t.Fatalf("above the diamond = (%d,%d), want (9,19)", x, y)
	}
}

func TestVisibleTiles(t *testing.T) {
	cx, cy := TileCenter(50, 50)
	minX, minY, maxX, maxY := VisibleTiles(cx, cy, 1, 1024, 768)
	if minX > 50 || maxX < 50 || minY > 50 || maxY < 50 {
		t.Fatalf("range (%d,%d)-(%d,%d) does not contain (50,50)", minX, minY, maxX, maxY)
	}
	// A zoomed-in view must see fewer cells than a zoomed-out one.
	nx0, ny0, nx1, ny1 := VisibleTiles(cx, cy, 2, 1024, 768)
	if (nx1-nx0)*(ny1-ny0) >= (maxX-minX)*(maxY-minY) {
		t.Fatalf("zoom 2 range is not smaller than zoom 1")
	}
}

func TestDiamondUVMapping(t *testing.T) {
	const w, h, hw, hh = 64.0, 64.0, 32.0, 16.0
	top, right, bottom, left := diamondUV(0, 0, w, h)
	want := [4][2]float32{{0, 0}, {64, 0}, {64, 64}, {0, 64}}
	for i, got := range [4][2]float32{top, right, bottom, left} {
		if got != want[i] {
			t.Fatalf("vertex %d uv = %v, want %v", i, got, want[i])
		}
	}
	// The affine map through the four vertices must reproduce the CPU
	// compositor's formula at every destination offset.
	corners := [4][2]float64{{0, -hh}, {hw, 0}, {0, hh}, {-hw, 0}}
	uvs := [4][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}}
	for _, p := range [][2]float64{{0, 0}, {10, -5}, {-17, 9}, {31, -15}} {
		u := w/2 + p[0] + 2*p[1]
		v := h/2 - p[0] + 2*p[1]
		// Interpolate the same point from the triangle top/right/bottom.
		gotU, gotV := bary(corners, uvs, p, 0, 1, 2)
		if math.Abs(gotU-u) > 1e-9 || math.Abs(gotV-v) > 1e-9 {
			t.Fatalf("uv at %v = (%v,%v), want (%v,%v)", p, gotU, gotV, u, v)
		}
	}
}

func bary(c, uv [4][2]float64, p [2]float64, a, b, d int) (float64, float64) {
	det := (c[b][0]-c[a][0])*(c[d][1]-c[a][1]) - (c[d][0]-c[a][0])*(c[b][1]-c[a][1])
	wa := ((c[b][0]-p[0])*(c[d][1]-p[1]) - (c[d][0]-p[0])*(c[b][1]-p[1])) / det
	wb := ((p[0]-c[a][0])*(c[d][1]-c[a][1]) - (c[d][0]-c[a][0])*(p[1]-c[a][1])) / det
	wd := 1 - wa - wb
	return wa*uv[a][0] + wb*uv[b][0] + wd*uv[d][0],
		wa*uv[a][1] + wb*uv[b][1] + wd*uv[d][1]
}

func TestPadTileBorder(t *testing.T) {
	pix := make([]byte, tileSize*tileSize*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i] = 10
		pix[i+3] = 255
	}
	pix[0], pix[1], pix[2] = 1, 2, 3
	last := (tileSize*tileSize - 1) * 4
	pix[last], pix[last+1], pix[last+2] = 4, 5, 6
	out := padTile(pix)
	if out[0] != 1 || out[1] != 2 || out[2] != 3 {
		t.Fatalf("top-left border = %v, want the first texel", out[:3])
	}
	lastOut := (slotSize*slotSize - 1) * 4
	if out[lastOut] != 4 || out[lastOut+1] != 5 || out[lastOut+2] != 6 {
		t.Fatalf("bottom-right border = %v, want the last texel", out[lastOut:lastOut+3])
	}
}

func TestNoWrapZoom(t *testing.T) {
	// The original 832x768 map never reaches the limit at S = 16 (0.25).
	for _, n := range []int{128, 256} {
		if z := NoWrapZoom(n, 832, 768); z > 0.25 {
			t.Errorf("n %d: original view needs zoom %v > 0.25", n, z)
		}
	}
	// 100 % at 1440p (map 2368x1440) on a 256 world: just above 0.25.
	if z := NoWrapZoom(256, 2368, 1440); z < 0.25 || z > 0.26 {
		t.Errorf("1440p 100%%: %v", z)
	}
	// Brute force: no lattice vector fits inside the view at the limit,
	// and one does just below it.
	fits := func(n, w, h int, z float64) bool {
		a, b := float64(n)*TileStepX*z, float64(n)*TileStepY*z
		for i := -4; i <= 4; i++ {
			for j := -4; j <= 4; j++ {
				if i == 0 && j == 0 {
					continue
				}
				x, y := a*float64(j-i), b*float64(i+j)
				if math.Abs(x) < float64(w) && math.Abs(y) < float64(h) {
					return true
				}
			}
		}
		return false
	}
	for _, c := range [][3]int{{256, 2368, 1440}, {128, 3648, 2160}, {256, 3648, 2160}, {128, 1173, 768}, {512, 5000, 300}} {
		z := NoWrapZoom(c[0], c[1], c[2])
		if fits(c[0], c[1], c[2], z*1.0001) {
			t.Errorf("%v: a copy is visible at the limit %v", c, z)
		}
		if !fits(c[0], c[1], c[2], z*0.999) {
			t.Errorf("%v: limit %v is not tight", c, z)
		}
	}
}
