package main

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/ui"
)

type app struct {
	cfg    *sessionConfig
	cur    *game
	paused *game
	menu   *ui.MenuState
	ui     *ui.Renderer
	frame  *ebiten.Image
	// menuShot is -shot in menu mode (debug): write the first menu frame
	// (800x600 logical) to this PNG and exit.
	menuShot     string
	menuShotDone bool
	// packIDs are the Content packs screen's pack ids by row.
	packIDs    []string
	animStart  time.Time
	animMenu   *ui.MenuState
	animScreen ui.MenuScreenID
	scrollDrag bool
	soundDrag  int // 1-based track while dragging, zero otherwise
	outro      *videoPlayback
	runesBuf   []rune
	// net is the multiplayer connection while its menus are open; a
	// running network game owns it (game.net).
	net *netSession
	// gameFolders: the player asked for the game folder window, which
	// runs in a fresh process once this game has ended (run).
	gameFolders bool
}

func run(a *app, w, h int) {
	ebiten.SetWindowSize(w, h)
	if a.cfg != nil && a.cfg.enh.Fullscreen {
		setFullscreen(true)
	}
	ebiten.SetWindowTitle("Open Nations")
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	err := ebiten.RunGame(a)
	a.closeMedia()
	a.closeNet()
	if err != nil {
		log.Fatal(err)
	}
	if a.gameFolders {
		os.Exit(relaunch(true))
	}
}

func newMainMenu() *ui.MenuState {
	return &ui.MenuState{
		Screen:     ui.MenuMain,
		HoverRow:   -1,
		InfSize:    8,
		InfDensity: 2, // The original sets = 2
	}
}

// savesDir is the shared save folder (sessionConfig.savesDir, the user
// data directory: 4). Without one, as in tests that build a bare
// sessionConfig, it is the install's Savegames.
func (a *app) savesDir() string {
	if a.cfg != nil && a.cfg.savesDir != "" {
		return a.cfg.savesDir
	}
	if a.cfg != nil && a.cfg.dir != "" {
		cand := filepath.Join(filepath.Dir(a.cfg.dir), "Savegames")
		if info, err := os.Stat(cand); err == nil && info.IsDir() {
			return cand
		}
		return cand
	}
	return "Savegames"
}

func (a *app) scanSaveSlots(forSave bool) []ui.SaveSlot {
	dir := a.savesDir()
	var slots []ui.SaveSlot
	firstFree := -1
	for i := 0; i < 100; i++ {
		path := filepath.Join(dir, fmt.Sprintf("SAVEGAME.%03d", i))
		name, err := assets.LoadSaveName(path)
		if err != nil {
			if firstFree < 0 {
				firstFree = i
			}
			continue
		}
		slots = append(slots, ui.SaveSlot{Index: i, Name: name, Exists: true})
	}
	if forSave && firstFree >= 0 {
		slots = append([]ui.SaveSlot{{Index: firstFree, IsNew: true}}, slots...)
	}
	return slots
}

func (a *app) openPauseMenu() {
	if a.cur == nil {
		return
	}
	a.paused = a.cur
	a.ui = a.cur.uiRenderer
	a.cur = nil
	a.menu = &ui.MenuState{
		Screen:   ui.MenuPause,
		InGame:   true,
		HoverRow: -1,
		InfSize:  8,
	}
	a.netPauseFlags(a.menu)
}

func (a *app) resumeGame() {
	if a.paused == nil {
		return
	}
	a.paused.lastUpdate = time.Now()
	a.paused.openPause = false
	if a.paused.sim != nil && a.cfg != nil && a.paused.net == nil {
		// The original ("Back to game") re-arms the autosave stub 0x39.
		a.paused.sim.ResumeFromPause(a.cfg.settings.Autosave)
	}
	a.cur = a.paused
	a.paused = nil
	a.menu = nil
}

func (a *app) openLoadMenu(ret ui.MenuScreenID) {
	inGame := a.paused != nil
	a.menu = &ui.MenuState{
		Screen:       ui.MenuLoad,
		ReturnScreen: ret,
		InGame:       inGame,
		SaveSlots:    a.scanSaveSlots(false),
		SaveSelected: -1,
		HoverRow:     -1,
	}
}

// openDeleteMenu: the Settings > Delete Savegame list, the same
// SAVEGAME.000..099 rows as the load list (with flag 0).
func (a *app) openDeleteMenu(ret ui.MenuScreenID, inGame bool) {
	a.menu = &ui.MenuState{
		Screen:       ui.MenuDeleteSave,
		ReturnScreen: ret,
		InGame:       inGame,
		SaveSlots:    a.scanSaveSlots(false),
		SaveSelected: -1,
		HoverRow:     -1,
	}
}

