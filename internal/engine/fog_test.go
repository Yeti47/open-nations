package engine

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestFogLevels pins the renderer's fog interpretation: the fog word's high
// byte is a nonzero visibility level and bit 0x02 is the explored flag (/
// the original terrain pass).
func TestFogLevels(t *testing.T) {
	for _, tc := range []struct {
		fog      uint16
		vis, exp bool
		level    int
		desc     string
	}{
		{0x0000, false, false, 0, "unseen"},
		{0x0080, false, false, 0, "entity present, unseen"},
		{0x0041, false, false, 0, "player-object flag, unseen"},
		{0x0002, false, true, 127, "explored, out of sight"},
		{0x0102, true, true, 255, "visible"},
		{0x0182, true, true, 255, "visible with object flag"},
		{0x0683, true, true, 255, "visible, high visibility level"},
	} {
		c := assets.Cell{Fog: tc.fog}
		if got := c.FogVisible(); got != tc.vis {
			t.Errorf("%s (fog %#04x): FogVisible = %v, want %v", tc.desc, tc.fog, got, tc.vis)
		}
		if got := c.FogExplored(); got != tc.exp {
			t.Errorf("%s (fog %#04x): FogExplored = %v, want %v", tc.desc, tc.fog, got, tc.exp)
		}
		if got := fogLevel(c); got != tc.level {
			t.Errorf("%s (fog %#04x): fogLevel = %d, want %d", tc.desc, tc.fog, got, tc.level)
		}
	}
}

// TestFogRender checks the three fog states produce full, half and zero
// brightness, and that the unfogged path ignores the bits.
func TestFogRender(t *testing.T) {
	dir := dataDir(t)
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Skipf("tiles not present: %v", err)
	}
	const n, margin = 3, 16
	build := func(centerFog uint16) *assets.Savegame {
		s := &assets.Savegame{N: n, Cells: make([]assets.Cell, n*n)}
		for i := range s.Cells {
			s.Cells[i] = assets.Cell{
				Entity: assets.EmptyEntity,
				Packed: 174, // tile 0, flat-ground shade
				Fog:    0x0102,
			}
		}
		s.Cells[1*n+1].Fog = centerFog
		return s
	}
	center := func(sc *Scene) [3]byte {
		const tx, ty = 1, 1
		cx := margin + n*DefaultStep.X + (ty-tx)*DefaultStep.X
		cy := margin + DefaultStep.Y + (tx+ty)*DefaultStep.Y
		i := (cy*sc.Canvas.W + cx) * 4
		return [3]byte{sc.Canvas.Pix[i], sc.Canvas.Pix[i+1], sc.Canvas.Pix[i+2]}
	}

	visible := center(ComposeSavegameFog(build(0x0102), glob, 0, 0, n, n, DefaultStep, margin, true))
	explored := center(ComposeSavegameFog(build(0x02), glob, 0, 0, n, n, DefaultStep, margin, true))
	unseen := center(ComposeSavegameFog(build(0x00), glob, 0, 0, n, n, DefaultStep, margin, true))
	if visible[0] == 0 && visible[1] == 0 && visible[2] == 0 {
		t.Fatal("visible cell is black")
	}
	if explored[0] == 0 || explored[0] >= visible[0] {
		t.Fatalf("explored cell = %v, visible = %v; want roughly half and non-zero", explored, visible)
	}
	if unseen[0] != 0 || unseen[1] != 0 || unseen[2] != 0 {
		t.Fatalf("unseen cell = %v, want black", unseen)
	}
	// With fog off, all three must be identical.
	offVis := center(ComposeSavegameFog(build(0x0102), glob, 0, 0, n, n, DefaultStep, margin, false))
	offUn := center(ComposeSavegameFog(build(0x00), glob, 0, 0, n, n, DefaultStep, margin, false))
	if offVis != offUn {
		t.Fatalf("fog off differs: visible %v unseen %v", offVis, offUn)
	}
	// The shaded path applies the per-vertex fog on top of the hillshade: the
	// fogged cell is quad (1,1)'s top vertex, so its centre darkens in order.
	shVis := center(ComposeSavegameShadedFog(build(0x0102), glob, nil, 0, 0, n, n, DefaultStep, margin, 174, true))
	shHalf := center(ComposeSavegameShadedFog(build(0x02), glob, nil, 0, 0, n, n, DefaultStep, margin, 174, true))
	shNone := center(ComposeSavegameShadedFog(build(0x00), glob, nil, 0, 0, n, n, DefaultStep, margin, 174, true))
	if shVis[0] == 0 || shHalf[0] >= shVis[0] || shNone[0] >= shHalf[0] {
		t.Fatalf("shaded fog: visible %v explored %v unseen %v", shVis, shHalf, shNone)
	}
	// The smooth (blended) path applies fog per vertex: one fogged cell
	// inside a visible field is a gradient between its visible neighbours,
	// darker the less it was seen, and a fully unseen field is black.
	smVis := center(ComposeSavegameSmoothFog(build(0x0102), glob, 0, 0, n, n, DefaultStep, margin, true))
	smHalf := center(ComposeSavegameSmoothFog(build(0x02), glob, 0, 0, n, n, DefaultStep, margin, true))
	smNone := center(ComposeSavegameSmoothFog(build(0x00), glob, 0, 0, n, n, DefaultStep, margin, true))
	if smVis[0] == 0 || smHalf[0] >= smVis[0] || smNone[0] >= smHalf[0] {
		t.Fatalf("smooth fog: visible %v explored %v unseen %v", smVis, smHalf, smNone)
	}
	dark := build(0x00)
	for i := range dark.Cells {
		dark.Cells[i].Fog = 0
	}
	if got := center(ComposeSavegameSmoothFog(dark, glob, 0, 0, n, n, DefaultStep, margin, true)); got != [3]byte{} {
		t.Fatalf("unseen field = %v, want black", got)
	}
}

