package engine

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/pack"
)

// writeSheet writes a cols x rows grid of w x h frames; frame (c, r) has
// one opaque pixel at (c, r) and a box from (w/4, h/4) to (w/2, h/2), so
// crops and frame picks are visible.
func writeSheet(t *testing.T, path string, w, h, cols, rows int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w*cols, h*rows))
	for r := range rows {
		for c := range cols {
			for y := h / 4; y <= h/2; y++ {
				for x := w / 4; x <= w/2; x++ {
					img.Set(c*w+x, r*h+y, color.NRGBA{uint8(10 * c), uint8(10 * r), 200, 255})
				}
			}
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// TestPackArtSprites: pack art wins over dv.od, inherited parts come from
// the extends chain down to the original record, and the anchor is the
// art's hotspot in the cropped picture.
func TestPackArtSprites(t *testing.T) {
	dir := dataDir(t)
	l, err := NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	const archer, barracks, heavy, fort = 29, 39, 256, 257
	recs := odb.Objects()
	for _, c := range [][2]int{{heavy, archer}, {fort, barracks}} {
		o, _ := odb.At(0, c[1])
		o.Slot, o.Custom, o.Role, o.Extends = c[0], true, c[1], c[1]
		recs = append(recs, o)
	}
	l.SetRoles(assets.NewODB(recs))

	tmp := t.TempDir()
	walk, site, done, door := filepath.Join(tmp, "walk.png"), filepath.Join(tmp, "site.png"),
		filepath.Join(tmp, "done.png"), filepath.Join(tmp, "door.png")
	writeSheet(t, walk, 32, 32, 3, pack.Facings)
	writeSheet(t, site, 64, 48, pack.SiteStages, 1)
	writeSheet(t, done, 96, 80, 1, 1)
	writeSheet(t, door, 8, 8, 4, 1)
	unit := &pack.ObjectArt{Name: "p/p.heavy", HotX: 16, HotY: 30, Icon: done}
	unit.Sets[0] = &pack.Sheet{Path: walk, FrameW: 32, FrameH: 32, Frames: 3, Rows: pack.Facings, FPS: 7}
	unit.Inherit[2] = true
	building := &pack.ObjectArt{Name: "p/p.fort", Kind: 1, HotX: 48, HotY: 70,
		Site:     &pack.Sheet{Path: site, FrameW: 64, FrameH: 48, Frames: pack.SiteStages, Rows: 1},
		Finished: done,
		Door:     &pack.Sheet{Path: door, FrameW: 8, FrameH: 8, Frames: 4, Rows: 1, OffX: 40, OffY: 50, Mode: pack.ModeOnce}}
	l.SetPackArt(map[[2]int]*pack.ObjectArt{{0, heavy}: unit, {0, fort}: building})

	sp, fps, ok := l.AnimSprite(0, heavy, 0, 5, 4)
	if !ok || sp.Name != "p/p.heavy/walk/5" || fps != 7 || len(sp.Frames) != 3 || sp.Frame != 1 {
		t.Fatalf("walk = %q fps %d frames %d frame %d ok %v", sp.Name, fps, len(sp.Frames), sp.Frame, ok)
	}
	// The box starts at (8, 8): the hotspot moves by the crop.
	if sp.W != 9 || sp.H != 9 || sp.HotX != 16-8 || sp.HotY != 30-8 || !sp.HasHot {
		t.Errorf("walk crop %dx%d hot (%d, %d)", sp.W, sp.H, sp.HotX, sp.HotY)
	}
	// Row 5 is facing MG5: its colour carries the row.
	if g := sp.Pix[1]; g != 50 {
		t.Errorf("walk row green = %d, want 50 (facing 5)", g)
	}
	// work is inherited: the archer's dv.od set, as without pack art.
	base, _, okb := l.AnimSprite(0, archer, 2, 3, 0)
	inh, _, oki := l.AnimSprite(0, heavy, 2, 3, 0)
	if okb != oki || inh.Name != base.Name {
		t.Errorf("inherited work = %q, archer's = %q", inh.Name, base.Name)
	}
	if s, ok := l.Sprite(0, heavy, 2, 0); !ok || s.Name != "p/p.heavy/walk/2" {
		t.Errorf("Sprite = %q, want the pack walk", s.Name)
	}
	if ic, ok := l.Icon(0, heavy); !ok || ic.Name != "p/p.heavy/icon" || ic.W != 96 {
		t.Errorf("icon = %q %d", ic.Name, ic.W)
	}
	// The original Archer is untouched.
	if a, _, _ := l.AnimSprite(0, archer, 0, 5, 0); a.Name == sp.Name {
		t.Error("the original archer draws the pack art")
	}

	st, ok := l.BuildingSprite(0, fort, 0, 13, true)
	if !ok || st.Name != "p/p.fort/site@3" || len(st.Layers) != 0 {
		t.Fatalf("site = %q layers %d", st.Name, len(st.Layers))
	}
	fin, ok := l.BuildingSprite(0, fort, 1, 0, true)
	if !ok || fin.Name != "p/p.fort/finished" || len(fin.Layers) != 1 {
		t.Fatalf("finished = %q layers %d", fin.Name, len(fin.Layers))
	}
	d := fin.Layers[0]
	// done's box starts at (24, 20); door's at (2, 2).
	if d.Kind != LayerDoor || d.Mode != pack.ModeOnce || d.FPS != defaultPackFPS || len(d.Frames) != 4 ||
		d.DX != 40+2-24 || d.DY != 50+2-20 || fin.HotX != 48-24 || fin.HotY != 70-20 {
		t.Errorf("door layer %+v, finished hot (%d, %d)", d, fin.HotX, fin.HotY)
	}
	if nl, _ := l.BuildingSprite(0, fort, 1, 0, false); len(nl.Layers) != 0 {
		t.Error("layers without asking")
	}
	// Without pack art the clone draws its role.
	l.SetPackArt(nil)
	if s, _, _ := l.AnimSprite(0, heavy, 0, 5, 0); s.Name != archerWalk(l, archer) {
		t.Errorf("clone without art = %q", s.Name)
	}
}

func archerWalk(l *ObjectSprites, slot int) string {
	s, _, _ := l.AnimSprite(0, slot, 0, 5, 0)
	return s.Name
}