// reopenSettings reopens the settings screen, reached from a sub screen's
// Back.
func (a *app) reopenSettings(ret ui.MenuScreenID, inGame bool) {
	st := &ui.MenuState{Screen: ui.MenuSettings, ReturnScreen: ret, InGame: inGame, HoverRow: -1}
	if a.cfg != nil {
		st.Settings, st.Enhance = a.cfg.settings, a.cfg.enh
		st.Languages, st.Language = a.cfg.languageCodes(), a.cfg.install.Lang
	}
	a.menu = st
}

// slotPath is the file a list row names (savegames\SAVEGAME.%03d).
func (a *app) slotPath(slot ui.SaveSlot) string {
	return filepath.Join(a.savesDir(), fmt.Sprintf("SAVEGAME.%03d", slot.Index))
}

// askDeleteSave: remember the row's path and ask DV.tdb[324]
// with Yes = the original and No.
func (a *app) askDeleteSave(st *ui.MenuState, slot ui.SaveSlot) {
	a.menu = &ui.MenuState{
		Screen:        ui.MenuConfirm,
		ReturnScreen:  st.ReturnScreen,
		InGame:        st.InGame,
		ConfirmAction: ui.ConfirmDeleteSave,
		DeleteSlot:    slot,
		HoverRow:      -1,
	}
}

// deleteSave: DeleteFileA on the remembered path, then the delete screen
// is rebuilt without the row.
func (a *app) deleteSave(st *ui.MenuState) {
	path := a.slotPath(st.DeleteSlot)
	err := os.Remove(path)
	if err == nil {
		err = pack.RemoveSidecar(path)
	}
	a.openDeleteMenu(st.ReturnScreen, st.InGame)
	if err != nil {
		log.Printf("game: delete %s: %v", path, err)
		a.menuNotice(a.menu, i18n.DeleteFailed, err)
		return
	}
	log.Printf("game: deleted %s", path)
}

func (a *app) openSaveMenu() {
	a.menu = &ui.MenuState{
		Screen:       ui.MenuSave,
		ReturnScreen: ui.MenuPause,
		InGame:       true,
		SaveSlots:    a.scanSaveSlots(true),
		SaveSelected: -1,
		HoverRow:     -1,
	}
}

func (a *app) openMissionSelect(campaign uint32, title string, ret ui.MenuScreenID) {
	if a.cfg == nil || campaign >= uint32(len(a.cfg.settings.Progress)) {
		return
	}
	mdb, err := assets.LoadMDB(filepath.Join(a.cfg.dir, assets.CampaignFiles[campaign]))
	if err != nil {
		if a.menu != nil {
			a.menuNotice(a.menu, i18n.CampaignLoadFailed, fmt.Errorf("%s: %w", assets.CampaignFiles[campaign], err))
		}
		return
	}
	// The original reads the ID-indexed vector built by the original.
	last := min(int64(int32(a.cfg.settings.Progress[campaign])), int64(len(mdb.Records)-1))
	names := make([]string, 0, max(0, last+1))
	ids := make([]uint32, 0, cap(names))
	for id := int64(0); id <= last; id++ {
		if r, ok := mdb.ByID(uint32(id)); ok {
			names = append(names, fmt.Sprintf("%d. %s", r.ID, r.Name))
			ids = append(ids, r.ID)
		}
	}
	a.menu = &ui.MenuState{
		Screen:          ui.MenuMissionSelect,
		ReturnScreen:    ret,
		Campaign:        campaign,
		CampaignTitle:   title,
		Missions:        names,
		MissionIDs:      ids,
		MissionSelected: -1,
		HoverRow:        -1,
	}
}

func (a *app) openBriefing(campaign uint32, rec assets.Mission, inGame bool, ret ui.MenuScreenID) {
	a.menu = &ui.MenuState{
		Screen:          ui.MenuBriefing,
		ReturnScreen:    ret,
		InGame:          inGame,
		Campaign:        campaign,
		MissionSelected: int(rec.ID),
		BriefingTitle:   rec.Name,
		BriefingBody:    rec.Briefing,
		BriefingPresent: [3]bool{
			rec.Factions[0].Present,
			rec.Factions[1].Present,
			rec.Factions[2].Present,
		},
		HoverRow: -1,
	}
	if a.cfg != nil {
		a.cfg.audio.briefing(rec.MapFile)
	}
}

