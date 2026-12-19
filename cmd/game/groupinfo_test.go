package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestGroupPanelCallbacks exercises panel 2 (event 0x10): a selection of
// several units opens it, the icon's left click keeps only that unit, the
// right-release callback drops one.
func TestGroupPanelCallbacks(t *testing.T) {
	dir := testdata.EN("Data")
	path := testdata.EN("Savegames", "SAVEGAME.071")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(path, odb)
	if err != nil {
		t.Fatal(err)
	}
	var units []assets.Entity
	for _, e := range sg.Entities {
		if e.Kind == 0 && e.Active && e.HasArt {
			units = append(units, e)
			if len(units) == 14 {
				break
			}
		}
	}
	if len(units) < 14 {
		t.Skip("save has too few units on the map")
	}
	g := &game{save: sg, odb: odb, panel: ui.PanelNone}

	g.setSelection(units[:3])
	if g.panel != ui.PanelGroupInfo || g.groupInfo == nil || len(g.groupInfo.Members) != 3 {
		t.Fatalf("3 units: panel %d, info %+v", g.panel, g.groupInfo)
	}
	for i, m := range g.groupInfo.Members {
		if m.ID != units[i].ID || int32(m.HP) != units[i].HP {
			t.Errorf("member %d = %+v, want id %d hp %d", i, m, units[i].ID, units[i].HP)
		}
		rc := ui.GroupIconRect(i)
		if got := g.groupInfo.IconAt(rc.Min.X+3, rc.Min.Y+3); got != i {
			t.Errorf("IconAt member %d = %d", i, got)
		}
	}
	// The icon grid is 3 columns of 60 px, rows of 45 from y 0x32.
	if a, b := ui.GroupIconRect(0), ui.GroupIconRect(4); b.Min.X-a.Min.X != 60 || b.Min.Y-a.Min.Y != 45 {
		t.Errorf("grid step %v -> %v", a, b)
	}

	// Right release on the second icon drops it; the panel stays with two.
	g.groupDrop(units[1].ID)
	if len(g.selection) != 2 || g.selection[0].ID != units[0].ID || g.selection[1].ID != units[2].ID || g.panel != ui.PanelGroupInfo {
		t.Fatalf("after drop: %d selected, panel %d", len(g.selection), g.panel)
	}
	// Dropping the next leaves one unit: its own information panel.
	g.groupDrop(units[0].ID)
	if len(g.selection) != 1 || g.panel != ui.PanelUnitInfo {
		t.Fatalf("after second drop: %d selected, panel %d", len(g.selection), g.panel)
	}
	// Dropping the last one empties the selection and closes the panel.
	g.groupDrop(units[2].ID)
	if len(g.selection) != 0 || g.panel != ui.PanelNone {
		t.Fatalf("after last drop: %d selected, panel %d", len(g.selection), g.panel)
	}

	// Left click keeps only the clicked unit.
	g.setSelection(units[:5])
	g.groupKeepOnly(units[3].ID) // not a member: still selectable by id
	if len(g.selection) != 1 || g.selection[0].ID != units[3].ID || g.panel != ui.PanelUnitInfo {
		t.Fatalf("keep only: %d selected, panel %d", len(g.selection), g.panel)
	}

	// Twelve is the most the panel lists (12 slots).
	g.setSelection(units[:12])
	if len(g.groupInfo.Members) != 12 {
		t.Errorf("12 selected: %d members", len(g.groupInfo.Members))
	}
	ev := ui.NewGroupInfo(units)
	if len(ev.Members) != 12 {
		t.Errorf("NewGroupInfo over 14 units: %d members, want 12", len(ev.Members))
	}

	// The refresh task rebuilds it from live state (0x2F).
	g.refreshPanel(int32(g.player))
	if g.panel != ui.PanelGroupInfo || len(g.groupInfo.Members) != 12 {
		t.Errorf("after refresh: panel %d", g.panel)
	}
}
