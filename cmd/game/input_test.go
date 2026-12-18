package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func TestResolveFaction(t *testing.T) {
	// Saved LocalFaction overrides any entity-count majority.
	s := &assets.Savegame{
		LocalFaction: 2,
		Entities: []assets.Entity{
			{Layer: 0, Kind: 1, HasArt: true}, {Layer: 1, Kind: 0, HasArt: true},
			{Layer: 1, Kind: 1, HasArt: true}, {Layer: 6, Kind: 2, HasArt: true},
		},
	}
	if player, name, err := resolveFaction(s, ""); err != nil || player != 2 || name != "Sajiki" {
		t.Fatalf("resolveFaction(LocalFaction=2) = (%d,%q,%v), want (2,Sajiki)", player, name, err)
	}
	if player, name, err := resolveFaction(s, "pimons"); err != nil || player != 1 || name != "Pimons" {
		t.Fatalf("resolveFaction(override) = (%d,%q,%v)", player, name, err)
	}
	// Fallback when LocalFaction is unset (< 0).
	s.LocalFaction = -1
	if player, name, err := resolveFaction(s, ""); err != nil || player != 1 || name != "Pimons" {
		t.Fatalf("resolveFaction(fallback) = (%d,%q,%v), want (1,Pimons)", player, name, err)
	}
	if _, _, err := resolveFaction(s, "invalid"); err == nil {
		t.Fatal("invalid faction was accepted")
	}

	// Real shipped saves: 000 Amazons (0), 044 Pimons (1), 034 Sajiki (2).
	for _, tc := range []struct {
		file string
		want int
		name string
	}{
		{"SAVEGAME.000", 0, "Amazons"},
		{"SAVEGAME.044", 1, "Pimons"},
		{"SAVEGAME.034", 2, "Sajiki"},
	} {
		path := testdata.EN("Savegames", tc.file)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		sg, err := assets.LoadSavegame(path)
		if err != nil {
			t.Fatalf("load %s: %v", tc.file, err)
		}
		if got, name, err := resolveFaction(sg, ""); err != nil || got != tc.want || name != tc.name {
			t.Errorf("%s: resolveFaction = (%d,%q,%v), want (%d,%q)", tc.file, got, name, err, tc.want, tc.name)
		}
	}
}

func TestOriginalZoom(t *testing.T) {
	if got := originalZoom(0.01); got != 0.25 {
		t.Fatalf("minimum zoom = %v", got)
	}
	if got := originalZoom(2); got != 1 {
		t.Fatalf("maximum zoom = %v", got)
	}
	if got := originalZoom(0.5); got != 0.5 {
		t.Fatalf("zoom = %v", got)
	}
}

// TestWheelZoom pins the original's wheel branch: 4 scale steps per notch,
// sub-notch deltas truncate toward zero, and an out-of-range result leaves
// the zoom unchanged.
func TestWheelZoom(t *testing.T) {
	for _, tc := range []struct {
		name        string
		zoom, notch float64
		want        float64
	}{
		{"one notch in", 0.5, 1, 36.0 / 64},
		{"one notch out", 0.5, -1, 28.0 / 64},
		{"two notches", 0.5, 2, 40.0 / 64},
		{"fine wheel 30 units", 0.5, 0.25, 33.0 / 64},
		{"below one step", 0.5, 0.2, 0.5},
		{"over the maximum is ignored", 62.0 / 64, 1, 62.0 / 64},
		{"exactly the maximum", 60.0 / 64, 1, 1},
		{"under the minimum is ignored", 18.0 / 64, -1, 18.0 / 64},
		{"exactly the minimum", 20.0 / 64, -1, 0.25},
	} {
		if got := wheelZoom(tc.zoom, tc.notch); got != tc.want {
			t.Errorf("%s: wheelZoom(%v, %v) = %v, want %v", tc.name, tc.zoom, tc.notch, got, tc.want)
		}
	}
}

