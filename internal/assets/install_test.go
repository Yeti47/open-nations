package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestGameplayDigestPinned: the English and German installs carry the same
// gameplay bytes, pinned as GameplaySHA256.
func TestGameplayDigestPinned(t *testing.T) {
	seen := 0
	for _, lang := range []string{"en", "de"} {
		d, err := GameplayDigest(testdata.Original(lang, "Data"))
		if err != nil {
			t.Logf("%s: skipped (%v)", lang, err)
			continue
		}
		seen++
		t.Logf("%s: %s", lang, d)
		if d != GameplaySHA256 {
			t.Errorf("%s: gameplay digest %s, want %s", lang, d, GameplaySHA256)
		}
	}
	if seen == 0 {
		t.Skip("original data not present")
	}
}

// TestCheckInstallBoth: both shipped installs pass and are recognised.
func TestCheckInstallBoth(t *testing.T) {
	seen := 0
	for _, lang := range []string{"en", "de"} {
		root := testdata.Original(lang)
		if _, err := os.Stat(root); err != nil {
			continue
		}
		seen++
		in, err := CheckInstall(root)
		if err != nil {
			t.Errorf("%s: %v", lang, err)
			continue
		}
		if in.TextLang != lang || in.Lang != lang {
			t.Errorf("%s: Lang %q TextLang %q", lang, in.Lang, in.TextLang)
		}
		if len(in.Warnings) > 0 {
			t.Errorf("%s: warnings %v", lang, in.Warnings)
		}
	}
	if seen == 0 {
		t.Skip("original installs not present")
	}
}

// mirrorInstall builds a temp install whose files are symlinks to src's,
// except the ones override replaces.
func mirrorInstall(t *testing.T, src string, override map[string]string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "xx")
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if o, ok := override[filepath.ToSlash(rel)]; ok {
			if o == "" {
				return nil // dropped
			}
			return os.Symlink(o, target)
		}
		return os.Symlink(path, target)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// TestCheckInstallRejects: a wrong executable, a missing file, dv.OD from
// the other language's art revision and changed gameplay bytes each reject.
func TestCheckInstallRejects(t *testing.T) {
	en, de := testdata.Original("en"), testdata.Original("de")
	if _, err := CheckInstall(en); err != nil {
		t.Skipf("English install not present (%v)", err)
	}
	if _, err := os.Stat(de); err != nil {
		t.Skip("German install not present")
	}
	odb, err := os.ReadFile(filepath.Join(en, "Data", "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	odb[0x10]++ // a gameplay field of record 0
	changed := filepath.Join(t.TempDir(), "dv.odb")
	if err := os.WriteFile(changed, odb, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		override map[string]string
		want     string
	}{
		{"exe", map[string]string{"Bin/AN.exe": filepath.Join(en, "Data", "dv.odb")}, "supported build"},
		{"missing", map[string]string{"Data/Mentor.tdb": ""}, "missing Data/Mentor.tdb"},
		{"mixed art", map[string]string{"Data/dv.OD": filepath.Join(de, "Data", "dv.OD")}, "different installs"},
		{"gameplay", map[string]string{"Data/dv.odb": changed}, "gameplay data"},
	} {
		_, err := CheckInstall(mirrorInstall(t, en, c.override))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.name, err, c.want)
		}
	}
}

// TestInstallAtNamesByText: an install chosen by its path (a GOG folder
// with any name) gets its language from DV.tdb, not from the folder.
func TestInstallAtNamesByText(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		src := testdata.Original(lang)
		if _, err := CheckInstall(src); err != nil {
			continue
		}
		root := mirrorInstall(t, src, nil) // folder "xx"
		in, err := InstallAt(root)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if in.Lang != lang || len(in.Warnings) > 0 {
			t.Errorf("%s: Lang %q, warnings %v", lang, in.Lang, in.Warnings)
		}
	}
}
