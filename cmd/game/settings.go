package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/ui"
)

func readGameSettings(path string) (assets.Settings, string) {
	if path == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			path = filepath.Join(dir, "open-nations", "an.cfg")
		}
	}
	if path != "" {
		s, err := assets.LoadSettings(path)
		if err == nil {
			return s, path
		}
		if !os.IsNotExist(err) {
			// Preserve an unreadable or unrecognised config rather than
			// replacing it with defaults when a setting is next changed.
			log.Printf("game: %v (settings changes will be session-only)", err)
			return assets.DefaultSettings(), ""
		}
	}
	return assets.DefaultSettings(), path
}

func (a *app) openSettings() {
	if a.cfg == nil {
		return
	}
	a.menu = &ui.MenuState{Screen: ui.MenuSettings, ReturnScreen: a.menu.Screen, InGame: a.menu.InGame,
		HoverRow: -1, Settings: a.cfg.settings, Enhance: a.cfg.enh,
		Languages: a.cfg.languageCodes(), Language: a.cfg.install.Lang}
}

func (a *app) applySettings() {
	s := a.menu.Settings
	a.cfg.settings = s
	a.cfg.audio.apply(s)
	a.menu.Notice = ""
	if a.cfg.settingsPath == "" {
		a.menuNotice(a.menu, i18n.SettingsSessionOnly, nil)
	} else if err := s.Write(a.cfg.settingsPath); err != nil {
		a.menuNotice(a.menu, i18n.SettingsNotSaved, err)
	}
}

// applyEnhancements stores the Enhancements screen's set in port.json and
// hands it to a paused game, whose next Update applies it (syncLayout).
func (a *app) applyEnhancements() {
	a.menu.Notice = ""
	if err := a.storeEnhancements(a.menu.Enhance); err != nil {
		a.menuNotice(a.menu, i18n.SettingsNotSaved, err)
	} else if a.cfg.portPath == "" {
		a.menuNotice(a.menu, i18n.SettingsSessionOnly, nil)
	}
}

// storeEnhancements makes e the session's set: the running or paused game
// takes it on its next Update, fullscreen changes at once, and port.json
// keeps it.
func (a *app) storeEnhancements(e enhance.Set) error {
	e = e.Valid()
	a.cfg.enh, a.cfg.port.Enhancements = e, e
	if a.menu != nil {
		a.menu.Enhance = e
	}
	for _, g := range []*game{a.cur, a.paused} {
		if g != nil {
			g.enh = e
		}
	}
	setFullscreen(e.Fullscreen)
	a.cfg.audio.setMaster(e.MasterLevel()) // [enhancement] master_volume
	err := savePortSettings(a.cfg.portPath, a.cfg.port)
	if err != nil {
		log.Printf("game: enhancements not saved: %v", err)
	}
	return err
}

// unlockCampaignMission is the win callback's the original update. The
// settings words cover the three campaigns and Tutorials, excluding Infinite.
func (a *app) unlockCampaignMission(campaign, next uint32) {
	if a.cfg == nil || next == 0 || campaign >= uint32(len(a.cfg.settings.Progress)) {
		return
	}
	progress := &a.cfg.settings.Progress[campaign]
	if int32(*progress) >= int32(next) {
		return
	}
	*progress = next
	if path := a.cfg.settingsPath; path != "" {
		if err := a.cfg.settings.Write(path); err != nil {
			log.Printf("game: campaign progress not saved: %v", err)
		}
	}
}

func (a *app) setResolution() {
	if a.cfg.enh.WideView {
		// The wide view renders at the window's own pixels: its
		// resolution is windowed or full screen.
		e := a.menu.Enhance
		e.Fullscreen = !e.Fullscreen // [enhancement] fullscreen
		a.menu.Enhance = e
		a.applyEnhancements()
		return
	}
	s := &a.menu.Settings
	width := 800
	if a.cfg.layout.Width() == 800 {
		width = 1024
	}
	layout, _ := ui.LayoutForWidth(width)
	s.Width, s.Height = uint32(layout.Width()), uint32(layout.Height())
	a.cfg.layout = layout
	if g := a.paused; g != nil {
		g.layout, g.baseLayout = layout, layout
		g.dropFrames()
	}
	if !a.cfg.fixedWindow {
		ebiten.SetWindowSize(layout.Width(), layout.Height())
	}
	a.applySettings()
}

// masterDrag is app.soundDrag while the master volume slider is dragged
// (1..3 are the original's three sliders).
const masterDrag = len(ui.SoundTracks) + 1

// changeVolume follows a dragged slider: track 0..2 are the original's
// effects, music and voice, masterDrag-1 the master volume.
func (a *app) changeVolume(track, x int) {
	if track == masterDrag-1 {
		// [enhancement] master_volume
		e := a.menu.Enhance.WithMasterVolume(int(ui.SoundVolumeAt(0, x)))
		if e != a.menu.Enhance {
			a.menu.Enhance = e
			a.cfg.audio.setMaster(e.MasterLevel())
		}
		return
	}
	s := &a.menu.Settings
	field := [...]*uint32{&s.Effects, &s.Music, &s.Voice}[track]
	value := ui.SoundVolumeAt(track, x)
	if *field != value {
		*field = value
		a.cfg.audio.apply(*s)
	}
}

// endSoundDrag stores the value of a slider being dragged: an.cfg for the
// original's, port.json for the master volume.
func (a *app) endSoundDrag() {
	switch a.soundDrag {
	case 0:
		return
	case masterDrag:
		a.applyEnhancements()
	default:
		a.applySettings()
	}
	a.soundDrag = 0
}

// endGame returns to the main menu after the original exit autosave path:
// SAVEGAME.000 in the shared save folder, which is in the user data
// directory, so an install's own Savegames are never written.
func (a *app) endGame() {
	if a.paused != nil && a.paused.net != nil {
		// A network game has no exit save: it cannot be resumed as one.
		a.paused.netLeave()
		a.paused = nil
		a.menu = newMainMenu()
		return
	}
	if a.paused != nil && a.cfg != nil && a.cfg.settings.Autosave != 0 && a.cfg.savesDir != "" {
		// The original writes savegames\SAVEGAME.000 under DV.tdb[313] and
		// ends the game whether or not the write worked: a failure is only
		// logged. A failed or interrupted write must leave the last exit
		// save intact, so it goes through a temp file.
		if err := a.writeExitSave(); err != nil {
			log.Printf("game: automatic save: %v", err)
		}
	}
	a.paused = nil
	a.menu = newMainMenu()
}

func (a *app) writeExitSave() error {
	dir := a.cfg.savesDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := a.paused.save.Name
	a.paused.save.Name = a.paused.label(textAutoName, ".Automatic save.")
	defer func() { a.paused.save.Name = name }()
	f, err := os.CreateTemp(dir, ".autosave-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Close(); err != nil {
		return err
	}
	if err := a.paused.writeSave(f.Name()); err != nil {
		return err
	}
	final := filepath.Join(dir, "SAVEGAME.000")
	if err := os.Rename(f.Name(), final); err != nil {
		return err
	}
	return a.paused.writePackSidecar(final)
}