func TestEdgeScrollDirections(t *testing.T) {
	for _, tc := range []struct {
		x, y, wantX, wantY int
	}{
		{0, 100, -4, 0}, {831, 100, 4, 0}, {100, 0, 0, -4}, {100, 767, 0, 4},
		{832, 0, 0, 0}, {100, 100, 0, 0},
	} {
		x, y := edgeScrollDirections(true, tc.x, tc.y, false)
		if x != tc.wantX || y != tc.wantY {
			t.Errorf("edge(%d,%d) = (%d,%d), want (%d,%d)", tc.x, tc.y, x, y, tc.wantX, tc.wantY)
		}
	}
	if x, y := edgeScrollDirections(true, 0, 0, true); x != 0 || y != 0 {
		t.Fatalf("drag edge scroll = (%d,%d)", x, y)
	}
	if x, y := edgeScrollDirections(false, 0, 0, false); x != 0 || y != 0 {
		t.Fatalf("outside edge scroll = (%d,%d)", x, y)
	}
}

func TestScrollVelocityAndAcceleration(t *testing.T) {
	if got := scrollInput(-8, -4); got != -8 {
		t.Fatalf("same-direction acceleration was reset to %d", got)
	}
	if got := scrollInput(-8, 4); got != 4 {
		t.Fatalf("direction reversal = %d", got)
	}
	if got := accelerate(30); got != 32 {
		t.Fatalf("positive clamp = %d", got)
	}
	if got := accelerate(-30); got != -32 {
		t.Fatalf("negative clamp = %d", got)
	}
}

func TestIntegrateScroll(t *testing.T) {
	dtx, dty, fx, fy := integrateScroll(64, 0, 0, 0, 64)
	if dtx != -1 || dty != 1 || fx != 64 || fy != 0 {
		t.Fatalf("horizontal scroll = (%d,%d,%d,%d)", dtx, dty, fx, fy)
	}
	dtx, dty, _, _ = integrateScroll(0, 64, 0, 0, 64)
	if dtx != 1 || dty != 1 {
		t.Fatalf("vertical scroll = (%d,%d)", dtx, dty)
	}
	dtx, dty, fx, fy = integrateScroll(32, 0, 32, 0, 64)
	if dtx != -1 || dty != 1 || fx&63 != 0 || fy&63 != 0 {
		t.Fatalf("fractional carry = (%d,%d,%d,%d)", dtx, dty, fx, fy)
	}
	dtx, dty, _, _ = integrateScroll(16, 0, 0, 0, 16)
	if dtx != -1 || dty != 1 {
		t.Fatalf("zoomed-out scroll = (%d,%d)", dtx, dty)
	}
}

func TestIntegrateScrollCameraIsContinuous(t *testing.T) {
	// A held diagonal must move both axes on every integration, not alternate
	// whole-tile x/y jumps one 25 ms tick apart. Over 16 ticks at velocity 4
	// the camera travels one 64x44 tile step (V/H = 0x2C0000/).
	fracX, fracY := 0, 0
	var totalX, totalY float64
	for i := 0; i < 16; i++ {
		dx, dy, fx, fy := integrateScrollCamera(4, -4, fracX, fracY, 64)
		fracX, fracY = fx, fy
		if dx != 4 || dy != -2.75 {
			t.Fatalf("tick %d delta = (%v,%v), want (4,-2.75)", i, dx, dy)
		}
		totalX += dx
		totalY += dy
	}
	if totalX != 64 || totalY != -44 {
		t.Fatalf("16-tick travel = (%v,%v), want (64,-44)", totalX, totalY)
	}

	// Single-axis input stays on its axis and still completes one whole step.
	fracX, fracY = 0, 0
	totalX, totalY = 0, 0
	for i := 0; i < 16; i++ {
		var dx, dy float64
		dx, dy, fracX, fracY = integrateScrollCamera(0, -4, fracX, fracY, 64)
		totalX += dx
		totalY += dy
	}
	if totalX != 0 || totalY != -44 {
		t.Fatalf("vertical travel = (%v,%v), want (0,-44)", totalX, totalY)
	}
}

func TestMergeSelectionCaps(t *testing.T) {
	selection := make([]assets.Entity, 0, 14)
	for i := 0; i < 14; i++ {
		selection = mergeSelection(selection, assets.Entity{ID: uint16(i), Kind: 0}, false)
	}
	if len(selection) != 12 {
		t.Fatalf("unit selection count = %d, want 12", len(selection))
	}
	selection = mergeSelection(selection, assets.Entity{ID: 100, Kind: 1}, false)
	selection = mergeSelection(selection, assets.Entity{ID: 101, Kind: 2}, false)
	if len(selection) != 13 {
		t.Fatalf("unit/special selection count = %d, want 13", len(selection))
	}
	selection = mergeSelection(selection, assets.Entity{ID: 100, Kind: 1}, true)
	if len(selection) != 12 {
		t.Fatalf("Ctrl toggle left %d entries, want 12", len(selection))
	}
}