func (a *app) startMenuMission(campaign, id uint32) error {
	if a.cfg == nil {
		return fmt.Errorf("missing session config")
	}
	g, err := a.cfg.startMission(campaign, id)
	if err != nil {
		return err
	}
	a.cur = g
	a.paused = nil
	a.menu = nil
	a.ui = g.uiRenderer
	return nil
}

func (a *app) loadMenuSave(slot ui.SaveSlot) error {
	if a.cfg == nil {
		return fmt.Errorf("missing session config")
	}
	path := a.slotPath(slot)
	g, err := a.cfg.loadSave(path)
	if err != nil {
		return err
	}
	a.cur = g
	a.paused = nil
	a.menu = nil
	a.ui = g.uiRenderer
	return nil
}

// quickSave is F12 (keydown 0x7B): SAVEGAME.001 under the DV.tdb[314]
// name.
func (a *app) quickSave() {
	g := a.cur
	if g == nil || g.save == nil || g.sim == nil {
		return
	}
	dir := a.savesDir()
	// The original ignores the write's result (key 0x7B): a failure is
	// only logged.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("game: quick save: %v", err)
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("SAVEGAME.%03d", quickSaveSlot))
	g.save.Name = g.label(textQuickName, ".Quick save.")
	if err := g.saveTo(path); err != nil {
		log.Printf("game: quick save %s: %v", path, err)
		return
	}
	log.Printf("game: quick save %s", path)
}

func (a *app) commitMenuSave() error {
	if a.paused == nil || a.paused.save == nil || a.menu == nil {
		return fmt.Errorf("no active game to save")
	}
	idx := a.menu.SaveSelected
	if idx < 0 || idx >= len(a.menu.SaveSlots) {
		return fmt.Errorf("no save slot selected")
	}
	slot := a.menu.SaveSlots[idx]
	// The original saves an empty name as DV.tdb[72] "No name".
	name := a.menu.SaveEditName
	if name == "" {
		name = a.paused.label(textNoName, "No name")
	}
	if len(name) > 30 {
		name = name[:30]
	}
	dir := a.savesDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf("SAVEGAME.%03d", slot.Index))
	a.paused.save.Name = name
	// The original (the save screen deferred write): back to the in-game
	// menu with no message on success; a failed write first shows
	// DV.tdb[234] in a message box (the port: the notice).
	err := a.paused.saveTo(path)
	a.menu = a.pauseMenu()
	if err != nil {
		log.Printf("game: save %s: %v", path, err)
		a.menu.Notice = a.paused.label(textSaveFailed, "Error: The game could not be saved!")
	}
	return nil
}

func (a *app) clickMenu(mx, my int) error {
	st := a.menu
	if st == nil {
		return nil
	}
	layout := ui.BuildMenuLayout(a.ui, st)
	if row := layout.ListRowAt(mx, my); row >= 0 {
		switch st.Screen {
		case ui.MenuMissionSelect:
			st.MissionSelected = row
			if a.cfg != nil && st.Campaign < uint32(len(a.cfg.settings.Progress)) && row < len(st.MissionIDs) {
				if mdb, err := assets.LoadMDB(filepath.Join(a.cfg.dir, assets.CampaignFiles[st.Campaign])); err == nil {
					if rec, ok := mdb.ByID(st.MissionIDs[row]); ok {
						a.openBriefing(st.Campaign, *rec, false, ui.MenuMissionSelect)
					}
				}
			}
		case ui.MenuLoad:
			st.SaveSelected = row
			if err := a.loadMenuSave(st.SaveSlots[row]); err != nil {
				a.menuNotice(st, loadFailedNotice(err), err)
			}
		case ui.MenuDeleteSave:
			a.askDeleteSave(st, st.SaveSlots[row])
		case ui.MenuNetSessions:
			a.netSessionRow(st, row)
		case ui.MenuNetSaves:
			st.SaveSelected = row
		case ui.MenuSave:
			st.SaveSelected = row
			st.SaveEditActive = true
			slot := st.SaveSlots[row]
			// The name prompt starts with the slot's own saved name, a
			// new slot with the empty string .
			st.SaveEditName = ""
			if !slot.IsNew {
				st.SaveEditName = slot.Name
			}
		}
		return nil
	}
	btn := layout.ButtonAt(mx, my)
	if btn == ui.BtnNone {
		return nil
	}
	// A disabled button does nothing (the port's Print keeps its notice).
	if b, ok := layout.Button(btn); ok && b.Disabled && btn != ui.BtnPrint {
		return nil
	}
	return a.triggerMenuButton(btn)
}

