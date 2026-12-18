package engine

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestComposeWindowsOverlap checks that the same world tile composed in two
// different windows is pixel-identical after the origin shift. Overlapping
// mapview windows and any future windowed renderer depend on this.
func TestComposeWindowsOverlap(t *testing.T) {
	dir := dataDir(t)
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	s, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Skipf("save not present: %v", err)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Skip(err)
	}
	props, err := LoadSavePropsFog(dir, s, true)
	if err != nil {
		t.Skip(err)
	}
	top := 0
	for _, p := range props {
		if p.H > top {
			top = p.H
		}
	}
	const cols, rows, margin = 40, 40, 16
	a := ComposeSavegameShadedFog(s, glob, props, 0, 0, cols, rows, DefaultStep, margin, 174, true)
	b := ComposeSavegameShadedFog(s, glob, props, 10, 10, cols, rows, DefaultStep, margin, 174, true)
	// The compositor places local tile (ltx,lty) at
	// (margin+cols*stepX + (lty-ltx)*stepX, margin+stepY+top + (ltx+lty)*stepY).
	// World (wx,wy) is local (wx-tx0, wy-ty0).
	tileXY := func(tx0, ty0, wx, wy int) (int, int) {
		ltx, lty := wx-tx0, wy-ty0
		return margin + cols*DefaultStep.X + (lty-ltx)*DefaultStep.X,
			margin + DefaultStep.Y + top + (ltx+lty)*DefaultStep.Y
	}
	const wx, wy = 20, 20
	ax, ay := tileXY(0, 0, wx, wy)
	bx, by := tileXY(10, 10, wx, wy)
	// Compare a 32x16 patch with the same top-left offset from the tile centre.
	for dy := 0; dy < 16; dy++ {
		for dx := 0; dx < 32; dx++ {
			ia := ((ay+dy)*a.Canvas.W + (ax + dx)) * 4
			ib := ((by+dy)*b.Canvas.W + (bx + dx)) * 4
			for ch := 0; ch < 4; ch++ {
				if a.Canvas.Pix[ia+ch] != b.Canvas.Pix[ib+ch] {
					t.Fatalf("pixel (%d,%d) differs: %v vs %v",
						dx, dy, a.Canvas.Pix[ia:ia+4], b.Canvas.Pix[ib:ib+4])
				}
			}
		}
	}
}
