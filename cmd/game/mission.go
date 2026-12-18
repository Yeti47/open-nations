package main

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
)

type missionFlags struct {
	seed       int
	tech       int
	wealth     int
	density    int
	mapSize    int
	noAutosave bool
	// net is a network game's start record.
	net *netMissionStart
}

// netMissionStart is what every peer of a network game starts with: the
// server's seeds, the human factions and the reference faction (the
// host's, LocalFaction on every peer).
type netMissionStart struct {
	clusterSeed uint32
	humans      []int32
	reference   int32
}

type endAction int

const (
	endBriefing endAction = iota
	endMenu
	endOutro
)

type transition struct {
	action   endAction
	campaign uint32
	id       uint32
	unlock   uint32 // next mission ID on an acknowledged win; zero otherwise
}

// parseMission parses "<campaign>/<id>" where campaign is 0..4 or a
// case-insensitive CampaignFiles base name (amazons, pimmons, sajikis,
// tutorials, infinite).
func parseMission(s string) (campaign, id uint32, err error) {
	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return 0, 0, fmt.Errorf("mission %q: expected <campaign>/<id>", s)
	}
	if n, nerr := strconv.ParseUint(parts[0], 10, 32); nerr == nil {
		if int(n) >= len(assets.CampaignFiles) {
			return 0, 0, fmt.Errorf("mission %q: campaign %d out of range [0,%d]", s, n, len(assets.CampaignFiles)-1)
		}
		campaign = uint32(n)
	} else {
		found := false
		for i, cf := range assets.CampaignFiles {
			base := strings.TrimSuffix(cf, filepath.Ext(cf))
			if strings.EqualFold(parts[0], base) {
				campaign = uint32(i)
				found = true
				break
			}
		}
		if !found {
			return 0, 0, fmt.Errorf("mission %q: unknown campaign %q", s, parts[0])
		}
	}
	parsedID, perr := strconv.ParseUint(parts[1], 10, 32)
	if perr != nil {
		return 0, 0, fmt.Errorf("mission %q: invalid id: %w", s, perr)
	}
	return campaign, uint32(parsedID), nil
}

// missionWorld starts a single-player mission at tick 0 through sim.StartMission.
func missionWorld(dir string, tables *pack.Result, glob *assets.GlobalTiles, campaign, id uint32, o missionFlags) (*sim.World, *assets.MDB, error) {
	odb := tables.ODB
	if odb == nil {
		return nil, nil, errors.New("dv.odb is required to start a mission")
	}
	if int(campaign) >= len(assets.CampaignFiles) {
		return nil, nil, fmt.Errorf("campaign %d out of range", campaign)
	}
	mdb, err := assets.LoadMDB(filepath.Join(dir, assets.CampaignFiles[campaign]))
	if err != nil {
		return nil, nil, err
	}
	ms, ok := mdb.ByID(id)
	if !ok {
		return nil, nil, fmt.Errorf("%s: mission id %d not found", assets.CampaignFiles[campaign], id)
	}
	var dvm *assets.DVM
	if ms.MapFile != "" {
		dvm, err = assets.LoadDVM(filepath.Join(dir, ms.MapFile))
		if err != nil {
			return nil, nil, err
		}
	}
	idb, wdb, tdb := simTablesOf(tables)

	var seed int32
	var clusterSeed uint32
	local, network := int32(-1), false
	var humans []int32
	if o.net != nil {
		clusterSeed, humans, local, network = o.net.clusterSeed, o.net.humans, o.net.reference, true
	}
	if o.net != nil {
		seed = int32(o.seed)
	} else if o.seed < 0 {
		// Emulate srand(time(0)); rand().
		now := uint32(time.Now().Unix())
		s := now*214013 + 2531011
		seed = int32((s >> 16) & 0x7FFF)
		clusterSeed = now
	} else {
		seed = int32(o.seed)
	}
	log.Printf("game: starting %s #%d (%q) seed=%d", assets.CampaignFiles[campaign], id, ms.Name, seed)

	var msMap uint32
	if o.mapSize >= 7 {
		msMap = uint32(o.mapSize)
	}
	w, err := sim.StartMission(sim.MissionOptions{
		Campaign:            campaign,
		Mission:             *ms,
		LocalFaction:        local,
		Humans:              humans,
		Network:             network,
		MapSize:             msMap,
		Seed:                seed,
		ClusterSeed:         clusterSeed,
		ResourceDensity:     o.density,
		TechLevel:           o.tech,
		WealthLevel:         o.wealth,
		DisableAutosaveTask: o.noAutosave,
		Tiles:               glob,
		DVM:                 dvm,
		ODB:                 odb,
		IDB:                 idb,
		Weapons:             wdb,
		Texts:               tdb,
	})
	if err != nil {
		return nil, nil, err
	}
	return w, mdb, nil
}

