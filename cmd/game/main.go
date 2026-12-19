// Command game opens a window showing a save with the GPU viewport renderer.
//
// The renderer follows the original engine's terrain pipeline: only visible
// cells are drawn, as four-vertex textured quads, and transitions come from a
// terrain-type-keyed 2x2 blend cache. The whole board is never precomposed, so
// panning and zooming do not load chunks.
//
// Controls: arrows / WASD alias pan, screen-edge scroll, +/- or wheel zoom,
// left click/drag selects, right click routes commands, Q debug-quits.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
	"github.com/Yeti47/open-nations/internal/version"
)

type game struct {
	layout      ui.Layout
	cursors     [6]gameCursor
	audio       *gameAudio
	soundPlayed map[uint16]effectCue
	// weapons and weaponSounds: an armed building's shot sound (content
	// packs, building weapons), cached per faction and weapon.
	weapons         *assets.WDB
	weaponSounds    map[[2]int32]int
	scrollInMenu    bool
	renderer        *gfx.Renderer
	ambience        *ambience
	uiRenderer      *ui.Renderer
	objectSprites   *engine.ObjectSprites
	minimap         *ebiten.Image
	minimapBase     *ui.MinimapBase
	minimapOpts     ui.MinimapOptions
	minimapDirty    bool
	minimapTick     uint32
	minimapGrab     ui.MinimapGrab
	pressedMMToggle int
	pressedMMRight  bool
	zoomSlider      ui.ZoomSlider
	save            *assets.Savegame
	odb             *assets.ODB
	packs           *pack.Result // the session's content packs
	props           []engine.SpriteAt
	impacts         []projectileImpact
	flights         map[uint64]bool
	sim             *sim.World
	player          int
	buildItems      []ui.BuildItem
	place           *placement              // the placement mode
	patrolMode      bool                    // patrol waypoint mode
	patrolAdded     int                     // waypoints clicked in this mode
	wildLook        map[uint16]wildState    // last drawn display set and frame of resource objects (syncWild)
	buildLook       map[uint16]buildingLook // last drawn set and stage of buildings (syncBuildings)
	buildStock      [5]uint32
	hasBuildStock   bool
	cityStats       *ui.CityStats
	depot           *ui.Depot
	residents       *ui.Residents
	motivation      *ui.Motivation
	training        *ui.Training
	production      *ui.Production
	overview        *ui.BuildingOverview
	diplomacy       *ui.Diplomacy
	// diplomacyTab is the selected diplomacy tab (-1 initially,
	// kept across panels).
	diplomacyTab int
	unitInfo     *ui.UnitInfo
	groupInfo    *ui.GroupInfo
	buildingInfo *ui.BuildingInfo
	// info is the local faction's DV.idb; research and history panels and
	// their selection globals (-1 initially).
	info        *assets.InfoTable
	research    *ui.ResearchView
	history     *ui.HistoryView
	researchSel int32
	// panelPosted is the last panel event the original posted
	// (postPanelEvent); nil after a command opens a panel.
	panelPosted any
	historySel  int32
	listHover   int
	// listIndex is the panel list the hover and clicks refer to (the
	// trade route has two).
	listIndex  int
	tradeRoute ui.TradeRouteView
	fog        bool
	cheatInput [cheatBufferSize]byte

	selection []assets.Entity
	menu      []ui.MenuEntry
	panel     ui.PanelID
	listRow   int // the list's first shown row (ui.ListGrid)
	gold      goldCounter
	notice    string
	// messages is the local player's sink and message list; msgEpoch
	// starts its millisecond clock.
	messages *ui.MessageLog
	msgEpoch time.Time
	// endText is event 0x3C's message box text (missionEnd); once set
	// the simulation stops.
	endText      string
	endResult    int
	campaign     uint32
	missionID    uint32
	missionCount int
	next         *transition
	openPause    bool
	keyPaused    bool // the Pause key's freeze (without the menu)
	quickSave    bool // F12 pressed: the app writes SAVEGAME.001
	dvText       *assets.TextTable
	// net is the network part of a network game (netgame.go), nil in
	// single player.
	net *netGame

	leftDown, rightDown            bool
	dragX0, dragY0, dragX1, dragY1 int
	rightX0, rightY0               int
	pressedCommand                 int
	pressedBuild                   int
	pressedPager                   int
	pressedRoot                    int
	pressedList                    int // list row index, or -1
	pressedScroll                  int // -1/+1 list scroll arrow, or 0
	pressedResearch                int // 1 start, 2 stop, or 0
	pressedTrainItem               int // training item index, or -1
	pressedTrainOrder              int // training queue index, or -1
	pressedDiplomacy               *ui.DiplomacyWidget
	pressedRoute                   *ui.TradeRouteWidget
	pressedListIndex               int // listIndex of pressedList
	// market is the open sale/purchase event (0x34 / 0x33); sellView and
	// buyView keep each panel's globals and widget state.
	market             *ui.Market
	sellView, buyView  ui.MarketView
	pressedMarket      *ui.MarketWidget
	statsSlider        ui.PercentSlider
	depotSlider        ui.PercentSlider
	pressedDepotConv   bool
	residentCycle      map[int]int  // the original's per-slot cycle (custom slots included)
	pressedResident    int          // panel-9 item index, or -1
	pressedResRight    int          // panel-9 city-view right-clicked item index, or -1
	pressedGroup       int          // panel-2 left-pressed icon index + 1, or 0
	cityList           *ui.CityList // the side panel's city listbox (citylist.go)
	cityHover          int          // hovered city row, -1 for none
	pressedCity        int          // left-pressed city row + 1, or 0
	pressedBubble      *uint32      // left-pressed status bubble's argument
	pressedCityScroll  int          // left-pressed list arrow (-1 up, +1 down)
	pressedGroupRight  int          // panel-2 right-pressed icon index + 1, or 0
	pressedUnitBtn     *ui.UnitButton
	pressedBuildingBtn *ui.BuildingButton
	rename             *ui.RenameDialog
	renameBuildingID   uint16
	renamePressedOK    bool
	runesBuf           []rune
	groups             [10][]uint16
	groupBucket        [10]int
	lastGroup          int // 1-based last recalled group; 0 = none
	hoverCommand       int
	hoverBuild         int
	lastLeftUp         time.Time
	lastClickID        uint16
	lastClickValid     bool

	// Camera: world pixels at the screen centre.
	camX, camY  float64
	zoom        float64
	speed       float64
	scrollVX    int
	scrollVY    int
	scrollTimer float64
	pan         dragPan // [enhancement] drag_pan

	debug    bool
	shot     string
	shotDone bool
	saveOut  string
	autopan  bool
	autodiag bool

	waterOverride int
	start         time.Time

	lastUpdate time.Time
	lastLog    time.Time
	frame      *ebiten.Image
	transform  ui.Transform
	// baseLayout is the chosen 800/1024 layout; layout is the wide view
	// instead while that enhancement is on and the window fits
	// (syncLayout). mapHi is the wide view's window-resolution map.
	baseLayout ui.Layout
	enh        enhance.Set
	mapHi      *ebiten.Image
	mouseX     int
	mouseY     int
	mouseIn    bool
}

