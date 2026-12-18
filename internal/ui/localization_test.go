package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestListFontsLanguageIndependent pins the premise of the constants the UI
// keeps instead of measuring: ListLineHeight was measured in the English
// original, derives it from the list font's line height, so the small fonts
// must have the same line height and ascent in every install. dv10pt,
// dv10pta, dv14pt and dv18pt do differ between languages; the UI measures
// those.
func TestListFontsLanguageIndependent(t *testing.T) {
	ref := map[string]*assets.Font{}
	for _, lang := range []string{"en", "de"} {
		data := testdata.Original(lang, "Data")
		if _, err := os.Stat(filepath.Join(data, "dv.odb")); err != nil {
			t.Logf("%s install not present", lang)
			continue
		}
		for _, name := range []string{"dv7pts", "dv7pts2", "dv8pt", "dv8pta", "dv8ptc"} {
			f, err := assets.LoadFont(filepath.Join(data, name+".dvf"))
			if err != nil {
				t.Fatal(err)
			}
			if r := ref[name]; r == nil {
				ref[name] = f
			} else if r.LineHeight != f.LineHeight || r.Ascent != f.Ascent {
				t.Errorf("%s/%s: line height %d ascent %d, other install %d/%d",
					lang, name, f.LineHeight, f.Ascent, r.LineHeight, r.Ascent)
			}
		}
	}
}

// TestEndBoxFitsLabel: the message box is sized for the install's own OK
// label (DV.tdb[181]), not an English literal.
func TestEndBoxFitsLabel(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		r, err := NewRenderer(testdata.Original(lang, "Data"), "Amazons")
		if err != nil {
			t.Logf("%s: skipped (%v)", lang, err)
			continue
		}
		l, err := LayoutForWidth(1024)
		if err != nil {
			t.Fatal(err)
		}
		okW, _ := r.title.Measure(r.label(181, "OK"))
		if rc := r.EndBoxRect("", l); rc.Dx() < okW+48 {
			t.Errorf("%s: box %v narrower than the OK label (%d)", lang, rc, okW)
		}
	}
}
