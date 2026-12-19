package main

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestMasterVolumeInSoundSettings: the master volume is on Sound >
// Enhancements (never among the original's sliders), a drag rescales the
// audio at once and the release stores it in port.json.
func TestMasterVolumeInSoundSettings(t *testing.T) {
	audio := &gameAudio{master: 1, settings: assets.DefaultSettings()}
	a := &app{cfg: &sessionConfig{portPath: filepath.Join(t.TempDir(), "port.json"), audio: audio, settings: assets.DefaultSettings()}}
	layout := func(screen ui.MenuScreenID) ui.MenuLayout {
		return ui.BuildMenuLayout(nil, &ui.MenuState{Screen: screen, ReturnScreen: ui.MenuMain, HoverRow: -1, Enhance: a.cfg.enh})
	}
	if _, ok := layout(ui.MenuSoundSettings).Button(ui.BtnSoundEnhancements); !ok {
		t.Fatal("Sound screen has no Enhancements button")
	}
	if n := len(layout(ui.MenuSoundSettings).Sprites); n != 6 {
		t.Fatalf("Sound screen has %d sprites, want the original's three sliders (6)", n)
	}
	a.menu = &ui.MenuState{Screen: ui.MenuSoundSettings, ReturnScreen: ui.MenuMain, HoverRow: -1}
	if err := a.triggerMenuButton(ui.BtnSoundEnhancements); err != nil || a.menu.Screen != ui.MenuSoundEnhancements {
		t.Fatalf("screen %v err %v", a.menu.Screen, err)
	}
	if n := len(layout(ui.MenuSoundEnhancements).Sprites); n != 2 {
		t.Fatalf("Sound > Enhancements has %d sprites, want one slider (2)", n)
	}

	// Drag to 40 %.
	tr := ui.MasterTrack
	a.soundDrag = masterDrag
	a.changeVolume(masterDrag-1, tr.Min.X+(tr.Dx()-1)*40/100)
	if got := a.menu.Enhance.MasterVolume(); got != 40 {
		t.Fatalf("master %d, want 40", got)
	}
	if audio.master != 0.4 || audio.level(50) != 0.2 {
		t.Fatalf("audio master %v level(50) %v", audio.master, audio.level(50))
	}
	if loadPortSettings(a.cfg.portPath).Enhancements.VolumeCut != 0 {
		t.Fatal("port.json written before the release")
	}
	a.endSoundDrag()
	if got := loadPortSettings(a.cfg.portPath).Enhancements; got.MasterVolume() != 40 || a.cfg.enh.MasterVolume() != 40 {
		t.Fatalf("port.json %+v cfg %+v", got, a.cfg.enh)
	}
	if a.cfg.settings.Effects != assets.DefaultSettings().Effects {
		t.Fatal("the master volume changed the original's settings")
	}
	if err := a.triggerMenuButton(ui.BtnBack); err != nil || a.menu.Screen != ui.MenuSoundSettings {
		t.Fatalf("Back went to %v", a.menu.Screen)
	}
}
