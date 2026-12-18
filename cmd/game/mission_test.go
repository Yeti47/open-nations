package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func TestParseMission(t *testing.T) {
	good := []struct {
		in   string
		camp uint32
		id   uint32
	}{
		{"amazons/0", 0, 0},
		{"0/0", 0, 0},
		{"Pimmons/4", 1, 4},
		{"INFINITE/2", 4, 2},
		{"sajikis/4", 2, 4},
		{"tutorials/4", 3, 4},
	}
	for _, tc := range good {
		c, id, err := parseMission(tc.in)
		if err != nil {
			t.Errorf("parseMission(%q): unexpected error %v", tc.in, err)
			continue
		}
		if c != tc.camp || id != tc.id {
			t.Errorf("parseMission(%q) = (%d, %d), want (%d, %d)", tc.in, c, id, tc.camp, tc.id)
		}
	}

	bad := []string{"foo/1", "5/0", "amazons", "amazons/x", "/0", "amazons/", "amazons/0/1"}
	for _, in := range bad {
		if c, id, err := parseMission(in); err == nil {
			t.Errorf("parseMission(%q) = (%d, %d), want error", in, c, id)
		}
	}
}

func TestEndCallback(t *testing.T) {
	cases := []struct {
		name     string
		campaign uint32
		id       uint32
		result   int
		count    int
		wantAct  endAction
		wantID   uint32
	}{
		{"win advances", 0, 4, 1, 10, endBriefing, 5},
		{"loss retries", 0, 4, 0, 10, endBriefing, 4},
		{"campaign 4 win to outro", 4, 0, 1, 10, endOutro, 0},
		{"campaign 4 loss to menu", 4, 0, 0, 10, endMenu, 0},
		{"win on last id to outro", 1, 9, 1, 10, endOutro, 0},
		{"tutorials win on last id to menu", 3, 9, 1, 10, endMenu, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			act, nextID := endCallback(tc.campaign, tc.id, tc.result, tc.count)
			if act != tc.wantAct || nextID != tc.wantID {
				t.Errorf("endCallback(%d,%d,%d,%d) = (%v,%d), want (%v,%d)",
					tc.campaign, tc.id, tc.result, tc.count, act, nextID, tc.wantAct, tc.wantID)
			}
		})
	}
}

func TestMissionStartSession(t *testing.T) {
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "dv.odb")); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	sprites, err := engine.NewObjectSprites(dir)
	if err != nil {
		t.Fatal(err)
	}
	tdb, err := assets.LoadTextTable(filepath.Join(dir, "DV.tdb"))
	if err != nil {
		t.Fatal(err)
	}

	w, mdb, err := missionWorld(dir, vanillaTables(t, dir, odb), glob, 0, 0, missionFlags{seed: -1})
	if err != nil {
		t.Fatal(err)
	}
	sg := w.Savegame()
	props, err := engine.LoadSavePropsFog(dir, sg, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(props) == 0 {
		t.Fatal("mission start produced 0 visible props")
	}

	g := &game{
		save: sg, odb: odb, props: props, sim: w,
		objectSprites: sprites, player: int(sg.LocalFaction), panel: ui.PanelNone,
		dvText: tdb,
		zoom:   1, researchSel: -1, historySel: -1, diplomacyTab: -1,
		pressedTrainItem: -1, pressedTrainOrder: -1, pressedResident: -1,
		campaign: 0, missionID: 0, missionCount: len(mdb.Records),
	}
	g.camX, g.camY = gfx.TileCenter(sg.CameraX, sg.CameraY)
	g.sim.OnEntityPlaced = g.entityPlaced
	g.sim.OnEntityHidden = g.entityHidden
	g.sim.OnPanelRefresh = g.refreshPanel
	g.sim.OnMissionEnd = g.missionEnd
	g.initSim()

	if g.player != int(sg.LocalFaction) {
		t.Fatalf("player = %d, want LocalFaction %d", g.player, sg.LocalFaction)
	}
	wantCamX, wantCamY := gfx.TileCenter(sg.CameraX, sg.CameraY)
	if g.camX != wantCamX || g.camY != wantCamY {
		t.Fatalf("cam = (%v,%v), want (%v,%v)", g.camX, g.camY, wantCamX, wantCamY)
	}

	for i := 0; i < 50; i++ {
		w.Update(sim.TickSeconds)
		g.syncSim()
	}

	g.missionEnd(int32(g.player), 1)
	g.endOK()
	if g.next == nil || g.next.action != endBriefing || g.next.campaign != 0 || g.next.id != 1 {
		t.Fatalf("win transition = %+v, want {endBriefing, 0, 1}", g.next)
	}

	g.endText, g.next = "", nil
	g.missionEnd(int32(g.player), 0)
	g.endOK()
	if g.next == nil || g.next.action != endBriefing || g.next.campaign != 0 || g.next.id != 0 {
		t.Fatalf("loss transition = %+v, want {endBriefing, 0, 0}", g.next)
	}
}

