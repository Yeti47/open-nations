package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/ui"
)

// Language selection: the game lists the installs under -installs that
// pass assets.CheckInstall, picks one (-lang, else the stored choice, else
// the only one) and asks with the picker otherwise. The choice is stored
// in the port's own settings file, next to an.cfg.

// portSettings is the port's own settings file (port.json). an.cfg keeps
// the original's 46-byte format, so port-only choices live here.
type portSettings struct {
	Language string `json:"language,omitempty"`
	// Multiplayer: the relay server's address, its secret and the
	// player's name (Windows-1252, as typed).
	Server string `json:"server,omitempty"`
	Secret string `json:"secret,omitempty"`
	Name   string `json:"name,omitempty"`
	// Rejoin is the running network game's seat, kept until the game ends
	// so a restarted client can rejoin it.
	Rejoin *rejoinTicket `json:"rejoin,omitempty"`
	// Enhancements are the opt-in enhancements.
	Enhancements enhance.Set `json:"enhancements,omitzero"`
	// Packs are the enabled content packs in order.
	Packs []string `json:"packs,omitempty"`
}

// rejoinTicket is a seat of a started network game.
type rejoinTicket struct {
	Server string `json:"server"`
	Lobby  string `json:"lobby"`
	Slot   int    `json:"slot"`
	Ticket string `json:"ticket"`
}

// portSettingsPath is port.json next to an.cfg, or "" (no persistence)
// when there is no settings path.
func portSettingsPath(settingsPath string) string {
	if settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(settingsPath), "port.json")
}

func loadPortSettings(path string) portSettings {
	var ps portSettings
	if path == "" {
		return ps
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &ps) // an unreadable file is the defaults
	}
	return ps
}

func savePortSettings(path string, ps portSettings) error {
	if path == "" {
		return nil
	}
	b, err := json.MarshalIndent(ps, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// The file holds the server secret: owner only, also when an older
	// port.json was written world-readable.
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// userDataDir is the per-user data directory: $XDG_DATA_HOME or
// ~/.local/share on Linux and the BSDs, the user config directory
// (%AppData%, ~/Library/Application Support) elsewhere.
func userDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows", "darwin", "ios", "android", "plan9":
		return os.UserConfigDir()
	}
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

// defaultSavesDir is the shared save folder for every language: the save
// format has no language field.
func defaultSavesDir() string {
	d, err := userDataDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "open-nations", "Savegames")
}

// chooseInstall picks the session's install: -lang, else the stored
// choice, else the only valid one. With several and no usable choice it
// returns a provisional install (English if present) and ask = true: the
// menu shows the picker, a headless run keeps the provisional one.
func chooseInstall(valid []assets.Install, flagLang, stored string) (in assets.Install, ask bool, err error) {
	if len(valid) == 0 {
		return in, false, errors.New("no valid game install")
	}
	find := func(code string) (assets.Install, bool) {
		for _, v := range valid {
			if strings.EqualFold(v.Lang, code) {
				return v, true
			}
		}
		return assets.Install{}, false
	}
	if flagLang != "" {
		if v, ok := find(flagLang); ok {
			return v, false, nil
		}
		return in, false, fmt.Errorf("no valid install for -lang %q (valid: %s)", flagLang, installCodes(valid))
	}
	if v, ok := find(stored); ok && stored != "" {
		return v, false, nil
	}
	if len(valid) == 1 {
		return valid[0], false, nil
	}
	if v, ok := find("en"); ok {
		return v, true, nil
	}
	return valid[0], true, nil
}

func installCodes(valid []assets.Install) string {
	codes := make([]string, len(valid))
	for i, v := range valid {
		codes[i] = v.Lang
	}
	return strings.Join(codes, ", ")
}

// noInstallMessage explains, when no install is valid, where installs go
// and why each candidate was rejected.
func noInstallMessage(dir string, rejected []assets.RejectedInstall) string {
	var b strings.Builder
	fmt.Fprintf(&b, "no valid game install in %q.\n", dir)
	fmt.Fprintf(&b, "Put one complete install of the original game per language there, named by\n")
	fmt.Fprintf(&b, "language code (%s/en/Bin/AN.exe, %s/en/Data/..., %s/de/...).\n", dir, dir, dir)
	for _, r := range rejected {
		if r.Lang != "" {
			fmt.Fprintf(&b, "  %s: %v\n", r.Lang, r.Err)
		} else {
			fmt.Fprintf(&b, "  %v\n", r.Err)
		}
	}
	return b.String()
}

// useInstall points the session at an install's Data: the object table,
// the global tiles and the audio. Menus and games built afterwards read
// the new language; a running game keeps the old one (the switch is only
// offered from the main menu's settings).
func (c *sessionConfig) useInstall(in assets.Install) error {
	if _, err := assets.LoadODB(filepath.Join(in.Data, "dv.odb")); err != nil {
		return err
	}
	glob, err := assets.LoadGlobalTiles(in.Data)
	if err != nil {
		return err
	}
	c.install, c.dir, c.glob = in, in.Data, glob
	c.loadTables() // the packs' text follows the language
	if c.audio != nil {
		c.audio.useData(in.Data)
	}
	return nil
}

// languageCodes are the valid installs' codes for the menus.
func (c *sessionConfig) languageCodes() []string {
	if len(c.installs) < 2 {
		return nil
	}
	codes := make([]string, len(c.installs))
	for i, v := range c.installs {
		codes[i] = v.Lang
	}
	return codes
}

// openLanguagePicker shows the picker: first run (required, no Back) or
// from Settings.
func (a *app) openLanguagePicker(required bool) {
	a.menu = &ui.MenuState{Screen: ui.MenuLanguage, ReturnScreen: ui.MenuSettings, HoverRow: -1,
		Languages: a.cfg.languageCodes(), Language: a.cfg.install.Lang, LanguageRequired: required}
}

// pickLanguage is a picker button: switch the session's install if it
// changed, rebuild the menu renderer, store the choice and go on (the
// intro on first run, Settings otherwise).
func (a *app) pickLanguage(i int) error {
	if i < 0 || i >= len(a.cfg.installs) {
		return nil
	}
	required := a.menu.LanguageRequired
	in := a.cfg.installs[i]
	if in.Lang != a.cfg.install.Lang || a.ui == nil {
		if err := a.cfg.useInstall(in); err != nil {
			a.menuNotice(a.menu, i18n.LanguageSwitchFailed, err)
			return nil
		}
		r, err := a.cfg.newUIRenderer("Amazons")
		if err != nil {
			a.menuNotice(a.menu, i18n.LanguageSwitchFailed, err)
			return nil
		}
		a.ui = r
	}
	a.cfg.port.Language = in.Lang
	if err := savePortSettings(a.cfg.portPath, a.cfg.port); err != nil {
		a.menuNotice(a.menu, i18n.LanguageNotSaved, err)
	}
	if required {
		a.startIntro()
		return nil
	}
	a.openSettings()
	a.menu.ReturnScreen = ui.MenuMain
	return nil
}
