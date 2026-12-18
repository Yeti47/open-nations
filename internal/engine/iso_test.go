package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func dataDir(t *testing.T) string {
	t.Helper()
	dir := testdata.EN("Data")
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	return dir
}

// TestComposeIso checks that composing a board actually paints terrain: the
// result must not be a single flat colour, and tile boundaries must differ.
func TestComposeIso(t *testing.T) {
	dir := dataDir(t)
	set, err := assets.LoadOS(filepath.Join(dir, "wiese.os"))
	if err != nil {
		t.Fatal(err)
	}
	sc := ComposeIso(8, 8, set, nil, DefaultStep, 8)
	c := sc.Canvas

	if c.W == 0 || c.H == 0 || len(c.Pix) != c.W*c.H*4 {
		t.Fatalf("canvas is %dx%d with %d bytes", c.W, c.H, len(c.Pix))
	}
	distinct := map[uint32]struct{}{}
	for i := 0; i < len(c.Pix); i += 4 {
		v := uint32(c.Pix[i])<<16 | uint32(c.Pix[i+1])<<8 | uint32(c.Pix[i+2])
		distinct[v] = struct{}{}
		if len(distinct) > 2000 {
			break
		}
	}
	if len(distinct) < 50 {
		t.Fatalf("only %d distinct colours: board looks blank", len(distinct))
	}

	// The top-left margin must stay backdrop, and the middle must be painted.
	bg := uint32(c.Pix[0])<<16 | uint32(c.Pix[1])<<8 | uint32(c.Pix[2])
	mid := (c.H/2*c.W + c.W/2) * 4
	midc := uint32(c.Pix[mid])<<16 | uint32(c.Pix[mid+1])<<8 | uint32(c.Pix[mid+2])
	if bg == midc {
		t.Fatalf("centre pixel equals backdrop %#06x: nothing drawn", bg)
	}
	t.Logf("%dx%d canvas, %d distinct colours", c.W, c.H, len(distinct))
}

// TestComposeIsoWithSprites places a building and checks it changes the output.
func TestComposeIsoWithSprites(t *testing.T) {
	dir := dataDir(t)
	set, err := assets.LoadOS(filepath.Join(dir, "wiese.os"))
	if err != nil {
		t.Fatal(err)
	}
	gdPath := filepath.Join(dir, "dv.gd")
	if _, err := os.Stat(gdPath); err != nil {
		t.Skip("dv.gd not present")
	}
	g, err := assets.LoadGD(gdPath)
	if err != nil {
		t.Fatal(err)
	}
	e, ok := g.Find(`AZ\BU\BANK\BU0`)
	if !ok {
		t.Fatal("bank sprite not found")
	}
	frames, err := g.Frames(e, false)
	if err != nil {
		t.Fatal(err)
	}
	flagged := []SpriteAt{}
	plain := ComposeIso(8, 8, set, nil, DefaultStep, 8)
	flagged = append(flagged, SpriteAt{
		TX: 4, TY: 4,
		W: e.Width(), H: e.Height(),
		Pix: frames[0].Pix,
	})
	with := ComposeIso(8, 8, set, flagged, DefaultStep, 8)

	diff := 0
	n := len(plain.Canvas.Pix)
	if len(with.Canvas.Pix) != n {
		t.Fatalf("canvas size changed")
	}
	for i := 0; i < n; i += 4 {
		if plain.Canvas.Pix[i] != with.Canvas.Pix[i] ||
			plain.Canvas.Pix[i+1] != with.Canvas.Pix[i+1] ||
			plain.Canvas.Pix[i+2] != with.Canvas.Pix[i+2] {
			diff++
		}
	}
	if diff < 1000 {
		t.Fatalf("sprite changed only %d pixels", diff)
	}
	t.Logf("sprite covers %d pixels", diff)
}
