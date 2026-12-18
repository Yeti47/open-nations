package pack

import (
	"path/filepath"

	"github.com/Yeti47/open-nations/internal/assets"
)

// FactionDirs are the install's faction folders, by layer.
var FactionDirs = [3]string{"Amazons", "Pimons", "Sajiki"}

// LoadBase reads the tables packs change from an install's Data folder.
// A missing table is left nil (the game runs without it, as before; the
// error is dv.odb's); Apply refuses packs then.
func LoadBase(dir string) (Tables, error) {
	var t Tables
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err == nil {
		t.ODB = odb
	}
	for f, name := range FactionDirs {
		if it, e := assets.LoadInfoTable(filepath.Join(dir, name, "DV.idb")); e == nil {
			t.IDB[f] = it
		}
	}
	if w, e := assets.LoadWDB(filepath.Join(dir, "dv.wdb")); e == nil {
		t.WDB = w
	}
	if l, e := assets.LoadTextTable(filepath.Join(dir, "DV.tdb")); e == nil {
		t.Labels = l
	}
	if m, e := assets.LoadTextTable(filepath.Join(dir, "Mentor.tdb")); e == nil {
		t.Mentor = m
	}
	if od, e := assets.LoadDVOD(assets.ResolvePath(filepath.Join(dir, "dv.od"))); e == nil {
		t.DVOD = od
	}
	return t, err
}
