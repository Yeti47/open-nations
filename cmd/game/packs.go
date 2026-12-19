package main

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/script"
	"github.com/Yeti47/open-nations/internal/ui"
)

// Content packs, a port addition: the enabled packs are applied to the
// install's tables once, here, and every session path reads the merged
// tables from c.tables.
// [enhancement] content_packs

// defaultPacksDir is <user data dir>/open-nations/Packs, next to
// Savegames.
func defaultPacksDir() string {
	d, err := userDataDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "open-nations", pack.Dir)
}

// parsePacksFlag is -packs: "" keeps the stored list (nil), "off" disables
// every pack, else a comma list in order.
func parsePacksFlag(s string) []string {
	s = strings.TrimSpace(s)
	switch s {
	case "":
		return nil
	case "off":
		return []string{}
	}
	var ids []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			ids = append(ids, f)
		}
	}
	return ids
}

// packList is the enabled pack ids: -packs for this run, else port.json's.
func (c *sessionConfig) packList() []string {
	if c.packsOverride != nil {
		return c.packsOverride
	}
	return c.port.Packs
}

// ensureTables loads the tables on first use (sessions built without
// main, as in tests).
func (c *sessionConfig) ensureTables() {
	if c.tables == nil {
		c.loadTables()
	}
}

// loadTables is the one table choke point: the install's dv.odb,
// DV.idb, dv.wdb, DV.tdb and Mentor.tdb with the enabled packs applied.
// A refused set keeps the original tables and records why in c.packErr,
// which refuses every session start until the set is fixed.
func (c *sessionConfig) loadTables() {
	base, err := pack.LoadBase(c.dir)
	if c.tables == nil && c.odb != nil {
		// A caller-provided table (tests) is the base on first use.
		base.ODB, err = c.odb, nil
	}
	if c.odbPath != "" {
		odb, oerr := assets.LoadODB(c.odbPath)
		if oerr != nil {
			log.Fatalf("game: %v", oerr)
		}
		base.ODB, err = odb, nil
	}
	if err != nil {
		log.Printf("game: %v (no object table)", err)
	}
	c.tables, c.odb, c.packErr, c.scripts = &pack.Result{Tables: base}, base.ODB, nil, nil
	defer func() { c.audio.setPackSounds(c.tables.Sounds) }()
	ids := c.packList()
	if len(ids) == 0 {
		return
	}
	lang := c.install.Lang
	if lang == "" {
		lang = assets.TextLanguage(base.Labels)
	}
	r, err := c.applyPacks(base, ids, lang)
	if err == nil {
		c.scripts, err = script.Load(r) // [enhancement] sim_scripts
	}
	if err != nil {
		c.packErr = err
		log.Printf("game: content packs refused:\n%v", err)
		return
	}
	c.tables, c.odb = r, r.ODB
	digest := "none (text only)"
	if r.Digest != "" {
		digest = r.Digest[:12]
	}
	log.Printf("game: content packs %s, sim digest %s", refList(r.Packs), digest)
}

// setAudio installs the session audio and plays the loaded packs' sounds
// on it: loadTables registers them only on audio that already exists.
// [enhancement] content_packs
func (c *sessionConfig) setAudio(a *gameAudio) {
	c.audio = a
	a.setMaster(c.enh.MasterLevel()) // [enhancement] master_volume
	if c.tables != nil {
		a.setPackSounds(c.tables.Sounds)
	}
}

// bindScripts gives g.sim its script host: the state of a snapshot
// (network start or resync), of the loaded save's sidecar, or a new one
// seeded from the World. [enhancement] sim_scripts
func (c *sessionConfig) bindScripts(g *game) {
	if c.scripts == nil {
		g.sim.SetScripts(nil)
		return
	}
	state := g.sim.PendingScriptState()
	if state == nil {
		state, c.saveScripts = c.saveScripts, nil
	}
	h, err := c.scripts.NewHost(g.sim, state)
	if err != nil {
		// The digest matched, so the state is the one these scripts wrote.
		log.Printf("game: sim scripts: %v (state reset)", err)
		if h, err = c.scripts.NewHost(g.sim, nil); err != nil {
			log.Printf("game: sim scripts: %v", err)
			return
		}
	}
	g.sim.SetScripts(h)
}

// newObjectSprites is the session's sprite lookup: dv.od/dv.gd with the
// tables' roles and the packs' art.
func (c *sessionConfig) newObjectSprites() (*engine.ObjectSprites, error) {
	c.ensureTables()
	s, err := engine.NewObjectSprites(c.dir)
	if err != nil {
		return nil, err
	}
	s.SetRoles(c.odb)
	s.SetPackArt(c.tables.Art)
	return s, nil
}

