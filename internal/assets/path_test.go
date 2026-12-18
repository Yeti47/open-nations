package assets

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolvePathIgnoresCase: the German install's `Data/AMAZONS/DV.idb`
// must be found for the port's `Data/Amazons/DV.idb`, as the original's
// Windows file API does.
func TestResolvePathIgnoresCase(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "Data", "AMAZONS", "DV.idb")
	if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{
		filepath.Join(root, "Data", "Amazons", "DV.idb"),
		filepath.Join(root, "data", "amazons", "dv.IDB"),
		want,
	} {
		if got := ResolvePath(in); got != want {
			t.Errorf("ResolvePath(%q) = %q, want %q", in, got, want)
		}
	}
	missing := filepath.Join(root, "Data", "Pimons", "DV.idb")
	if got := ResolvePath(missing); got != missing {
		t.Errorf("ResolvePath(missing) = %q, want it unchanged", got)
	}

	// Relative paths keep resolving relative to the working directory.
	t.Chdir(root)
	if got := ResolvePath(filepath.Join("data", "amazons", "dv.idb")); got != filepath.Join("Data", "AMAZONS", "DV.idb") {
		t.Errorf("relative ResolvePath = %q", got)
	}
}
