package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// pausedGame loads an install's SAVEGAME.000 as the paused game of an app
// whose saves go to a temp folder.
func pausedGame(t *testing.T, lang string) *app {
	t.Helper()
	data := testdata.Original(lang, "Data")
	if _, err := os.Stat(filepath.Join(data, "dv.odb")); err != nil {
		t.Skipf("%s install not present (%v)", lang, err)
	}
	cfg := testSessionConfig(t, data)
	cfg.savesDir = t.TempDir()
	cfg.settings = assets.DefaultSettings()
	cfg.settings.Autosave = 1
	g, err := cfg.loadSave(testdata.Original(lang, "Savegames", "SAVEGAME.000"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := ui.NewRenderer(data, "Amazons")
	if err != nil {
		t.Fatal(err)
	}
	return &app{cfg: cfg, paused: g, ui: r, menu: &ui.MenuState{Screen: ui.MenuPause, InGame: true}}
}

// TestExitSaveNameFromTDB: the exit autosave is named
// DV.tdb[313], so the German install writes the German name.
func TestExitSaveNameFromTDB(t *testing.T) {
	for lang, want := range map[string]string{"en": ".Automatic save.", "de": ".Automatische Speicherung."} {
		t.Run(lang, func(t *testing.T) {
			a := pausedGame(t, lang)
			a.endGame()
			name, err := assets.LoadSaveName(filepath.Join(a.cfg.savesDir, "SAVEGAME.000"))
			if err != nil || name != want {
				t.Fatalf("exit save name %q (%v), want %q", name, err, want)
			}
			if a.paused != nil || a.menu.Screen != ui.MenuMain || a.menu.Notice != "" {
				t.Fatalf("after endGame: paused=%v menu=%+v", a.paused != nil, a.menu)
			}
		})
	}
}

// TestExitSaveFailureEndsGame: the original ends the game even when the
// write fails, with no message.
func TestExitSaveFailureEndsGame(t *testing.T) {
	a := pausedGame(t, "en")
	blocker := filepath.Join(a.cfg.savesDir, "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a.cfg.savesDir = filepath.Join(blocker, "Savegames") // cannot be created
	a.endGame()
	if a.paused != nil || a.menu.Screen != ui.MenuMain || a.menu.Notice != "" {
		t.Fatalf("after a failed exit save: paused=%v menu=%+v", a.paused != nil, a.menu)
	}
}

// TestMenuSaveMessages: the original returns to the in-game menu with no
// message on success, and shows DV.tdb[234] when the write fails.
func TestMenuSaveMessages(t *testing.T) {
	for lang, want := range map[string]string{"en": "Error: The game could not be saved!",
		"de": "Fehler: Der Spielstand konnte nicht gespeichert werden!"} {
		t.Run(lang, func(t *testing.T) {
			a := pausedGame(t, lang)
			a.menu = &ui.MenuState{Screen: ui.MenuSave, InGame: true, SaveEditName: "probe",
				SaveSlots: []ui.SaveSlot{{Index: 5, IsNew: true}}, SaveSelected: 0}
			if err := a.commitMenuSave(); err != nil {
				t.Fatal(err)
			}
			if a.menu.Screen != ui.MenuPause || a.menu.Notice != "" {
				t.Fatalf("success: %+v", a.menu)
			}
			if name, _ := assets.LoadSaveName(filepath.Join(a.cfg.savesDir, "SAVEGAME.005")); name != "probe" {
				t.Fatalf("saved name %q", name)
			}
			// A directory where the file should go makes the write fail.
			if err := os.Mkdir(filepath.Join(a.cfg.savesDir, "SAVEGAME.006"), 0o755); err != nil {
				t.Fatal(err)
			}
			a.menu = &ui.MenuState{Screen: ui.MenuSave, InGame: true, SaveEditName: "x",
				SaveSlots: []ui.SaveSlot{{Index: 6, IsNew: true}}, SaveSelected: 0}
			if err := a.commitMenuSave(); err != nil {
				t.Fatal(err)
			}
			if a.menu.Screen != ui.MenuPause || a.menu.Notice != want {
				t.Fatalf("failure: notice %q, want %q", a.menu.Notice, want)
			}
		})
	}
}

// TestMenuNoticeLanguage: port-only notices follow the install's DV.tdb.
func TestMenuNoticeLanguage(t *testing.T) {
	for lang, want := range map[string]string{"en": "Printing is not available", "de": "Drucken ist nicht verf\xfcgbar"} {
		data := testdata.Original(lang, "Data")
		r, err := ui.NewRenderer(data, "Amazons")
		if err != nil {
			t.Logf("%s: skipped (%v)", lang, err)
			continue
		}
		a := &app{ui: r}
		st := &ui.MenuState{}
		a.menuNotice(st, i18n.PrintUnavailable, errors.New("cause"))
		if st.Notice != want {
			t.Errorf("%s: %q, want %q", lang, st.Notice, want)
		}
	}
}

// TestMenuSaveEmptyName: the original saves an empty name as DV.tdb[72].
func TestMenuSaveEmptyName(t *testing.T) {
	for lang, want := range map[string]string{"en": "No name", "de": "Unbenannt"} {
		t.Run(lang, func(t *testing.T) {
			a := pausedGame(t, lang)
			a.menu = &ui.MenuState{Screen: ui.MenuSave, InGame: true,
				SaveSlots: []ui.SaveSlot{{Index: 9, IsNew: true}}, SaveSelected: 0}
			if err := a.commitMenuSave(); err != nil {
				t.Fatal(err)
			}
			if name, _ := assets.LoadSaveName(filepath.Join(a.cfg.savesDir, "SAVEGAME.009")); name != want {
				t.Fatalf("saved name %q, want %q", name, want)
			}
		})
	}
}
