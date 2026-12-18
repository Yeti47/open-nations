package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestLoadFactionSpriteArchives(t *testing.T) {
	root := testdata.EN("Data")
	if _, err := os.Stat(root); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	for _, faction := range []string{"Amazons", "Pimons", "Sajiki"} {
		a, err := LoadSpriteArchive(filepath.Join(root, faction, "interface.gd"))
		if err != nil {
			t.Errorf("%s: %v", faction, err)
			continue
		}
		if len(a.frames) == 0 {
			t.Errorf("%s: no sprites", faction)
		}
		for name, height := range map[string]int{"INTERFACE800": 600, "INTERFACE1024": 768} {
			img := a.Image(name, 0)
			if img == nil || img.Bounds() != image.Rect(0, 0, PanelWidth, height) {
				t.Errorf("%s: missing or mis-sized %s", faction, name)
			}
		}
		for name, frames := range a.frames {
			if len(frames) == 0 || frames[0] == nil || frames[0].Bounds().Empty() {
				t.Errorf("%s %s: no usable frame 0", faction, name)
			}
		}
	}
	menu, err := LoadSpriteArchive(filepath.Join(root, "mainmenu.gd"))
	if err != nil {
		t.Fatalf("mainmenu.gd: %v", err)
	}
	for _, name := range []string{"MAINMENU", "BRIEFINGSCREEN", "RASSENWAHL", "AMABRIEF", "PIMBRIEF", "SABRIEF", "AZ", "PI", "SA_B", "WAEHLEVOLK", "SCHIEBERING-SOUND0"} {
		if img := menu.Image(name, 0); img == nil {
			t.Errorf("mainmenu.gd missing frame 0 for %s", name)
		}
	}
}
