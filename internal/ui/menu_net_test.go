package ui

import (
	"os"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestNetMaskVisible: the secret's mask is drawable in both menu fonts of
// every install (the German fonts have no '*').
func TestNetMaskVisible(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		dir := testdata.Original(lang, "Data")
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		r, err := NewRenderer(dir, "Amazons")
		if err != nil {
			t.Fatal(err)
		}
		for name, f := range map[string]*FontRenderer{"small": r.small, "medium": r.medium} {
			if w, _ := f.Measure(netMask(f, 3)); w <= 0 {
				t.Errorf("%s %s font: the mask %q draws nothing", lang, name, netMask(f, 3))
			}
		}
	}
}
