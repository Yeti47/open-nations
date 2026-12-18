package ui

import (
	"image"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
)

func pickSave() *assets.Savegame {
	s := &assets.Savegame{N: 4, Cells: make([]assets.Cell, 16)}
	for i := range s.Cells {
		s.Cells[i].Entity = assets.EmptyEntity
		s.Cells[i].Fog = 0x100
		s.Cells[i].Height = gfx.FlatHeight
	}
	s.Entities = []assets.Entity{{ID: 0, Kind: 1, HasArt: true}, {ID: 7, Kind: 0, HasArt: true}}
	return s
}

func TestPickThresholdsAndRectangle(t *testing.T) {
	if !ClickDrag(10, 10, 7, 13) || ClickDrag(10, 10, 14, 10) {
		t.Fatal("left-click drag threshold is wrong")
	}
	if !CommandDrag(10, 10, 1, 19) || CommandDrag(10, 10, 20, 10) {
		t.Fatal("right-command drag threshold is wrong")
	}
	r := PickRectangle(10, 12, 7, 14)
	if r.Min.X != 5 || r.Min.Y != 10 || r.Max.X != 13 || r.Max.Y != 17 {
		t.Fatalf("padded rectangle = %v", r)
	}
}

func TestEntityAtScreenCell(t *testing.T) {
	s := pickSave()
	s.Cells[0].Entity = 0 // id zero is selectable and distinct from no metadata.
	camX, camY := gfx.TileCenter(0, 0)
	// (40,8) is the centre of (0,0)'s click diamond in this view (see
	// TestScreenCellUsesHeightDisplacedDiamonds).
	e, ok := EntityAtScreenCell(s, 40, 8, camX, camY, 1, 80, 60, true)
	if !ok || e.ID != 0 || e.Kind != 1 {
		t.Fatalf("centre pick = (%+v,%v)", e, ok)
	}
}

func TestScreenCellUsesHeightDisplacedDiamonds(t *testing.T) {
	s := pickSave()
	camX, camY := gfx.TileCenter(0, 0)
	// 80x60 view at S=64: the original uses m = 34 half-rows (2 mod 4), so
	// the camera cell sits at picker lattice (1,-1). Cell (0,0) is then the
	// right corner of the quad with corners (0,-1) top, (1,-1) left, (1,0)
	// bottom, whose flat-ground centre is (40,8) with 32x22 half-extents.
	if x, y, ok := ScreenCell(s, 40, 8, camX, camY, 1, 80, 60); !ok || x != 0 || y != 0 {
		t.Fatalf("centre pick = (%d,%d,%v), want (0,0)", x, y, ok)
	}
	if x, y, _ := ScreenCell(s, 40, 24, camX, camY, 1, 80, 60); x != 0 || y != 0 {
		t.Fatalf("flat lower pick = (%d,%d), want (0,0)", x, y)
	}
	// Each corner is lifted by its own cell: raising the bottom corner's cell
	// (1,0) by 22 moves that corner from y=30 to y=8, so (40,24) leaves (0,0).
	s.Cells[0*4+1].Height = 150
	if x, y, _ := ScreenCell(s, 40, 24, camX, camY, 1, 80, 60); x == 0 && y == 0 {
		t.Fatalf("height-aware pick still (0,0)")
	}
	// The upper half is unchanged.
	if x, y, _ := ScreenCell(s, 40, 0, camX, camY, 1, 80, 60); x != 0 || y != 0 {
		t.Fatalf("upper pick = (%d,%d), want (0,0)", x, y)
	}
}

func TestEntityAtScreenCellWrapsAndHonoursFog(t *testing.T) {
	s := pickSave()
	s.Cells[3].Entity = 7 // (3,0), also the wrapped cell (-1,0).
	s.CameraX = 3         // camera cell parity follows the saved camera
	camX, camY := gfx.TileCenter(-1, 0)
	e, ok := EntityAtScreenCell(s, 40, 8, camX, camY, 1, 80, 60, true)
	if !ok || e.ID != 7 {
		t.Fatalf("wrapped pick = (%+v,%v)", e, ok)
	}
	s.Cells[3].Fog = 0
	if _, ok := EntityAtScreenCell(s, 40, 8, camX, camY, 1, 80, 60, true); ok {
		t.Fatal("never-seen entity was selected")
	}
	if _, ok := EntityAtScreenCell(s, 40, 8, camX, camY, 1, 80, 60, false); !ok {
		t.Fatal("debug no-fog pick did not select the entity")
	}
	s.Cells[3].Fog = 0x02
	if _, ok := EntityAtScreenCell(s, 40, 8, camX, camY, 1, 80, 60, true); !ok {
		t.Fatal("explored entity was not selectable")
	}
}

// TestSelectionFrame: draws once the drag spans more than 5 pixels on either
// axis, as a closed 1-pixel outline including both corners, in the 16-bit
// rendering of RGB(185,185,185) the screenshots show.
func TestSelectionFrame(t *testing.T) {
	if _, ok := SelectionFrame(100, 100, 105, 95); ok {
		t.Error("frame shown at 5 pixels")
	}
	edges, ok := SelectionFrame(711, 259, 479, 50) // screenshot_selection.png
	if !ok {
		t.Fatal("frame hidden")
	}
	want := [4]image.Rectangle{
		image.Rect(479, 50, 712, 51), image.Rect(479, 259, 712, 260),
		image.Rect(479, 50, 480, 260), image.Rect(711, 50, 712, 260),
	}
	if edges != want {
		t.Errorf("edges %v, want %v", edges, want)
	}
	if c := SelectionFrameColor; c.R != 189 || c.G != 186 || c.B != 189 {
		t.Errorf("colour %v, want (189,186,189)", c)
	}
}