func (a *app) triggerMenuButton(btn ui.MenuButtonID) error {
	st := a.menu
	if st == nil {
		return nil
	}
	if a.cfg != nil && st.Screen == ui.MenuBriefing && (btn == ui.BtnBack || btn == ui.BtnOK) {
		a.cfg.audio.stopVoice()
	}
	if btn == ui.BtnGameFolders {
		a.gameFolders = true
		return nil
	}
	if btn >= ui.BtnLanguageFirst && st.Screen == ui.MenuLanguage {
		return a.pickLanguage(int(btn - ui.BtnLanguageFirst))
	}
	if isNetScreen(st.Screen) && a.netButton(st, btn) {
		return nil
	}
	if a.cfg != nil && a.packButton(st, btn) { // [enhancement] content_packs
		return nil
	}
	switch btn {
	case ui.BtnLanguage:
		a.openLanguagePicker(false)
	case ui.BtnSinglePlayer:
		a.menu = &ui.MenuState{Screen: ui.MenuSinglePlayer, ReturnScreen: ui.MenuMain, HoverRow: -1}
	case ui.BtnMultiPlayer:
		a.openNetConnect()
	case ui.BtnSettings:
		a.openSettings()
	case ui.BtnSoundSettings:
		st.Screen = ui.MenuSoundSettings
	case ui.BtnDeleteSave:
		a.openDeleteMenu(st.ReturnScreen, st.InGame)
	case ui.BtnGraphicsSettings:
		st.Screen = ui.MenuGraphicsSettings
	case ui.BtnEnhancements:
		st.Screen = ui.MenuEnhancements
	case ui.BtnControlEnhancements:
		st.Screen = ui.MenuControlEnhancements
	case ui.BtnSoundEnhancements:
		st.Screen = ui.MenuSoundEnhancements
	case ui.BtnEnhanceWide:
		st.Enhance.WideView = !st.Enhance.WideView
		a.applyEnhancements()
	case ui.BtnEnhanceScale:
		st.Enhance.Scale = st.Enhance.NextScale(ui.WideFit(screenSize()))
		a.applyEnhancements()
	case ui.BtnEnhanceUpscale:
		st.Enhance = st.Enhance.NextUpscale()
		a.applyEnhancements()
	case ui.BtnEnhanceDragPan:
		st.Enhance.DragPan = !st.Enhance.DragPan
		a.applyEnhancements()
	case ui.BtnEnhanceFullscreen:
		st.Enhance.Fullscreen = !st.Enhance.Fullscreen
		a.applyEnhancements()
	case ui.BtnControlSettings:
		st.Screen = ui.MenuControlSettings
	case ui.BtnSoundEnabled:
		st.Settings.Sound = !st.Settings.Sound
		a.applySettings()
	case ui.BtnMenuScroll:
		st.Settings.ScrollInMenu = !st.Settings.ScrollInMenu
		if a.paused != nil {
			a.paused.scrollInMenu = st.Settings.ScrollInMenu
		}
		a.applySettings()
	case ui.BtnAutosave:
		st.Settings.Autosave = (st.Settings.Autosave + 1) % 4
		a.applySettings()
	case ui.BtnResolution:
		a.setResolution()
	case ui.BtnPrint:
		a.menuNotice(st, i18n.PrintUnavailable, nil)
	case ui.BtnExitGame:
		return ebiten.Termination
	case ui.BtnLoadGame:
		a.openLoadMenu(st.Screen)
	case ui.BtnIntroduction:
		a.openMissionSelect(3, "Tutorials", ui.MenuSinglePlayer)
	case ui.BtnCampaigns:
		a.menu = &ui.MenuState{Screen: ui.MenuFaction, ReturnScreen: ui.MenuSinglePlayer, HoverRow: -1}
	case ui.BtnNeverEnding:
		a.menu = &ui.MenuState{
			Screen:       ui.MenuInfiniteSetup,
			ReturnScreen: ui.MenuSinglePlayer,
			InfSize:      8,
			InfDensity:   2,
			InfTech:      0,
			InfWealth:    0,
			HoverRow:     -1,
		}
	case ui.BtnInfSize:
		st.InfSize++
		if st.InfSize < 7 || st.InfSize > 9 {
			st.InfSize = 7
		}
	case ui.BtnInfRaw:
		st.InfDensity = (st.InfDensity + 1) % 3
	case ui.BtnInfTech:
		st.InfTech = (st.InfTech + 1) % 3
	case ui.BtnInfStock:
		st.InfWealth = (st.InfWealth + 1) % 3
	case ui.BtnFactionAmazons, ui.BtnFactionPimmons, ui.BtnFactionSajiki:
		var fid uint32
		switch btn {
		case ui.BtnFactionPimmons:
			fid = 1
		case ui.BtnFactionSajiki:
			fid = 2
		}
		if st.InfiniteMode {
			if a.cfg != nil {
				a.cfg.seed = -1
				a.cfg.density = st.InfDensity
				a.cfg.tech = st.InfTech
				a.cfg.wealth = st.InfWealth
				a.cfg.mapSize = st.InfSize
			}
			if err := a.startMenuMission(4, fid); err != nil {
				a.menuNotice(st, startFailedNotice(err), err)
			}
		} else {
			a.openMissionSelect(fid, factionNames[fid], ui.MenuFaction)
		}
	case ui.BtnResume:
		a.resumeGame()
	case ui.BtnReadMission:
		if a.paused != nil && a.cfg != nil {
			camp, id := a.paused.campaign, a.paused.missionID
			if a.paused.missionCount == 0 && a.paused.save != nil {
				camp, id = a.paused.save.Campaign, a.paused.save.Mission
			}
			var rec *assets.Mission
			if int(camp) < len(assets.CampaignFiles) {
				if mdb, err := assets.LoadMDB(filepath.Join(a.cfg.dir, assets.CampaignFiles[camp])); err == nil {
					if r, ok := mdb.ByID(id); ok {
						rec = r
					}
				}
			}
			if rec != nil {
				a.openBriefing(camp, *rec, true, ui.MenuPause)
			} else {
				a.menuNotice(st, i18n.NoBriefing, nil)
			}
		}
	case ui.BtnSaveGame:
		if a.paused != nil && a.paused.net != nil {
			a.openNetSave()
			break
		}
		a.openSaveMenu()
	case ui.BtnRestart:
		a.menu = &ui.MenuState{
			Screen:        ui.MenuConfirm,
			ReturnScreen:  ui.MenuPause,
			InGame:        true,
			ConfirmAction: ui.ConfirmRestart,
			HoverRow:      -1,
		}
	case ui.BtnEndGame:
		a.menu = &ui.MenuState{
			Screen:        ui.MenuConfirm,
			ReturnScreen:  ui.MenuPause,
			InGame:        true,
			ConfirmAction: ui.ConfirmEndGame,
			HoverRow:      -1,
		}
	case ui.BtnYes:
		if st.ConfirmAction == ui.ConfirmNetDeleteSave {
			a.netDeleteSave(st.Net.SaveID)
			break
		}
		if st.ConfirmAction == ui.ConfirmDeleteSave {
			a.deleteSave(st)
			break
		}
		if st.ConfirmAction == ui.ConfirmRestart && a.paused != nil {
			camp, id := a.paused.campaign, a.paused.missionID
			if a.paused.save != nil && a.paused.missionCount == 0 {
				camp, id = a.paused.save.Campaign, a.paused.save.Mission
			}
			if err := a.startMenuMission(camp, id); err != nil {
				a.menuNotice(st, i18n.RestartFailed, err)
			}
		} else {
			a.endGame()
		}
	case ui.BtnNo:
		if st.ConfirmAction == ui.ConfirmNetDeleteSave {
			a.openNetSaves()
			break
		}
		if st.ConfirmAction == ui.ConfirmDeleteSave {
			a.openDeleteMenu(st.ReturnScreen, st.InGame) // The original
			break
		}
		a.menu = a.pauseMenu()
	case ui.BtnOK:
		switch st.Screen {
		case ui.MenuInfiniteSetup:
			a.menu = &ui.MenuState{
				Screen:       ui.MenuFaction,
				ReturnScreen: ui.MenuInfiniteSetup,
				InfiniteMode: true,
				InfSize:      st.InfSize,
				InfDensity:   st.InfDensity,
				InfTech:      st.InfTech,
				InfWealth:    st.InfWealth,
				HoverRow:     -1,
			}
		case ui.MenuSave:
			if st.SaveEditActive {
				if err := a.commitMenuSave(); err != nil {
					log.Printf("game: save: %v", err)
					st.Notice = a.ui.Label(textSaveFailed, "Error: The game could not be saved!")
				}
			}
		case ui.MenuBriefing:
			if st.InGame {
				a.menu = a.pauseMenu()
			} else {
				if a.cfg != nil {
					a.cfg.mapSize = 0
				}
				if err := a.startMenuMission(st.Campaign, uint32(st.MissionSelected)); err != nil {
					a.menuNotice(st, startFailedNotice(err), err)
				}
			}
		}
	case ui.BtnBack:
		switch st.Screen {
		case ui.MenuSoundSettings, ui.MenuGraphicsSettings, ui.MenuControlSettings:
			st.Screen = ui.MenuSettings
		case ui.MenuEnhancements:
			st.Screen = ui.MenuGraphicsSettings
		case ui.MenuControlEnhancements:
			st.Screen = ui.MenuControlSettings
		case ui.MenuSoundEnhancements:
			st.Screen = ui.MenuSoundSettings
		case ui.MenuContentPacks:
			a.reopenSettings(st.ReturnScreen, false)
		case ui.MenuDeleteSave:
			a.reopenSettings(st.ReturnScreen, st.InGame) // The original
		case ui.MenuLanguage:
			a.reopenSettings(ui.MenuMain, false)
		case ui.MenuConfirm:
			if st.ConfirmAction == ui.ConfirmDeleteSave {
				a.openDeleteMenu(st.ReturnScreen, st.InGame)
			} else {
				a.menu = newMainMenu() // unchanged: the shared default
			}
		case ui.MenuSettings:
			a.menu = &ui.MenuState{Screen: st.ReturnScreen, InGame: st.InGame, HoverRow: -1}
		case ui.MenuSinglePlayer:
			a.menu = newMainMenu()
		case ui.MenuFaction:
			if st.InfiniteMode {
				a.menu = &ui.MenuState{
					Screen:       ui.MenuInfiniteSetup,
					ReturnScreen: ui.MenuSinglePlayer,
					InfSize:      st.InfSize,
					InfDensity:   st.InfDensity,
					InfTech:      st.InfTech,
					InfWealth:    st.InfWealth,
					HoverRow:     -1,
				}
			} else {
				a.menu = &ui.MenuState{Screen: ui.MenuSinglePlayer, ReturnScreen: ui.MenuMain, HoverRow: -1}
			}
		case ui.MenuInfiniteSetup:
			a.menu = &ui.MenuState{Screen: ui.MenuSinglePlayer, ReturnScreen: ui.MenuMain, HoverRow: -1}
		case ui.MenuMissionSelect:
			if st.Campaign == 3 {
				a.menu = &ui.MenuState{Screen: ui.MenuSinglePlayer, ReturnScreen: ui.MenuMain, HoverRow: -1}
			} else {
				a.menu = &ui.MenuState{Screen: ui.MenuFaction, ReturnScreen: ui.MenuSinglePlayer, HoverRow: -1}
			}
		case ui.MenuSave:
			if st.SaveEditActive {
				st.SaveEditActive = false
			} else {
				a.menu = a.pauseMenu()
			}
		case ui.MenuLoad:
			if st.InGame {
				a.menu = a.pauseMenu()
			} else {
				a.menu = newMainMenu()
			}
		case ui.MenuBriefing:
			if st.InGame {
				a.menu = a.pauseMenu()
			} else {
				switch {
				case st.Campaign == 3:
					a.openMissionSelect(3, "Tutorials", ui.MenuSinglePlayer)
				case st.Campaign < 3:
					a.openMissionSelect(st.Campaign, factionNames[st.Campaign], ui.MenuFaction)
				default:
					a.menu = newMainMenu()
				}
			}
		default:
			a.menu = newMainMenu()
		}
	}
	return nil
}

