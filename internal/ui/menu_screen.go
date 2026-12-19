package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/i18n"
)

// Menu canvas geometry (800x600 screens centred inside the 1024x768 logical
// frame so sprite art and bitmap fonts stay pixel-sharp).
const (
	MenuWidth   = 800
	MenuHeight  = 600
	MenuOriginX = (LogicalWidth - MenuWidth) / 2
	MenuOriginY = (LogicalHeight - MenuHeight) / 2
)

// MenuPoint converts 1024x768 logical coordinates into 800x600 menu canvas
// coordinates.
func MenuPoint(lx, ly int) (int, int, bool) {
	mx, my := lx-MenuOriginX, ly-MenuOriginY
	if mx < 0 || my < 0 || mx >= MenuWidth || my >= MenuHeight {
		return 0, 0, false
	}
	return mx, my, true
}

var (
	// Win32 COLORREF (0x00BBGGRR) constants.
	menuColorNormal  = colorRef(0x00345060)
	menuColorHeading = colorRef(0x00FC5060)
	menuColorHover   = colorRef(0x000000FF)
	menuColorDim     = color.RGBA{R: 0x70, G: 0x68, B: 0x58, A: 0xFF}
)

// MenuScreenID identifies which 800x600 menu or briefing screen is active.
type MenuScreenID int

const (
	MenuMain MenuScreenID = iota
	MenuSinglePlayer
	MenuFaction
	MenuMissionSelect
	MenuInfiniteSetup
	MenuPause
	MenuConfirm
	MenuLoad
	MenuSave
	MenuBriefing
	MenuSettings
	MenuSoundSettings
	MenuGraphicsSettings
	MenuControlSettings
	MenuDeleteSave // Settings > Delete Savegame
	// MenuEnhancements is the port's Graphics > Enhancements
	// screen; the original has no such screen.
	MenuEnhancements
	// MenuControlEnhancements is the port's Control > Enhancements
	// screen: the input enhancements, kept apart from the original's
	// Control buttons like the graphics ones.
	MenuControlEnhancements
	// MenuSoundEnhancements is the port's Sound > Enhancements
	// screen: the master volume.
	MenuSoundEnhancements
	// MenuContentPacks is the port's Settings > Content packs
	// screen.
	MenuContentPacks
	// MenuLanguage is the port's language picker; the original
	// has no such screen.
	MenuLanguage
	// The port's multiplayer screens, replacing the DirectPlay
	// connection, session and nation screens (A.4).
	MenuNetConnect
	MenuNetSessions
	MenuNetCreate
	MenuNetLobby
	// MenuNetSave is the in-game name prompt of a server-side save,
	// MenuNetSaves the session screen's list of the server's saves
	// (B.11); the original cannot save a network game.
	MenuNetSave
	MenuNetSaves
)

// MenuButtonID identifies an interactive control on a menu or briefing screen.
type MenuButtonID int

const (
	BtnNone MenuButtonID = iota
	BtnSinglePlayer
	BtnMultiPlayer
	BtnLoadGame
	BtnSettings
	BtnExitGame
	BtnIntroduction
	BtnCampaigns
	BtnNeverEnding
	BtnBack
	BtnOK
	BtnPrint
	BtnFactionAmazons
	BtnFactionPimmons
	BtnFactionSajiki
	BtnInfSize
	BtnInfRaw
	BtnInfTech
	BtnInfStock
	BtnResume
	BtnReadMission
	BtnSaveGame
	BtnRestart
	BtnEndGame
	BtnYes
	BtnNo
	BtnSoundSettings
	BtnDeleteSave
	BtnGraphicsSettings
	BtnControlSettings
	BtnSoundEnabled
	BtnResolution
	BtnMenuScroll
	BtnAutosave
	// Multiplayer screens (menu_net.go).
	BtnNetServer
	BtnNetSecret
	BtnNetName
	BtnNetConnect
	BtnNetSearch
	BtnNetNew
	BtnNetSessionName
	BtnNetPlayers
	BtnNetFaction0 // + faction 0..2
	BtnNetFaction1
	BtnNetFaction2
	BtnNetReady
	BtnNetStart
	BtnNetShowSecret // the secret edit box's Show / Hide toggle
	BtnNetPaste      // the server and secret edit boxes' Paste button
	// Server-side saves (B.11): the save name field, the session
	// screen's Load game, the saves list's Load and Delete, and a resume
	// lobby's per-faction AI / wait toggle (+ faction 0..2).
	BtnNetSaveName
	BtnNetSaves
	BtnNetLoad
	BtnNetDelete
	BtnNetSeat0
	BtnNetSeat1
	BtnNetSeat2
	// Enhancements (port addition): Graphics > Enhancements,
	// Control > Enhancements and their toggles.
	BtnEnhancements
	BtnControlEnhancements
	BtnSoundEnhancements
	BtnEnhanceWide
	BtnEnhanceScale
	BtnEnhanceUpscale
	BtnEnhanceFullscreen
	BtnEnhanceDragPan
	// BtnLanguage opens the language picker from Settings (port addition).
	BtnLanguage
	// BtnGameFolders (language picker) opens the game folder window.
	BtnGameFolders
	// BtnLanguageFirst + i picks MenuState.Languages[i]; keep it last.
	BtnLanguageFirst
)