// clockStepMS is the -clockstep flag: see sim.World.SetClockStep.
var clockStepMS = sim.ClockStepMS

func main() {
	var installFlags stringList
	flag.Var(&installFlags, "install", "the original game's install folder (holding Bin and Data); repeat for more languages. Replaces the stored game folders and the default original/ folders for this run")
	installsDir := flag.String("installs", "", "folder with one original game install per language (<dir>/en, <dir>/de); default: original/ next to the program, in the user data folder and in the working directory")
	setupFlag := flag.Bool("setup", false, "open the game folder window first")
	langFlag := flag.String("lang", "", "language of the install to use (en, de, ...); default: the stored choice")
	savesFlag := flag.String("saves", "", "save folder (default: <user data dir>/open-nations/Savegames, shared by every language)")
	tilesPath := flag.String("tiles", "", "debug: a Data directory's .os file; uses that directory without install checks")
	savePath := flag.String("save", "", "savegame to render")
	missionFlag := flag.String("mission", "", "start a mission (<campaign>/<id>, e.g. amazons/0 or 1/4)")
	seedFlag := flag.Int("seed", -1, "mission terrain seed (-1 = time-based)")
	techFlag := flag.Int("tech", 0, "infinite-game tech level (0..2)")
	wealthFlag := flag.Int("wealth", 0, "infinite-game wealth level (0..2)")
	densityFlag := flag.Int("density", 0, "seed -1 resource density (0..2)")
	tx0 := flag.Int("tx0", -1, "focused tile X (-1 = centre on the explored area)")
	ty0 := flag.Int("ty0", -1, "focused tile Y (-1 = centre on the explored area)")
	dvmPath := flag.String("dvm", "", "fallback mission map (.dvm) when the save has no entity records")
	odbPath := flag.String("odb", "", "object table (dv.odb); default <data>/dv.odb")
	factionFlag := flag.String("faction", "", "UI faction: Amazons, Pimons or Sajiki (default: infer from save)")
	live := flag.Bool("live", true, "draw the save's live entities instead of the mission layout")
	fog := flag.Bool("fog", true, "apply the save's fog of war (visible / explored / unseen)")
	viewW := flag.Int("w", 0, "window width (0 = logical width)")
	viewH := flag.Int("h", 0, "window height (0 = logical height)")
	interfaceWidth := flag.Int("interface", 0, "logical in-game interface width (800 or 1024; 0 reads settings)")
	settingsFile := flag.String("settings", "", "an.cfg path (default: user config directory)")
	noAudio := flag.Bool("no-audio", false, "disable playback for this run")
	cursorExe := flag.String("cursor-exe", "", "AN.exe for original cursors (default: ../Bin/AN.exe relative to game data)")
	zoomFlag := flag.Float64("zoom", 1, "initial zoom (original S/64 range 0.25..1.0)")
	speedFlag := flag.Float64("speed", 900, "debug autopan speed in screen pixels/second")
	debugFlag := flag.Bool("debug", false, "show renderer statistics and the port's debug status line")
	shot := flag.String("shot", "", "render one frame to this PNG and exit")
	saveOut := flag.String("saveout", "", "debug: save the state to this path when -shot renders its frame (F12 is the quick save, SAVEGAME.001)")
	selectIDs := flag.String("select", "", "debug: select entity ids (comma separated) before drawing")
	moveX := flag.Int("movex", -1, "debug: order selected units to this tile x")
	moveY := flag.Int("movey", -1, "debug: order selected units to this tile y")
	simTime := flag.Float64("simtime", 0, "debug: advance the simulation this many seconds before drawing")
	flag.Float64Var(&clockStepMS, "clockstep", sim.ClockStepMS, "host clock step in ms the scheduler quantises to (the original reads GetTickCount: 15.625 on Windows 10/11, so ticks are 109.4/62.5/31.25 ms at F5/F6/F7); 0 = ideal 95/47/23 ms")
	buildMenu := flag.Bool("buildmenu", false, "debug: open the building panel before drawing")
	commandFlag := flag.Int("command", -1, "debug: route this context-menu command (0..14) before drawing")
	autopan := flag.Bool("autopan", false, "debug: pan right automatically")
	autodiag := flag.Bool("autodiag", false, "debug: pan diagonally automatically")
	waterFrame := flag.Int("waterframe", -1, "debug: force water animation frame 0..3 (-1 = animate)")
	animTime := flag.Float64("animtime", 0, "debug: start the unit/water animation clock this many seconds in")
	packsFlag := flag.String("packs", "", "content packs for this run, in order: a,b or off; default: the stored list")
	packsDirFlag := flag.String("packsdir", "", "content pack folder (default: <user data dir>/open-nations/Packs)")
	enhanceFlag := flag.String("enhance", "", "opt-in enhancements for this run: wide, upscale, scale=0..3, off; default: the stored choice")
	versionFlag := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *versionFlag {
		fmt.Println("open-nations", version.String())
		return
	}
	settings, settingsPath := readGameSettings(*settingsFile)
	portPath := portSettingsPath(settingsPath)
	var install assets.Install
	var installs []assets.Install
	askLang := false
	if *tilesPath != "" {
		d := dirOf(*tilesPath)
		install = assets.Install{Root: filepath.Dir(d), Data: d, Bin: filepath.Join(d, "..", "Bin")}
	} else {
		// 2/3: list the installs that pass the checks, then -lang, the
		// stored choice, or the only one.
		port := loadPortSettings(portPath)
		src := installSourcesFor(installFlags, *installsDir, port)
		valid, rejected := usableInstalls(scanInstalls(src))
		for _, r := range rejected {
			log.Printf("game: install %s not used: %v", r.Root, r.Err)
		}
		if len(valid) == 0 || *setupFlag {
			// The game folder window runs as its own Ebiten game, so a
			// start goes through a fresh run of this program.
			if len(valid) == 0 {
				fmt.Fprint(os.Stderr, "game: "+noInstallMessage(src, rejected))
			}
			if src.explicit && !*setupFlag || *shot != "" {
				os.Exit(1)
			}
			lang := port.Language
			if lang == "" {
				lang = systemLanguage()
			}
			start, err := runSetup(portPath, lang)
			if err != nil {
				log.Printf("game: %v", err)
			}
			if !start {
				if len(valid) == 0 {
					os.Exit(1)
				}
				os.Exit(0)
			}
			os.Exit(relaunch(false))
		}
		for _, v := range valid {
			for _, w := range v.Warnings {
				log.Printf("game: install %q: %s", v.Lang, w)
			}
		}
		var cerr error
		install, askLang, cerr = chooseInstall(valid, *langFlag, port.Language)
		if cerr != nil {
			log.Fatalf("game: %v", cerr)
		}
		installs = valid
	}
	dir := install.Data
	savesDir := *savesFlag
	if savesDir == "" {
		savesDir = defaultSavesDir()
	}
	if *interfaceWidth == 0 {
		*interfaceWidth = 1024
		if settings.Width == 800 && settings.Height == 600 {
			*interfaceWidth = 800
		}
	}
	layout, err := ui.LayoutForWidth(*interfaceWidth)
	if err != nil {
		log.Fatal(err)
	}
	fixedWindow := *viewW != 0 || *viewH != 0
	if *viewW == 0 {
		*viewW = layout.Width()
	}
	if *viewH == 0 {
		*viewH = layout.Height()
	}

	if *savePath != "" && *missionFlag != "" {
		fmt.Fprintln(os.Stderr, "game: pass at most one of -save or -mission (omit both for main menu)")
		flag.Usage()
		os.Exit(2)
	}

	exe := *cursorExe
	if exe == "" {
		exe = install.Exe()
	}
	cursors, cursorErr := assets.LoadCursors(exe)
	if cursorErr != nil && (*cursorExe != "" || !os.IsNotExist(cursorErr)) {
		log.Printf("game: original cursors unavailable: %v", cursorErr)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		log.Fatalf("game: %v", err)
	}
	cfg := &sessionConfig{
		layout: layout, cursors: makeGameCursors(cursors),
		settings: settings, settingsPath: settingsPath, fixedWindow: fixedWindow,
		dir: dir, glob: glob, odbPath: *odbPath, packsDir: *packsDirFlag,
		install: install, installs: installs, savesDir: savesDir, portPath: portPath, port: loadPortSettings(portPath),
		fog: *fog, debug: *debugFlag, live: *live,
		zoom: *zoomFlag, saveOut: *saveOut, faction: *factionFlag, dvmPath: *dvmPath,
		seed: *seedFlag, tech: *techFlag, wealth: *wealthFlag, density: *densityFlag,
	}
	cfg.enh = cfg.port.Enhancements.Valid()
	if *enhanceFlag != "" {
		if cfg.enh, err = enhance.Parse(*enhanceFlag, cfg.enh); err != nil {
			log.Fatalf("game: %v", err)
		}
	}
	if cfg.packsDir == "" {
		cfg.packsDir = defaultPacksDir()
	}
	cfg.packsOverride = parsePacksFlag(*packsFlag) // [enhancement] content_packs
	cfg.loadTables()
	if !*noAudio && *shot == "" {
		cfg.setAudio(newGameAudio(dir, settings))
	}

	if *missionFlag == "" && *savePath == "" {
		menuUI, err := cfg.newUIRenderer("Amazons")
		if err != nil {
			log.Fatalf("game: %v", err)
		}
		a := &app{cfg: cfg, ui: menuUI, menuShot: *shot}
		if askLang {
			a.openLanguagePicker(true) // first run: the intro follows the pick
		} else if *shot != "" {
			a.menu = newMainMenu() // the shot skips the intro video
		} else {
			a.startIntro()
		}
		run(a, *viewW, *viewH)
		return
	}

	if askLang {
		log.Printf("game: several installs (%s) and no stored choice; using %q (-lang chooses)", installCodes(installs), install.Lang)
	}
	var g *game
	if *missionFlag != "" {
		camp, id, perr := parseMission(*missionFlag)
		if perr != nil {
			log.Fatalf("game: %v", perr)
		}
		g, err = cfg.startMission(camp, id)
	} else {
		g, err = cfg.loadSave(*savePath)
	}
	if err != nil {
		log.Fatalf("game: %v", err)
	}
	if *tx0 >= 0 && *ty0 >= 0 {
		ctx, cty := float64(*tx0), float64(*ty0)
		g.camX = (cty - ctx) * gfx.TileStepX
		g.camY = (ctx + cty) * gfx.TileStepY
	}
	g.shot = *shot
	g.autopan = *autopan
	g.autodiag = *autodiag
	g.waterOverride = *waterFrame
	g.start = time.Now().Add(-time.Duration(*animTime * float64(time.Second)))
	if *selectIDs != "" {
		var sel []assets.Entity
		for _, f := range strings.Split(*selectIDs, ",") {
			id, err := strconv.Atoi(strings.TrimSpace(f))
			if e, ok := g.save.EntityByID(uint16(id)); err == nil && id >= 0 && ok {
				sel = append(sel, e)
			} else {
				log.Printf("game: entity %q not found", f)
			}
		}
		g.setSelection(sel)
	}
	if *moveX >= 0 && *moveY >= 0 {
		if n := g.orderMove(*moveX, *moveY); n == 0 {
			log.Printf("game: no unit could move to (%d,%d)", *moveX, *moveY)
		}
	}
	// -simtime advances the whole simulation (scheduler ring and moves).
	for t := 0.0; t < *simTime; t += 0.05 {
		g.sim.Update(0.05)
		g.syncSim()
	}
	if *buildMenu {
		g.routeCommand(ui.CommandBuildings)
	}
	if *commandFlag >= 0 {
		g.routeCommand(ui.Command(*commandFlag))
	}
	if g.speed = *speedFlag; g.speed <= 0 {
		g.speed = 900
	}
	fmt.Printf("game: %d cells, %s UI, %s\n", g.save.N*g.save.N, factionNames[g.player], g.renderer.AtlasStats())
	run(&app{cfg: cfg, cur: g}, *viewW, *viewH)
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "."
}