func (a *app) updateMenuInput() error {
	st := a.menu
	if st == nil {
		return nil
	}
	// Menu buttons are built with their screen, so the
	// animation clock restarts when a screen opens.
	if st != a.animMenu || st.Screen != a.animScreen {
		a.animMenu, a.animScreen, a.animStart = st, st.Screen, time.Now()
	}
	st.AnimSec = time.Since(a.animStart).Seconds()

	if st.Screen == ui.MenuSave && st.SaveEditActive {
		a.runesBuf = ebiten.AppendInputChars(a.runesBuf[:0])
		st.SaveEditName = appendTyped(st.SaveEditName, a.runesBuf, 30)
		if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && len(st.SaveEditName) > 0 {
			st.SaveEditName = st.SaveEditName[:len(st.SaveEditName)-1]
		}
		if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter) {
			if err := a.commitMenuSave(); err != nil {
				log.Printf("game: save: %v", err)
				st.Notice = a.ui.Label(textSaveFailed, "Error: The game could not be saved!")
			}
			return nil
		}
	}

	typing := st.Screen == ui.MenuSave && st.SaveEditActive
	if isNetScreen(st.Screen) {
		a.runesBuf = ebiten.AppendInputChars(a.runesBuf[:0])
		typing = a.netTyping(st, a.runesBuf, inpututil.IsKeyJustPressed(ebiten.KeyBackspace),
			inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter), pastePressed())
		if a.menu != st {
			return nil
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyQ) && !typing {
		return ebiten.Termination
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		a.endSoundDrag()
		if st.Screen == ui.MenuPause {
			a.resumeGame()
		} else if st.Screen != ui.MenuMain {
			return a.triggerMenuButton(ui.BtnBack)
		}
		return nil
	}
	if (inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter)) && st.Screen == ui.MenuBriefing {
		return a.triggerMenuButton(ui.BtnOK)
	}

	cx, cy := ebiten.CursorPosition()
	tr := ui.NewTransform(screenSize())
	lx, ly, inClient := tr.LogicalPoint(cx, cy)
	mx, my, inMenu := ui.MenuPoint(lx, ly)
	inMenu = inMenu && inClient
	if st.Screen == ui.MenuSoundSettings || st.Screen == ui.MenuSoundEnhancements {
		if inMenu && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
			if st.Screen == ui.MenuSoundEnhancements {
				if image.Pt(mx, my).In(ui.MasterTrack) {
					a.soundDrag = masterDrag // [enhancement] master_volume
				}
			} else {
				for i, track := range ui.SoundTracks {
					if image.Pt(mx, my).In(track) {
						a.soundDrag = i + 1
						break
					}
				}
			}
		}
		if a.soundDrag != 0 {
			if tr.Valid {
				x := int(math.Floor((float64(cx)-tr.OriginX)/tr.Scale)) - ui.MenuOriginX
				a.changeVolume(a.soundDrag-1, x)
			}
			if !ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) {
				a.endSoundDrag()
			}
			return nil
		}
	}

	layout := ui.BuildMenuLayout(a.ui, st)
	if inMenu {
		st.HoverButton = layout.ButtonAt(mx, my)
		st.HoverRow = layout.ListRowAt(mx, my)
		if a.cfg != nil && inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && (st.HoverButton != ui.BtnNone || st.HoverRow >= 0) {
			a.cfg.audio.effect(buttonSound)
		}
	} else {
		st.HoverButton = ui.BtnNone
		st.HoverRow = -1
	}

	_, wy := ebiten.Wheel()
	if wy != 0 {
		delta := -1
		if wy < 0 {
			delta = 1
		}
		if layout.Wrapped != nil {
			st.BriefingScroll = clampInt(st.BriefingScroll+delta, 0, layout.Wrapped.MaxScroll)
		} else if layout.List != nil && layout.List.RowHeight > 0 {
			vis := layout.List.Rect.Dy() / layout.List.RowHeight
			maxS := len(layout.List.Items) - vis
			if maxS < 0 {
				maxS = 0
			}
			a.setListScroll(st, clampInt(a.getListScroll(st)+delta, 0, maxS))
		}
	}

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && inMenu {
		if layout.Wrapped != nil && image.Pt(mx, my).In(layout.Wrapped.ThumbTrack) {
			a.scrollDrag = true
		} else if layout.List != nil && image.Pt(mx, my).In(layout.List.ThumbTrack) {
			a.scrollDrag = true
		}
	}
	if a.scrollDrag {
		if ebiten.IsMouseButtonPressed(ebiten.MouseButtonLeft) && inMenu {
			if layout.Wrapped != nil {
				st.BriefingScroll = ui.ScrollFromTrack(my, layout.Wrapped.ThumbTrack, layout.Wrapped.MaxScroll)
			} else if layout.List != nil && layout.List.RowHeight > 0 {
				vis := layout.List.Rect.Dy() / layout.List.RowHeight
				maxS := len(layout.List.Items) - vis
				if maxS < 0 {
					maxS = 0
				}
				a.setListScroll(st, ui.ScrollFromTrack(my, layout.List.ThumbTrack, maxS))
			}
		} else {
			a.scrollDrag = false
		}
		return nil
	}

	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) && inMenu {
		return a.clickMenu(mx, my)
	}
	return nil
}

