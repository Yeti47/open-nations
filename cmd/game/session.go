package main

import (
	"fmt"
	"log"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/enhance"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/script"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

type sessionConfig struct {
	layout       ui.Layout
	cursors      [6]gameCursor
	settings     assets.Settings
	settingsPath string
	fixedWindow  bool
	audio        *gameAudio
	dir          string // the install's Data directory
	install      assets.Install
	installs     []assets.Install // every valid install, for the picker
	savesDir     string           // shared player saves (user data dir)
	portPath     string           // port.json, the port's own settings
	port         portSettings     // its contents
	odb          *assets.ODB
	glob         *assets.GlobalTiles
	fog          bool
	debug        bool
	live         bool
	zoom         float64
	saveOut      string
	faction      string
	dvmPath      string
	seed         int
	tech         int
	wealth       int
	density      int // 0..2
	mapSize      int // 7..9 when > 0 for seed -1 maps
	// enh is the effective enhancement set: port.json's, overridden by
	// -enhance for this run.
	enh enhance.Set
	// Content packs: packsDir is the Packs folder, packsOverride the
	// -packs list for this run (nil: port.json's), odbPath the -odb
	// debug table; tables are the merged tables every session reads
	// (loadTables) and packErr why the set is refused.
	packsDir      string
	packsOverride []string
	odbPath       string
	tables        *pack.Result
	packErr       error
	// scripts are the packs' sim scripts (nil without), loaded with the
	// tables; saveScripts is the script state of the save being loaded
	// (its sidecar), taken by the next bindWorld. [enhancement] sim_scripts
	scripts     *script.Program
	saveScripts []byte
}

func (c *sessionConfig) loadSave(path string) (*game, error) {
	c.ensureTables()
	if err := c.packsReady(); err != nil {
		return nil, err
	}
	ext, err := c.checkSavePacks(path)
	if err != nil {
		return nil, err
	}
	sg, err := assets.LoadSavegameODB(path, c.odb)
	if err != nil {
		return nil, err
	}
	if err := ext.Apply(sg); err != nil {
		return nil, err
	}
	if ext != nil {
		c.saveScripts = ext.Scripts
	}
	defer func() { c.saveScripts = nil }()
	sg.RoleTable = c.odb // roles for the props before the World binds the tables
	player, faction, err := resolveFaction(sg, c.faction)
	if err != nil {
		return nil, err
	}
	g, err := c.newGame(sg, nil, player, faction)
	if err != nil {
		return nil, err
	}
	fmt.Printf("%s: %d live entities, %d sprites\n", path, len(sg.LiveEntities()), len(g.props))
	return g, nil
}

// loadProps is the map's object sprites for a save.
func (c *sessionConfig) loadProps(sg *assets.Savegame) ([]engine.SpriteAt, error) {
	var props []engine.SpriteAt
	var err error
	if c.live {
		if len(sg.LiveEntities()) != 0 {
			sprites, serr := c.newObjectSprites()
			if serr != nil {
				return nil, serr
			}
			props = sprites.SaveProps(sg, false) // visibility can change during play
		}
	}
	if len(props) == 0 && c.dvmPath != "" {
		props, err = engine.LoadProps(c.dir, c.dvmPath)
		if err != nil {
			return nil, err
		}
	}
	return props, nil
}

func (c *sessionConfig) newGame(sg *assets.Savegame, w *sim.World, player int, faction string) (*game, error) {
	c.ensureTables()
	props, err := c.loadProps(sg)
	if err != nil {
		return nil, err
	}

	objectSprites, err := c.newObjectSprites()
	if err != nil {
		return nil, fmt.Errorf("UI object sprites: %w", err)
	}
	uiRenderer, err := c.newUIRenderer(faction)
	if err != nil {
		return nil, fmt.Errorf("UI: %w", err)
	}
	infoTable := c.factionInfo(factionIndex(faction))
	minimapBase := ui.BuildMinimapBase(c.glob, ui.MinimapSize)
	minimapOpts := ui.DefaultMinimapOptions(c.fog)
	renderer := gfx.NewRenderer(c.glob)
	renderer.SetFog(c.fog)
	if err := renderer.LoadWaterSets(c.dir); err != nil {
		log.Printf("game: water animation: %v (using frame-0 water and generated blends)", err)
	}
	renderer.Prewarm(sg)
	var marks [3]engine.SpriteAt
	for i := range marks {
		if sp, ok := objectSprites.Sprite(gfx.BorderMarkLayer, gfx.BorderMarkSlot+i, 0, 0); ok {
			marks[i] = sp
		}
	}
	renderer.SetBorderMarks(marks)

	// A loaded game starts on the saved camera cell (session globals +0x10
	// +0x24/+0x28) with no sub-tile scroll; that cell's terrain vertex is on the
	// view centre. Saves without one fall back to the seen area.
	ctx, cty := float64(sg.CameraX), float64(sg.CameraY)
	if sg.CameraX <= 0 && sg.CameraY <= 0 || sg.CameraX >= sg.N || sg.CameraY >= sg.N {
		fx, fy, fw, fh := sg.Focus()
		ctx = float64(fx) + float64(fw)/2
		cty = float64(fy) + float64(fh)/2
	}
	if int32(player) != sg.LocalFaction {
		// A network player other than the reference starts on its own city or City founder.
		if x, y, ok := ownStartCell(sg, c.odb, player); ok {
			ctx, cty = float64(x), float64(y)
		}
	}

	fromSave := w == nil
	if fromSave {
		w = sim.NewWorld(sg, c.glob)
	}
	w.SetClockStep(clockStepMS)
	g := &game{
		layout: c.layout, baseLayout: c.layout, enh: c.enh, cursors: c.cursors,
		audio: c.audio, scrollInMenu: c.settings.ScrollInMenu,
		renderer: renderer, uiRenderer: uiRenderer, objectSprites: objectSprites,
		minimapBase: minimapBase, minimapOpts: minimapOpts, minimapTick: w.GameTicks(),
		save: sg, odb: c.odb, packs: c.tables, props: props, sim: w,
		player: player,
		fog:    c.fog, panel: ui.PanelNone,
		info: infoTable, researchSel: -1, historySel: -1, listHover: -1,
		pressedList:    -1,
		pressedCommand: -1, pressedBuild: -1, pressedPager: -1, pressedRoot: -1, pressedMMToggle: -1,
		pressedTrainItem: -1, pressedTrainOrder: -1, pressedResident: -1, pressedResRight: -1, diplomacyTab: -1,
		sellView: ui.NewMarketView(), buyView: ui.NewMarketView(),
		hoverCommand: -1, hoverBuild: -1,
		camX:          (cty - ctx) * gfx.TileStepX,
		camY:          (ctx + cty) * gfx.TileStepY,
		zoom:          originalZoom(c.zoom),
		debug:         c.debug,
		saveOut:       c.saveOut,
		waterOverride: -1,
		gold:          newGoldCounter(),
		start:         time.Now(),
	}
	g.refreshBuildItems()
	g.restoreControlGroups()
	c.bindWorld(g, fromSave)
	mentor := c.tables.Mentor
	if mentor == nil {
		log.Printf("game: no Mentor.tdb (messages show empty lines)")
	}
	g.messages, g.msgEpoch = ui.NewMessageLog(mentor), time.Now()
	g.menu = ui.MenuEntries(player, g.canBuild(), nil, c.odb, false, nil)
	return g, nil
}

// bindWorld installs the game's callbacks on g.sim and builds what the
// view derives from it; a network resync runs it again on the reloaded
// World (adoptWorld).
func (c *sessionConfig) bindWorld(g *game, fromSave bool) {
	objectSprites, renderer, sg, player := g.objectSprites, g.renderer, g.save, g.player
	g.initSim()
	g.sim.OnPanelRefresh = g.refreshPanel
	g.sim.OnMessage = g.onMessage
	g.sim.OnMissionEnd = g.missionEnd
	g.sim.OnCityList = g.onCityList
	g.initCityList()
	g.sim.OnResearchDone = g.researchDone
	g.sim.OnEntityPlaced = g.entityPlaced
	g.sim.OnEntityHidden = g.entityHidden
	g.sim.OnSound = g.entitySound
	g.sim.OnBuildingShot = g.buildingShot // [enhancement] content_packs
	_, g.weapons, _ = c.simTables()
	g.weaponSounds = nil
	g.sim.OnAnimStop = g.stopAnimSound
	g.sim.OnDeathEffect = g.deathEffect
	if objectSprites != nil {
		g.sim.HasAnimSet = objectSprites.HasAnim
		// The original compares a sapling's stage with its display set's
		// frame count; new animals size their walk cycle the same way.
		g.sim.WalkFrames = func(layer, slot, set, facing int) int {
			s, _, ok := objectSprites.AnimSprite(layer, slot, set, facing, 0)
			if !ok {
				return 0
			}
			return len(s.Frames)
		}
		g.sim.SetFrames = func(layer, slot, set int) int {
			return g.sim.WalkFrames(layer, slot, set, 0)
		}
	}
	if fromSave {
		// one DV.idb research table per faction (player id = layer).
		tables, wdb, tdb := c.simTables()
		var lookup sim.ObjectLookup
		if c.odb != nil {
			lookup = c.odb
		}
		g.sim.SetResearchTables(tables, lookup)
		// dv.wdb: the weapon table (.odb +0x144); without it every attack
		// fails at once and nobody fights.
		if wdb != nil {
			g.sim.SetWeapons(wdb)
		}
		if tdb != nil {
			g.sim.SetTexts(tdb) // the original's city names
		}
		g.loadMission(c.dir)
	}
	g.dvText = c.tables.Labels
	if player != int(sg.LocalFaction) {
		g.minimapOpts.FogView = g.viewFog
		renderer.SetFogView(g.viewFog)
	}
	g.refreshMinimap()
	// Display +0xC8: drawn in the last frame.
	g.sim.SetOnScreen(func(id uint16) bool { return g.renderer != nil && g.renderer.Drawn(id) })
	c.bindScripts(g)
}

func (g *game) viewFog(x, y int) uint16 {
	if g.sim != nil {
		return g.sim.FogAt(g.player, x, y)
	}
	return g.save.At(x, y).Fog
}
