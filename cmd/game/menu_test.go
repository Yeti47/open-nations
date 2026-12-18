package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func TestCampaignUnlockPersistsAndGatesMenu(t *testing.T) {
	dataDir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dataDir, "Amazons.mdb")); os.IsNotExist(err) {
		t.Skip("original data not present")
	}
	path := filepath.Join(t.TempDir(), "an.cfg")
	settings := assets.DefaultSettings()
	settings.Music = 42
	a := &app{cfg: &sessionConfig{dir: dataDir, settings: settings, settingsPath: path}}
	a.openMissionSelect(0, "Amazons", ui.MenuFaction)
	if !slices.Equal(a.menu.MissionIDs, []uint32{0}) {
		t.Fatalf("fresh mission IDs: %v", a.menu.MissionIDs)
	}
	for _, tc := range []struct {
		campaign, mission uint32
		result            int
	}{{0, 0, sim.MissionWon}, {0, 2, sim.MissionWon}, {0, 1, sim.MissionWon}, {0, 4, sim.MissionLost}, {4, 0, sim.MissionWon}, {1, 9, sim.MissionWon}} {
		g := &game{campaign: tc.campaign, missionID: tc.mission, missionCount: 10, endResult: tc.result}
		g.endOK()
		a.unlockCampaignMission(g.next.campaign, g.next.unlock)
	}
	settings, err := assets.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Progress != [4]uint32{3, 10, 0, 4} || settings.Music != 42 {
		t.Fatalf("reloaded settings: %+v", settings)
	}
	a = &app{cfg: &sessionConfig{dir: dataDir, settings: settings, settingsPath: path}}
	a.openMissionSelect(0, "Amazons", ui.MenuFaction)
	if !slices.Equal(a.menu.MissionIDs, []uint32{0, 1, 2, 3}) {
		t.Fatalf("reloaded mission IDs: %v", a.menu.MissionIDs)
	}
	if err := a.clickMenu(395, 355); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuBriefing || a.menu.MissionSelected != 1 || a.menu.BriefingTitle != "The holy tree" {
		t.Fatalf("row 1 did not open record 1: %+v", a.menu)
	}
}