// TestScrollWorldDeltaMatchesIntegrate pins the linear conversion against the
// fixed-point the original port at several zoom scales.
func TestScrollWorldDeltaMatchesIntegrate(t *testing.T) {
	for _, scale := range []int{16, 32, 64} {
		dx, dy, _, _ := integrateScrollCamera(32, -16, 0, 0, scale)
		wx, wy := scrollWorldDelta(32, -16, scale)
		if math.Abs(dx-wx) > 1.01 || math.Abs(dy-wy) > 1.01 {
			t.Errorf("scale %d: integrate (%v,%v) vs linear (%v,%v)", scale, dx, dy, wx, wy)
		}
	}
}

// TestCameraMovesEveryFrame: with a held key the camera must advance on every
// rendered frame (no 0-tick stalls) and cover the same distance per second as
// the original 25 ms tick model.
func TestCameraMovesEveryFrame(t *testing.T) {
	for _, hz := range []float64{60, 144} {
		g := &game{zoom: 1}
		g.scrollVX = 32 // already at max velocity
		dt := 1 / hz
		prev := g.camX
		var minStep, maxStep = math.Inf(1), 0.0
		frames := int(hz)
		for f := 0; f < frames; f++ {
			// updateCamera reads the keyboard; drive the tick/integration
			// part directly the same way it does.
			var acc float64
			for rem := dt; rem > 0; {
				step := math.Min(rem, 0.025-g.scrollTimer)
				acc += float64(g.scrollVX) * step / 0.025
				g.scrollTimer += step
				rem -= step
				if g.scrollTimer >= 0.025-1e-9 {
					g.scrollTimer = 0
				}
			}
			dx, _ := scrollWorldDelta(acc, 0, 64)
			g.camX += dx
			s := g.camX - prev
			prev = g.camX
			minStep, maxStep = math.Min(minStep, s), math.Max(maxStep, s)
		}
		if minStep <= 0 {
			t.Errorf("%.0f Hz: a frame did not move the camera", hz)
		}
		if maxStep-minStep > 1e-6 {
			t.Errorf("%.0f Hz: per-frame step varies %v..%v", hz, minStep, maxStep)
		}
		if want := 1280.0; math.Abs(g.camX-want) > 1e-6 {
			t.Errorf("%.0f Hz: 1 s at max speed = %v px, want %v", hz, g.camX, want)
		}
	}
}

