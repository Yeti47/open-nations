package ui

import (
	"image/color"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestWidgetTintBlends: the button draw blends the picture 50 % with the
// flag colour (measured on the original "Disabled widgets"): colour 0
// halves it, colour 0x80 adds red 128 / 2.
func TestWidgetTintBlends(t *testing.T) {
	for _, c := range []struct {
		t    widgetTint
		want [3]int
	}{{tintNone, [3]int{200, 100, 50}}, {tintDisabled, [3]int{100, 50, 25}}, {tintShort, [3]int{164, 50, 25}}} {
		m := tintMatrix(c.t)
		r, g, b, _ := m.Apply(color.RGBA{200, 100, 50, 255}).RGBA()
		got := [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
		for k := range got {
			if d := got[k] - c.want[k]; d < -1 || d > 1 {
				t.Fatalf("tint %d = %v, want %v", c.t, got, c.want)
			}
		}
	}
}

// TestCostIconsAreBubbles: the build and training panels draw costs from
// interface.od layer 0, the 15x15 BUBBLE icons, half the size of layer 6's
// RS icons.
func TestCostIconsAreBubbles(t *testing.T) {
	r, err := NewRenderer(testdata.EN("Data"), "Pimons")
	if err != nil {
		t.Skip(err)
	}
	for res := 0; res < 5; res++ {
		name := r.bubble(res)
		img := r.sprites.Image(name, 0)
		if img == nil || img.Bounds().Dx() != 15 || img.Bounds().Dy() != 15 {
			t.Fatalf("bubble(%d) = %q, image %v, want 15x15", res, name, img)
		}
	}
}
