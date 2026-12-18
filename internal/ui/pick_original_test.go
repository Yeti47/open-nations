package ui

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestScreenCellMatchesOriginal replays six right-click move orders made in
// the original game (Sajiki mission 2, a City founder on a slope, zoom S=32),
// in the original's own screen coordinates. Each save holds the cell the
// founder walked to, i.e. what the original returned.
//
// The camera is reconstructed from the screenshots: aligning the port's
// terrain to them (object pixels masked out) puts the saved camera cell
// (31,26) on the view centre with no sub-tile scroll for PICK_1..3 and an
// 8-world-pixel (4 screen pixel) horizontal scroll for PICK_4..6.
func TestScreenCellMatchesOriginal(t *testing.T) {
	dir := testdata.EN("Savegames")
	camX, camY := gfx.TileCenter(31, 26)
	for _, tc := range []struct {
		save   string
		sx, sy int
		scroll float64 // world pixels
		x, y   int
	}{
		{"SAVEGAME.075", 520, 420, 0, 33, 35}, // PICK_1
		{"SAVEGAME.074", 533, 526, 0, 36, 38}, // PICK_2
		{"SAVEGAME.073", 421, 468, 0, 38, 33}, // PICK_3
		{"SAVEGAME.072", 485, 448, 8, 35, 35}, // PICK_4
		{"SAVEGAME.071", 590, 415, 8, 31, 37}, // PICK_5
		{"SAVEGAME.070", 641, 436, 8, 30, 39}, // PICK_6
	} {
		s, err := assets.LoadSavegame(filepath.Join(dir, tc.save))
		if err != nil {
			t.Skipf("%s not present (%v)", tc.save, err)
		}
		if s.CameraX != 31 || s.CameraY != 26 {
			t.Fatalf("%s: saved camera cell (%d,%d), want (31,26)", tc.save, s.CameraX, s.CameraY)
		}
		if e, ok := s.EntityByID(557); !ok || e.X != tc.x || e.Y != tc.y {
			t.Fatalf("%s: founder at (%d,%d), want (%d,%d)", tc.save, e.X, e.Y, tc.x, tc.y)
		}
		x, y, ok := ScreenCell(s, tc.sx, tc.sy, camX+tc.scroll, camY, 0.5, MapWidth, LogicalHeight)
		if !ok || x != tc.x || y != tc.y {
			t.Errorf("%s: ScreenCell = (%d,%d), original picked (%d,%d)", tc.save, x, y, tc.x, tc.y)
		}
	}
}

// TestScreenCellMatchesOriginalS64 covers zoom S=64, where the original's
// half-row count (66) is 2 mod 4 and the camera cell sits at picker lattice
// (1,-1) instead of (1,0): click regions are one lattice row higher than at
// S=32. Two move orders for the Master builder 1809 in AMAZON_INIT2 (camera
// cell (92,124), no scroll; the port's render of this view matches the
// original screenshot within 1 px) distinguish the two lattices. A third
// order (PICK_7, SAVEGAME.069) ended one cell beside both candidates, next to
// a walking unit, and is left out as inconclusive.
func TestScreenCellMatchesOriginalS64(t *testing.T) {
	dir := testdata.EN("Savegames")
	for _, tc := range []struct {
		save   string
		sx, sy int
		x, y   int
	}{
		{"SAVEGAME.068", 560, 144, 82, 119}, // PICK_8 (the (1,0) lattice gives (82,118))
		{"SAVEGAME.067", 300, 144, 86, 115}, // PICK_9 (the (1,0) lattice gives (86,114))
	} {
		s, err := assets.LoadSavegame(filepath.Join(dir, tc.save))
		if err != nil {
			t.Skipf("%s not present (%v)", tc.save, err)
		}
		if e, ok := s.EntityByID(1809); !ok || e.X != tc.x || e.Y != tc.y {
			t.Fatalf("%s: master builder at (%d,%d), want (%d,%d)", tc.save, e.X, e.Y, tc.x, tc.y)
		}
		camX, camY := gfx.TileCenter(s.CameraX, s.CameraY)
		x, y, ok := ScreenCell(s, tc.sx, tc.sy, camX, camY, 1, MapWidth, LogicalHeight)
		if !ok || x != tc.x || y != tc.y {
			t.Errorf("%s: ScreenCell = (%d,%d), original picked (%d,%d)", tc.save, x, y, tc.x, tc.y)
		}
	}
}

func TestCameraCellKeepsParityAndRemainder(t *testing.T) {
	cx, cy := gfx.TileCenter(31, 26)
	for _, d := range [][2]float64{{0, 0}, {8, 0}, {63, 43}, {0.5, 20}} {
		if x, y := cameraCell(cx+d[0], cy+d[1], 1); x != 31 || y != 26 {
			t.Errorf("offset %v: camera cell (%d,%d), want (31,26)", d, x, y)
		}
	}
	// One full step right (64 world px) moves the cell by (-1,+1).
	if x, y := cameraCell(cx+64, cy, 1); x != 30 || y != 27 {
		t.Errorf("step right: (%d,%d), want (30,27)", x, y)
	}
	// A negative remainder belongs to the previous cell.
	if x, y := cameraCell(cx, cy-1, 1); x != 30 || y != 25 {
		t.Errorf("one px up: (%d,%d), want (30,25)", x, y)
	}
}