func TestSelectionBucketsAndEnemyInspection(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.029")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Player in 029 is 2 (Sajiki). Find an enemy unit (owner != 2), an enemy
	// building (owner != 2), and a local unit (owner == 2).
	var enemyUnit, enemyBld, ownUnit assets.Entity
	for _, e := range sg.Entities {
		if !e.Active {
			continue
		}
		if e.Kind == 0 && e.Owner == 1 && e.Unit.Target == -1 && enemyUnit.ID == 0 {
			enemyUnit = e
		}
		if e.Kind == 1 && e.Owner == 1 && enemyBld.ID == 0 {
			enemyBld = e
		}
		if e.Kind == 0 && e.Owner == 2 && e.Slot != sim.SlotCriminal && e.Unit.Target == -1 && ownUnit.ID == 0 {
			ownUnit = e
		}
	}
	if enemyUnit.ID == 0 || enemyBld.ID == 0 || ownUnit.ID == 0 {
		t.Fatalf("missing test entities: enemyUnit=%d enemyBld=%d ownUnit=%d", enemyUnit.ID, enemyBld.ID, ownUnit.ID)
	}

	w := sim.NewWorld(sg, glob)
	g := &game{
		renderer: gfx.NewRenderer(glob),
		save:     sg,
		odb:      odb,
		sim:      w,
		player:   int(sg.LocalFaction),
		panel:    ui.PanelNone,
		zoom:     1,
	}
	g.initCityList()

	// Bucket classification matches the original.
	if b, lim, ok := g.selectionBucket(ownUnit); !ok || b != 0 || lim != 12 {
		t.Fatalf("ownUnit bucket = (%d,%d,%v), want (0,12,true)", b, lim, ok)
	}
	if b, lim, ok := g.selectionBucket(enemyUnit); !ok || b != 1 || lim != 12 {
		t.Fatalf("enemyUnit bucket = (%d,%d,%v), want (1,12,true)", b, lim, ok)
	}
	if b, lim, ok := g.selectionBucket(enemyBld); !ok || b != 4 || lim != 1 {
		t.Fatalf("enemyBld bucket = (%d,%d,%v), want (4,1,true)", b, lim, ok)
	}
	crim := ownUnit
	crim.Slot = sim.SlotCriminal
	if b, _, ok := g.selectionBucket(crim); !ok || b != 1 {
		t.Fatalf("Criminal bucket = (%d,%v), want (1,true)", b, ok)
	}

	// Selecting an enemy unit opens PanelUnitInfo for inspection without
	// command buttons, and right-clicking does not command it.
	g.setSelection([]assets.Entity{enemyUnit})
	if g.panel != ui.PanelUnitInfo || g.unitInfo == nil {
		t.Fatalf("enemy unit panel = %d, unitInfo = %+v", g.panel, g.unitInfo)
	}
	obj, _ := odb.At(enemyUnit.Layer, enemyUnit.Slot)
	if btns := g.unitInfo.Buttons(obj, g.player); len(btns) != 0 {
		t.Fatalf("enemy unit Buttons = %+v, want none", btns)
	}
	if len(g.menu) == 0 || g.menu[len(g.menu)-1].Command != ui.CommandInformation {
		t.Fatalf("enemy unit menu = %+v", g.menu)
	}
	prevTask := enemyUnit.Unit.Task
	g.rightX0, g.rightY0, g.dragX1, g.dragY1 = 100, 100, 100, 100
	g.handleMapRightRelease()
	if cur, _ := sg.EntityByID(enemyUnit.ID); cur.Unit.Task != prevTask || w.Unit(enemyUnit.ID).Moving {
		t.Fatalf("enemy unit was commanded: task %d->%d moving=%v", prevTask, cur.Unit.Task, w.Unit(enemyUnit.ID).Moving)
	}

	// Selecting an enemy building opens PanelBuildingInfo.
	g.setSelection([]assets.Entity{enemyBld})
	if g.panel != ui.PanelBuildingInfo {
		t.Fatalf("enemy building panel = %d, want PanelBuildingInfo", g.panel)
	}

	// Left-click hit test on a real prop of enemyUnit (ignoring fog for
	// deterministic offscreen pick) selects enemyUnit; dragging over both
	// enemyUnit and ownUnit picks only ownUnit.
	prop := engine.SpriteAt{
		TX: enemyUnit.X, TY: enemyUnit.Y,
		W: 16, H: 16, HotX: 8, HotY: 8, HasHot: true,
		EntityID: enemyUnit.ID, EntityKind: enemyUnit.Kind, HasEntity: true,
		Pix: make([]byte, 16*16*4),
	}
	for i := 3; i < len(prop.Pix); i += 4 {
		prop.Pix[i] = 255
	}
	g.props = []engine.SpriteAt{prop}
	g.camX, g.camY = gfx.TileCenter(enemyUnit.X, enemyUnit.Y)
	lift := int(sg.At(enemyUnit.X, enemyUnit.Y).Height) - gfx.FlatHeight
	g.dragX0, g.dragY0 = ui.MapWidth/2, ui.LogicalHeight/2+gfx.TileStepY-lift
	g.dragX1, g.dragY1 = g.dragX0, g.dragY0
	g.handleMapLeftRelease(time.Now())
	if len(g.selection) != 1 || g.selection[0].ID != enemyUnit.ID {
		t.Fatalf("left-click on enemy unit = %+v, want entity %d", g.selection, enemyUnit.ID)
	}
	// Double-click on enemy unit must not call selectSameType / switch away.
	g.handleMapLeftRelease(time.Now())
	if len(g.selection) != 1 || g.selection[0].ID != enemyUnit.ID {
		t.Fatalf("double-click on enemy unit = %+v, want entity %d", g.selection, enemyUnit.ID)
	}
	// Drag over both ownUnit and enemyUnit picks ownUnit (bucket 0 > bucket 1).
	ownProp := prop
	ownProp.TX, ownProp.TY = enemyUnit.X, enemyUnit.Y
	ownProp.EntityID, ownProp.EntityKind = ownUnit.ID, ownUnit.Kind
	g.props = []engine.SpriteAt{prop, ownProp}
	g.dragX0, g.dragY0 = ui.MapWidth/2-20, ui.LogicalHeight/2+gfx.TileStepY-lift-20
	g.dragX1, g.dragY1 = ui.MapWidth/2+20, ui.LogicalHeight/2+gfx.TileStepY-lift+20
	g.handleMapLeftRelease(time.Now())
	if len(g.selection) != 1 || g.selection[0].ID != ownUnit.ID {
		t.Fatalf("mixed drag selection = %+v, want ownUnit %d", g.selection, ownUnit.ID)
	}
}