func (g *game) Update() error {
	now := time.Now()
	dt := 1.0 / 60
	if !g.lastUpdate.IsZero() {
		dt = now.Sub(g.lastUpdate).Seconds()
		if dt > 0.1 {
			dt = 0.1
		} else if dt <= 0 {
			dt = 1.0 / 60
		}
	}
	g.lastUpdate = now
	g.syncLayout()
	g.messages.Expire(g.msgClock(now))

	elapsed := now.Sub(g.start).Seconds()
	if g.waterOverride >= 0 {
		g.renderer.SetWaterFrame(g.waterOverride)
	} else {
		g.renderer.SetWaterFrame(int(elapsed))
	}
	g.renderer.SetAnimationClock(elapsed)

	if inpututil.IsKeyJustPressed(ebiten.KeyQ) && g.rename == nil { // debug convenience, not an original binding
		return ebiten.Termination
	}
	if g.shotDone {
		return ebiten.Termination
	}

	g.updateInput(now, dt)
	g.updateCursor()
	if g.net != nil {
		// A network game runs on behind the end box and the Pause key's
		// notice: the turns come from the server (netgame.go).
		g.netAdvance(now, dt)
	} else if g.sim != nil && g.endText == "" && !g.keyPaused {
		g.sim.Update(dt)
		g.syncSim()
		if tick := g.sim.GameTicks(); tick != g.minimapTick {
			g.minimapTick = tick
			g.minimapDirty = true
		}
	}
	if g.minimapDirty {
		g.refreshMinimap()
		g.minimapDirty = false
	}
	if g.debug && now.Sub(g.lastLog) >= time.Second {
		g.lastLog = now
		log.Printf("fps %.1f tps %.1f  %s", ebiten.ActualFPS(), ebiten.ActualTPS(), g.renderer.Stats())
	}
	return nil
}