// SaveSlot describes one entry in the Save/Load list.
type SaveSlot struct {
	Index  int
	Name   string
	IsNew  bool
	Exists bool
}

// MenuConfirmAction distinguishes the original's confirmation prompts.
type MenuConfirmAction int

const (
	ConfirmEndGame MenuConfirmAction = iota
	ConfirmRestart
	ConfirmDeleteSave // DV.tdb[324]
	// ConfirmNetDeleteSave deletes a server-side save (B.11), with the
	// same prompt.
	ConfirmNetDeleteSave
)

// MenuState holds all presentation inputs for building and drawing an 800x600
// front-end menu, pause menu, save/load screen, or briefing screen.
type MenuState struct {
	Screen MenuScreenID
	// ReturnScreen is where MenuLoad / MenuConfirm / MenuBriefing return on Back/No.
	ReturnScreen MenuScreenID
	InGame       bool // true when opened from pause (!= 0)
	// NetGame: the in-game menu of a network game (no load or restart;
	// saving only when NetSave: the server keeps saves, B.11).
	NetGame bool
	NetSave bool

	// Languages are the valid installs' codes (assets.Install.Lang), in
	// picker order; Language is the current one. Settings shows its
	// Language button only with more than one, and never in game.
	// LanguageRequired is the first-run picker: no Back button.
	Languages        []string
	Language         string
	LanguageRequired bool
	InfiniteMode     bool // true when MenuFaction starts Never-ending game vs Campaign

	// Mission select / briefing fields.
	Campaign         uint32
	CampaignTitle    string
	Missions         []string
	MissionIDs       []uint32 // record IDs corresponding to the mission list rows
	MissionScroll    int
	MissionSelected  int
	BriefingTitle    string
	BriefingBody     string
	BriefingPresent  [3]bool
	BriefingScroll   int
	BriefingMaxLines int // updated from WrapLines when building layout
	Settings         assets.Settings
	// Enhance is the enhancement set the Enhancements screen edits.
	Enhance enhance.Set
	// Content packs screen: the rows, the first shown, the selected row
	// (-1 none), the set's problems and the Packs folder.
	Packs        []PackRow
	PackFirst    int
	PackSelected int
	PackErrors   string
	PacksDir     string

	// Never-ending parameters: Size 7..9, Density/Tech/Wealth 0..2.
	InfSize    int
	InfDensity int
	InfTech    int
	InfWealth  int

	// Pause confirmation action.
	ConfirmAction MenuConfirmAction

	// Save / Load list.
	SaveSlots      []SaveSlot
	SaveScroll     int
	SaveSelected   int
	SaveEditActive bool
	SaveEditName   string
	// DeleteSlot is the row the original picked (path) while the
	// ConfirmDeleteSave box is open.
	DeleteSlot SaveSlot

	// Net is the multiplayer screens' state.
	Net NetMenu

	HoverButton MenuButtonID
	HoverRow    int     // -1 when none
	AnimSec     float64 // seconds since this screen opened
	Notice      string
}

// menuAnimStepMS is the menu buttons' frame period: the pump advances a
// frame once GetTickCount is more than 50 ms past the last step, and
// GetTickCount moves in 15.625 ms steps, so a frame lasts 62.5 ms.
const menuAnimStepMS = 62.5

// MenuButton is a clickable text/region control on the 800x600 menu canvas.
type MenuButton struct {
	ID       MenuButtonID
	Rect     image.Rectangle
	Label    string
	FontSize int // 18, 14, or 7
	Align    Horizontal
	Disabled bool
	// Selected draws the label in the heading colour (the player's own
	// faction in the lobby).
	Selected bool
}

// MenuSprite is a mainmenu.gd sprite placement at (X, Y) in 800x600 coords.
type MenuSprite struct {
	Name  string
	Frame int
	X, Y  int
}

