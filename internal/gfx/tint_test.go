package gfx

import "testing"

// TestScreenTintBands pins the three shade ranges.
func TestScreenTintBands(t *testing.T) {
	const dst, src = 0x1234, 0x0421
	if got := ScreenTint(dst, src, 0xF0, Masks565); got != src {
		t.Errorf("shade 0xF0 = %#x, want src %#x", got, src)
	}
	if got := ScreenTint(dst, src, 0xFF, Masks565); got != src {
		t.Errorf("shade 0xFF = %#x, want src %#x", got, src)
	}
	if got := ScreenTint(dst, src, 0x0F, Masks565); got != dst {
		t.Errorf("shade 0x0F = %#x, want dst %#x", got, dst)
	}
}

// TestScreenTintHandComputed: shade 0x80 gives k = (0x80)>>4 = 8, so a channel
// is scaled by 8/16. Blue 31 becomes 15 (31*8/16 = 15.5, truncated).
func TestScreenTintHandComputed(t *testing.T) {
	if got := ScreenTint(0x001F, 0, 0x80, Masks565); got != 0x000F {
		t.Errorf("blue 31 at k=8 = %#x, want 0x000F", got)
	}
	// Red 31 at k=8 gives red 15, i.e. 15<<11 = 0x7800.
	if got := ScreenTint(0xF800, 0, 0x80, Masks565); got != 0x7800 {
		t.Errorf("red 31 at k=8 = %#x, want 0x7800", got)
	}
	// Green 63 at k=8 gives 31 in the 6-bit field, i.e. 31<<5 = 0x03E0.
	if got := ScreenTint(0x07E0, 0, 0x80, Masks565); got != 0x03E0 {
		t.Errorf("green 63 at k=8 = %#x, want 0x03E0", got)
	}
}

// TestScreenTintAddsSource: the source pixel is added after the darkening.
func TestScreenTintAddsSource(t *testing.T) {
	if got := ScreenTint(0x001F, 0x0100, 0x80, Masks565); got != 0x010F {
		t.Errorf("blue 31 + src 0x0100 = %#x, want 0x010F", got)
	}
}

// TestShadeLiftHandComputed follows the original's expression:
// ((shade*B>>8) & m + (px & m)) >> 1 + (~B & px), with B = 0x1F, m = 0x1E.
func TestShadeLiftHandComputed(t *testing.T) {
	// shade 0x40: 0x40*0x1F = 0x7C0, >>8 = 7, &0x1E = 6; (6+0)>>1 = 3.
	if got := ShadeLift(0x0000, 0x40, 0x001F); got != 3 {
		t.Errorf("ShadeLift(0, 0x40) = %#x, want 3", got)
	}
	// 0xFFFF: (6 + 0x1E)>>1 = 18; plus ~0x1F & 0xFFFF = 0xFFE0 -> 0xFFF2.
	if got := ShadeLift(0xFFFF, 0x40, 0x001F); got != 0xFFF2 {
		t.Errorf("ShadeLift(0xFFFF, 0x40) = %#x, want 0xFFF2", got)
	}
	// Shade 0x1F and below are untouched (the pass runs only above 0x1F).
	if got := ShadeLift(0x1234, 0x1F, 0x001F); got != 0x1234 {
		t.Errorf("ShadeLift at shade 0x1F changed the pixel to %#x", got)
	}
}

// TestApplySelectionTintMeasuredPixel checks a concrete pixel pair measured
// between re/captures/screenshots/screenshot1.png and re/captures/screenshots/screenshot1_selected.png:
// (419, 294) went from RGB(165, 138, 49) to RGB(165, 138, 148) at opaque alpha.
func TestApplySelectionTintMeasuredPixel(t *testing.T) {
	src := []byte{
		165, 138, 49, 255, // opaque pixel: R/G unchanged, B lifted 6 -> 18 (148)
		165, 138, 49, 0x1F, // alpha <= 0x1F: untouched
	}
	got := ApplySelectionTintNRGBA(src)
	if got[0] != 165 || got[1] != 138 || got[2] != 148 || got[3] != 255 {
		t.Errorf("opaque pixel = %v, want [165 138 148 255]", got[:4])
	}
	if got[4] != 165 || got[5] != 138 || got[6] != 49 || got[7] != 0x1F {
		t.Errorf("low-alpha pixel = %v, want [165 138 49 31]", got[4:8])
	}
}
