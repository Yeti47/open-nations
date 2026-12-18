package sim

import (
	"os"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestRealSaveStep is a smoke test on a shipped save: a unit takes one legal
// adjacent step, updates its save entity and frees/occupies the grid cells.
func TestRealSaveStep(t *testing.T) {
	path := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	s, err := assets.LoadSavegameODB(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWorld(s, testTiles(t))
	for _, id := range w.Units() {
		u := w.Unit(id)
		if u == nil {
			continue
		}
		for _, step := range [8][2]int{{1, 1}, {1, 0}, {1, -1}, {0, -1}, {-1, -1}, {-1, 0}, {-1, 1}, {0, 1}} {
			tx, ty := wrap(u.X+step[0], s.N), wrap(u.Y+step[1], s.N)
			if w.blocked(tx, ty, id) {
				continue
			}
			old := wrap(u.Y, s.N)*s.N + wrap(u.X, s.N)
			if !w.OrderMove(id, Point{tx, ty}) {
				continue
			}
			w.Update(1.0)
			if u.X != tx || u.Y != ty {
				t.Fatalf("unit %d = (%d,%d), want (%d,%d)", id, u.X, u.Y, tx, ty)
			}
			if s.Cells[ty*s.N+tx].Entity != id || s.Cells[old].Entity == id {
				t.Fatalf("grid cells stale after step")
			}
			return
		}
	}
	t.Skip("no unit with a free adjacent cell")
}
