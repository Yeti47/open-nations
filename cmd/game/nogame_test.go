package main

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestNoGameScreen draws the no-install window in both languages with a
// rejected install. NOGAME_PNG=<dir> writes the frames for a look.
func TestNoGameScreen(t *testing.T) {
	rejected := []assets.RejectedInstall{{Lang: "en", Err: errors.New("Bin/AN.exe is not the supported build (SHA-256 0123456789abcdef)")}}
	for _, lang := range []string{"en", "de"} {
		s, err := newNoGameScreen("original", rejected, lang)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.buttons) != 3 || s.buttons[2].rect.Max.X > noGameW-noGameMargin {
			t.Fatalf("%s: buttons %v do not fit", lang, s.buttons)
		}
		img := s.frame(0)
		if dir := os.Getenv("NOGAME_PNG"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "nogame-"+lang+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(f, img)
			f.Close()
		}
	}
}