// TestVertexFog checks the original's per-vertex fog: each quad corner takes
// its own cell's level (QuadCorners), so a quad on a visible/unseen border
// fades across itself instead of switching at its edge.
func TestVertexFog(t *testing.T) {
	const n = 4
	s := &assets.Savegame{N: n, Cells: make([]assets.Cell, n*n)}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if x < 2 {
				s.Cells[y*n+x].Fog = 0x0102 // visible half x < 2
			}
		}
	}
	// Quad (1,1) has corners (1,1) top, (1,2) right, (2,2) bottom, (2,1)
	// left: the first two visible, the others unseen.
	if top, right, bottom, left := vertexFog(s, 1, 1); top != 255 || right != 255 || bottom != 0 || left != 0 {
		t.Fatalf("border quad = %d %d %d %d", top, right, bottom, left)
	}
	if top, right, bottom, left := vertexFog(s, 2, 1); top != 0 || right != 0 || bottom != 0 || left != 0 {
		t.Fatalf("unseen quad = %d %d %d %d", top, right, bottom, left)
	}
}

// TestFogProps checks objects follow the same rules: unseen ones are dropped,
// explored-only ones are marked Dim, visible ones are untouched.
func TestFogProps(t *testing.T) {
	s := &assets.Savegame{N: 2, Cells: []assets.Cell{
		{Fog: 0x0102}, {Fog: 0x0002},
		{Fog: 0x0000}, {Fog: 0x0102},
	}}
	props := []SpriteAt{
		{TX: 0, TY: 0}, {TX: 1, TY: 0}, {TX: 0, TY: 1}, {TX: 1, TY: 1},
	}
	got := FogProps(s, props, true)
	if len(got) != 3 {
		t.Fatalf("fogged props = %d, want 3", len(got))
	}
	for _, p := range got {
		if p.TX == 0 && p.TY == 1 {
			t.Fatal("unseen prop survived")
		}
		if p.TX == 1 && p.TY == 0 {
			if !p.Dim {
				t.Fatal("explored-only prop is not dimmed")
			}
		} else if p.Dim {
			t.Fatalf("prop (%d,%d) unexpectedly dimmed", p.TX, p.TY)
		}
	}
	if all := FogProps(s, props, false); len(all) != 4 {
		t.Fatalf("unfogged props = %d, want 4", len(all))
	}
}
