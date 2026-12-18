package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func saveDir(t *testing.T) string {
	t.Helper()
	dir := testdata.EN("Savegames")
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("savegames not present (%v)", err)
	}
	return dir
}

func TestLoadODB(t *testing.T) {
	dir := dataDir(t)
	o, err := LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	if o.Len() != 215 {
		t.Fatalf("objects = %d, want 215", o.Len())
	}
	// WOHN is a 2x2 building at layer 0 slot 37; the Rathaus a 3x2 (rows x
	// columns) at slot 40, and the first Amazon unit a 1x1 at slot 9.
	for _, tc := range []struct {
		layer, slot int
		kind        int
		rows, cols  int
	}{
		{0, 37, 1, 2, 2},
		{0, 40, 1, 3, 2},
		{0, 9, 0, 1, 1},
		{6, 9, 2, 1, 1},
	} {
		obj, ok := o.At(tc.layer, tc.slot)
		if !ok {
			t.Fatalf("(%d,%d) missing", tc.layer, tc.slot)
		}
		if obj.Kind != tc.kind || obj.Rows != tc.rows || obj.Cols != tc.cols {
			t.Fatalf("(%d,%d) = kind %d rows %d cols %d, want kind %d %dx%d",
				tc.layer, tc.slot, obj.Kind, obj.Rows, obj.Cols, tc.kind, tc.rows, tc.cols)
		}
	}
	// +0x04 is the one-shot sound trigger frame.
	for _, tc := range []struct{ layer, slot, frame int }{
		{0, 11, 3}, {0, 17, 7}, {0, 19, 6}, {0, 27, 3}, {0, 9, 0},
	} {
		obj, ok := o.At(tc.layer, tc.slot)
		if !ok || obj.SoundFrame != tc.frame {
			t.Fatalf("(%d,%d) sound frame = %d, want %d", tc.layer, tc.slot, obj.SoundFrame, tc.frame)
		}
	}
}

// TestSavegameEntities decodes the entity records of every shipped save and checks the invariants
// established from the writer: every located record names an .odb object of the entity's kind,
// footprints agree with the .odb table, and all 1x1 decorations are found.
func TestSavegameEntities(t *testing.T) {
	dir := saveDir(t)
	odb, err := LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "SAVEGAME.*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 20 {
		t.Fatalf("found %d saves, want the shipped set", len(paths))
	}
	for _, path := range paths {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			s, err := LoadSavegameODB(path, odb)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Entities) != int(s.Slots) {
				t.Fatalf("entities = %d, slots = %d", len(s.Entities), s.Slots)
			}
			var art, veg, mobiles, vegMissing, mobilesMissing int
			for _, e := range s.Entities {
				switch e.Kind {
				case 2:
					veg++
					// The original draws only the entity a cell names; a
					// decoration whose record cell belongs to no one or to
					// another object (cacao plants stacked by a plantation)
					// is not drawn. One that owns its cell must be.
					owns := e.X >= 0 && e.Y >= 0 && e.X < s.N && e.Y < s.N &&
						s.Cells[e.Y*s.N+e.X].Entity == e.ID
					if owns && !e.HasArt {
						vegMissing++
					}
				case 0, 1:
					mobiles++
				}
				if !e.HasArt {
					// A unit inside a building has no grid cell; that is the
					// only expected miss among kind 0/1.
					if (e.Kind == 0 || e.Kind == 1) && s.hasCells(e.ID) {
						mobilesMissing++
					}
					continue
				}
				art++
				obj, ok := odb.At(e.Layer, e.Slot)
				if !ok {
					t.Fatalf("entity %d: (%d,%d) not in .odb", e.ID, e.Layer, e.Slot)
				}
				if obj.Kind != int(e.Kind) {
					t.Fatalf("entity %d kind %d resolves to .odb kind %d (%d,%d)",
						e.ID, e.Kind, obj.Kind, e.Layer, e.Slot)
				}
				if e.Kind == 1 && (e.W != obj.Cols || e.H != obj.Rows) {
					t.Fatalf("entity %d footprint %dx%d, .odb says %dx%d",
						e.ID, e.W, e.H, obj.Cols, obj.Rows)
				}
				if e.Kind == 1 {
					if maxX, maxY, ok := s.maxCell(e.ID); ok && (e.X != maxX || e.Y != maxY) {
						t.Fatalf("entity %d anchored at (%d,%d), footprint max is (%d,%d)",
							e.ID, e.X, e.Y, maxX, maxY)
					}
				}
				if e.W < 1 || e.H < 1 {
					t.Fatalf("entity %d has empty footprint", e.ID)
				}
			}
			if mobilesMissing != 0 {
				t.Fatalf("%d of %d units/buildings with grid cells have no record", mobilesMissing, mobiles)
			}
			if vegMissing != 0 {
				t.Fatalf("%d decorations own their cell but are not drawable", vegMissing)
			}
			t.Logf("N=%d slots=%d bodyCount=%d art=%d veg=%d (missing %d) mobiles=%d",
				s.N, s.Slots, s.EntityCount, art, veg, vegMissing, mobiles)
		})
	}
}

