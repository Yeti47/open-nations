package ui

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func testFont() *assets.Font {
	glyph := func(code uint32, width int) assets.FontGlyph {
		return assets.FontGlyph{Code: code, Width: width, Alpha: make([]byte, width*10)}
	}
	return &assets.Font{LineHeight: 10, Glyphs: map[uint32]assets.FontGlyph{
		'A': glyph('A', 3), 'E': glyph('E', 4), 0xB4: glyph(0xB4, 2), 0xC4: glyph(0xC4, 5),
	}}
}

func TestFontMeasureAndFallbacks(t *testing.T) {
	r := smallMetrics(NewFontRenderer(testFont()))
	if w, h := r.Measure("A A"); w != 10 || h != 10 {
		t.Fatalf("Measure(A A) = (%d,%d), want (10,10)", w, h)
	}
	if w, _ := r.Measure("'"); w != 2 {
		t.Fatalf("apostrophe fallback width = %d, want 2", w)
	}
	if w, _ := r.Measure(string([]byte{0xE4})); w != 5 {
		t.Fatalf("umlaut fallback width = %d, want 5", w)
	}
	// A capitals-only font (German dv18pt) draws a lower-case letter with
	// its upper-case glyph (islower, toupper).
	if w, _ := r.Measure("a"); w != 3 {
		t.Fatalf("lower-case fallback width = %d, want 3", w)
	}
	if w, _ := r.Measure("e"); w != 4 {
		t.Fatalf("lower-case fallback width = %d, want 4", w)
	}
	if w, h := r.Measure(""); w != 0 || h != 0 {
		t.Fatalf("empty text = (%d,%d)", w, h)
	}
}

func TestFontTracking(t *testing.T) {
	r := smallMetrics(NewFontRenderer(testFont()))
	r.Tracking = 1
	if w, _ := r.Measure("A A"); w != 13 {
		t.Fatalf("tracked width = %d, want 13", w)
	}
}

// TestDrawFieldIgnoresCaret: a centred field is placed by its text
// alone, so " " and "_" carets give the same origin; an empty field is
// placed as "A".
func TestDrawFieldIgnoresCaret(t *testing.T) {
	r := smallMetrics(NewFontRenderer(testFont()))
	x, y := r.alignedOrigin("AE", 0, 0, 99, 19, AlignCenter, AlignMiddle)
	if want := (100 - 7) / 2; x != want || y != 5 {
		t.Fatalf("origin (%d,%d), want (%d,5)", x, y, want)
	}
	if wx, _ := r.alignedOrigin("AEA", 0, 0, 99, 19, AlignCenter, AlignMiddle); wx == x {
		t.Fatal("fixture too small: the caret should move a box-aligned text")
	}
	if ex, _ := r.alignedOrigin("A", 0, 0, 99, 19, AlignCenter, AlignMiddle); ex != (100-3)/2 {
		t.Fatalf("empty field origin %d", ex)
	}
}

// smallMetrics gives r dv7pts2's tuned metrics (tracking 0, space 4).
func smallMetrics(r *FontRenderer) *FontRenderer {
	r.Tracking, r.SpaceWidth = 0, 4
	return r
}

// TestFontConstructorDefaults: sets tracking 1 and space width -1, which
// the original resolves to the width of glyph 'E'.
func TestFontConstructorDefaults(t *testing.T) {
	r := NewFontRenderer(testFont()) // A 3, E 4
	if w, _ := r.Measure("A A"); w != (3+1)+(4+1)+(3+1) {
		t.Fatalf("Measure(A A) = %d, want 12", w)
	}
}
