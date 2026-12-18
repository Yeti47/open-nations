package engine

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestPropsRender checks placed sprites are blitted on top of the terrain and
// that props outside the window are skipped.
func TestPropsRender(t *testing.T) {
	dir := dataDir(t)
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	s := &assets.Savegame{N: n, Cells: make([]assets.Cell, n*n)}
	for i := range s.Cells {
		s.Cells[i] = assets.Cell{Entity: assets.EmptyEntity, Packed: 100}
	}
	// A 12x12 solid magenta sprite.
	const sw, sh = 12, 12
	pix := make([]byte, sw*sh*4)
	for i := 0; i < sw*sh; i++ {
		pix[i*4], pix[i*4+1], pix[i*4+2], pix[i*4+3] = 255, 0, 255, 255
	}
	props := []SpriteAt{{TX: 4, TY: 4, W: sw, H: sh, Pix: pix}}
	with := ComposeSavegameShadedFog(s, glob, props, 0, 0, n, n, DefaultStep, 16, 174, false)
	without := ComposeSavegameShadedFog(s, glob, nil, 0, 0, n, n, DefaultStep, 16, 174, false)

	countMagenta := func(sc *Scene) int {
		c := 0
		for i := 0; i+3 < len(sc.Canvas.Pix); i += 4 {
			if sc.Canvas.Pix[i] == 255 && sc.Canvas.Pix[i+1] == 0 && sc.Canvas.Pix[i+2] == 255 {
				c++
			}
		}
		return c
	}
	if got := countMagenta(with); got < sw*sh/2 {
		t.Fatalf("prop not drawn: %d magenta pixels", got)
	}
	if got := countMagenta(without); got != 0 {
		t.Fatalf("unexpected magenta without props: %d", got)
	}
	// A prop outside a window smaller than the world must not appear.
	off := ComposeSavegameShadedFog(s, glob, []SpriteAt{{TX: 7, TY: 7, W: sw, H: sh, Pix: pix}},
		0, 0, 4, 4, DefaultStep, 16, 174, false)
	if got := countMagenta(off); got != 0 {
		t.Fatalf("off-window prop drew %d pixels", got)
	}
	// The world wraps: a prop at x=0 is drawn in the window at x=6..9.
	wrapped := ComposeSavegameShadedFog(s, glob, []SpriteAt{{TX: 0, TY: 0, W: sw, H: sh, Pix: pix}},
		6, 0, 4, 4, DefaultStep, 16, 174, false)
	if got := countMagenta(wrapped); got == 0 {
		t.Fatal("wrapped prop was not drawn")
	}
}

// TestShadingBrightens checks the shaded composer: a brighter shade byte yields
// a brighter image, and shadeDiv=0 disables shading (matching the smooth path).
func TestShadingBrightens(t *testing.T) {
	dir := dataDir(t)
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	build := func(shade byte) *assets.Savegame {
		s := &assets.Savegame{N: n, Cells: make([]assets.Cell, n*n)}
		for i := range s.Cells {
			s.Cells[i] = assets.Cell{Entity: assets.EmptyEntity,
				Packed: uint16(0<<8) | uint16(shade)}
		}
		return s
	}
	meanLum := func(sc *Scene) int {
		var sum, cnt int
		for i := 0; i+3 < len(sc.Canvas.Pix); i += 4 {
			if sc.Canvas.Pix[i+3] == 0 {
				continue
			}
			sum += int(sc.Canvas.Pix[i]) + int(sc.Canvas.Pix[i+1]) + int(sc.Canvas.Pix[i+2])
			cnt++
		}
		if cnt == 0 {
			return 0
		}
		return sum / cnt
	}
	dark := meanLum(ComposeSavegameShadedFog(build(128), glob, nil, 0, 0, n, n, DefaultStep, 16, 174, false))
	bright := meanLum(ComposeSavegameShadedFog(build(239), glob, nil, 0, 0, n, n, DefaultStep, 16, 174, false))
	off := meanLum(ComposeSavegameShadedFog(build(128), glob, nil, 0, 0, n, n, DefaultStep, 16, 0, false))
	plain := meanLum(ComposeSavegameSmoothFog(build(128), glob, 0, 0, n, n, DefaultStep, 16, false))
	t.Logf("mean luminance: shade128=%d shade239=%d shade-off=%d smooth=%d", dark, bright, off, plain)
	if bright <= dark {
		t.Fatalf("shade 239 should be brighter than 128: %d vs %d", bright, dark)
	}
	if off != plain {
		t.Fatalf("shadeDiv=0 should match the smooth path: %d vs %d", off, plain)
	}
}