func (s *Savegame) maxCell(id uint16) (int, int, bool) {
	var xs, ys []int
	for y := 0; y < s.N; y++ {
		for x := 0; x < s.N; x++ {
			if s.Cells[y*s.N+x].Entity == id {
				xs, ys = append(xs, x), append(ys, y)
			}
		}
	}
	if len(xs) == 0 {
		return -1, -1, false
	}
	maxX, _ := WrapExtent(xs, s.N)
	maxY, _ := WrapExtent(ys, s.N)
	return maxX, maxY, true
}

func (s *Savegame) hasCells(id uint16) bool {
	for _, c := range s.Cells {
		if c.Entity == id {
			return true
		}
	}
	return false
}

// TestSavegameEntityRecord checks a known live layout: the auto-save's first
// tree, a Rathaus and a unit.
func TestSavegameEntityRecord(t *testing.T) {
	dir := saveDir(t)
	odb, err := LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	s, err := LoadSavegameODB(filepath.Join(dir, "SAVEGAME.000"), odb)
	if err != nil {
		t.Fatal(err)
	}
	if s.EntityCount != 24 {
		t.Fatalf("entity count = %d, want 24", s.EntityCount)
	}
	// Entity 0 is a 1x1 tree at (32,176), filed under layer 6 slot 12 (BAUM4).
	tree, ok := s.EntityByID(0)
	if !ok || !tree.HasArt {
		t.Fatalf("entity 0 not recovered: %+v", tree)
	}
	if tree.Kind != 2 || tree.Layer != 6 || tree.Slot != 12 || tree.X != 32 || tree.Y != 176 {
		t.Fatalf("entity 0 = %+v", tree)
	}
	// Entity 1807 is a 2x3 Rathaus anchored at (91,125).
	rathaus, ok := s.EntityByID(1807)
	if !ok || !rathaus.HasArt {
		t.Fatalf("entity 1807 not recovered: %+v", rathaus)
	}
	if rathaus.Kind != 1 || rathaus.Layer != 0 || rathaus.Slot != 40 ||
		rathaus.X != 91 || rathaus.Y != 125 || rathaus.W != 2 || rathaus.H != 3 {
		t.Fatalf("entity 1807 = %+v", rathaus)
	}
	// Entity 1809 is a unit at (92,123), facing 7 on animation frame 5.
	unit, ok := s.EntityByID(1809)
	if !ok || !unit.HasArt || unit.Kind != 0 || unit.X != 92 || unit.Y != 123 {
		t.Fatalf("entity 1809 = %+v", unit)
	}
	if unit.Direction != 7 || unit.Frame != 5 {
		t.Fatalf("unit 1809 direction/frame = %d/%d, want 7/5", unit.Direction, unit.Frame)
	}
	for _, e := range s.LiveEntities() {
		if e.Kind == 0 || (e.Kind == 2 && e.Sub == 3) {
			if e.Direction > 7 || e.Frame > 15 {
				t.Fatalf("entity %d direction/frame = %d/%d out of range", e.ID, e.Direction, e.Frame)
			}
		}
	}
	names := map[[2]int]string{}
	od, err := LoadDVOD(testdata.EN("Data", "dv.OD"))
	if err == nil {
		for _, e := range s.LiveEntities() {
			if n, ok := od.Name(uint32(e.Layer), uint32(e.Slot)); ok {
				names[[2]int{e.Layer, e.Slot}] = n
			}
		}
	}
	if name := names[[2]int{0, 40}]; name != "" && !strings.Contains(name, "RATHAUS") {
		t.Fatalf("(0,40) resolved to %q", name)
	}
}

func TestWrapExtent(t *testing.T) {
	for _, tc := range []struct {
		vs         []int
		last, size int
	}{
		{[]int{4, 5, 4, 5}, 5, 2},
		{[]int{255, 0, 255, 0}, 0, 2},
		{[]int{254, 255, 0}, 0, 3},
		{[]int{7}, 7, 1},
	} {
		if last, size := WrapExtent(tc.vs, 256); last != tc.last || size != tc.size {
			t.Errorf("%v: (%d,%d), want (%d,%d)", tc.vs, last, size, tc.last, tc.size)
		}
	}
}
