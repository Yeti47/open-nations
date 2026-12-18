package ui

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestMenuLayoutScreensAndHitTesting(t *testing.T) {
	mx, my, ok := MenuPoint(MenuOriginX+300, MenuOriginY+270)
	if !ok || mx != 300 || my != 270 {
		t.Fatalf("MenuPoint = (%d,%d,%v), want (300,270,true)", mx, my, ok)
	}
	if _, _, ok := MenuPoint(0, 0); ok {
		t.Fatal("MenuPoint(0, 0) unexpectedly inside 800x600 menu area")
	}

	// Main menu buttons.
	mainLayout := BuildMenuLayout(nil, &MenuState{Screen: MenuMain})
	if mainLayout.Background != "MAINMENU" {
		t.Fatalf("main background = %q, want MAINMENU", mainLayout.Background)
	}
	if got := mainLayout.ButtonAt(350, 270); got != BtnSinglePlayer {
		t.Fatalf("main ButtonAt(350,270) = %v, want BtnSinglePlayer", got)
	}
	if got := mainLayout.ButtonAt(350, 370); got != BtnLoadGame {
		t.Fatalf("main ButtonAt(350,370) = %v, want BtnLoadGame", got)
	}
	if got := mainLayout.ButtonAt(350, 470); got != BtnExitGame {
		t.Fatalf("main ButtonAt(350,470) = %v, want BtnExitGame", got)
	}

	// Faction screen sprites + hover plate.
	fac := &MenuState{Screen: MenuFaction, HoverButton: BtnFactionAmazons}
	facLayout := BuildMenuLayout(nil, fac)
	if facLayout.Background != "RASSENWAHL" {
		t.Fatalf("faction background = %q, want RASSENWAHL", facLayout.Background)
	}
	if got := facLayout.ButtonAt(380, 200); got != BtnFactionAmazons {
		t.Fatalf("faction ButtonAt(380,200) = %v, want BtnFactionAmazons", got)
	}
	if got := facLayout.ButtonAt(100, 250); got != BtnFactionPimmons {
		t.Fatalf("faction ButtonAt(100,250) = %v, want BtnFactionPimmons", got)
	}
	if got := facLayout.ButtonAt(560, 200); got != BtnFactionSajiki {
		t.Fatalf("faction ButtonAt(560,200) = %v, want BtnFactionSajiki", got)
	}
	hasHoverPlate := false
	for _, sp := range facLayout.Sprites {
		if sp.Name == "AMAZONEN" && sp.X == 270 && sp.Y == 460 {
			hasHoverPlate = true
		}
	}
	if !hasHoverPlate {
		t.Fatalf("hovered Amazons missing AMAZONEN nameplate sprite in %+v", facLayout.Sprites)
	}

	// Pause menu + briefing art & portraits.
	pauseLayout := BuildMenuLayout(nil, &MenuState{Screen: MenuPause, InGame: true})
	if got := pauseLayout.ButtonAt(350, 260); got != BtnReadMission {
		t.Fatalf("pause ButtonAt(350,260) = %v, want BtnReadMission", got)
	}
	if got := pauseLayout.ButtonAt(350, 440); got != BtnResume {
		t.Fatalf("pause ButtonAt(350,440) = %v, want BtnResume", got)
	}

	brief := &MenuState{
		Screen:          MenuBriefing,
		BriefingTitle:   "Mission 1",
		BriefingBody:    "Line 1\nLine 2\nLine 3",
		BriefingPresent: [3]bool{true, false, true},
	}
	briefLayout := BuildMenuLayout(nil, brief)
	if briefLayout.Background != "BRIEFINGSCREEN" {
		t.Fatalf("brief background = %q, want BRIEFINGSCREEN", briefLayout.Background)
	}
	var ama, pim, saj bool
	for _, sp := range briefLayout.Sprites {
		switch sp.Name {
		case "AMABRIEF":
			ama = sp.X == 344 && sp.Y == 20
		case "PIMBRIEF":
			pim = true
		case "SABRIEF":
			saj = sp.X == 511 && sp.Y == 55
		}
	}
	if !ama || pim || !saj {
		t.Fatalf("brief portraits ama=%v pim=%v saj=%v, want true/false/true", ama, pim, saj)
	}
	if got := briefLayout.ButtonAt(280, 480); got != BtnBack {
		t.Fatalf("brief ButtonAt(280,480) = %v, want BtnBack", got)
	}
	if got := briefLayout.ButtonAt(520, 480); got != BtnOK {
		t.Fatalf("brief ButtonAt(520,480) = %v, want BtnOK", got)
	}

	// List hit testing and scrollbar track mapping.
	msLayout := BuildMenuLayout(nil, &MenuState{
		Screen:   MenuMissionSelect,
		Missions: []string{"Alpha", "Beta", "Gamma"},
	})
	if got := msLayout.ListRowAt(300, 330+20); got != 1 {
		t.Fatalf("ListRowAt row 1 = %d, want 1", got)
	}
	if got := ScrollFromTrack(300, image.Rect(672, 258, 702, 454), 10); got < 1 || got >= 10 {
		t.Fatalf("ScrollFromTrack mid = %d, want 1..9", got)
	}
}

