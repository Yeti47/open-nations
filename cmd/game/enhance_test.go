package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestEnhancementsMenu: Graphics > Enhancements toggles the set, stores it
// in port.json and hands it to the paused game.
func TestEnhancementsMenu(t *testing.T) {
	setScreenSize(2560, 1440) // auto fits at 1.875: 100 .. 175 % are offered
	defer setScreenSize(0, 0)
	portPath := filepath.Join(t.TempDir(), "port.json")
	paused := &game{}
	a := &app{cfg: &sessionConfig{portPath: portPath}, paused: paused}
	a.menu = &ui.MenuState{Screen: ui.MenuGraphicsSettings, ReturnScreen: ui.MenuMain, HoverRow: -1}

	found := false
	for _, b := range ui.BuildMenuLayout(nil, a.menu).Buttons {
		found = found || b.ID == ui.BtnEnhancements
	}
	if !found {
		t.Fatal("Graphics screen has no Enhancements button")
	}
	if err := a.triggerMenuButton(ui.BtnEnhancements); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuEnhancements {
		t.Fatalf("screen %v, want MenuEnhancements", a.menu.Screen)
	}
	for _, b := range []ui.MenuButtonID{ui.BtnEnhanceWide, ui.BtnEnhanceScale, ui.BtnEnhanceScale, ui.BtnEnhanceUpscale, ui.BtnEnhanceUpscale} {
		if err := a.triggerMenuButton(b); err != nil {
			t.Fatal(err)
		}
	}
	want := enhance.Set{WideView: true, Scale: 125, Upscale: true, Scaler: enhance.ScalerEPX}
	if a.cfg.enh != want || paused.enh != want {
		t.Fatalf("cfg %+v paused %+v, want %+v", a.cfg.enh, paused.enh, want)
	}
	if got := loadPortSettings(portPath).Enhancements; got != want {
		t.Fatalf("port.json holds %+v, want %+v", got, want)
	}
	// From 125 %: 150, 175, then back to auto (200 % and up exceed the fit).
	for range 3 {
		if err := a.triggerMenuButton(ui.BtnEnhanceScale); err != nil {
			t.Fatal(err)
		}
	}
	if a.cfg.enh.Scale != 0 {
		t.Fatalf("scale after a full cycle = %d, want 0 (auto)", a.cfg.enh.Scale)
	}
	if err := a.triggerMenuButton(ui.BtnBack); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuGraphicsSettings {
		t.Fatalf("Back went to %v, want Graphics", a.menu.Screen)
	}
}

// TestSyncLayoutDefaultOff: without the enhancement the game keeps its
// chosen layout whatever the window size.
func TestSyncLayoutDefaultOff(t *testing.T) {
	setScreenSize(3840, 2160)
	defer setScreenSize(0, 0)
	g := &game{}
	g.syncLayout()
	if g.layout != (ui.Layout{}) {
		t.Fatalf("layout %+v without the wide view", g.layout)
	}
	g.enh = enhance.Set{WideView: true}
	g.syncLayout()
	if !g.layout.Wide() || g.layout.Scale() != 2.8125 || g.layout.Width() != 1365 || g.layout.Height() != 768 {
		t.Fatalf("wide layout %+v", g.layout)
	}
	g.enh = enhance.Set{}
	g.syncLayout()
	if g.layout != (ui.Layout{}) {
		t.Fatalf("turning the wide view off left %+v", g.layout)
	}
}

// TestWideZoomNoWrap: the wide view's smallest zoom shows no part of the
// world twice; the base layout keeps the original S = 16.
func TestWideZoomNoWrap(t *testing.T) {
	g := &game{save: &assets.Savegame{N: 256}, zoom: 0.25}
	g.layout, _ = ui.LayoutForWidth(1024)
	if z := g.clampWideZoom(0.25); z != 0.25 {
		t.Fatalf("base layout clamped to %v", z)
	}
	wide, ok := ui.WideLayout(2560, 1440, 100) // map 2368x1440 at s = 1
	if !ok {
		t.Fatal("no wide layout")
	}
	g.layout = wide
	z := g.clampWideZoom(0.25)
	if z <= 0.25 || z*64 != math.Trunc(z*64) {
		t.Fatalf("1440p 100%%: zoom %v, want a whole S above 16", z)
	}
	if z < gfx.NoWrapZoom(256, wide.MapWidth(), wide.Height()) {
		t.Fatalf("zoom %v still wraps", z)
	}
	if g.clampWideZoom(1) != 1 {
		t.Fatal("clamp changed a zoom above the limit")
	}
	g.save.N = 128 // a small map: S = 33 at least
	if z := g.clampWideZoom(0.25); z < 0.5 {
		t.Fatalf("128 map: zoom %v", z)
	}
}