// TestObjectLimitBoxes: event 0x3C result 2 opens the DV.tdb[319] box, whose
// callback opens the DV.tdb[218] box with the win callback (the aborted game
// ends as a won mission).
func TestObjectLimitBoxes(t *testing.T) {
	g := &game{campaign: 0, missionID: 4, missionCount: 10}
	g.missionEnd(int32(g.player), sim.MissionObjectLimit)
	if !strings.Contains(g.endText, "Objects") || g.endResult != sim.MissionObjectLimit {
		t.Fatalf("first box = %q result %d", g.endText, g.endResult)
	}
	g.endOK()
	if g.next != nil || g.endResult != sim.MissionWon || !strings.Contains(g.endText, "successfully") {
		t.Fatalf("after OK: next %+v result %d text %q, want the win box", g.next, g.endResult, g.endText)
	}
	g.endOK()
	if g.next == nil || g.next.action != endBriefing || g.next.id != 5 || g.next.unlock != 5 {
		t.Fatalf("win callback = %+v, want briefing 5 and unlock 5", g.next)
	}
}

// TestBuildCommandAfterFounding: a never-ending game as the Pimmons
// (Infinite.mdb record 1) starts without a city, so the original
// shows no GEBAEUDEBAUEN; founding posts event 0x1C, the local
// faction's city-name list gains the city and the next strip rebuild
// shows the build button.
func TestBuildCommandAfterFounding(t *testing.T) {
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "dv.odb")); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := missionWorld(dir, vanillaTables(t, dir, odb), glob, 4, 1, missionFlags{seed: -1})
	if err != nil {
		t.Fatal(err)
	}
	sg := w.Savegame()
	g := &game{save: sg, odb: odb, sim: w, player: int(sg.LocalFaction), panel: ui.PanelNone}
	g.initCityList()
	w.OnCityList = g.onCityList
	hasBuild := func() bool {
		for _, m := range g.menu {
			if m.Command == ui.CommandBuildings {
				return true
			}
		}
		return false
	}
	g.refreshMenu()
	if g.canBuild() || hasBuild() {
		t.Fatalf("Infinite/1 starts with %d listed cities; want none", len(g.cityList.Rows))
	}
	founder := -1
	for _, e := range sg.Entities {
		if e.Kind == 0 && e.Layer == g.player && e.Slot == 0x0A {
			founder = int(e.ID)
			break
		}
	}
	if founder < 0 {
		t.Fatal("no City founder for the local faction")
	}
	e, _ := sg.EntityByID(uint16(founder))
	founded := false
	for r := 4; r < 30 && !founded; r++ {
		for d := -r; d <= r && !founded; d++ {
			for _, c := range [][2]int{{e.X + d, e.Y - r}, {e.X + d, e.Y + r}, {e.X - r, e.Y + d}, {e.X + r, e.Y + d}} {
				if w.FoundCity(uint16(founder), c[0], c[1]) {
					founded = true
					break
				}
			}
		}
	}
	if !founded {
		t.Fatal("no valid founding site near the founder")
	}
	// The founder stays selected; the next 0x2F refresh rebuilds the
	// strip.
	g.refreshPanel(int32(g.player))
	if !g.canBuild() || !hasBuild() {
		t.Fatalf("after founding: %d listed cities, build button %v", len(g.cityList.Rows), hasBuild())
	}
}

// vanillaTables is the install's tables without packs, on odb.
func vanillaTables(t *testing.T, dir string, odb *assets.ODB) *pack.Result {
	t.Helper()
	base, err := pack.LoadBase(dir)
	if err != nil {
		t.Fatal(err)
	}
	base.ODB = odb
	return &pack.Result{Tables: base}
}
