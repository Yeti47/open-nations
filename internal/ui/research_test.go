package ui

import (
	"image"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func rowIDs(rows []ListRow) []int32 {
	ids := make([]int32, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

// TestListBoxGeometry pins the original for both panels: three 14-px rows
// (measured in the VM), items x 8..135 inside the LISTBOX at window (1,
// y).
func TestListBoxGeometry(t *testing.T) {
	if ResearchList.Visible() != 3 || HistoryList.Visible() != 3 {
		t.Fatalf("visible rows %d/%d, want 3/3", ResearchList.Visible(), HistoryList.Visible())
	}
	if got := ResearchList.RowRect(0); got != image.Rect(PanelX+9, 441+14, PanelX+137, 441+28) {
		t.Fatalf("research row 0 = %v", got)
	}
	if got := HistoryList.RowRect(2); got != image.Rect(PanelX+9, 401+11+28, PanelX+137, 401+11+42) {
		t.Fatalf("history row 2 = %v", got)
	}
	rows := make([]ListRow, 5)
	if got := ResearchList.RowAt(rows, 2, PanelX+20, 441+14+14); got != 3 {
		t.Fatalf("RowAt = %d, want 3", got)
	}
	if got := ResearchList.RowAt(rows[:1], 0, PanelX+20, 441+14+14); got != -1 {
		t.Fatalf("RowAt past the rows = %d", got)
	}
	if got := ResearchList.ClampOffset(5, 9); got != 2 {
		t.Fatalf("ClampOffset = %d", got)
	}
	if got := ResearchList.ClampOffset(2, 1); got != 0 {
		t.Fatalf("ClampOffset short list = %d", got)
	}
}

// TestResearchRowsFUN00410490 covers both iterator modes on a synthetic table.
func TestResearchRowsFUN00410490(t *testing.T) {
	info := assets.NewInfoTable([]assets.InfoRecord{
		{ID: 0, Prerequisites: [3]int32{-1, -1, -1}, Cost: 10, Name: "Done"},
		{ID: 1, Prerequisites: [3]int32{0, -1, -1}, Cost: 15, Name: "Ready"},
		{ID: 2, Prerequisites: [3]int32{1, -1, -1}, Cost: 20, Name: "Locked"},
		{ID: 3, Prerequisites: [3]int32{-1, -1, -1}, Cost: 20, Name: "Running"},
		{ID: 4, Prerequisites: [3]int32{-1, 99, -1}, Cost: 20, Name: "BadPrereq"},
	})
	p := &assets.PlayerState{}
	p.Research[0].Progress = 10
	p.Research[3].Flag = 1
	rows := ResearchRows(p, info, false, "%s (%d)")
	if want := []ListRow{{ID: 1, Text: "Ready (60)"}}; !reflect.DeepEqual(rows, want) {
		t.Fatalf("research rows = %v, want %v", rows, want)
	}
	// 2/3 with a finished Library: int(60 * 0.666…) = 40.
	if rows := ResearchRows(p, info, true, "%s (%d)"); rows[0].Text != "Ready (40)" {
		t.Fatalf("library row = %q", rows[0].Text)
	}
	if got := rowIDs(HistoryRows(p, info)); !reflect.DeepEqual(got, []int32{0}) {
		t.Fatalf("history ids = %v", got)
	}
}

// TestResearchViewFUN0041A420 covers the per-draw state of panel 4.
func TestResearchViewFUN0041A420(t *testing.T) {
	builds := 0
	rows := func() []ListRow { builds++; return []ListRow{{ID: 5}, {ID: 6}, {ID: 7}, {ID: 8}} }

	v := NewResearchView(-1)
	v.Update(Research{Active: 3, Percent: 40}, rows)
	if v.List.Selected != 3 || v.StopDisabled || builds != 1 {
		t.Fatalf("running: sel %d stop-disabled %t builds %d", v.List.Selected, v.StopDisabled, builds)
	}
	// The running entry is flagged and not listed: no description, no start.
	if v.DescriptionShown() || v.StartEnabled() {
		t.Fatal("running research must not show a description")
	}
	v.List.Offset = 1
	v.Update(Research{Active: 3, Percent: 41}, rows)
	if builds != 1 || v.List.Offset != 1 {
		t.Fatalf("running refresh rebuilt the list (builds %d, offset %d)", builds, v.List.Offset)
	}

	v = NewResearchView(6)
	v.Update(Research{Active: -1}, rows)
	v.List.Offset = 1
	v.Update(Research{Active: -1}, rows)
	if builds != 3 || v.List.Offset != 0 {
		t.Fatalf("idle refresh must rebuild and reset (builds %d, offset %d)", builds, v.List.Offset)
	}
	if !v.StopDisabled || !v.DescriptionShown() || !v.StartEnabled() {
		t.Fatalf("idle with a listed selection: stop-disabled %t, start %t", v.StopDisabled, v.StartEnabled())
	}

	// Exactly 100% neither defaults the selection nor keeps stop enabled.
	v = NewResearchView(-1)
	v.Update(Research{Active: 2, Percent: 100}, rows)
	if v.List.Selected != -1 || !v.StopDisabled {
		t.Fatalf("100%%: sel %d stop-disabled %t", v.List.Selected, v.StopDisabled)
	}
}

// TestHistoryViewRebuildsOnActiveChange covers the original's
// test of the running research.
func TestHistoryViewRebuildsOnActiveChange(t *testing.T) {
	builds := 0
	rows := func() []ListRow { builds++; return nil }
	v := NewHistoryView(-1)
	v.Update(History{Active: -1}, rows)
	v.Update(History{Active: -1}, rows)
	v.Update(History{Active: 4}, rows)
	if builds != 2 {
		t.Fatalf("builds = %d, want 2", builds)
	}
}

// TestResearchPanelsRealSave pins the Joyshire laboratory of SAVEGAME.000
// and the running Agriculture research of SAVEGAME.070.
func TestResearchPanelsRealSave(t *testing.T) {
	dir := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(dir, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	info, err := assets.LoadInfoTable(filepath.Join(dir, "Data", "Amazons", "DV.idb"))
	if err != nil {
		t.Skipf("DV.idb not present (%v)", err)
	}
	for _, tc := range []struct {
		save    string
		want    Research
		rows    []int32
		history int
	}{
		{"SAVEGAME.000", Research{Active: -1}, []int32{8, 9, 10, 11}, 8},
		{"SAVEGAME.070", Research{Active: 3, Percent: 71}, []int32{4, 5, 6}, 3},
	} {
		s, err := assets.LoadSavegameODB(filepath.Join(dir, "Savegames", tc.save), odb)
		if err != nil {
			t.Skipf("original save not present (%v)", err)
		}
		p, _ := s.PlayerByID(0)
		c, ok := p.CityByID(0)
		if !ok {
			t.Fatalf("%s: no city 0", tc.save)
		}
		if got := NewResearch(s, c, p, info); got != tc.want {
			t.Errorf("%s: research = %+v, want %+v", tc.save, got, tc.want)
		}
		rows := ResearchRows(p, info, false, "%s (%d)")
		if got := rowIDs(rows); !reflect.DeepEqual(got, tc.rows) {
			t.Errorf("%s: research rows %v, want %v", tc.save, got, tc.rows)
		}
		if got := len(HistoryRows(p, info)); got != tc.history {
			t.Errorf("%s: %d inventions, want %d", tc.save, got, tc.history)
		}
	}
}
