package assets

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestLoadGDIndexMatchesLoadGD: the directory-only reader sees the same
// entries as the full loader (the install check lists dv.gd through it).
func TestLoadGDIndexMatchesLoadGD(t *testing.T) {
	for _, name := range []string{"mainmenu.gd", "dv.gd"} {
		path := testdata.EN("Data", name)
		full, err := LoadGD(path)
		if err != nil {
			t.Skipf("original data not present (%v)", err)
		}
		idx, err := LoadGDIndex(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(idx.Entries) != len(full.Entries) {
			t.Fatalf("%s: %d entries, want %d", name, len(idx.Entries), len(full.Entries))
		}
		for i := range full.Entries {
			if idx.Entries[i].Name != full.Entries[i].Name || idx.Entries[i].Payload != full.Entries[i].Payload {
				t.Fatalf("%s: entry %d differs", name, i)
			}
		}
	}
}
