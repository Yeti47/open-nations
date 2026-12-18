package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestCropToContent checks a sprite is cropped to its non-transparent bounds.
func TestCropToContent(t *testing.T) {
	const w, h = 10, 8
	pix := make([]byte, w*h*4)
	// One opaque pixel at (3,2).
	o := (2*w + 3) * 4
	pix[o], pix[o+1], pix[o+2], pix[o+3] = 10, 20, 30, 255
	cw, ch, cp := cropToContent(w, h, pix)
	if cw != 1 || ch != 1 {
		t.Fatalf("crop = %dx%d, want 1x1", cw, ch)
	}
	if cp[0] != 10 || cp[3] != 255 {
		t.Fatalf("crop pixel = %v", cp[:4])
	}
}

// TestBuildingStageFills checks that a mission building draws its finished
// art (set 1's MS0), which must be dense.
func TestBuildingStageFills(t *testing.T) {
	dir := dataDir(t)
	props, err := LoadProps(dir, filepath.Join(dir, "Amazon0.dvm"))
	if err != nil {
		t.Skipf("mission data not present: %v", err)
	}
	// A building prop must be reasonably dense (its holes are filled). Take the
	// RATHAUS, which is a large structure.
	var tall []SpriteAt
	for _, p := range props {
		if p.W > 200 && p.H > 150 {
			tall = append(tall, p)
		}
	}
	if len(tall) == 0 {
		t.Fatal("no large building props found")
	}
	for _, p := range tall {
		opaque := 0
		for i := 0; i < p.W*p.H; i++ {
			if p.Pix[i*4+3] > 0 {
				opaque++
			}
		}
		frac := float64(opaque) / float64(p.W*p.H)
		if frac < 0.25 {
			t.Fatalf("building prop %dx%d only %.0f%% covered — wrong stage?",
				p.W, p.H, frac*100)
		}
	}
}

// TestLoadPropsGroundsSprites checks the mission props load and every sprite is
// cropped tight, i.e. its top row and left column contain a drawn pixel — the
// property the renderer relies on to sit sprites on their tile.
func TestLoadPropsGroundsSprites(t *testing.T) {
	dir := dataDir(t)
	props, err := LoadProps(dir, filepath.Join(dir, "Amazon0.dvm"))
	if err != nil {
		t.Skipf("mission data not present: %v", err)
	}
	if len(props) < 100 {
		t.Fatalf("only %d props for a full mission map", len(props))
	}
	kinds := map[int]int{}
	for _, p := range props {
		kinds[p.W*10000+p.H]++
		for x := 0; x < p.W; x++ {
			if p.Pix[x*4+3] != 0 {
				goto topOK
			}
		}
		t.Fatalf("sprite %dx%d has an empty top row (not cropped tight)", p.W, p.H)
	topOK:
	}
	t.Logf("%d props, %d distinct sizes", len(props), len(kinds))
}