func (a *app) getListScroll(st *ui.MenuState) int {
	if st.Screen == ui.MenuMissionSelect {
		return st.MissionScroll
	}
	return st.SaveScroll
}

func (a *app) setListScroll(st *ui.MenuState, v int) {
	if st.Screen == ui.MenuMissionSelect {
		st.MissionScroll = v
	} else {
		st.SaveScroll = v
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (a *app) Update() error {
	if a.menuShotDone || a.gameFolders {
		return ebiten.Termination
	}
	if a.outro != nil {
		return a.updateOutro()
	}
	a.toggleFullscreen()
	if a.cfg != nil {
		mode := musicMenu
		if a.cur != nil {
			mode = musicGame
		}
		a.cfg.audio.update(mode, time.Now())
	}
	if a.paused != nil && a.paused.net != nil {
		a.paused.netBackground() // the others wait for this peer's turns
		if n := a.paused.net; n.notice != "" && a.menu != nil && a.menu.Screen == ui.MenuPause {
			a.menu.Notice = n.notice // a save's outcome (B.11)
		}
	}
	if a.cur != nil && a.cur.net != nil {
		a.cur.net.notice = "" // shown in the HUD
	}
	if a.cur == nil && a.net != nil {
		a.pollNet()
	}
	if a.cur != nil {
		if err := a.cur.Update(); err != nil {
			return err
		}
		if a.cur.quickSave {
			a.cur.quickSave = false
			a.quickSave()
		}
		if a.cur.openPause {
			a.cur.openPause = false
			if a.cfg != nil {
				a.cfg.audio.stopVoice()
			}
			a.openPauseMenu()
			return nil
		}
		if tr := a.cur.next; tr != nil {
			a.cur.next = nil
			if a.cur.net != nil {
				a.cur.netLeave() // the player's part is over; the others go on
				tr.unlock = 0
			}
			a.unlockCampaignMission(tr.campaign, tr.unlock)
			a.ui = a.cur.uiRenderer
			faction := a.cur.player
			a.cur = nil
			if a.cfg != nil {
				a.cfg.audio.stopVoice()
			}
			switch tr.action {
			case endMenu:
				a.menu = newMainMenu()
			case endOutro:
				a.startOutro(faction)
				if tr.campaign == 4 {
					a.menu.Notice = "" // never-ending game: no campaign to complete
				}
			case endBriefing:
				mdb, err := assets.LoadMDB(filepath.Join(a.cfg.dir, assets.CampaignFiles[tr.campaign]))
				if err != nil {
					log.Printf("game: briefing load %s: %v", assets.CampaignFiles[tr.campaign], err)
					a.menu = newMainMenu()
					return nil
				}
				rec, ok := mdb.ByID(tr.id)
				if !ok {
					log.Printf("game: briefing %s #%d not found", assets.CampaignFiles[tr.campaign], tr.id)
					a.menu = newMainMenu()
					return nil
				}
				a.openBriefing(tr.campaign, *rec, false, ui.MenuMissionSelect)
			}
		}
		return nil
	}
	if a.menu != nil {
		if ebiten.CursorMode() != ebiten.CursorModeVisible {
			ebiten.SetCursorMode(ebiten.CursorModeVisible)
		}
		return a.updateMenuInput()
	}
	return nil
}

func (a *app) Draw(screen *ebiten.Image) {
	if a.outro != nil {
		a.outro.draw(screen)
		return
	}
	if a.cur != nil {
		a.cur.Draw(screen)
		return
	}
	if a.menu == nil || a.ui == nil {
		return
	}
	if a.frame == nil {
		a.frame = ebiten.NewImage(ui.LogicalWidth, ui.LogicalHeight)
	}
	a.ui.DrawMenuScreen(a.frame, a.menu)
	if a.menuShot != "" && !a.menuShotDone {
		a.menuShotDone = true
		if err := writePNG(a.menuShot, a.frame); err != nil {
			log.Printf("shot: %v", err)
		}
	}
	tr := ui.NewTransform(screen.Bounds().Dx(), screen.Bounds().Dy())
	screen.Fill(color.Black)
	if tr.Valid {
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
		if a.cfg != nil && a.cfg.enh.WideView && tr.Scale != math.Trunc(tr.Scale) {
			op.Filter = ebiten.FilterLinear // [enhancement] wide_view: fractional native scale
		}
		op.GeoM.Scale(tr.Scale, tr.Scale)
		op.GeoM.Translate(tr.OriginX, tr.OriginY)
		screen.DrawImage(a.frame, op)
	}
}

func (a *app) Layout(outsideW, outsideH int) (int, int) {
	return deviceLayout(outsideW, outsideH, a.cfg != nil && a.cfg.enh.WideView)
}

// screenW/screenH are the last Layout size: the screen the frame is drawn
// on, in the units of ebiten.CursorPosition. ebiten.WindowSize() is not a
// substitute: it reports the requested size until the window manager's
// first resize event, so a tiling compositor that sizes the window itself
// left the mouse mapped to the wrong size until a manual resize.
var screenW, screenH int

func setScreenSize(w, h int) { screenW, screenH = w, h }

// screenSize is the size input maps the cursor against; before the first
// Layout it falls back to the window size.
func screenSize() (int, int) {
	if screenW <= 0 || screenH <= 0 {
		return ebiten.WindowSize()
	}
	return screenW, screenH
}
