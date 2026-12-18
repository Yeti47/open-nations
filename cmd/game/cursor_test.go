package main

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/ui"
)

func TestGameCursorSelection(t *testing.T) {
	g := game{player: 1}
	for _, tc := range []struct {
		name          string
		onMap, patrol bool
		selection     []assets.Entity
		want          int
	}{
		{name: "default", onMap: true, want: cursorDefault},
		{name: "foreign soldier", onMap: true, selection: []assets.Entity{{Layer: 0, Slot: 0x1D}}, want: cursorDefault},
		{name: "own building", onMap: true, selection: []assets.Entity{{Kind: 1, Layer: 1, Slot: 0x24}}, want: cursorDefault},
		{name: "own hunter", onMap: true, selection: []assets.Entity{{Layer: 1, Slot: 0x11}}, want: cursorArmed},
		{name: "mixed own slots", onMap: true, selection: []assets.Entity{{Layer: 1, Slot: 9}, {Layer: 1, Slot: 0x1A}}, want: cursorArmed},
		{name: "own soldier", onMap: true, selection: []assets.Entity{{Layer: 1, Slot: 0x24}}, want: cursorArmed},
		{name: "patrol overrides selection", onMap: true, patrol: true, selection: []assets.Entity{{Layer: 1, Slot: 0x24}}, want: cursorPatrol},
		{name: "panel while patrolling", patrol: true, want: cursorDefault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g.patrolMode, g.selection = tc.patrol, tc.selection
			if got := g.cursorIndex(tc.onMap); got != tc.want {
				t.Fatalf("cursor = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestCompactMapEdgeAndPager(t *testing.T) {
	l, err := ui.LayoutForWidth(800)
	if err != nil {
		t.Fatal(err)
	}
	g := game{layout: l}
	if x, y := edgeScrollInLayout(true, 607, 599, false, l); x != 4 || y != 4 {
		t.Fatalf("compact lower-right map scroll = (%d,%d)", x, y)
	}
	if x, y := edgeScrollInLayout(true, 608, 599, false, l); x != 0 || y != 0 {
		t.Fatalf("panel scrolls the map: (%d,%d)", x, y)
	}
	// the original's pager: PFEILRECHTS at x+101 is the up arrow (row--)
	// and exists only from row 1; PFEILLINKS at x+20 steps down.
	g.panel, g.buildItems = ui.PanelBuild, make([]ui.BuildItem, 15)
	upX, downX := l.PanelInputX(713), l.PanelInputX(632)
	if got := g.buildPagerAt(upX, 585); got != 0 {
		t.Fatalf("up arrow hit on row 0 = %d", got)
	}
	if got := g.buildPagerAt(downX, 587); got != 1 {
		t.Fatalf("compact down pager hit = %d", got)
	}
	g.listRow = 1
	if got := g.buildPagerAt(upX, 585); got != -1 {
		t.Fatalf("compact up pager hit = %d", got)
	}
}

// TestListStepRows: each pager press or wheel notch moves the list one
// row, and stops where the original creates no button.
func TestListStepRows(t *testing.T) {
	l, err := ui.LayoutForWidth(800)
	if err != nil {
		t.Fatal(err)
	}
	g := game{layout: l, panel: ui.PanelBuild, buildItems: make([]ui.BuildItem, 15)}
	// 8 visible in 2 columns: rows 0..4 (ceil((15-8)/2) = 4 steps).
	for want := 1; want <= 4; want++ {
		g.stepList(1)
		if g.listRow != want {
			t.Fatalf("down step %d: row %d", want, g.listRow)
		}
	}
	g.stepList(1)
	if g.listRow != 4 {
		t.Fatalf("stepped past the last row: %d", g.listRow)
	}
	g.stepList(-1)
	if g.listRow != 3 {
		t.Fatalf("up step: row %d", g.listRow)
	}
	g.panel = ui.PanelNone
	g.stepList(-1)
	if g.listRow != 3 {
		t.Fatalf("no list panel moved the row: %d", g.listRow)
	}
}