func TestObjectSpritesForUI(t *testing.T) {
	loader, err := NewObjectSprites(dataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	town, ok := loader.Sprite(0, 40, 0, 0)
	if !ok || town.W < 200 || town.H < 150 || town.Name == "" {
		t.Fatalf("Town hall UI sprite = %+v, %v", town, ok)
	}
	dwellings, ok := loader.Sprite(0, 37, 0, 0)
	if !ok || dwellings.W == 0 || dwellings.H == 0 {
		t.Fatalf("Dwellings UI sprite = %+v, %v", dwellings, ok)
	}
}

// TestLoadSavePropsFog checks the save's own entity records drive the same sprite
// pipeline: a tree resolves through layer 6 to BAUM4's standing CA0 art, and a
// Rathaus resolves through (0,40) to its finished BU0 stage at the footprint's
// anchor cell.
func TestLoadSavePropsFog(t *testing.T) {
	dir := dataDir(t)
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Skipf("save not present: %v", err)
	}
	props, err := LoadSavePropsFog(dir, sg, true)
	if err != nil {
		t.Fatal(err)
	}
	live := len(sg.LiveEntities())
	if len(props) == 0 || len(props) >= live {
		t.Fatalf("fogged props = %d, live entities = %d", len(props), live)
	}
	for _, p := range props {
		if c := sg.At(p.TX, p.TY); !c.FogVisible() && !c.FogExplored() {
			t.Fatalf("prop at (%d,%d) is on an unseen cell", p.TX, p.TY)
		}
		e, ok := sg.EntityByID(p.EntityID)
		if !p.HasEntity || !ok || e.Kind != p.EntityKind || e.X != p.TX || e.Y != p.TY {
			t.Fatalf("prop at (%d,%d) has inconsistent entity metadata: %+v", p.TX, p.TY, p)
		}
	}
	animated := 0
	for _, p := range props {
		if strings.Contains(p.Name, `\MG`) && len(p.Frames) > 1 {
			animated++
			if p.Speed != 0 {
				t.Errorf("%s: stationary save prop has a playback rate of %d", p.Name, p.Speed)
			}
		}
	}
	if animated == 0 {
		t.Fatal("no unit/animal props carry animation frames")
	}
	all, err := LoadSavePropsFog(dir, sg, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != live {
		t.Fatalf("unfogged props = %d, live entities = %d", len(all), live)
	}
	var tree, rathaus *SpriteAt
	for i := range props {
		switch {
		case props[i].TX == 91 && props[i].TY == 101:
			tree = &props[i]
		case props[i].TX == 91 && props[i].TY == 125:
			rathaus = &props[i]
		}
	}
	if tree == nil {
		t.Fatal("visible tree at (91,101) has no sprite")
	}
	if tree.W < 40 || tree.H < 40 {
		t.Fatalf("tree sprite is only %dx%d", tree.W, tree.H)
	}
	if rathaus == nil {
		t.Fatal("Rathaus at (91,125) has no sprite")
	}
	if rathaus.W < 200 || rathaus.H < 150 {
		t.Fatalf("Rathaus sprite is only %dx%d", rathaus.W, rathaus.H)
	}
	// The finished cumulative stage must be substantially covered.
	opaque := 0
	for i := 0; i < rathaus.W*rathaus.H; i++ {
		if rathaus.Pix[i*4+3] > 0 {
			opaque++
		}
	}
	if frac := float64(opaque) / float64(rathaus.W*rathaus.H); frac < 0.25 {
		t.Fatalf("Rathaus only %.0f%% covered", frac*100)
	}
	t.Logf("%d live entities -> %d fogged sprites (tree %dx%d, Rathaus %dx%d)",
		live, len(props), tree.W, tree.H, rathaus.W, rathaus.H)
}

// TestPanelIcons: every faction's dv.od icon layer (faction + 3) names a
// dv.gd frame for each unit and building slot 9..61, at most 50x50 (most
// are 45x45). Slots without an entry have no icon.
func TestPanelIcons(t *testing.T) {
	dir := testdata.EN("Data")
	l, err := NewObjectSprites(dir)
	if err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	for f := 0; f < 3; f++ {
		for slot := 9; slot <= 61; slot++ {
			s, ok := l.Icon(f, slot)
			if !ok || s.W < 40 || s.W > 50 || s.H < 40 || s.H > 50 || !strings.HasPrefix(s.Name, "BI") {
				t.Errorf("faction %d slot %d: icon %q %dx%d ok %v", f, slot, s.Name, s.W, s.H, ok)
			}
		}
		if _, ok := l.Icon(f, 8); ok {
			t.Errorf("faction %d slot 8 has an icon", f)
		}
	}
}

// TestBuildingDisplaySets: a save's sites draw BU0 at their saved stage
// (display +0x1E4) and finished buildings set 1's MS0 with every further
// set-1 layer ("Animation layers"); the stages are distinct cumulative
// frames.
func TestBuildingDisplaySets(t *testing.T) {
	dir := dataDir(t)
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	sg, err := assets.LoadSavegameODB(testdata.EN("Savegames", "SAVEGAME.034"), odb)
	if err != nil {
		t.Skipf("save not present: %v", err)
	}
	props, err := LoadSavePropsFog(dir, sg, false)
	if err != nil {
		t.Fatal(err)
	}
	od, err := assets.LoadDVOD(firstExisting(dir+"/dv.OD", dir+"/dv.od"))
	if err != nil {
		t.Fatal(err)
	}
	sites, finished := 0, 0
	for _, p := range props {
		if p.EntityKind != 1 {
			continue
		}
		e, _ := sg.EntityByID(p.EntityID)
		if !e.BodyDecoded {
			continue
		}
		switch {
		case e.Anim.Group == 0:
			sites++
			want := `\BU0@` + string(rune('0'+e.Frame))
			if !strings.HasSuffix(p.Name, want) || len(p.Layers) != 0 {
				t.Errorf("site %d draws %q (%d layers), want …%s", e.ID, p.Name, len(p.Layers), want)
			}
		default:
			finished++
			if !strings.Contains(p.Name, `\MS0@0`) {
				t.Errorf("building %d (state %d) draws %q, want MS0", e.ID, e.BuildingState, p.Name)
			}
			if o := len(od.Layers(e.Layer, e.Slot, 1)) - 1; len(p.Layers) != o {
				t.Errorf("building %d draws %d layers over MS0, dv.od has %d", e.ID, len(p.Layers), o)
			}
		}
	}
	if sites == 0 || finished == 0 {
		t.Fatalf("sites %d finished %d", sites, finished)
	}
	os, err := NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := os.BuildingSprite(0, 37, 0, 0, false)
	b, _ := os.BuildingSprite(0, 37, 0, 9, false)
	c, _ := os.BuildingSprite(0, 37, 0, 19, false) // wraps at ten stages
	if a.Name == b.Name || b.Name != c.Name || a.H >= b.H {
		t.Errorf("stages 0/9/19: %q %dx%d, %q %dx%d, %q", a.Name, a.W, a.H, b.Name, b.W, b.H, c.Name)
	}
	g, _ := os.BuildingSprite(0, 37, 1, 0, false)
	d, _ := os.BuildingSprite(0, 37, 1, 0, true)
	// Amazon dwelling: MS0, then its door and the ambience RA0 (0x42).
	if !strings.HasSuffix(g.Name, `\MS0@0`) || len(g.Layers) != 0 || len(d.Layers) != 2 ||
		d.Layers[0].Kind != LayerDoor || d.Layers[0].FPS != 7 || len(d.Layers[0].Frames) < 2 ||
		d.Layers[1].Kind != LayerAmbient || d.Layers[1].Mode != 2 {
		t.Errorf("finished %q, with layers %+v", g.Name, d.Layers)
	}
	// Amazon Bank: door and the work layer PE0 (0x20, 16 frames looping).
	bank, _ := os.BuildingSprite(0, 49, 1, 0, true)
	if len(bank.Layers) != 2 || bank.Layers[1].Kind != LayerWork || bank.Layers[1].Mode != 0 ||
		len(bank.Layers[1].Frames) != 16 {
		t.Errorf("bank layers %+v", bank.Layers)
	}
}

// TestArtOriginAlignment checks the original's (p1+minx, p2+miny) origin rule:
// when MS0's content stops short of p3/p4 (because a door/PE0 cutout touches
// its right/bottom edge), layer DX/DY must still match (layer.p1 - base.p1,
// layer.p2 - base.p2).
func TestArtOriginAlignment(t *testing.T) {
	e := &assets.Entry{Payload: [13]uint32{52, 100, 63, 285, 221, 340, 255}}
	ax, ay := artOrigin(e, 0, 0)
	if ax != 100 || ay != 63 {
		t.Fatalf("artOrigin(0,0) = (%d,%d), want (100,63)", ax, ay)
	}
	ax, ay = artOrigin(e, 169, 0)
	if ax != 269 || ay != 63 {
		t.Fatalf("artOrigin(169,0) = (%d,%d), want (269,63)", ax, ay)
	}

	dir := dataDir(t)
	os, err := NewObjectSprites(dir)
	if err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	// SA\BU\KASERNEK: MS0 p1..p4=(100,63,285,221) with content width 157 (<185),
	// DO0 p1..p4=(119,141,150,196), PE0 p1..p4=(216,81,327,176).
	kasernek, ok := os.BuildingSprite(2, 39, 1, 0, true)
	if !ok || len(kasernek.Layers) != 2 {
		t.Fatalf("SA Kasernek ok=%v layers=%d", ok, len(kasernek.Layers))
	}
	if kasernek.Layers[0].DX != 119-100 || kasernek.Layers[0].DY != 141-63 {
		t.Errorf("SA Kasernek DO0 offset=(%d,%d), want (19,78)", kasernek.Layers[0].DX, kasernek.Layers[0].DY)
	}
	if kasernek.Layers[1].DX != 216-100 || kasernek.Layers[1].DY != 81-63 {
		t.Errorf("SA Kasernek PE0 offset=(%d,%d), want (116,18)", kasernek.Layers[1].DX, kasernek.Layers[1].DY)
	}
}

// TestResourceDisplaySetAndFrame checks that kind-2 props resolve their saved
// display set (CA0 when standing, MS0 when felled, plus WO0/ST0) and explicit
// yield/growth frame without treating multi-frame static resources as MG loops.
func TestResourceDisplaySetAndFrame(t *testing.T) {
	dir := dataDir(t)
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Skipf("save not present: %v", err)
	}
	props, err := LoadSavePropsFog(dir, sg, false)
	if err != nil {
		t.Fatal(err)
	}
	var treeID uint16
	foundTree := false
	for _, p := range props {
		if strings.Contains(p.Name, `\CA0`) {
			treeID = p.EntityID
			foundTree = true
			if p.Speed != 0 {
				t.Fatalf("standing tree prop = %q speed=%d, want speed 0", p.Name, p.Speed)
			}
			break
		}
	}
	if !foundTree {
		t.Fatal("no standing \\CA0 tree prop found in SAVEGAME.000")
	}
	idx := -1
	for i := range sg.Entities {
		if sg.Entities[i].ID == treeID {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("tree entity missing from Savegame")
	}

	// Sapling stage frame must be honoured without auto-loop speed.
	sg.Entities[idx].Resource.Standing = false
	sg.Entities[idx].Anim = assets.Anim{Group: 1, Base: 1}
	sg.Entities[idx].Frame = 1
	saplingProps, err := LoadSavePropsFog(dir, sg, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range saplingProps {
		if p.EntityID == treeID {
			found = true
			if !strings.Contains(p.Name, `\ST0`) || p.Frame != 1 || p.Speed != 0 {
				t.Errorf("sapling prop = %q frame=%d speed=%d, want \\ST0 frame 1 speed 0", p.Name, p.Frame, p.Speed)
			}
			break
		}
	}
	if !found {
		t.Fatal("sapling prop missing after update")
	}

	// Felled tree must stay on MS0 (not forced back to CA0).
	sg.Entities[idx].Anim = assets.Anim{Group: 0, Base: 0}
	sg.Entities[idx].Frame = 0
	felledProps, err := LoadSavePropsFog(dir, sg, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range felledProps {
		if p.EntityID == treeID {
			if !strings.Contains(p.Name, `\MS0`) || strings.Contains(p.Name, `\CA0`) {
				t.Errorf("felled tree prop = %q, want \\MS0", p.Name)
			}
			return
		}
	}
	t.Fatal("felled tree prop missing after update")
}