func avg(pix []byte) (r, g, b int) {
	var n int
	for i := 0; i+3 < len(pix); i += 4 {
		r += int(pix[i])
		g += int(pix[i+1])
		b += int(pix[i+2])
		n++
	}
	if n == 0 {
		return 0, 0, 0
	}
	return r / n, g / n, b / n
}

// TestBlendIsGradient checks the bilinear transition tile really interpolates:
// blending a green and a grey tile must give a centre colour between the two,
// not one or the other.
func TestBlendIsGradient(t *testing.T) {
	dir := dataDir(t)
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	// wiese tile 0 (green) and rock tile 55 (grey) are distinct terrain types.
	green, grey := 0, 55
	if glob.TerrainType(green) == glob.TerrainType(grey) {
		t.Fatalf("tiles %d and %d should be different terrain types", green, grey)
	}
	bc := newBlendCache(glob)
	// A block that is half green, half grey.
	k := blendKey{green, grey, green, grey}
	p := bc.get(k)
	gr, gg, gb := avg(glob.Tiles[green].Pix)
	rr, rg, rb := avg(glob.Tiles[grey].Pix)
	pr, pg, pb := avg(p)
	between := func(v, a, b int) bool {
		lo, hi := a, b
		if lo > hi {
			lo, hi = hi, lo
		}
		return v >= lo-2 && v <= hi+2
	}
	if !between(pr, gr, rr) || !between(pg, gg, rg) || !between(pb, gb, rb) {
		t.Fatalf("blend avg (%d,%d,%d) not between green (%d,%d,%d) and grey (%d,%d,%d)",
			pr, pg, pb, gr, gg, gb, rr, rg, rb)
	}
	// The blend's top-left corner must equal the green tile's top-left pixel,
	// and its top-right corner the grey tile's top-right pixel (weights 1 there).
	gp, rp := glob.Tiles[green].Pix, glob.Tiles[grey].Pix
	w := glob.Tiles[green].Width
	for ch := 0; ch < 3; ch++ {
		if p[ch] != gp[ch] {
			t.Fatalf("blend top-left ch%d = %d, want green's %d", ch, p[ch], gp[ch])
		}
		trIdx := (w - 1) * 4
		if p[trIdx+ch] != rp[trIdx+ch] {
			t.Fatalf("blend top-right ch%d = %d, want grey's %d", ch, p[trIdx+ch], rp[trIdx+ch])
		}
	}
}

// TestSmoothSoftensBoundary builds a map that is green on the left and grey on
// the right, then checks the smooth composer produces intermediate colours along
// the seam while the discrete composer does not.
func TestSmoothSoftensBoundary(t *testing.T) {
	dir := dataDir(t)
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	const n = 8
	s := &assets.Savegame{N: n, Cells: make([]assets.Cell, n*n)}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			ti := 0
			if x >= n/2 {
				ti = 55
			}
			s.Cells[y*n+x] = assets.Cell{Entity: assets.EmptyEntity, Packed: uint16(ti << 8)}
		}
	}
	step := DefaultStep
	disc := ComposeSavegameFog(s, glob, 0, 0, n, n, step, 16, false)
	smoo := ComposeSavegameSmoothFog(s, glob, 0, 0, n, n, step, 16, false)

	// Count distinct colours in the interior: a smooth seam introduces many
	// intermediate shades, a hard seam only the two terrain colours (+texture).
	count := func(c *Canvas) int {
		seen := make(map[uint32]struct{})
		for y := c.H / 4; y < 3*c.H/4; y++ {
			for x := c.W / 4; x < 3*c.W/4; x++ {
				i := (y*c.W + x) * 4
				key := uint32(c.Pix[i])<<16 | uint32(c.Pix[i+1])<<8 | uint32(c.Pix[i+2])
				seen[key] = struct{}{}
			}
		}
		return len(seen)
	}
	d, sm := count(disc.Canvas), count(smoo.Canvas)
	t.Logf("distinct interior colours: discrete=%d smooth=%d", d, sm)
	if sm <= d {
		t.Fatalf("smooth render should introduce intermediate seam colours: discrete=%d smooth=%d", d, sm)
	}
}