func (g *game) Draw(screen *ebiten.Image) {
	// A session started or resumed from the menu is drawn once before its
	// first Update: apply the layout here too, or that frame shows the
	// base layout and the view jumps on the next one.
	g.syncLayout()
	if g.frame == nil {
		g.frame = ebiten.NewImage(g.layout.Width(), g.layout.Height())
	}
	if g.layout.Wide() {
		g.frame.Clear() // [enhancement] wide_view: the map is underneath
	} else {
		g.frame.Fill(color.Black)
	}
	mapFrame := g.frame.SubImage(image.Rect(0, 0, g.layout.MapWidth(), g.layout.Height())).(*ebiten.Image)
	mapDst, mapZoom := g.mapTarget(mapFrame)
	selectedIDs := make([]uint16, len(g.selection))
	for i, e := range g.selection {
		selectedIDs[i] = e.ID
	}
	g.renderer.SetSelected(selectedIDs)
	g.renderer.Draw(mapDst, g.save, g.props, g.camX, g.camY, mapZoom)
	overlays := g.projectileOverlays()
	if ghost, ok := g.placementGhost(); ok {
		overlays = append(overlays, ghost)
	}
	if len(overlays) != 0 {
		g.renderer.DrawOverlay(mapDst, g.save, overlays, g.camX, g.camY, mapZoom)
	}
	if g.leftDown && g.place == nil {
		// draws into the viewport's DC, so the frame is clipped to the
		// map.
		if edges, ok := ui.SelectionFrame(g.dragX0, g.dragY0, g.dragX1, g.dragY1); ok {
			for _, r := range edges {
				if r = r.Intersect(mapFrame.Bounds()); !r.Empty() {
					mapFrame.SubImage(r).(*ebiten.Image).Fill(ui.SelectionFrameColor)
				}
			}
		}
	}
	// The original steps the side panel's gold counter once per drawn frame.
	now := time.Now()
	if gold, ok := localGold(g.save, g.player); ok {
		g.gold.setTarget(gold)
	}
	g.gold.step(now)
	v := g.view()
	v.Gold = g.gold.view(now)
	g.uiRenderer.Draw(g.frame, v)

	if g.debug {
		msg := fmt.Sprintf("open-nations  zoom %.2fx  cam %.0f,%.0f  %s",
			g.zoom, g.camX, g.camY, g.renderer.Stats())
		ebitenutil.DebugPrint(mapFrame, msg)
	}
	g.drawCursor()

	// Scale the selected logical client uniformly instead of
	// letting the host resolution change UI hit boxes.
	tr := g.layout.Transform(screen.Bounds().Dx(), screen.Bounds().Dy())
	screen.Fill(color.Black)
	if tr.Valid {
		if mapDst != mapFrame {
			op := &ebiten.DrawImageOptions{} // [enhancement] wide_view
			op.GeoM.Translate(tr.OriginX, tr.OriginY)
			screen.DrawImage(mapDst, op)
		}
		op := &ebiten.DrawImageOptions{Filter: frameFilter(g.layout, tr.Scale)}
		op.GeoM.Scale(tr.Scale, tr.Scale)
		op.GeoM.Translate(tr.OriginX, tr.OriginY)
		screen.DrawImage(g.frame, op)
	}

	if g.shot != "" && !g.shotDone {
		g.saveShot(screen)
	}
}

// writePNG writes an ebiten image to a PNG file (debug -shot).
func writePNG(path string, src *ebiten.Image) error {
	b := src.Bounds()
	pix := make([]byte, b.Dx()*b.Dy()*4)
	src.ReadPixels(pix)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = png.Encode(f, &image.NRGBA{Pix: pix, Stride: b.Dx() * 4, Rect: image.Rect(0, 0, b.Dx(), b.Dy())})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (g *game) saveShot(screen *ebiten.Image) {
	if err := writePNG(g.shot, screen); err != nil {
		log.Printf("shot: %v", err)
		g.shotDone = true
		return
	}
	if g.saveOut != "" {
		// Debug: -saveout with -shot writes the state the frame shows.
		if err := g.saveTo(g.saveOut); err != nil {
			log.Printf("saveout: %v", err)
		}
	}
	g.shotDone = true
}

func (g *game) Layout(outsideW, outsideH int) (int, int) {
	return deviceLayout(outsideW, outsideH, g.enh.WideView)
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