// simTablesOf is the game data a World runs with besides the object
// table: the factions' DV.idb (by player id), dv.wdb and DV.tdb.
func simTablesOf(t *pack.Result) (map[int32]*assets.InfoTable, *assets.WDB, *assets.TextTable) {
	idb := map[int32]*assets.InfoTable{}
	for f, it := range t.IDB {
		if it != nil {
			idb[int32(f)] = it
		}
	}
	if t.WDB == nil {
		log.Printf("game: no dv.wdb (combat disabled)")
	}
	if t.Labels == nil {
		log.Printf("game: no DV.tdb (city names use fallback)")
	}
	return idb, t.WDB, t.Labels
}

func (c *sessionConfig) startMission(campaign, id uint32) (*game, error) {
	c.ensureTables()
	if err := c.packsReady(); err != nil {
		return nil, err
	}
	w, mdb, err := missionWorld(c.dir, c.tables, c.glob, campaign, id, missionFlags{
		seed:       c.seed,
		tech:       c.tech,
		wealth:     c.wealth,
		density:    c.density,
		mapSize:    c.mapSize,
		noAutosave: c.settingsPath != "" && c.settings.Autosave == 0,
	})
	if err != nil {
		return nil, err
	}
	sg := w.Savegame()
	player := int(sg.LocalFaction)
	faction := factionNames[player]
	if c.faction != "" {
		var ferr error
		player, faction, ferr = resolveFaction(sg, c.faction)
		if ferr != nil {
			return nil, ferr
		}
	}
	g, err := c.newGame(sg, w, player, faction)
	if err != nil {
		return nil, err
	}
	g.campaign = campaign
	g.missionID = id
	g.missionCount = len(mdb.Records)
	return g, nil
}

// loadMission gives the mission check 0x2D its record: the save's
// campaign file and mission id.
func (g *game) loadMission(dir string) {
	if g.save == nil || int(g.save.Campaign) >= len(assets.CampaignFiles) {
		return
	}
	m, err := assets.LoadMDB(filepath.Join(dir, assets.CampaignFiles[g.save.Campaign]))
	if err != nil {
		log.Printf("game: %v (no mission conditions)", err)
		return
	}
	g.campaign = g.save.Campaign
	g.missionID = g.save.Mission
	g.missionCount = len(m.Records)
	if r, ok := m.ByID(g.save.Mission); ok {
		g.sim.SetMission(r)
		log.Printf("game: mission %q (%s #%d)", r.Name, assets.CampaignFiles[g.save.Campaign], r.ID)
	}
}

// missionEnd is event 0x3C's execute the original: the message box with
// DV.tdb 219 (lost) or 218 (won).
// [deviation] The box is the port's overlay and stops the simulation behind it.
func (g *game) missionEnd(player int32, result int) {
	if int(player) != g.player || g.endText != "" {
		return
	}
	id, fallback := uint32(219), "You have lost the mission!"
	switch result {
	case sim.MissionWon:
		id, fallback = 218, "You have successfully concluded the mission!"
	case sim.MissionObjectLimit:
		id, fallback = 319, "The maximum number of Objects has been exceeded. Aborting!"
	}
	g.setEndBox(result, id, fallback)
	log.Printf("sim: event 0x3C result %d: %s", result, g.endText)
}

func (g *game) setEndBox(result int, id uint32, fallback string) {
	g.endResult = result
	g.endText = fallback
	if s, ok := g.dvText.Text(id); ok && s != "" {
		g.endText = s
	}
}

// endCallback implements the end callbacks of result 0 and result 1 and the
// original's count check. Result 2's callback opens the win box instead
// (endOK), so it never reaches here.
func endCallback(campaign, id uint32, result, count int) (endAction, uint32) {
	if result != 0 && result != 1 {
		return endMenu, 0
	}
	if campaign == 4 {
		// a single-player win plays the local faction's outro
		// (completion opens the menu); a loss goes straight to the menu.
		if result == 1 {
			return endOutro, 0
		}
		return endMenu, 0
	}
	next := id
	if result == 1 {
		next = id + 1
	}
	if int(next) >= count {
		if campaign == 3 {
			return endMenu, 0
		}
		return endOutro, 0
	}
	return endBriefing, next
}

func (g *game) endOK() {
	if g.endResult == sim.MissionObjectLimit {
		// The original with DV.tdb[218] and the win callback , so the
		// aborted game ends as a won mission.
		g.setEndBox(sim.MissionWon, 218, "You have successfully concluded the mission!")
		return
	}
	campaign, id := g.campaign, g.missionID
	if g.missionCount == 0 && g.save != nil {
		campaign, id = g.save.Campaign, g.save.Mission
	}
	act, nextID := endCallback(campaign, id, g.endResult, g.missionCount)
	g.next = &transition{action: act, campaign: campaign, id: nextID}
	if g.endResult == sim.MissionWon {
		g.next.unlock = id + 1
	}
}
