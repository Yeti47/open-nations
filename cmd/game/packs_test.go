package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func examplePacks() string { return filepath.Join(testdata.Root(), "docs", "examples", "packs") }

func needInstall(t *testing.T) string {
	t.Helper()
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "Amazons.mdb")); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	return dir
}

func TestParsePacksFlag(t *testing.T) {
	if parsePacksFlag("") != nil {
		t.Error(`"" is not the stored list`)
	}
	if l := parsePacksFlag("off"); l == nil || len(l) != 0 {
		t.Errorf("off = %v", l)
	}
	if l := parsePacksFlag(" a, b ,"); !slices.Equal(l, []string{"a", "b"}) {
		t.Errorf("list = %v", l)
	}
}

// TestNetDigestPacks: without packs hello's digest is unchanged; a pack
// digest is appended.
func TestNetDigestPacks(t *testing.T) {
	dir := needInstall(t)
	art, err := engine.SimArtDigest(dir)
	if err != nil {
		t.Fatal(err)
	}
	vanilla, err := netDigest(dir, "", "")
	if err != nil || vanilla != assets.GameplaySHA256+"+"+art {
		t.Fatalf("vanilla digest %q, %v", vanilla, err)
	}
	modded, _ := netDigest(dir, "abc", "")
	if modded != vanilla+"+packs:abc" {
		t.Errorf("modded digest %q", modded)
	}
	cfg := testSessionConfig(t, dir)
	cfg.packsDir = t.TempDir()
	cfg.loadTables()
	if cfg.packDigest() != "" || cfg.packHello() != nil {
		t.Errorf("no packs: digest %q hello %v", cfg.packDigest(), cfg.packHello())
	}
}

