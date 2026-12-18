package assets

import (
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestLoadOriginalCursors(t *testing.T) {
	path := testdata.EN("Bin", "AN.exe")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("original executable not present")
	}
	cursors, err := LoadCursors(path)
	if err != nil {
		t.Fatal(err)
	}
	hotspots := [...]image.Point{{0, 0}, {0, 0}, {15, 15}, {16, 13}, {15, 16}, {16, 15}}
	opaque := [...]int{127, 166, 425, 216, 84, 208}
	for i, c := range cursors {
		if c.Image.Bounds() != image.Rect(0, 0, 32, 32) || c.Hotspot != hotspots[i] {
			t.Errorf("cursor %d: bounds %v, hotspot %v", i, c.Image.Bounds(), c.Hotspot)
		}
		n := 0
		for y := range 32 {
			for x := range 32 {
				p := c.Image.NRGBAAt(x, y)
				switch p {
				case color.NRGBA{A: 255}, color.NRGBA{R: 255, G: 255, B: 255, A: 255}:
					n++
				case color.NRGBA{}:
				default:
					t.Fatalf("cursor %d has unexpected pixel %v", i, p)
				}
			}
		}
		if n != opaque[i] {
			t.Errorf("cursor %d: %d opaque pixels, want %d", i, n, opaque[i])
		}
	}
}
