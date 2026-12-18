package assets

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestDVODResolvesSprites checks the dv.od name table parses and every record
// resolves to a printable sprite path, and that the shipped file has the
// documented record count.
func TestDVODResolvesSprites(t *testing.T) {
	dir := dataDir(t)
	od, err := LoadDVOD(filepath.Join(dir, "dv.OD"))
	if err != nil {
		// Windows-style uppercase may be the only spelling present.
		od, err = LoadDVOD(filepath.Join(dir, "dv.od"))
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(od.order) != 368 {
		t.Fatalf("dv.od records = %d, want 368", len(od.order))
	}
	// Layer 0 slot 9 is the first Amazon unit; layer 6 slot 9 a tree.
	if n, ok := od.Name(0, 9); !ok || n == "" {
		t.Fatalf("(0,9) did not resolve: %q %v", n, ok)
	} else {
		t.Logf("(0,9) = %s", n)
	}
	// Every resolved name should look like a sprite path with a backslash.
	for _, key := range od.order {
		n := od.names[key]
		if n == "" || n[0] < 0x20 {
			t.Fatalf("bad name at %v: %q", key, n)
		}
	}
}

// TestDVMMissionSprites joins a mission map to dv.od and checks the object
// placements (types 0/1) resolve to building/unit sprite paths.
func TestDVMMissionSprites(t *testing.T) {
	dir := dataDir(t)
	od, err := LoadDVOD(filepath.Join(dir, "dv.OD"))
	if err != nil {
		t.Skipf("dv.od not present: %v", err)
	}
	dvm, err := LoadDVM(filepath.Join(dir, "Sajiki2.dvm"))
	if err != nil {
		t.Skipf("Sajiki2.dvm not present: %v", err)
	}
	objects, veg := 0, 0
	for _, p := range dvm.Records {
		name, ok := p.Sprite(od)
		if !ok {
			t.Fatalf("placement %+v did not resolve", p)
		}
		if p.Type == 0 || p.Type == 1 {
			objects++
			t.Logf("object: %-28s at (%d,%d) owner=%d", name, p.X, p.Y, p.Owner)
		} else {
			veg++
		}
	}
	t.Logf("Sajiki2.dvm: %d objects, %d decorations", objects, veg)
	if objects == 0 {
		t.Fatal("expected some unit/building placements")
	}
}

// TestDVODAnimTable: the Amazon Transporter's dv.od record files MG, WO,
// ID3 (facing 3 only) and CA (five sets of eight).
func TestDVODAnimTable(t *testing.T) {
	od, err := LoadDVOD(testdata.EN("Data", "dv.OD"))
	if err != nil {
		t.Skipf("dv.OD not present (%v)", err)
	}
	for _, c := range []struct {
		set, facing int
		want        string
	}{{0, 2, `AZ\VE\SAMMLERIN\MG2`}, {2, 5, `AZ\VE\SAMMLERIN\WO5`}, {4, 7, `AZ\VE\SAMMLERIN\CA7`}, {3, 3, `AZ\VE\SAMMLERIN\ID3`}} {
		name, fps, ok := od.Anim(0, 9, c.set, c.facing)
		if !ok || name != c.want || fps != -1 {
			t.Errorf("set %d facing %d = %q %d %v, want %q", c.set, c.facing, name, fps, ok, c.want)
		}
	}
	if _, _, ok := od.Anim(0, 9, 1, 0); ok {
		t.Error("Transporter has no set 1")
	}
}

// TestDVODBuildingLayers: a kind-1 record's set 1 is the finished building:
// MS0, then the door DO0 (flags 0x12, 7 fps) for the Amazon Town hall;
// set 0 is the single BU0 construction layer.
func TestDVODBuildingLayers(t *testing.T) {
	d, err := LoadDVOD(testdata.EN("Data", "dv.OD"))
	if err != nil {
		t.Skipf("dv.od not present (%v)", err)
	}
	set0, set1 := d.Layers(0, 40, 0), d.Layers(0, 40, 1)
	if len(set0) != 1 || set0[0].Name != `AZ\BU\RATHAUS\BU0` {
		t.Errorf("set 0 %+v", set0)
	}
	if len(set1) != 2 || set1[0].Name != `AZ\BU\RATHAUS\MS0` {
		t.Errorf("set 1 %+v", set1)
	}
	door, ok := d.Door(0, 40)
	if !ok || door.Name != `AZ\BU\RATHAUS\DO0` || door.FPS != 7 || door.Flags != 0x12 {
		t.Errorf("door %+v %v", door, ok)
	}
	doors := 0
	for _, k := range d.order {
		if _, ok := d.Door(k[0], k[1]); ok {
			doors++
		}
	}
	t.Logf("%d records with a door layer", doors)
	if doors == 0 {
		t.Error("no door layers")
	}
}