func (c *sessionConfig) applyPacks(base pack.Tables, ids []string, lang string) (*pack.Result, error) {
	sel, err := pack.Select(pack.Discover(c.packsDir), ids)
	if err != nil {
		return nil, err
	}
	return pack.Apply(base, sel, lang)
}

func refList(refs []pack.Ref) string {
	s := make([]string, len(refs))
	for i, r := range refs {
		s[i] = r.String()
	}
	return strings.Join(s, ", ")
}

// errPacksRefused marks a session start refused for the pack set.
var errPacksRefused = errors.New("content packs refused")

// packsReady refuses a session start while the enabled set is refused.
func (c *sessionConfig) packsReady() error {
	if c.packErr != nil {
		return fmt.Errorf("%w: %w", errPacksRefused, c.packErr)
	}
	return nil
}

// simTables are the session's merged sim tables (simTablesOf).
func (c *sessionConfig) simTables() (map[int32]*assets.InfoTable, *assets.WDB, *assets.TextTable) {
	c.ensureTables()
	return simTablesOf(c.tables)
}

// factionInfo is the merged DV.idb of a player id.
func (c *sessionConfig) factionInfo(player int) *assets.InfoTable {
	if c.tables == nil || player < 0 || player >= len(c.tables.IDB) {
		return nil
	}
	return c.tables.IDB[player]
}

// newUIRenderer is ui.NewRenderer with the packs' text.
func (c *sessionConfig) newUIRenderer(faction string) (*ui.Renderer, error) {
	r, err := ui.NewRenderer(c.dir, faction)
	if err != nil {
		return nil, err
	}
	if c.tables != nil {
		r.SetText(c.tables.Labels, c.factionInfo(factionIndex(faction)))
	}
	return r, nil
}

// factionIndex is the player id of a faction folder name, or -1.
func factionIndex(name string) int {
	for i, f := range factionNames {
		if strings.EqualFold(f, name) {
			return i
		}
	}
	return -1
}

// checkSavePacks is the load gate: a save loads only with exactly the
// pack digest its sidecar records.
func (c *sessionConfig) checkSavePacks(path string) (*pack.Extension, error) {
	digest := ""
	if c.tables != nil {
		digest = c.tables.Digest
	}
	return pack.CheckSave(path, digest)
}

// writePackSidecar writes (or removes) the sidecar of a written save, with
// the custom-slot data of the World's save.
func (g *game) writePackSidecar(path string) error {
	var ext *pack.Extension
	if g.sim != nil {
		ext = pack.CaptureExtension(g.sim.Savegame())
		if h := g.sim.Scripts(); h != nil { // [enhancement] sim_scripts
			if ext == nil {
				ext = &pack.Extension{}
			}
			ext.Scripts = h.State()
		}
	}
	return pack.WriteSidecar(path, g.packs, ext)
}

// loadFailedNotice is the menu notice of a failed load: the pack mismatch
// has its own.
func loadFailedNotice(err error) i18n.Key {
	var mm *pack.MismatchError
	if errors.As(err, &mm) {
		return i18n.PacksSaveMismatch
	}
	if errors.Is(err, errPacksRefused) {
		return i18n.PacksRefused
	}
	return i18n.LoadFailed
}

// startFailedNotice is the menu notice of a failed mission start.
func startFailedNotice(err error) i18n.Key {
	if errors.Is(err, errPacksRefused) {
		return i18n.PacksRefused
	}
	return i18n.StartFailed
}

// packHello is the hello's pack list (id@version), nil without
// packs.
func (c *sessionConfig) packHello() []string {
	if c.tables == nil || len(c.tables.Packs) == 0 {
		return nil
	}
	out := make([]string, len(c.tables.Packs))
	for i, r := range c.tables.Packs {
		out[i] = r.String()
	}
	return out
}

// packDigest is the sim digest of the session's packs ("" without).
func (c *sessionConfig) packDigest() string {
	if c.tables == nil {
		return ""
	}
	return c.tables.Digest
}