// MenuLabel is a static text box on the 800x600 canvas.
type MenuLabel struct {
	Rect     image.Rectangle
	Text     string
	FontSize int
	Align    Horizontal
	Color    color.RGBA
	// Wrap draws a wrapped-text widget instead: WrapLines for
	// the rect's width, left aligned from its top-left corner.
	Wrap bool
}

// MenuList is a scrollable list box on the 800x600 canvas.
type MenuList struct {
	Rect       image.Rectangle
	Items      []string
	Scroll     int
	Selected   int
	RowHeight  int
	Centered   bool
	ThumbTrack image.Rectangle
}

// MenuWrapped is a scrollable wrapped text area.
type MenuWrapped struct {
	Rect       image.Rectangle
	Lines      []string
	Step       int
	Scroll     int
	MaxScroll  int
	ThumbTrack image.Rectangle
}

// MenuInput is the save-name entry box (INPUT1 widget).
type MenuInput struct {
	Prompt string
	Text   string
	Sprite MenuSprite
	Rect   image.Rectangle
}

// MenuLayout is the resolved 800x600 geometry and content of the active screen.
type MenuLayout struct {
	Background string
	Sprites    []MenuSprite
	Labels     []MenuLabel
	Buttons    []MenuButton
	List       *MenuList
	Wrapped    *MenuWrapped
	Input      *MenuInput
	Notice     string
}