// TestPackSessionTables starts a mission with the example pack: the World
// and the view read the merged tables, and the save carries the sidecar.
func TestPackSessionTables(t *testing.T) {
	dir := needInstall(t)
	cfg := testSessionConfig(t, dir)
	cfg.packsDir, cfg.packsOverride = examplePacks(), []string{"bow_rebalance"}
	cfg.loadTables()
	if cfg.packErr != nil {
		t.Fatal(cfg.packErr)
	}
	g, err := cfg.startMission(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if g.packs == nil || g.packs.Digest == "" {
		t.Fatal("the game has no pack digest")
	}
	if o, _ := g.odb.At(0, 29); o.MaxHP != 120 || o.Name != "Bowwoman" {
		t.Errorf("game odb archer = %d %q", o.MaxHP, o.Name)
	}
	if o, _ := g.sim.Object(0, 29); o.MaxHP != 120 {
		t.Errorf("sim odb archer max_hp %d", o.MaxHP)
	}
	if w := g.sim.Weapons().Weapon(3); w.DamageMin != 30 {
		t.Errorf("sim battle bow %+v", w)
	}
	if r, _ := g.info.At(15); r.Cost != 80 {
		t.Errorf("game research cost %d", r.Cost)
	}
	idb, wdb, _ := cfg.simTables()
	if wdb.Weapon(3).DamageMin != 30 || mustInfo(t, idb[0], 15).Cost != 80 {
		t.Error("sim tables are not merged")
	}

	saves := t.TempDir()
	path := filepath.Join(saves, "SAVEGAME.005")
	if err := g.saveTo(path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(pack.SidecarPath(path))
	if err != nil {
		t.Fatalf("no sidecar: %v", err)
	}
	var sc pack.Sidecar
	if err := json.Unmarshal(b, &sc); err != nil || sc.Digest != g.packs.Digest ||
		len(sc.Packs) != 1 || sc.Packs[0].ID != "bow_rebalance" {
		t.Fatalf("sidecar %s, %v", b, err)
	}
	if _, err := cfg.loadSave(path); err != nil {
		t.Errorf("same packs refused the save: %v", err)
	}

	// TestPackSaveGate's other half: without the pack the save is refused
	// with the packs it needs.
	plain := testSessionConfig(t, dir)
	plain.packsDir = t.TempDir()
	plain.loadTables()
	_, err = plain.loadSave(path)
	var mm *pack.MismatchError
	if !errors.As(err, &mm) || !strings.Contains(err.Error(), "bow_rebalance@1.0.0") {
		t.Errorf("vanilla load of a modded save: %v", err)
	}
	if loadFailedNotice(err) != "packs.save-mismatch" {
		t.Errorf("notice %q", loadFailedNotice(err))
	}
}

func mustInfo(t *testing.T, it *assets.InfoTable, id uint32) assets.InfoRecord {
	t.Helper()
	r, ok := it.At(id)
	if !ok {
		t.Fatalf("no research %d", id)
	}
	return r
}

// TestPackSaveGate: a vanilla game writes no sidecar (and removes a stale
// one), and a refused pack set refuses session starts.
func TestPackSaveGate(t *testing.T) {
	dir := needInstall(t)
	cfg := testSessionConfig(t, dir)
	cfg.packsDir = t.TempDir()
	cfg.loadTables()
	g, err := cfg.startMission(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "SAVEGAME.007")
	if err := os.WriteFile(pack.SidecarPath(path), []byte(`{"format":1,"digest":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := g.saveTo(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pack.SidecarPath(path)); !os.IsNotExist(err) {
		t.Errorf("vanilla save kept a sidecar: %v", err)
	}
	if _, err := cfg.loadSave(path); err != nil {
		t.Errorf("vanilla reload: %v", err)
	}

	bad := testSessionConfig(t, dir)
	bad.packsDir, bad.packsOverride = t.TempDir(), []string{"not_there"}
	bad.loadTables()
	if bad.packErr == nil || bad.tables.Digest != "" {
		t.Fatal("a missing pack was accepted")
	}
	if _, err := bad.startMission(0, 0); !errors.Is(err, errPacksRefused) || startFailedNotice(err) != "packs.refused" {
		t.Errorf("start with a refused set: %v", err)
	}
	if _, err := bad.loadSave(path); !errors.Is(err, errPacksRefused) {
		t.Errorf("load with a refused set: %v", err)
	}
	a := &app{cfg: bad}
	st := &ui.MenuState{Screen: ui.MenuNetConnect}
	a.netConnect(st)
	if st.Notice != "The enabled content packs were refused" || a.net != nil {
		t.Errorf("network connect with a refused set: notice %q", st.Notice)
	}
}

// TestContentPacksMenu drives Settings > Content packs: enable, reorder,
// disable, with port.json and the tables following.
func TestContentPacksMenu(t *testing.T) {
	dir := needInstall(t)
	root := t.TempDir()
	for _, id := range []string{"alpha", "beta"} {
		p := filepath.Join(root, id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := "id: " + id + "\nname: Pack " + id + "\nversion: 2\nformat: 1\nauthors: [Tester]\n"
		if err := os.WriteFile(filepath.Join(p, "pack.yaml"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		hp := map[string]string{"alpha": "111", "beta": "222"}[id]
		if err := os.WriteFile(filepath.Join(p, "weapons.yaml"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(p, "objects"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "objects", "o.yaml"), []byte("override:\n  amazons.archer: {max_hp: "+hp+"}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := testSessionConfig(t, dir)
	cfg.packsDir, cfg.portPath = root, filepath.Join(t.TempDir(), "port.json")
	cfg.loadTables()
	a := &app{cfg: cfg}
	a.reopenSettings(ui.MenuMain, false)
	layout := ui.BuildMenuLayout(a.ui, a.menu)
	if _, ok := layout.Button(ui.BtnContentPacks); !ok {
		t.Fatal("Settings has no Content packs button")
	}
	press := func(b ui.MenuButtonID) {
		t.Helper()
		if err := a.triggerMenuButton(b); err != nil {
			t.Fatal(err)
		}
	}
	hp := func() int32 { o, _ := cfg.odb.At(0, 29); return o.MaxHP }
	stored := func() []string { return loadPortSettings(cfg.portPath).Packs }

	press(ui.BtnContentPacks)
	if a.menu.Screen != ui.MenuContentPacks || len(a.menu.Packs) != 2 || a.menu.Packs[0].Enabled {
		t.Fatalf("screen %v rows %+v", a.menu.Screen, a.menu.Packs)
	}
	pick := func(row int, b ui.MenuButtonID) {
		t.Helper()
		press(ui.BtnPackRow + ui.MenuButtonID(row))
		if a.menu.PackSelected != row {
			t.Fatalf("row %d not selected (%d)", row, a.menu.PackSelected)
		}
		press(b)
	}
	pick(1, ui.BtnPackToggle) // beta on
	if got := stored(); !slices.Equal(got, []string{"beta"}) || hp() != 222 || a.menu.PackSelected != 0 {
		t.Fatalf("stored %v, archer hp %d, selected %d", got, hp(), a.menu.PackSelected)
	}
	pick(1, ui.BtnPackToggle) // alpha (now second) on
	if got := stored(); !slices.Equal(got, []string{"beta", "alpha"}) || hp() != 111 {
		t.Fatalf("stored %v, archer hp %d", got, hp())
	}
	if a.menu.PackSelected != 1 || !strings.HasPrefix(a.menu.Packs[1].Label, "Pack alpha 2") {
		t.Errorf("selection %d rows %+v", a.menu.PackSelected, a.menu.Packs)
	}
	press(ui.BtnPackUp) // alpha first
	if got := stored(); !slices.Equal(got, []string{"alpha", "beta"}) || hp() != 222 || a.menu.PackSelected != 0 {
		t.Fatalf("after up: %v, hp %d", got, hp())
	}
	if !strings.Contains(a.menu.Packs[0].Info, "Tester") {
		t.Errorf("info %q", a.menu.Packs[0].Info)
	}
	press(ui.BtnPackToggle) // alpha off
	if got := stored(); !slices.Equal(got, []string{"beta"}) || hp() != 222 {
		t.Fatalf("after off: %v, hp %d", got, hp())
	}
	pick(0, ui.BtnPackToggle) // beta off
	if got := stored(); len(got) != 0 || cfg.tables.Digest != "" || hp() == 222 {
		t.Fatalf("all off: %v digest %q", got, cfg.tables.Digest)
	}
	press(ui.BtnBack)
	if a.menu.Screen != ui.MenuSettings {
		t.Errorf("Back went to %v", a.menu.Screen)
	}
	// In game the button is not offered.
	a.reopenSettings(ui.MenuMain, true)
	if _, ok := ui.BuildMenuLayout(a.ui, a.menu).Button(ui.BtnContentPacks); ok {
		t.Error("Content packs offered in game")
	}
}

// TestPackNewRecordsSession plays the heavy_archers example (new unit,
// weapon and research): the session accepts the set, the unit can be
// trained at the Barracks role, its icon falls back to the Archer's, and
// a save carries the custom id map and the pack research through the
// sidecar into a reload.
func TestPackNewRecordsSession(t *testing.T) {
	dir := needInstall(t)
	cfg := testSessionConfig(t, dir)
	cfg.packsDir, cfg.packsOverride = examplePacks(), []string{"heavy_archers"}
	cfg.loadTables()
	if cfg.packErr != nil {
		t.Fatal(cfg.packErr)
	}
	ids := cfg.tables.IDs
	slot := ids.Objects["heavy_archers.heavy_archer"]
	rid := ids.Research["heavy_archers.heavy_bows"]
	if slot != [2]int{0, 256} || rid != [2]int{0, 256} || ids.Weapons["heavy_archers.heavy_bow"] != 128 {
		t.Fatalf("ids %+v", ids)
	}
	g, err := cfg.startMission(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	o, ok := g.sim.Object(0, 256)
	if !ok || o.Role != 29 || o.Weapon != 128 || o.Name != "Heavy archer" {
		t.Fatalf("sim object %+v", o)
	}
	// The example's shot sound: the first pack id, a pack WAV.
	if o.Variant != 70 || !strings.HasSuffix(filepath.ToSlash(cfg.tables.Sounds[70]), "heavy_archers/sound/heavy_bow.wav") {
		t.Errorf("sound %d, file %q", o.Variant, cfg.tables.Sounds[70])
	}
	// main loads the tables before it creates the audio: setAudio must
	// register the packs' sounds (they never played before it did).
	cfg.setAudio(newGameAudio(cfg.dir, assets.DefaultSettings()))
	audio := cfg.audio
	if pcm := audio.decodeClip(sfxKey(70)); len(pcm) == 0 || len(pcm)%4 != 0 {
		t.Errorf("the pack WAV decodes to %d bytes", len(pcm))
	}
	// The script message's horn (sounds.yaml named:).
	if id := cfg.tables.SoundNames["heavy_archers"]["horn"]; id != 71 || len(audio.decodeClip(sfxKey(id))) == 0 {
		t.Errorf("horn id %d does not decode", id)
	}
	// The example's art: its own walk, shot and icon.
	const art = "heavy_archers/heavy_archers.heavy_archer"
	if ic, ok := g.objectSprites.Icon(0, 256); !ok || ic.Name != art+"/icon" || ic.W != 45 {
		t.Errorf("icon %q %dx%d, want the pack's 45x45", ic.Name, ic.W, ic.H)
	}
	if w, _, ok := g.objectSprites.AnimSprite(0, 256, sim.AnimWalk, 4, 0); !ok || w.Name != art+"/walk/4" || len(w.Frames) != 8 {
		t.Errorf("walk %q frames %d", w.Name, len(w.Frames))
	}
	// The shot replaces the Archer's like for like: 12 frames at 7 a
	// second, so the sound frame 7 and the flight keep their timing.
	shot, fps, _ := g.objectSprites.AnimSprite(0, 256, sim.AnimWorkAlt, 4, 0)
	archer, _, _ := g.objectSprites.AnimSprite(0, 29, sim.AnimWorkAlt, 4, 0)
	if shot.Name != art+"/work_alt/4" || len(shot.Frames) != len(archer.Frames) || fps != 7 {
		t.Errorf("shot %q frames %d fps %d, want the pack's, %d frames at 7", shot.Name, len(shot.Frames), fps, len(archer.Frames))
	}
	p, _ := g.sim.Savegame().PlayerByID(0)
	*p.ResearchRef(256) = assets.ResearchEntry{Flag: 1, Progress: 60}
	path := filepath.Join(t.TempDir(), "SAVEGAME.008")
	if err := g.saveTo(path); err != nil {
		t.Fatal(err)
	}
	sc, err := pack.ReadSidecar(path)
	if err != nil || sc.IDs == nil || sc.Players["0"].Research["256"].Progress != 60 {
		t.Fatalf("sidecar %+v, %v", sc, err)
	}
	// The example's script: bound, its state in the sidecar.
	if g.sim.Scripts() == nil || len(sc.Scripts) == 0 || !strings.Contains(string(sc.Scripts), `"heavy_archers"`) {
		t.Fatalf("scripts: host %v, sidecar %s", g.sim.Scripts() != nil, sc.Scripts)
	}
	g2, err := cfg.loadSave(path)
	if err != nil {
		t.Fatal(err)
	}
	p2, _ := g2.sim.Savegame().PlayerByID(0)
	if e, _ := p2.ResearchOf(256); e.Flag != 1 || e.Progress != 60 {
		t.Errorf("reloaded research %+v", e)
	}
	var want bytes.Buffer // the sidecar is indented
	if err := json.Compact(&want, sc.Scripts); err != nil || g2.sim.Scripts() == nil || string(g2.sim.Scripts().State()) != want.String() {
		t.Errorf("reloaded script state %s, want %s (%v)", g2.sim.Scripts().State(), want.Bytes(), err)
	}
}