func testSessionConfig(t *testing.T, dataDir string) *sessionConfig {
	t.Helper()
	odb, err := assets.LoadODB(filepath.Join(dataDir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	glob, err := assets.LoadGlobalTiles(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	return &sessionConfig{
		dir: dataDir, odb: odb, glob: glob,
		fog: true, live: false, zoom: 1, seed: -1,
	}
}

func TestMenuFlowCampaignPauseSaveLoadAndInfinite(t *testing.T) {
	dataDir, err := filepath.Abs(testdata.EN("Data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "Amazons.mdb")); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	tmpRoot := t.TempDir()
	// Mirror Data + Savegames layout so savesDir writes inside tmpRoot/Savegames.
	if err := os.Symlink(dataDir, filepath.Join(tmpRoot, "Data")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmpRoot, "Savegames"), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := testSessionConfig(t, filepath.Join(tmpRoot, "Data"))
	a := &app{cfg: cfg, menu: newMainMenu()}

	// Main -> Single-player -> Campaigns -> Amazons -> Mission 0 -> Briefing -> Start.
	if err := a.triggerMenuButton(ui.BtnSinglePlayer); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuSinglePlayer {
		t.Fatalf("screen = %v, want MenuSinglePlayer", a.menu.Screen)
	}
	if err := a.triggerMenuButton(ui.BtnCampaigns); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuFaction {
		t.Fatalf("screen = %v, want MenuFaction", a.menu.Screen)
	}
	if err := a.triggerMenuButton(ui.BtnFactionAmazons); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuMissionSelect || len(a.menu.Missions) == 0 {
		t.Fatalf("screen = %v missions=%d, want non-empty MenuMissionSelect", a.menu.Screen, len(a.menu.Missions))
	}
	// Click row 0 in MenuMissionSelect.
	if err := a.clickMenu(300, 332); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuBriefing || a.menu.InGame {
		t.Fatalf("after mission row click: screen=%v inGame=%v", a.menu.Screen, a.menu.InGame)
	}
	if err := a.triggerMenuButton(ui.BtnOK); err != nil {
		t.Fatal(err)
	}
	if a.cur == nil || a.menu != nil {
		t.Fatalf("mission failed to start: cur=%v menu=%v", a.cur != nil, a.menu)
	}

	// Root Options button opens Pause menu -> Read mission -> Back -> Resume.
	a.cur.activateRoot(3)
	if !a.cur.openPause {
		t.Fatal("activateRoot(3) did not request pause menu")
	}
	a.openPauseMenu()
	if a.menu == nil || a.menu.Screen != ui.MenuPause || a.paused == nil {
		t.Fatalf("openPauseMenu failed: menu=%v paused=%v", a.menu, a.paused != nil)
	}
	if err := a.triggerMenuButton(ui.BtnReadMission); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuBriefing || !a.menu.InGame {
		t.Fatalf("read mission screen=%v inGame=%v", a.menu.Screen, a.menu.InGame)
	}
	if err := a.triggerMenuButton(ui.BtnBack); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuPause {
		t.Fatalf("briefing Back from pause went to %v, want MenuPause", a.menu.Screen)
	}

	// Save game -> select row 0 ("New save game") -> commit custom name.
	if err := a.triggerMenuButton(ui.BtnSaveGame); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuSave || len(a.menu.SaveSlots) == 0 || !a.menu.SaveSlots[0].IsNew {
		t.Fatalf("MenuSave slots = %+v", a.menu.SaveSlots)
	}
	if err := a.clickMenu(300, 322); err != nil {
		t.Fatal(err)
	}
	if !a.menu.SaveEditActive {
		t.Fatal("clicking Save slot did not open name edit")
	}
	a.menu.SaveEditName = "PolishTest"
	if err := a.triggerMenuButton(ui.BtnOK); err != nil {
		t.Fatal(err)
	}
	savedPath := filepath.Join(tmpRoot, "Savegames", "SAVEGAME.000")
	gotName, err := assets.LoadSaveName(savedPath)
	if err != nil || gotName != "PolishTest" {
		t.Fatalf("LoadSaveName(%s) = (%q, %v), want %q", savedPath, gotName, err, "PolishTest")
	}

	// End game -> confirm Yes -> Main menu -> Load saved game back.
	if err := a.triggerMenuButton(ui.BtnEndGame); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuConfirm {
		t.Fatalf("End game screen = %v, want MenuConfirm", a.menu.Screen)
	}
	if err := a.triggerMenuButton(ui.BtnYes); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuMain || a.paused != nil {
		t.Fatalf("after confirm end: screen=%v paused=%v", a.menu.Screen, a.paused != nil)
	}
	if err := a.triggerMenuButton(ui.BtnLoadGame); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuLoad || len(a.menu.SaveSlots) != 1 || a.menu.SaveSlots[0].Name != "PolishTest" {
		t.Fatalf("MenuLoad slots = %+v", a.menu.SaveSlots)
	}
	if err := a.clickMenu(300, 322); err != nil {
		t.Fatal(err)
	}
	if a.cur == nil || a.cur.save.Name != "PolishTest" {
		t.Fatalf("loaded game=%v name=%q", a.cur != nil, a.cur.save.Name)
	}

	// Pause -> End -> Infinite Setup -> Small + Start Amazons Infinite (#3).
	a.openPauseMenu()
	_ = a.triggerMenuButton(ui.BtnEndGame)
	_ = a.triggerMenuButton(ui.BtnYes)
	_ = a.triggerMenuButton(ui.BtnSinglePlayer)
	_ = a.triggerMenuButton(ui.BtnNeverEnding)
	if a.menu.Screen != ui.MenuInfiniteSetup {
		t.Fatalf("screen = %v, want MenuInfiniteSetup", a.menu.Screen)
	}
	_ = a.triggerMenuButton(ui.BtnInfSize) // 8 -> 9 (Large)
	_ = a.triggerMenuButton(ui.BtnInfSize) // 9 -> 7 (Small)
	if a.menu.InfSize != 7 {
		t.Fatalf("InfSize = %d, want 7 (Small)", a.menu.InfSize)
	}
	_ = a.triggerMenuButton(ui.BtnOK)
	if a.menu.Screen != ui.MenuFaction || !a.menu.InfiniteMode {
		t.Fatalf("infinite faction screen=%v infinite=%v", a.menu.Screen, a.menu.InfiniteMode)
	}
	if err := a.triggerMenuButton(ui.BtnFactionAmazons); err != nil {
		t.Fatal(err)
	}
	if a.cur == nil || a.cur.save.N != 128 || a.cur.campaign != 4 {
		t.Fatalf("infinite start N=%d campaign=%d, want 128/4", a.cur.save.N, a.cur.campaign)
	}
}

// TestDeleteSavegameScreen covers the Delete Savegame screen (Settings >
// Delete Savegame): a row asks DV.tdb[324], Yes deletes the file and rebuilds
// the list, No just rebuilds it.
func TestDeleteSavegameScreen(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Savegames")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dataDir, err := filepath.Abs(testdata.EN("Data"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := filepath.Abs(testdata.EN("Savegames", "SAVEGAME.032"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	for _, n := range []int{5, 7} {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("SAVEGAME.%03d", n)), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dataDir, filepath.Join(root, "Data")); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &sessionConfig{dir: filepath.Join(root, "Data")}}
	a.menu = &ui.MenuState{Screen: ui.MenuSettings, ReturnScreen: ui.MenuMain, HoverRow: -1}

	layout := ui.BuildMenuLayout(nil, a.menu)
	var del bool
	for _, b := range layout.Buttons {
		del = del || b.ID == ui.BtnDeleteSave
	}
	if !del {
		t.Fatal("settings screen has no Delete Savegame button")
	}
	if err := a.triggerMenuButton(ui.BtnDeleteSave); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuDeleteSave || len(a.menu.SaveSlots) != 2 {
		t.Fatalf("delete screen = %v with %d rows, want 2", a.menu.Screen, len(a.menu.SaveSlots))
	}
	// Row 0 (SAVEGAME.005) asks first; No keeps it.
	a.askDeleteSave(a.menu, a.menu.SaveSlots[0])
	if a.menu.Screen != ui.MenuConfirm || a.menu.ConfirmAction != ui.ConfirmDeleteSave {
		t.Fatalf("row click: screen %v action %v", a.menu.Screen, a.menu.ConfirmAction)
	}
	if err := a.triggerMenuButton(ui.BtnNo); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuDeleteSave || len(a.menu.SaveSlots) != 2 {
		t.Fatalf("after No: %v with %d rows", a.menu.Screen, len(a.menu.SaveSlots))
	}
	// Yes deletes it and rebuilds the list.
	a.askDeleteSave(a.menu, a.menu.SaveSlots[0])
	if err := a.triggerMenuButton(ui.BtnYes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SAVEGAME.005")); !os.IsNotExist(err) {
		t.Fatalf("SAVEGAME.005 still exists (err %v)", err)
	}
	if a.menu.Screen != ui.MenuDeleteSave || len(a.menu.SaveSlots) != 1 || a.menu.SaveSlots[0].Index != 7 {
		t.Fatalf("after Yes: %v rows %+v", a.menu.Screen, a.menu.SaveSlots)
	}
	// Back returns to Settings with the original return screen.
	if err := a.triggerMenuButton(ui.BtnBack); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuSettings || a.menu.ReturnScreen != ui.MenuMain {
		t.Fatalf("after Back: %v return %v", a.menu.Screen, a.menu.ReturnScreen)
	}
}
