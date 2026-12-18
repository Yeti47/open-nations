// Package testdata locates the local, gitignored game files the tests read:
// one legally purchased install per language under original/<lang>/ and the
// development evidence measured on the original under re/captures/ (VM
// captures and RNG tapes in traces/, comparison screenshots).
//
// Paths are absolute, found from the module root (the directory holding
// go.mod), so they don't depend on the test's package directory. Nothing
// here skips: tests keep their own "not present" skips, so a machine
// without the game files still runs the rest of the suite.
package testdata

import (
	"os"
	"path/filepath"
	"sync"
)

var (
	rootOnce sync.Once
	root     string
)

// Root is the module root. It falls back to the working directory when no
// go.mod is found above it.
func Root() string {
	rootOnce.Do(func() {
		dir, err := os.Getwd()
		if err != nil {
			root = "."
			return
		}
		for d := dir; ; {
			if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
				root = d
				return
			}
			parent := filepath.Dir(d)
			if parent == d {
				root = dir
				return
			}
			d = parent
		}
	})
	return root
}

// Original is a path inside the install of one language, for example
// Original("de", "Data", "DV.tdb") = <root>/original/de/Data/DV.tdb.
func Original(lang string, elem ...string) string {
	return filepath.Join(append([]string{Root(), "original", lang}, elem...)...)
}

// EN is a path inside the English install, the one the port was measured
// against: EN("Data", "dv.odb"), EN("Savegames", "SAVEGAME.071").
func EN(elem ...string) string { return Original("en", elem...) }

// Captures is a path inside re/captures.
func Captures(elem ...string) string {
	return filepath.Join(append([]string{Root(), "re", "captures"}, elem...)...)
}

// Traces is a path inside re/captures/traces: Traces("tut3"),
// Traces("start-SAVEGAME.031").
func Traces(elem ...string) string { return Captures(append([]string{"traces"}, elem...)...) }