// TestDoubleClickRadius5 verifies the original's nearby/visible/Shift/Ctrl
// predicates: units within dx²+dy² < 25 (toroidal) of the clicked unit are
// gathered up to 12, units at distance >= 5 or of a different slot are excluded,
// Shift preserves prior bucket-0 selection, and Ctrl toggles selected units.
func TestDoubleClickRadius5(t *testing.T) {
	ref := testdata.EN()
	savePath := filepath.Join(ref, "Savegames", "SAVEGAME.000")
	dataDir := filepath.Join(ref, "Data")
	if _, err := os.Stat(savePath); err != nil {
		t.Skip("original game files not present")
	}
	tiles, err := assets.LoadGlobalTiles(dataDir)
	if err != nil {
		t.Fatalf("LoadGlobalTiles: %v", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dataDir, "dv.odb"))
	if err != nil {
		t.Fatalf("LoadODB: %v", err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatalf("LoadSavegameODB: %v", err)
	}

	mkUnit := func(id uint16, x, y, slot int) assets.Entity {
		return assets.Entity{
			ID: id, Kind: 0, X: x, Y: y, W: 1, H: 1,
			Layer: int(sg.LocalFaction), Slot: slot,
			Owner: sg.LocalFaction, Active: true,
			BodyDecoded: true, Unit: assets.UnitState{Active: true, Task: -1, Target: -1, Workplace: -1},
		}
	}
	// Place centre at (1, 1) so toroidal wrap (-3, -3) -> (N-2, N-2) is also tested:
	// dx=3, dy=3 -> 18 < 25 (inside radius 5), whereas (1, 6) has dy=5 -> 25 >= 25 (outside).
	n := sg.N
	sg.Entities = []assets.Entity{
		mkUnit(100, 1, 1, 9),                 // clicked Transporter
		mkUnit(101, 4, 4, 9),                 // dx=3, dy=3 => 18 < 25 (inside)
		mkUnit(102, (1-3+n)%n, (1-3+n)%n, 9), // toroidal wrap dx=-3, dy=-3 => 18 < 25 (inside)
		mkUnit(103, 1, 6, 9),                 // dy=5 => 25 >= 25 (outside)
		mkUnit(104, 2, 2, 19),                // different slot (Woodcutter, inside disc)
	}

	pix := make([]byte, 16*16*4)
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	var props []engine.SpriteAt
	for _, e := range sg.Entities {
		props = append(props, engine.SpriteAt{
			TX: e.X, TY: e.Y, W: 16, H: 16, HotX: 8, HotY: 8, HasHot: true,
			EntityID: e.ID, EntityKind: e.Kind, HasEntity: true, Pix: pix,
		})
	}
	g := &game{
		save:     sg,
		odb:      odb,
		player:   int(sg.LocalFaction),
		renderer: gfx.NewRenderer(tiles),
		props:    props,
		zoom:     1,
	}
	g.camX, g.camY = gfx.TileCenter(1, 1)

	g.selectSameType(sg.Entities[0], false, false)
	got := map[uint16]bool{}
	for _, e := range g.selection {
		got[e.ID] = true
	}
	if len(got) != 3 || !got[100] || !got[101] || !got[102] || got[103] || got[104] {
		t.Fatalf("double-click radius-5 selection = %v, want {100,101,102}", got)
	}

	// Shift preserves an existing bucket-0 unit (104) while adding the double-click set.
	g.setSelection([]assets.Entity{sg.Entities[4]})
	g.selectSameType(sg.Entities[0], true, false)
	got = map[uint16]bool{}
	for _, e := range g.selection {
		got[e.ID] = true
	}
	if len(got) != 4 || !got[104] || !got[100] || !got[101] || !got[102] {
		t.Fatalf("Shift+double-click selection = %v, want {104,100,101,102}", got)
	}

	// Ctrl toggles already-selected units out.
	g.selectSameType(sg.Entities[0], true, true)
	got = map[uint16]bool{}
	for _, e := range g.selection {
		got[e.ID] = true
	}
	if len(got) != 1 || !got[104] {
		t.Fatalf("Ctrl+double-click toggle = %v, want {104}", got)
	}

	// End-to-end two rapid left-clicks via handleMapLeftRelease trigger the original.
	g.setSelection(nil)
	lift := int(sg.At(1, 1).Height) - gfx.FlatHeight
	g.dragX0, g.dragY0 = ui.MapWidth/2, ui.LogicalHeight/2+gfx.TileStepY-lift
	g.dragX1, g.dragY1 = g.dragX0, g.dragY0
	t0 := time.Now()
	g.handleMapLeftRelease(t0)
	if len(g.selection) != 1 || g.selection[0].ID != 100 {
		t.Fatalf("click 1 selection = %+v, want entity 100", g.selection)
	}
	g.handleMapLeftRelease(t0.Add(100 * time.Millisecond))
	got = map[uint16]bool{}
	for _, e := range g.selection {
		got[e.ID] = true
	}
	if len(got) != 3 || !got[100] || !got[101] || !got[102] {
		t.Fatalf("handleMapLeftRelease double-click = %v, want {100,101,102}", got)
	}
}

func TestControlGroupsAndTownHallRename(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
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
	wdb, err := assets.LoadWDB(filepath.Join(dir, "dv.wdb"))
	if err != nil {
		t.Fatal(err)
	}
	tdb, err := assets.LoadTextTable(filepath.Join(dir, "DV.tdb"))
	if err != nil {
		t.Fatal(err)
	}
	tables := map[int32]*assets.InfoTable{}
	for i, fn := range factionNames {
		if it, err := assets.LoadInfoTable(filepath.Join(dir, fn, "DV.idb")); err == nil {
			tables[int32(i)] = it
		}
	}

	g := loadHeadlessGame(t, dir, savePath, odb, glob, sprites, wdb, tdb, tables)
	var units []assets.Entity
	var th, res assets.Entity
	for _, e := range g.save.Entities {
		if !e.Active {
			continue
		}
		switch {
		case e.Kind == 0 && e.Layer == g.player && e.Slot != sim.SlotCriminal && e.Unit.Target == -1 && len(units) < 2:
			units = append(units, e)
		case e.Kind == 1 && e.Layer == g.player && e.Slot == 0x28 && th.ID == 0:
			th = e
		case e.Kind == 2 && res.ID == 0:
			res = e
		}
	}
	if len(units) < 2 || th.ID == 0 || res.ID == 0 {
		t.Fatalf("missing test entities: units=%d th=%d res=%d", len(units), th.ID, res.ID)
	}

	// Resources and foreign selections are rejected by Ctrl+N.
	g.setSelection([]assets.Entity{res})
	if g.assignGroup(1) {
		t.Fatal("assignGroup accepted resource selection")
	}

	// Assign group 1 (local units) and group 2 (Town hall).
	g.setSelection(units)
	if !g.assignGroup(1) {
		t.Fatal("assignGroup(1) failed for local units")
	}
	g.setSelection([]assets.Entity{th})
	if !g.assignGroup(2) {
		t.Fatal("assignGroup(2) failed for local Town hall")
	}

	// First recall selects group 1 without moving camera; second recall centres on units[0].
	g.camX, g.camY = 0, 0
	if !g.recallGroup(1) {
		t.Fatal("first recallGroup(1) failed")
	}
	if len(g.selection) != 2 || g.selection[0].ID != units[0].ID || g.selection[1].ID != units[1].ID {
		t.Fatalf("recallGroup(1) selection = %+v", g.selection)
	}
	if g.camX != 0 || g.camY != 0 {
		t.Fatalf("first recall moved camera to (%.0f,%.0f)", g.camX, g.camY)
	}
	if !g.recallGroup(1) {
		t.Fatal("second recallGroup(1) failed")
	}
	wantCX, wantCY := gfx.TileCenter(units[0].X, units[0].Y)
	if g.camX != wantCX || g.camY != wantCY {
		t.Fatalf("repeated recall camera = (%.0f,%.0f), want (%.0f,%.0f)", g.camX, g.camY, wantCX, wantCY)
	}

	// Normal selection resets so the next recall of 1 selects without centring.
	g.setSelection([]assets.Entity{th})
	g.camX, g.camY = 0, 0
	if !g.recallGroup(1) || g.camX != 0 || g.camY != 0 {
		t.Fatalf("recall after setSelection should not centre, cam=(%.0f,%.0f)", g.camX, g.camY)
	}

	// Hidden/dead entity is pruned from group and active selection.
	g.entityHidden(units[0].ID)
	if len(g.selection) != 1 || g.selection[0].ID != units[1].ID {
		t.Fatalf("selection after entityHidden = %+v, want [%d]", g.selection, units[1].ID)
	}

	// Persist groups via saveTo and reload in a fresh game instance.
	out := filepath.Join(t.TempDir(), "SAVEGAME.GRP")
	if err := g.saveTo(out); err != nil {
		t.Fatalf("saveTo: %v", err)
	}
	g2 := loadHeadlessGame(t, dir, out, odb, glob, sprites, wdb, tdb, tables)
	g2.restoreControlGroups()
	if !g2.recallGroup(2) || len(g2.selection) != 1 || g2.selection[0].ID != th.ID {
		t.Fatalf("reloaded recallGroup(2) = %+v, want Town hall %d", g2.selection, th.ID)
	}

	// Click RENAME button on Town hall panel 1 and commit a new city name.
	btn := g2.buildingButtonAt(ui.DetailX+115, ui.DetailY+145)
	if btn == nil || btn.Kind != ui.BuildingRename {
		t.Fatalf("expected enabled RENAME button, got %+v", btn)
	}
	origCity := g2.buildingInfo.City
	g2.pressBuildingButton(*btn)
	if g2.rename == nil || g2.rename.Text != origCity {
		t.Fatalf("rename dialog = %+v, want seeded %q", g2.rename, origCity)
	}
	g2.rename.Text = "Newhaven"
	g2.commitRename()
	if g2.rename != nil {
		t.Fatal("rename dialog stayed open after commit")
	}
	if g2.buildingInfo.City != "Newhaven" {
		t.Fatalf("buildingInfo.City = %q, want Newhaven", g2.buildingInfo.City)
	}
}

func TestHomeCentresOnSelection(t *testing.T) {
	g := &game{camX: 7, camY: 9}
	g.centreOnSelection()
	if g.camX != 7 || g.camY != 9 {
		t.Fatalf("empty selection moved the camera to (%v,%v)", g.camX, g.camY)
	}
	g.selection = []assets.Entity{{ID: 1, X: 40, Y: 61}, {ID: 2, X: 3, Y: 4}}
	g.centreOnSelection()
	wx, wy := gfx.TileCenter(40, 61)
	if g.camX != wx || g.camY != wy {
		t.Fatalf("camera = (%v,%v), want first selected cell (%v,%v)", g.camX, g.camY, wx, wy)
	}
}

// TestScreenSizeFollowsLayout: input maps the cursor against the size
// ebiten passes to Layout, not the requested window size (a tiling window
// manager resizes the window without a resize event first).
func TestScreenSizeFollowsLayout(t *testing.T) {
	defer setScreenSize(screenW, screenH)
	setScreenSize(1280, 1400)
	if w, h := screenSize(); w != 1280 || h != 1400 {
		t.Fatalf("screenSize = %dx%d after Layout 1280x1400", w, h)
	}
	a := &app{}
	if w, h := a.Layout(900, 700); w != 900 || h != 700 {
		t.Fatalf("Layout = %dx%d", w, h)
	}
	if w, h := screenSize(); w != 900 || h != 700 {
		t.Fatalf("screenSize = %dx%d after Layout 900x700", w, h)
	}
}
