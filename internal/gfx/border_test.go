package gfx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestBorderMarksQueue pins the original's queue rule: border bits 0x0C give
// colour (bits >> 2) - 1, only visible cells qualify while the fog gate is
// set (MAGICEYE queues every one), and the mark's top-left is the cell's
// height-displaced vertex.
func TestBorderMarksQueue(t *testing.T) {
	s := &assets.Savegame{N: 16, Cells: make([]assets.Cell, 256)}
	for i := range s.Cells {
		s.Cells[i].Height = FlatHeight
	}
	at := func(x, y int) *assets.Cell { return &s.Cells[y*s.N+x] }
	*at(3, 3) = assets.Cell{Fog: 0x100 | 0x40 | 0x08 | 0x02, Height: FlatHeight + 10} // visible, colour 1
	*at(5, 3) = assets.Cell{Fog: 0x40 | 0x0C | 0x02, Height: FlatHeight}              // explored only, colour 2
	*at(4, 4) = assets.Cell{Fog: 0x100 | 0x40 | 0x02, Height: FlatHeight}             // 0x40 alone: no colour

	// Camera on cell (3,3)'s flat vertex: TileCenter(3,3), view 200x200, S=32.
	cx, cy := TileCenter(3, 3)
	marks := BorderMarks(s, nil, true, cx, cy, 0.5, 200, 200)
	if len(marks) != 1 {
		t.Fatalf("fog on: %d marks, want 1 (%+v)", len(marks), marks)
	}
	m := marks[0]
	if m.TX != 3 || m.TY != 3 || m.Colour != 1 {
		t.Fatalf("mark %+v, want cell (3,3) colour 1", m)
	}
	// The vertex is the view centre, raised by (height-128) * zoom.
	if m.X != 100 || m.Y != 100-10*0.5 {
		t.Fatalf("mark at (%v,%v), want (100,95)", m.X, m.Y)
	}

	marks = BorderMarks(s, nil, false, cx, cy, 0.5, 200, 200)
	if len(marks) != 2 || marks[1].TX != 5 || marks[1].Colour != 2 {
		t.Fatalf("MAGICEYE: %+v, want (3,3) and the unseen (5,3) colour 2", marks)
	}

	// The local player's view decides visibility; the colour stays the grid's.
	hidden := func(x, y int) uint16 { return 0x02 }
	if got := BorderMarks(s, hidden, true, cx, cy, 0.5, 200, 200); len(got) != 0 {
		t.Fatalf("a mark the local player cannot see was queued: %+v", got)
	}
}

// TestBorderMarksRealSave checks the marks on a save with a founded
// territory (048, TestFoundingMatches048) and that layer 7 slots
// 0x0E..0x10 are the three factions' marks.
func TestBorderMarksRealSave(t *testing.T) {
	root := testdata.EN()
	s, err := assets.LoadSavegame(filepath.Join(root, "Savegames", "SAVEGAME.048"))
	if err != nil {
		t.Skipf("save not present: %v", err)
	}
	cells := 0
	var first [2]int
	for y := 0; y < s.N; y++ {
		for x := 0; x < s.N; x++ {
			if s.At(x, y).Fog&borderBits != 0 {
				if cells == 0 {
					first = [2]int{x, y}
				}
				cells++
			}
		}
	}
	if cells == 0 {
		t.Fatal("SAVEGAME.048 has no border cells")
	}
	cx, cy := TileCenter(first[0], first[1])
	marks := BorderMarks(s, nil, false, cx, cy, 1, 832, 768)
	found := false
	for _, m := range marks {
		want := int(s.At(m.TX, m.TY).Fog&borderBits>>2) - 1
		if m.Colour != want || m.Colour < 0 || m.Colour > 2 {
			t.Fatalf("mark %+v, want colour %d", m, want)
		}
		if m.TX == first[0] && m.TY == first[1] {
			found = true
		}
	}
	if !found {
		t.Fatalf("border cell %v not queued (%d marks, %d border cells)", first, len(marks), cells)
	}

	data := filepath.Join(root, "Data")
	if _, err := os.Stat(filepath.Join(data, "dv.gd")); err != nil {
		t.Skip("dv.gd not present")
	}
	sprites, err := engine.NewObjectSprites(data)
	if err != nil {
		t.Fatal(err)
	}
	for i, tag := range []string{"GRENZEAZ", "GRENZEPI", "GRENZESA"} {
		sp, ok := sprites.Sprite(BorderMarkLayer, BorderMarkSlot+i, 0, 0)
		if !ok || !strings.Contains(sp.Name, tag) || sp.W != 19 || sp.H != 18 {
			t.Fatalf("colour %d: %v %q %dx%d, want %s 19x18", i, ok, sp.Name, sp.W, sp.H, tag)
		}
	}
}

// TestBorderMarksSurviveTextureScale: the upscale enhancement drops the
// sprite cache, so the marks must be rebuilt from their sprites, not kept
// as images (kept images were released and drew nothing).
func TestBorderMarksSurviveTextureScale(t *testing.T) {
	const w, h = 4, 3
	pix := make([]byte, w*h*4)
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	r := &Renderer{props: map[string]*ebiten.Image{}, texScale: 1}
	r.SetBorderMarks([3]engine.SpriteAt{{W: w, H: h, Pix: pix, Name: "mark"}})
	before, ok := r.markImages()
	if !ok || before[0] == nil || before[0].Bounds().Dx() != w {
		t.Fatalf("mark image before the scale change: %v", before[0])
	}
	r.texScale, r.scalerID, r.scaler = 2, "epx", enhance.ScaleEPX
	r.dropProps()
	after, ok := r.markImages()
	if !ok || after[0] == nil || after[0] == before[0] {
		t.Fatal("mark image not rebuilt after the cache was dropped")
	}
	if got := after[0].Bounds().Dx(); got != 2*w {
		t.Fatalf("upscaled mark is %d px wide, want %d", got, 2*w)
	}
}