func TestMenuTextColors(t *testing.T) {
	if got := menuButtonColor(MenuButton{ID: BtnLoadGame}, false); got != menuColorNormal {
		t.Fatalf("normal button color = %v, want %v", got, menuColorNormal)
	}
	if got := menuButtonColor(MenuButton{ID: BtnLoadGame}, true); got != menuColorHover {
		t.Fatalf("hovered button color = %v, want %v", got, menuColorHover)
	}
	if got := menuButtonColor(MenuButton{ID: BtnMultiPlayer, Disabled: true}, true); got != menuColorDim {
		t.Fatalf("disabled hovered button color = %v, want %v", got, menuColorDim)
	}
	if got := menuListRowColor(0, 1, 2); got != menuColorNormal {
		t.Fatalf("normal row color = %v, want %v", got, menuColorNormal)
	}
	if got := menuListRowColor(2, 1, 2); got != menuColorHover {
		t.Fatalf("hovered row color = %v, want %v", got, menuColorHover)
	}
	if got := menuListRowColor(1, 1, 1); got != menuColorHeading {
		t.Fatalf("selected row color = %v, want %v", got, menuColorHeading)
	}
}

// TestFactionPortraitsAnimateWithoutHover: the picker's portraits loop
// whether hovered or not (pump, draw), from frame 0 when the screen
// opens, one frame per 62.5 ms.
func TestFactionPortraitsAnimateWithoutHover(t *testing.T) {
	frames := func(n int) []*ebiten.Image { return make([]*ebiten.Image, n) }
	r := &Renderer{menuSprites: &SpriteArchive{frames: map[string][]*ebiten.Image{
		"AZ": frames(10), "PI": frames(12), "SA_B": frames(8),
	}}}
	frameOf := func(st *MenuState, name string) int {
		for _, s := range BuildMenuLayout(r, st).Sprites {
			if s.Name == name {
				return s.Frame
			}
		}
		t.Fatalf("no %s sprite", name)
		return -1
	}
	st := &MenuState{Screen: MenuFaction, HoverRow: -1}
	for _, name := range []string{"AZ", "PI", "SA_B"} {
		if f := frameOf(st, name); f != 0 {
			t.Fatalf("%s opens on frame %d, want 0", name, f)
		}
	}
	st.AnimSec = 0.7 // 11 steps of 62.5 ms
	for name, want := range map[string]int{"AZ": 1, "PI": 11, "SA_B": 3} {
		if f := frameOf(st, name); f != want {
			t.Fatalf("%s at 0.7 s without hover: frame %d, want %d", name, f, want)
		}
	}
}

// TestEndGamePromptWraps: the original's prompt [203] is a wrapped-text
// widget in dv18pt over (250,270)..(575,399); the original breaks it
// between "WANT" and "TO".
func TestEndGamePromptWraps(t *testing.T) {
	dir := testdata.EN("Data")
	font, err := assets.LoadFont(filepath.Join(dir, "dv18pt.dvf"))
	if err != nil {
		t.Skipf("original font not present (%v)", err)
	}
	tdb, err := assets.LoadTextTable(filepath.Join(dir, "DV.tdb"))
	if err != nil {
		t.Skipf("DV.tdb not present (%v)", err)
	}
	text, _ := tdb.Text(203)
	l := BuildMenuLayout(nil, &MenuState{Screen: MenuConfirm, ConfirmAction: ConfirmEndGame})
	if len(l.Labels) != 1 || !l.Labels[0].Wrap || l.Labels[0].FontSize != 18 {
		t.Fatalf("labels %+v", l.Labels)
	}
	rect := l.Labels[0].Rect
	lines, _ := NewFontRenderer(font).WrapLines(text, rect.Dx()+1)
	if len(lines) != 2 || !strings.HasSuffix(strings.TrimSpace(strings.ToUpper(lines[0])), "WANT") {
		t.Fatalf("%q wraps as %q", text, lines)
	}
}

// TestFactionButtonsSizedFromSprites: the original sizes the faction
// picker's picture buttons to the sprite's content box, so the German
// SA_B (346x393) gets a larger hit area than the English one (271x323).
func TestFactionButtonsSizedFromSprites(t *testing.T) {
	for _, c := range []struct {
		dir  string
		want image.Rectangle
	}{
		{testdata.EN("Data"), image.Rect(486, 100, 486+271, 100+323)},
		{testdata.Original("de", "Data"), image.Rect(486, 100, 486+346, 100+393)},
	} {
		r, err := NewRenderer(c.dir, "Sajiki")
		if err != nil || r.menuSprites == nil {
			t.Logf("%s: skipped (%v)", c.dir, err)
			continue
		}
		lay := BuildMenuLayout(r, &MenuState{Screen: MenuFaction})
		for _, b := range lay.Buttons {
			if b.ID == BtnFactionSajiki && b.Rect != c.want {
				t.Errorf("%s: Sajiki button %v, want %v", c.dir, b.Rect, c.want)
			}
		}
	}
}
