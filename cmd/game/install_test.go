package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestChooseInstall: -lang, then the stored choice, then the only install;
// with several and no choice, English provisionally and ask.
func TestChooseInstall(t *testing.T) {
	en, de := assets.Install{Lang: "en"}, assets.Install{Lang: "de"}
	both := []assets.Install{de, en}
	for _, c := range []struct {
		name         string
		valid        []assets.Install
		flag, stored string
		want         string
		ask, wantErr bool
	}{
		{"flag", both, "de", "en", "de", false, false},
		{"flag case", both, "DE", "", "de", false, false},
		{"flag invalid", both, "fr", "", "", false, true},
		{"stored", both, "", "de", "de", false, false},
		{"stored gone", []assets.Install{en}, "", "de", "en", false, false},
		{"only one", []assets.Install{de}, "", "", "de", false, false},
		{"ask", both, "", "", "en", true, false},
		{"ask no en", []assets.Install{de, {Lang: "fr"}}, "", "", "de", true, false},
		{"none", nil, "", "", "", false, true},
	} {
		in, ask, err := chooseInstall(c.valid, c.flag, c.stored)
		if (err != nil) != c.wantErr || (err == nil && (in.Lang != c.want || ask != c.ask)) {
			t.Errorf("%s: got %q ask=%v err=%v, want %q ask=%v err=%v", c.name, in.Lang, ask, err, c.want, c.ask, c.wantErr)
		}
	}
}

func TestPortSettingsRoundTrip(t *testing.T) {
	path := portSettingsPath(filepath.Join(t.TempDir(), "cfg", "an.cfg"))
	if got := loadPortSettings(path); got.Language != "" {
		t.Fatalf("missing file: %+v", got)
	}
	if err := savePortSettings(path, portSettings{Language: "de"}); err != nil {
		t.Fatal(err)
	}
	if got := loadPortSettings(path); got.Language != "de" {
		t.Fatalf("round trip: %+v", got)
	}
	if portSettingsPath("") != "" || savePortSettings("", portSettings{}) != nil {
		t.Fatal("no settings path must mean no persistence")
	}
}

// TestLanguageSwitch: with English and German installs, Settings offers the
// language, the picker switches the session's Data, the menu text follows
// DV.tdb, and the choice is stored. A first-run pick has no Back button.
func TestLanguageSwitch(t *testing.T) {
	valid, _ := assets.DiscoverInstalls(testdata.Root() + "/original")
	if len(valid) < 2 {
		t.Skipf("needs two installs, found %d", len(valid))
	}
	in, ask, err := chooseInstall(valid, "", "")
	if err != nil || !ask || in.Lang != "en" {
		t.Fatalf("chooseInstall = %q ask=%v err=%v", in.Lang, ask, err)
	}
	cfg := testSessionConfig(t, in.Data)
	cfg.install, cfg.installs = in, valid
	cfg.portPath = filepath.Join(t.TempDir(), "port.json")
	menuUI, err := ui.NewRenderer(cfg.dir, "Amazons")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg, ui: menuUI}

	a.openLanguagePicker(true)
	lay := ui.BuildMenuLayout(a.ui, a.menu)
	for _, b := range lay.Buttons {
		if b.ID == ui.BtnBack {
			t.Fatal("first-run picker has a Back button")
		}
	}
	if len(lay.Buttons) != len(valid)+1 {
		t.Fatalf("picker buttons %d, want %d languages and Game folders", len(lay.Buttons), len(valid))
	}
	if _, ok := lay.Button(ui.BtnGameFolders); !ok {
		t.Fatal("the picker has no Game folders button")
	}

	// Pick German (installs are sorted: de, en).
	if valid[0].Lang != "de" {
		t.Fatalf("install order %s", installCodes(valid))
	}
	if err := a.triggerMenuButton(ui.BtnLanguageFirst); err != nil {
		t.Fatal(err)
	}
	if cfg.install.Lang != "de" || cfg.dir != valid[0].Data {
		t.Fatalf("session install %q dir %q", cfg.install.Lang, cfg.dir)
	}
	if got := a.ui.Label(75, ""); got != "Zur\xfcck" {
		t.Fatalf("menu Back label %q, want the German DV.tdb text", got)
	}
	if got := loadPortSettings(cfg.portPath).Language; got != "de" {
		t.Fatalf("stored language %q", got)
	}
	if a.menu == nil || a.menu.Screen != ui.MenuMain {
		t.Fatalf("after the first-run pick: %+v", a.menu)
	}

	// Settings -> Language -> English, then Back from the picker.
	a.openSettings()
	found := false
	for _, b := range ui.BuildMenuLayout(a.ui, a.menu).Buttons {
		if b.ID == ui.BtnLanguage {
			found = true
			if b.Label != "Sprache: Deutsch" {
				t.Errorf("settings language button %q", b.Label)
			}
		}
	}
	if !found {
		t.Fatal("Settings has no Language button")
	}
	if err := a.triggerMenuButton(ui.BtnLanguage); err != nil {
		t.Fatal(err)
	}
	if err := a.triggerMenuButton(ui.BtnLanguageFirst + 1); err != nil {
		t.Fatal(err)
	}
	if cfg.install.Lang != "en" || a.menu.Screen != ui.MenuSettings || a.ui.Label(75, "") != "Back" {
		t.Fatalf("switch back: install %q screen %v", cfg.install.Lang, a.menu.Screen)
	}
	if err := a.triggerMenuButton(ui.BtnLanguage); err != nil {
		t.Fatal(err)
	}
	if err := a.triggerMenuButton(ui.BtnBack); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuSettings || cfg.install.Lang != "en" {
		t.Fatalf("Back from the picker: screen %v install %q", a.menu.Screen, cfg.install.Lang)
	}

	// In game, Settings never offers the switch.
	a.menu = &ui.MenuState{Screen: ui.MenuPause, InGame: true}
	a.openSettings()
	for _, b := range ui.BuildMenuLayout(a.ui, a.menu).Buttons {
		if b.ID == ui.BtnLanguage {
			t.Fatal("Language offered in game")
		}
	}
}

// TestSharedSaveFolder: the save list and the exit autosave both use the
// shared folder, whatever the install.
func TestSharedSaveFolder(t *testing.T) {
	src := testdata.EN("Savegames", "SAVEGAME.078")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	saves := t.TempDir()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saves, "SAVEGAME.007"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &sessionConfig{dir: testdata.EN("Data"), savesDir: saves}}
	if a.savesDir() != saves {
		t.Fatalf("savesDir %q", a.savesDir())
	}
	slots := a.scanSaveSlots(false)
	if len(slots) != 1 || slots[0].Index != 7 || a.slotPath(slots[0]) != filepath.Join(saves, "SAVEGAME.007") {
		t.Fatalf("slots %+v", slots)
	}
}