// BuildMenuLayout constructs the declarative 800x600 layout for st using r's
// DV.tdb labels and fonts. Safe with r == nil (falls back to English defaults).
func BuildMenuLayout(r *Renderer, st *MenuState) MenuLayout {
	if st == nil {
		return MenuLayout{Background: "MAINMENU"}
	}
	tdb := func(id uint32, fallback string) string {
		if r != nil {
			if s, ok := r.labels.Text(id); ok && s != "" {
				return s
			}
		}
		return fallback
	}

	out := MenuLayout{Background: "MAINMENU", Notice: st.Notice}
	switch st.Screen {
	case MenuMain:
		out.Buttons = []MenuButton{
			{ID: BtnSinglePlayer, Rect: image.Rect(230, 255, 565, 294), Label: tdb(65, "Single-player mode"), FontSize: 18, Align: AlignCenter},
			{ID: BtnMultiPlayer, Rect: image.Rect(230, 295, 565, 334), Label: tdb(66, "Multi-player mode"), FontSize: 18, Align: AlignCenter},
			{ID: BtnLoadGame, Rect: image.Rect(230, 350, 565, 389), Label: tdb(67, "Load game"), FontSize: 18, Align: AlignCenter},
			{ID: BtnSettings, Rect: image.Rect(230, 390, 565, 429), Label: tdb(68, "Settings"), FontSize: 18, Align: AlignCenter},
			{ID: BtnExitGame, Rect: image.Rect(230, 450, 565, 490), Label: tdb(247, "Exit game"), FontSize: 18, Align: AlignCenter},
		}

	case MenuSinglePlayer:
		out.Labels = []MenuLabel{
			{Rect: image.Rect(230, 270, 565, 299), Text: tdb(185, "Select mode"), FontSize: 18, Align: AlignCenter, Color: menuColorHeading},
		}
		out.Buttons = []MenuButton{
			{ID: BtnIntroduction, Rect: image.Rect(230, 320, 565, 359), Label: tdb(251, "Introduction"), FontSize: 14, Align: AlignCenter},
			{ID: BtnCampaigns, Rect: image.Rect(230, 360, 565, 399), Label: tdb(186, "Campaigns"), FontSize: 14, Align: AlignCenter},
			{ID: BtnNeverEnding, Rect: image.Rect(230, 400, 565, 440), Label: tdb(187, "Never-ending game"), FontSize: 14, Align: AlignCenter},
			{ID: BtnBack, Rect: image.Rect(340, 460, 460, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
		}

	case MenuFaction:
		out.Background = "RASSENWAHL"
		out.Sprites = append(out.Sprites, MenuSprite{Name: "WAEHLEVOLK", Frame: 0, X: 227, Y: 56})
		type raceBtn struct {
			id     MenuButtonID
			sprite string
			plate  string
			sx, sy int
			sw, sh int
			px, py int
		}
		races := []raceBtn{
			{BtnFactionAmazons, "AZ", "AMAZONEN", 350, 110, 121, 362, 270, 460},
			{BtnFactionPimmons, "PI", "PIMONS", 58, 153, 205, 341, 95, 499},
			{BtnFactionSajiki, "SA_B", "SAJIKI", 486, 100, 271, 323, 535, 495},
		}
		for _, rb := range races {
			frameCount := 1
			if r != nil && r.menuSprites != nil {
				if fc := len(r.menuSprites.frames[rb.sprite]); fc > 0 {
					frameCount = fc
				}
			}
			// Every multi-frame button loops, hovered or not: the menu pump
			// steps the button's frame whenever 50 ms have passed since the
			// screen was built, and the draw shows that frame.
			frame := int(st.AnimSec*1000/menuAnimStepMS) % frameCount
			out.Sprites = append(out.Sprites, MenuSprite{Name: rb.sprite, Frame: frame, X: rb.sx, Y: rb.sy})
			if st.HoverButton == rb.id {
				out.Sprites = append(out.Sprites, MenuSprite{Name: rb.plate, Frame: 0, X: rb.px, Y: rb.py})
			}
			// The original sizes the button to the sprite's content box (p3-p1 x
			// p4-p2); sw/sh are the English mainmenu.gd sizes, used only without
			// the archive. The German SA_B is 346x393, not 271x323.
			sw, sh := rb.sw, rb.sh
			if r != nil && r.menuSprites != nil {
				if img := r.menuSprites.Image(rb.sprite, 0); img != nil {
					sw, sh = img.Bounds().Dx(), img.Bounds().Dy()
				}
			}
			out.Buttons = append(out.Buttons, MenuButton{
				ID:   rb.id,
				Rect: image.Rect(rb.sx, rb.sy, rb.sx+sw, rb.sy+sh),
			})
		}
		out.Buttons = append(out.Buttons, MenuButton{
			ID: BtnBack, Rect: image.Rect(340, 522, 460, 540), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter,
		})

	case MenuMissionSelect:
		title := tdb(196, "Select mission")
		if st.CampaignTitle != "" {
			title = st.CampaignTitle + ": " + title
		}
		out.Labels = []MenuLabel{
			{Rect: image.Rect(230, 270, 565, 299), Text: title, FontSize: 14, Align: AlignCenter, Color: menuColorHeading},
		}
		out.List = &MenuList{
			Rect:       image.Rect(220, 330, 580, 450),
			Items:      st.Missions,
			Scroll:     st.MissionScroll,
			Selected:   st.MissionSelected,
			RowHeight:  16,
			ThumbTrack: image.Rect(584, 330, 616, 450),
		}
		out.Buttons = []MenuButton{
			{ID: BtnBack, Rect: image.Rect(345, 470, 455, 490), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
		}

	case MenuInfiniteSetup:
		sizeText := map[int]string{7: tdb(294, "Small"), 8: tdb(295, "Medium"), 9: tdb(296, "Large")}[st.InfSize]
		if sizeText == "" {
			sizeText = tdb(295, "Medium")
		}
		rawText := []string{tdb(297, "Little"), tdb(295, "Medium"), tdb(298, "Much")}[clamp012(st.InfDensity)]
		techText := []string{tdb(299, "Low"), tdb(295, "Medium"), tdb(300, "High")}[clamp012(st.InfTech)]
		stockText := []string{tdb(299, "Low"), tdb(295, "Medium"), tdb(300, "High")}[clamp012(st.InfWealth)]
		out.Labels = []MenuLabel{
			{Rect: image.Rect(230, 255, 565, 285), Text: tdb(293, "World parameter"), FontSize: 18, Align: AlignCenter, Color: menuColorHeading},
			{Rect: image.Rect(230, 320, 480, 350), Text: tdb(301, "Size of world:"), FontSize: 14, Align: AlignLeft, Color: menuColorNormal},
			{Rect: image.Rect(230, 350, 480, 380), Text: tdb(302, "Raw material:"), FontSize: 14, Align: AlignLeft, Color: menuColorNormal},
			{Rect: image.Rect(230, 380, 480, 410), Text: tdb(303, "Techlevel:"), FontSize: 14, Align: AlignLeft, Color: menuColorNormal},
			{Rect: image.Rect(230, 410, 480, 440), Text: tdb(304, "Stock:"), FontSize: 14, Align: AlignLeft, Color: menuColorNormal},
		}
		out.Buttons = []MenuButton{
			{ID: BtnInfSize, Rect: image.Rect(485, 320, 575, 348), Label: sizeText, FontSize: 14, Align: AlignCenter},
			{ID: BtnInfRaw, Rect: image.Rect(485, 350, 575, 378), Label: rawText, FontSize: 14, Align: AlignCenter},
			{ID: BtnInfTech, Rect: image.Rect(485, 380, 575, 408), Label: techText, FontSize: 14, Align: AlignCenter},
			{ID: BtnInfStock, Rect: image.Rect(485, 410, 575, 438), Label: stockText, FontSize: 14, Align: AlignCenter},
			{ID: BtnBack, Rect: image.Rect(230, 470, 370, 500), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
			{ID: BtnOK, Rect: image.Rect(410, 470, 570, 500), Label: tdb(181, "OK"), FontSize: 14, Align: AlignCenter},
		}

	case MenuPause:
		out.Buttons = []MenuButton{
			{ID: BtnReadMission, Rect: image.Rect(230, 245, 565, 274), Label: tdb(243, "Read mission"), FontSize: 14, Align: AlignCenter},
			{ID: BtnSaveGame, Rect: image.Rect(230, 290, 565, 320), Label: tdb(71, "Save game"), FontSize: 14, Align: AlignCenter, Disabled: st.NetGame && !st.NetSave},
			{ID: BtnLoadGame, Rect: image.Rect(230, 320, 565, 350), Label: tdb(67, "Load game"), FontSize: 14, Align: AlignCenter, Disabled: st.NetGame},
			{ID: BtnSettings, Rect: image.Rect(230, 350, 565, 380), Label: tdb(68, "Settings"), FontSize: 14, Align: AlignCenter},
			{ID: BtnRestart, Rect: image.Rect(230, 395, 565, 425), Label: tdb(317, "Restart mission"), FontSize: 14, Align: AlignCenter, Disabled: st.NetGame},
			{ID: BtnResume, Rect: image.Rect(230, 425, 565, 455), Label: tdb(70, "Back to game"), FontSize: 14, Align: AlignCenter},
			{ID: BtnEndGame, Rect: image.Rect(230, 470, 565, 500), Label: tdb(69, "End game"), FontSize: 14, Align: AlignCenter},
		}

	case MenuConfirm:
		prompt := tdb(203, "Are you sure you want to end the game?")
		switch st.ConfirmAction {
		case ConfirmRestart:
			prompt = tdb(316, "Are you sure that you want to restart the mission?")
		case ConfirmDeleteSave, ConfirmNetDeleteSave:
			prompt = tdb(324, "Do you really want to delete this Savegame?")
		}
		// The original puts [203] / [316] in a wrapped-text widget at
		// (250,270)..(575,399), dv18pt, colour 0x345060.
		label := MenuLabel{Rect: image.Rect(250, 270, 575, 399), Text: prompt, FontSize: 18, Color: menuColorNormal, Wrap: true}
		if st.ConfirmAction == ConfirmDeleteSave || st.ConfirmAction == ConfirmNetDeleteSave {
			label = MenuLabel{Rect: image.Rect(230, 270, 565, 360), Text: prompt, FontSize: 14, Align: AlignCenter, Color: menuColorHeading}
		}
		out.Labels = []MenuLabel{label}
		out.Buttons = []MenuButton{
			{ID: BtnYes, Rect: image.Rect(260, 420, 370, 470), Label: tdb(204, "Yes"), FontSize: 14, Align: AlignCenter},
			{ID: BtnNo, Rect: image.Rect(410, 420, 550, 470), Label: tdb(205, "No"), FontSize: 14, Align: AlignCenter},
		}

	case MenuLoad, MenuSave, MenuDeleteSave:
		heading := tdb(67, "Load game")
		if st.Screen == MenuSave {
			heading = tdb(71, "Save game")
		} else if st.Screen == MenuDeleteSave {
			heading = tdb(323, "Delete Savegame")
		}
		out.Labels = []MenuLabel{
			{Rect: image.Rect(230, 270, 565, 299), Text: heading, FontSize: 18, Align: AlignCenter, Color: menuColorHeading},
		}
		items := make([]string, len(st.SaveSlots))
		for i, slot := range st.SaveSlots {
			if slot.IsNew {
				items[i] = tdb(77, "New save game")
			} else {
				items[i] = fmt.Sprintf("SAVEGAME.%03d  %s", slot.Index, slot.Name)
			}
		}
		listRect := image.Rect(265, 320, 550, 465)
		if st.Screen == MenuSave && st.SaveEditActive {
			listRect = image.Rect(265, 315, 550, 415)
			out.Input = &MenuInput{
				Prompt: tdb(73, "Name of game?"),
				Text:   st.SaveEditName,
				Sprite: MenuSprite{Name: "INPUT1", Frame: 0, X: 227, Y: 418},
				Rect:   image.Rect(256, 430, 556, 470),
			}
			out.Buttons = append(out.Buttons,
				MenuButton{ID: BtnOK, Rect: image.Rect(240, 475, 360, 498), Label: tdb(181, "OK"), FontSize: 14, Align: AlignCenter},
				MenuButton{ID: BtnBack, Rect: image.Rect(420, 475, 540, 498), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
			)
		} else {
			out.Buttons = append(out.Buttons,
				MenuButton{ID: BtnBack, Rect: image.Rect(340, 470, 460, 490), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
			)
		}
		out.List = &MenuList{
			Rect:       listRect,
			Items:      items,
			Scroll:     st.SaveScroll,
			Selected:   st.SaveSelected,
			RowHeight:  16,
			ThumbTrack: image.Rect(556, listRect.Min.Y, 588, listRect.Max.Y),
		}

	case MenuBriefing:
		out.Background = "BRIEFINGSCREEN"
		if st.BriefingPresent[0] {
			out.Sprites = append(out.Sprites, MenuSprite{Name: "AMABRIEF", Frame: 0, X: 344, Y: 20})
		}
		if st.BriefingPresent[1] {
			out.Sprites = append(out.Sprites, MenuSprite{Name: "PIMBRIEF", Frame: 0, X: 138, Y: 70})
		}
		if st.BriefingPresent[2] {
			out.Sprites = append(out.Sprites, MenuSprite{Name: "SABRIEF", Frame: 0, X: 511, Y: 55})
		}
		out.Labels = []MenuLabel{
			{Rect: image.Rect(230, 220, 565, 240), Text: st.BriefingTitle, FontSize: 14, Align: AlignCenter, Color: menuColorHeading},
		}
		bodyRect := image.Rect(220, 260, 580, 450)
		var lines []string
		step := 14
		if r != nil && r.small != nil {
			lines, step = r.small.WrapLines(strings.ReplaceAll(strings.TrimSpace(st.BriefingBody), "\r", ""), bodyRect.Dx()+1)
			if step <= 0 {
				step = 14
			}
		} else {
			for _, p := range strings.Split(strings.TrimSpace(st.BriefingBody), "\n") {
				lines = append(lines, p)
			}
		}
		visLines := bodyRect.Dy() / step
		if visLines < 1 {
			visLines = 1
		}
		maxScroll := len(lines) - visLines
		if maxScroll < 0 {
			maxScroll = 0
		}
		scroll := st.BriefingScroll
		if scroll > maxScroll {
			scroll = maxScroll
		}
		if scroll < 0 {
			scroll = 0
		}
		st.BriefingMaxLines = maxScroll
		out.Wrapped = &MenuWrapped{
			Rect:       bodyRect,
			Lines:      lines,
			Step:       step,
			Scroll:     scroll,
			MaxScroll:  maxScroll,
			ThumbTrack: image.Rect(672, 258, 702, 454),
		}
		out.Buttons = []MenuButton{
			{ID: BtnBack, Rect: image.Rect(220, 470, 340, 490), Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter},
			{ID: BtnPrint, Rect: image.Rect(340, 470, 460, 490), Label: tdb(282, "Print"), FontSize: 14, Align: AlignCenter, Disabled: true},
			{ID: BtnOK, Rect: image.Rect(460, 470, 580, 490), Label: tdb(181, "OK"), FontSize: 14, Align: AlignCenter},
		}
	case MenuSettings, MenuSoundSettings, MenuGraphicsSettings, MenuControlSettings, MenuEnhancements,
		MenuControlEnhancements, MenuSoundEnhancements, MenuContentPacks:
		buildSettingsMenu(&out, st, tdb, r.TextLang())

	case MenuNetConnect, MenuNetSessions, MenuNetCreate, MenuNetLobby, MenuNetSave, MenuNetSaves:
		buildNetMenu(r, &out, st, tdb)

	case MenuLanguage:
		// Port addition: one button per valid install, named in its own
		// language, laid out like the single-player screen's buttons; Back
		// unless it is the first run.
		lang := r.TextLang()
		out.Labels = []MenuLabel{{Rect: image.Rect(230, 250, 565, 279), Text: i18n.Text(lang, i18n.Language),
			FontSize: 18, Align: AlignCenter, Color: menuColorHeading}}
		for i, code := range st.Languages {
			y := 320 + 40*i
			out.Buttons = append(out.Buttons, MenuButton{ID: BtnLanguageFirst + MenuButtonID(i),
				Rect: image.Rect(230, y, 565, y+39), Label: i18n.Name(code), FontSize: 18, Align: AlignCenter})
		}
		// Port addition: the game folder window, where the player adds or
		// removes installs (a fresh run of the program).
		out.Buttons = append(out.Buttons, MenuButton{ID: BtnGameFolders, Rect: image.Rect(230, 445, 565, 475),
			Label: i18n.Text(lang, i18n.SetupTitle) + " ...", FontSize: 14, Align: AlignCenter})
		if !st.LanguageRequired {
			out.Buttons = append(out.Buttons, MenuButton{ID: BtnBack, Rect: image.Rect(340, 500, 460, 530),
				Label: tdb(75, "Back"), FontSize: 14, Align: AlignCenter})
		}
	}
	return out
}

// Button returns the layout's button id.
func (l MenuLayout) Button(id MenuButtonID) (MenuButton, bool) {
	for _, b := range l.Buttons {
		if b.ID == id {
			return b, true
		}
	}
	return MenuButton{}, false
}

// ButtonAt returns the hovered MenuButtonID at (mx, my) on the 800x600 canvas.
func (l MenuLayout) ButtonAt(mx, my int) MenuButtonID {
	pt := image.Pt(mx, my)
	for _, b := range l.Buttons {
		if pt.In(b.Rect) {
			return b.ID
		}
	}
	return BtnNone
}

// ListRowAt returns the clicked/hovered item index in l.List at (mx, my), or -1.
func (l MenuLayout) ListRowAt(mx, my int) int {
	if l.List == nil || !image.Pt(mx, my).In(l.List.Rect) || l.List.RowHeight <= 0 {
		return -1
	}
	row := l.List.Scroll + (my-l.List.Rect.Min.Y)/l.List.RowHeight
	if row < 0 || row >= len(l.List.Items) {
		return -1
	}
	return row
}

// ScrollFromTrack maps a Y click/drag inside track onto 0..maxScroll.
func ScrollFromTrack(my int, track image.Rectangle, maxScroll int) int {
	if maxScroll <= 0 || track.Dy() <= 36 {
		return 0
	}
	span := track.Dy() - 36
	pos := my - track.Min.Y - 18
	if pos < 0 {
		pos = 0
	}
	if pos > span {
		pos = span
	}
	return (pos*maxScroll + span/2) / span
}

func clamp012(v int) int {
	if v < 0 {
		return 0
	}
	if v > 2 {
		return 2
	}
	return v
}

func (r *Renderer) menuFont(size int) *FontRenderer {
	switch size {
	case 18:
		if r.large != nil {
			return r.large
		}
	case 14:
		if r.medium != nil {
			return r.medium
		}
	}
	if size <= 8 && r.small != nil {
		return r.small
	}
	if r.title != nil {
		return r.title
	}
	return r.small
}

func (r *Renderer) drawMenuSprite(dst *ebiten.Image, name string, frame, x, y int) {
	if r == nil || r.menuSprites == nil {
		return
	}
	img := r.menuSprites.Image(name, frame)
	if img == nil {
		return
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(MenuOriginX+x), float64(MenuOriginY+y))
	dst.DrawImage(img, op)
}

func (r *Renderer) drawMenuThumb(dst *ebiten.Image, track image.Rectangle, scroll, maxScroll int) {
	if maxScroll <= 0 || track.Empty() {
		return
	}
	span := track.Dy() - 36
	if span < 0 {
		span = 0
	}
	ty := track.Min.Y + (scroll*span)/maxScroll
	if r != nil && r.menuSprites != nil && r.menuSprites.Image("SCHIEBERING-SOUND0", 0) != nil {
		r.drawMenuSprite(dst, "SCHIEBERING-SOUND0", 0, track.Min.X, ty)
		return
	}
	vector.DrawFilledRect(dst, float32(MenuOriginX+track.Min.X), float32(MenuOriginY+ty), 28, 36, menuColorNormal, false)
}

func menuButtonColor(b MenuButton, hovered bool) color.RGBA {
	if b.Disabled {
		return menuColorDim
	}
	if b.Selected {
		return menuColorHeading
	}
	if hovered {
		return menuColorHover
	}
	return menuColorNormal
}

func menuListRowColor(idx, selected, hover int) color.RGBA {
	if idx == selected {
		return menuColorHeading
	}
	if idx == hover {
		return menuColorHover
	}
	return menuColorNormal
}

// DrawMenuScreen renders st's 800x600 artwork, labels, buttons, lists, and
// wrapped briefing text centred inside the 1024x768 dst frame.
func (r *Renderer) DrawMenuScreen(dst *ebiten.Image, st *MenuState) {
	if dst == nil || st == nil {
		return
	}
	dst.Fill(color.Black)
	layout := BuildMenuLayout(r, st)
	if r == nil {
		return
	}

	if layout.Background != "" {
		r.drawMenuSprite(dst, layout.Background, 0, 0, 0)
	}
	if r.menuSprites == nil {
		vector.DrawFilledRect(dst, float32(MenuOriginX), float32(MenuOriginY), MenuWidth, MenuHeight, color.RGBA{R: 210, G: 192, B: 162, A: 255}, false)
	}
	for _, sp := range layout.Sprites {
		r.drawMenuSprite(dst, sp.Name, sp.Frame, sp.X, sp.Y)
	}
	for _, lb := range layout.Labels {
		if lb.Text == "" {
			continue
		}
		if f := r.menuFont(lb.FontSize); f != nil && lb.Wrap {
			f.DrawWrapped(dst, lb.Text, MenuOriginX+lb.Rect.Min.X, MenuOriginY+lb.Rect.Min.Y,
				MenuOriginX+lb.Rect.Max.X, lb.Color)
		} else if f != nil {
			f.DrawBox(dst, lb.Text, MenuOriginX+lb.Rect.Min.X, MenuOriginY+lb.Rect.Min.Y,
				MenuOriginX+lb.Rect.Max.X, MenuOriginY+lb.Rect.Max.Y, lb.Align, AlignMiddle, lb.Color)
		}
	}
	if layout.Wrapped != nil {
		wr := layout.Wrapped
		if f := r.small; f != nil {
			vis := wr.Rect.Dy() / wr.Step
			for i := 0; i < vis && wr.Scroll+i < len(wr.Lines); i++ {
				f.Draw(dst, wr.Lines[wr.Scroll+i], MenuOriginX+wr.Rect.Min.X, MenuOriginY+wr.Rect.Min.Y+i*wr.Step, menuColorNormal)
			}
		}
		r.drawMenuThumb(dst, wr.ThumbTrack, wr.Scroll, wr.MaxScroll)
	}
	if lst := layout.List; lst != nil {
		if f := r.small; f != nil && lst.RowHeight > 0 {
			vis := lst.Rect.Dy() / lst.RowHeight
			maxScroll := len(lst.Items) - vis
			if maxScroll < 0 {
				maxScroll = 0
			}
			for i := 0; i < vis && lst.Scroll+i < len(lst.Items); i++ {
				idx := lst.Scroll + i
				ry0 := MenuOriginY + lst.Rect.Min.Y + i*lst.RowHeight
				ry1 := ry0 + lst.RowHeight - 1
				rx0, rx1 := MenuOriginX+lst.Rect.Min.X, MenuOriginX+lst.Rect.Max.X
				c := menuListRowColor(idx, lst.Selected, st.HoverRow)
				f.DrawBox(dst, lst.Items[idx], rx0+4, ry0, rx1-4, ry1, AlignLeft, AlignMiddle, c)
			}
			r.drawMenuThumb(dst, lst.ThumbTrack, lst.Scroll, maxScroll)
		}
	}
	if inp := layout.Input; inp != nil {
		if inp.Sprite.Name != "" {
			r.drawMenuSprite(dst, inp.Sprite.Name, inp.Sprite.Frame, inp.Sprite.X, inp.Sprite.Y)
		}
		if f := r.small; f != nil {
			f.DrawBox(dst, inp.Prompt, MenuOriginX+inp.Rect.Min.X, MenuOriginY+inp.Rect.Min.Y-16,
				MenuOriginX+inp.Rect.Max.X, MenuOriginY+inp.Rect.Min.Y-2, AlignLeft, AlignMiddle, menuColorHeading)
			f.DrawField(dst, inp.Text, r.caret.caret(), MenuOriginX+inp.Rect.Min.X, MenuOriginY+inp.Rect.Min.Y,
				MenuOriginX+inp.Rect.Max.X, MenuOriginY+inp.Rect.Max.Y, AlignLeft, AlignMiddle, menuColorNormal)
		}
	}
	for _, b := range layout.Buttons {
		if b.Label == "" {
			continue
		}
		c := menuButtonColor(b, st.HoverButton == b.ID)
		if f := r.menuFont(b.FontSize); f != nil {
			f.DrawBox(dst, b.Label, MenuOriginX+b.Rect.Min.X, MenuOriginY+b.Rect.Min.Y,
				MenuOriginX+b.Rect.Max.X, MenuOriginY+b.Rect.Max.Y, b.Align, AlignMiddle, c)
		}
	}
	if layout.Notice != "" {
		if f := r.small; f != nil {
			f.DrawBox(dst, layout.Notice, MenuOriginX+180, MenuOriginY+548, MenuOriginX+620, MenuOriginY+572, AlignCenter, AlignMiddle, menuColorHover)
		}
	}
}