// openContentPacks shows Settings > Content packs: the enabled packs in
// order (a missing one too, so it can be switched off), then every other
// pack found, by id.
func (a *app) openContentPacks(ret ui.MenuScreenID, selected int) {
	st := &ui.MenuState{Screen: ui.MenuContentPacks, ReturnScreen: ret, HoverRow: -1,
		PackSelected: selected, PacksDir: a.cfg.packsDir}
	a.packIDs = a.packIDs[:0]
	found := pack.Discover(a.cfg.packsDir)
	byID := map[string]*pack.Pack{}
	for _, p := range found {
		byID[p.ID] = p
	}
	lang := a.ui.TextLang()
	row := func(id string, enabled bool) {
		r := ui.PackRow{Enabled: enabled}
		p := byID[id]
		switch {
		case p == nil:
			r.Label, r.Info = pack.DisplayText(id), i18n.Text(lang, i18n.PacksMissing)
		case p.Err != nil:
			r.Label, r.Info = pack.DisplayText(id), pack.DisplayText(p.Err.Error())
		default:
			r.Label = pack.DisplayText(strings.TrimSpace(p.Name + " " + p.Version))
			r.Info = pack.DisplayText(strings.TrimSpace(i18n.Text(lang, i18n.PacksAuthors) + ": " +
				strings.Join(p.Authors, ", ") + ". " + p.Description))
		}
		st.Packs = append(st.Packs, r)
		a.packIDs = append(a.packIDs, id)
	}
	enabled := map[string]bool{}
	for _, id := range a.cfg.packList() {
		if !enabled[id] {
			enabled[id] = true
			row(id, true)
		}
	}
	for _, p := range found {
		if !enabled[p.ID] {
			row(p.ID, false)
		}
	}
	if err := a.cfg.packErr; err != nil {
		st.PackErrors = i18n.Text(lang, i18n.PacksRefused) + ": " + pack.DisplayText(firstErrors(err, 3))
	}
	if selected >= 0 {
		st.PackFirst = selected / ui.PackRows * ui.PackRows
	}
	a.menu = st
}

// firstErrors is the first n problems of a refused set, for the screen
// (the log has all).
func firstErrors(err error, n int) string {
	var list pack.Errors
	if !errors.As(err, &list) {
		return err.Error()
	}
	var s []string
	for i, e := range list {
		if i == n {
			s = append(s, fmt.Sprintf("(+%d)", len(list)-n))
			break
		}
		s = append(s, e.Error())
	}
	return strings.Join(s, " / ")
}

// packButton handles the Content packs screen's buttons; false when btn is
// none of them.
func (a *app) packButton(st *ui.MenuState, btn ui.MenuButtonID) bool {
	switch btn {
	case ui.BtnContentPacks:
		a.openContentPacks(st.ReturnScreen, -1)
		return true
	case ui.BtnPackPrev:
		st.PackFirst = max(st.PackFirst-ui.PackRows, 0)
		return true
	case ui.BtnPackNext:
		if st.PackFirst+ui.PackRows < len(st.Packs) {
			st.PackFirst += ui.PackRows
		}
		return true
	}
	if row, ok := ui.PackRowButton(btn); ok {
		if idx := st.PackFirst + row; idx < len(st.Packs) {
			st.PackSelected = idx
		}
		return true
	}
	if btn != ui.BtnPackToggle && btn != ui.BtnPackUp && btn != ui.BtnPackDown {
		return false
	}
	idx := st.PackSelected
	if idx < 0 || idx >= len(st.Packs) || idx >= len(a.packIDs) {
		return true
	}
	var list []string
	for i, r := range st.Packs {
		if r.Enabled {
			list = append(list, a.packIDs[i])
		}
	}
	id := a.packIDs[idx]
	switch btn {
	case ui.BtnPackToggle:
		if st.Packs[idx].Enabled {
			list = slices.Delete(list, idx, idx+1) // enabled rows come first, in order
		} else {
			list = append(list, id)
		}
	case ui.BtnPackUp:
		if idx == 0 || !st.Packs[idx].Enabled {
			return true
		}
		list[idx-1], list[idx] = list[idx], list[idx-1]
	case ui.BtnPackDown:
		if idx+1 >= len(list) || !st.Packs[idx].Enabled {
			return true
		}
		list[idx+1], list[idx] = list[idx], list[idx+1]
	}
	a.setPacks(list)
	// The acted-on pack stays selected wherever it moved.
	ids := slices.Clone(a.cfg.packList())
	for _, p := range pack.Discover(a.cfg.packsDir) {
		if !slices.Contains(ids, p.ID) {
			ids = append(ids, p.ID)
		}
	}
	a.openContentPacks(st.ReturnScreen, slices.Index(ids, id))
	return true
}

// setPacks stores the enabled list in port.json (it replaces -packs for
// the rest of the run) and re-applies the tables.
func (a *app) setPacks(list []string) {
	c := a.cfg
	c.port.Packs = slices.Clone(list)
	c.packsOverride = nil
	c.loadTables()
	if a.ui != nil {
		a.ui.SetText(c.tables.Labels, c.factionInfo(0))
	}
	if err := savePortSettings(c.portPath, c.port); err != nil {
		log.Printf("game: %s: %v", i18n.Text(i18n.Fallback, i18n.PacksNotSaved), err)
	}
}
