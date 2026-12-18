package assets

import (
	"path/filepath"
	"testing"
)

func TestLoadShippedInfoTables(t *testing.T) {
	dir := dataDir(t)
	for _, faction := range []string{"Amazons", "Pimons", "Sajiki"} {
		table, err := LoadInfoTable(filepath.Join(dir, faction, "DV.idb"))
		if err != nil {
			t.Errorf("%s: %v", faction, err)
			continue
		}
		if table.Len() != 30 {
			t.Errorf("%s: %d records, want 30", faction, table.Len())
		}
		for id := uint32(0); id < 30; id++ {
			r, ok := table.At(id)
			if !ok || r.Name == "" {
				t.Errorf("%s record %d: missing name (%q, %v)", faction, id, r.Name, ok)
			}
		}
	}
}

func TestInfoTablePrerequisites(t *testing.T) {
	table, err := LoadInfoTable(filepath.Join(dataDir(t), "Amazons", "DV.idb"))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := table.At(25)
	if !ok {
		t.Fatal("record 25 not found")
	}
	if r.Name != "Crossbows woman" {
		t.Fatalf("record 25 name = %q, want Crossbows woman", r.Name)
	}
	if r.Prerequisites[0] != 16 || r.Prerequisites[1] != 22 || r.Prerequisites[2] != -1 {
		t.Fatalf("record 25 prerequisites = %v, want [16 22 -1]", r.Prerequisites)
	}
}
