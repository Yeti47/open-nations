package main

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestSetupScreen draws the game folder window in both languages, empty and
// with a rejected folder, and checks that every button fits.
// SETUP_PNG=<dir> writes the frames for a look.
func TestSetupScreen(t *testing.T) {
	for _, lang := range []string{"en", "de"} {
		for _, name := range []string{"empty", "rejected"} {
			portPath := filepath.Join(t.TempDir(), "port.json")
			s, err := newSetupScreen(portPath, portSettings{}, nil, lang)
			if err != nil {
				t.Fatal(err)
			}
			if name == "rejected" {
				s.entries = []installEntry{
					{Root: "/home/player/GOG Games/Alien Nations", Configured: true,
						Err: errors.New("Bin/AN.exe is not the supported build (SHA-256 0123456789abcdef)")},
					{Root: "/opt/open-nations/original/de", Install: assets.Install{Lang: "de"}},
				}
				s.input = []rune("/home/player/Spiele/Die Völker")
				s.setStatus(s.t(i18n.SetupNotUsable)+": Bin/AN.exe: open /home/player/Spiele/Die Völker/Bin/AN.exe: no such file or directory", setupBad)
			}
			img := s.frame(0, true)
			if len(s.buttons) < 4 {
				t.Fatalf("%s/%s: %d buttons", lang, name, len(s.buttons))
			}
			for _, b := range s.buttons {
				if b.rect.Max.X > setupW-setupMargin+1 || b.rect.Max.Y > setupH {
					t.Errorf("%s/%s: button %q at %v does not fit", lang, name, b.label, b.rect)
				}
			}
			// "rejected" also lists a usable German install.
			if start := s.buttons[len(s.buttons)-2]; start.disabled != (name == "empty") {
				t.Errorf("%s/%s: Start disabled %v", lang, name, start.disabled)
			}
			if dir := os.Getenv("SETUP_PNG"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "setup-"+lang+"-"+name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				png.Encode(f, img)
				f.Close()
			}
		}
	}
}

// TestSetupAddsInstall: adding the install's Bin folder stores the
// install's root in port.json, a second add of it is refused, and Remove
// takes it out again. A folder that is no install is not stored.
func TestSetupAddsInstall(t *testing.T) {
	en := testdata.Original("en")
	if _, err := assets.CheckInstall(en); err != nil {
		t.Skipf("English install not present (%v)", err)
	}
	portPath := filepath.Join(t.TempDir(), "port.json")
	if err := savePortSettings(portPath, portSettings{Language: "de"}); err != nil {
		t.Fatal(err)
	}
	s, err := newSetupScreen(portPath, loadPortSettings(portPath), nil, "en")
	if err != nil {
		t.Fatal(err)
	}
	s.addFolder(t.TempDir())
	if len(s.port.Installs) != 0 || s.statusC != setupBad {
		t.Fatalf("a non-install was stored: %v (%q)", s.port.Installs, s.status)
	}
	s.addFolder(`"` + filepath.Join(en, "Bin") + `"`)
	root := absPath(en)
	got := loadPortSettings(portPath)
	if !slices.Equal(got.Installs, []string{root}) || got.Language != "de" {
		t.Fatalf("port.json = %+v, want installs [%s] and the language kept", got, root)
	}
	if !s.usable() || len(s.entries) != 1 || s.entries[0].Install.Lang != "en" {
		t.Fatalf("entries %+v", s.entries)
	}
	s.addFolder(en)
	if len(s.port.Installs) != 1 {
		t.Fatalf("added twice: %v", s.port.Installs)
	}
	s.removeFolder(root)
	if got := loadPortSettings(portPath); len(got.Installs) != 0 || s.usable() {
		t.Fatalf("not removed: %v", got.Installs)
	}
}

// TestScanInstalls: configured paths come first, a missing default folder
// is not reported, a folder holding something else is, and the second
// install of a language is shadowed.
func TestScanInstalls(t *testing.T) {
	tmp := t.TempDir()
	junk := filepath.Join(tmp, "dirs", "xx")
	if err := os.MkdirAll(junk, 0o755); err != nil {
		t.Fatal(err)
	}
	src := installSources{paths: []string{filepath.Join(tmp, "nothing")},
		dirs: []string{filepath.Join(tmp, "missing"), filepath.Join(tmp, "dirs")}}
	entries := scanInstalls(src)
	if len(entries) != 2 || !entries[0].Configured || entries[0].Err == nil || entries[1].Configured || entries[1].Err == nil {
		t.Fatalf("entries %+v", entries)
	}
	if valid, rejected := usableInstalls(entries); len(valid) != 0 || len(rejected) != 2 {
		t.Fatalf("valid %d rejected %d", len(valid), len(rejected))
	}

	en := testdata.Original("en")
	if _, err := assets.CheckInstall(en); err != nil {
		return
	}
	entries = scanInstalls(installSources{paths: []string{en}, dirs: []string{filepath.Dir(en)}})
	var used, shadowed int
	for _, e := range entries {
		if e.Err == nil && e.Install.Lang == "en" {
			if e.Shadowed {
				shadowed++
			} else if e.Configured {
				used++
			}
		}
	}
	if used != 1 {
		t.Errorf("the configured English install is not the one used: %+v", entries)
	}
	if shadowed != 0 {
		t.Errorf("the same folder found twice was shadowed instead of skipped: %+v", entries)
	}
}

func TestInstallSourcesFor(t *testing.T) {
	port := portSettings{Installs: []string{"/games/an"}}
	if s := installSourcesFor(nil, "", port); s.explicit || !slices.Equal(s.paths, port.Installs) || len(s.dirs) == 0 {
		t.Errorf("default sources %+v", s)
	}
	if s := installSourcesFor([]string{"/x"}, "", port); !s.explicit || !slices.Equal(s.paths, []string{"/x"}) || len(s.dirs) != 0 {
		t.Errorf("-install sources %+v", s)
	}
	if s := installSourcesFor(nil, "original", port); !s.explicit || len(s.paths) != 0 || !slices.Equal(s.dirs, []string{"original"}) {
		t.Errorf("-installs sources %+v", s)
	}
}

func TestRelaunchArgs(t *testing.T) {
	args := []string{"-setup", "-lang", "de", "--setup=true", "-mission", "amazons/0"}
	if got := relaunchArgs(args, false); !slices.Equal(got, []string{"-lang", "de", "-mission", "amazons/0"}) {
		t.Errorf("relaunchArgs(false) = %q", got)
	}
	if got := relaunchArgs([]string{"-lang", "de"}, true); !slices.Equal(got, []string{"-setup", "-lang", "de"}) {
		t.Errorf("relaunchArgs(true) = %q", got)
	}
}

func TestCleanPastedPath(t *testing.T) {
	for in, want := range map[string]string{
		`"C:\GOG Games\Alien Nations"`:                   `C:\GOG Games\Alien Nations`,
		"file:///home/p/GOG%20Games/Die%20V%C3%B6lker\n": "/home/p/GOG Games/Die Völker",
		"  /games/an  \n/other":                          "/games/an",
	} {
		if got := cleanPastedPath(in); got != want {
			t.Errorf("cleanPastedPath(%q) = %q, want %q", in, got, want)
		}
	}
	if c := installCandidates("/games/an/Bin"); len(c) != 2 || c[1] != filepath.Clean("/games/an") {
		t.Errorf("installCandidates = %v", c)
	}
}
