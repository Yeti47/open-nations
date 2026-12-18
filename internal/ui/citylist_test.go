package ui

import (
	"image"
	"testing"

	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestCityListEvents covers the list's event semantics: 0x1C appends and
// rebuilds, 0x41 selects only listed cities, 0x4C keeps the selection
// and 0x5E needs a row.
func TestCityListEvents(t *testing.T) {
	c := NewCityList()
	if c.Selected != -1 {
		t.Fatalf("new list selection %d, want -1", c.Selected)
	}
	c.Announce(3, "Alpha")
	c.Announce(5, "Beta")
	c.Announce(9, "Gamma")
	if len(c.Rows) != 3 || c.Selected != 9 {
		t.Fatalf("rows %+v selected %d", c.Rows, c.Selected)
	}
	c.SetStatus(5, sim.CityStatus{Wish: true, Lab: 0xFFFF})
	if len(c.Rows[1].Bubbles) != 1 || c.Rows[1].Bubbles[0].Sprite != "WISH" {
		t.Fatalf("bubbles %+v", c.Rows[1].Bubbles)
	}
	c.SetStatus(77, sim.CityStatus{Wish: true}) // no row: nothing
	c.Select(77)
	if c.Selected != 9 {
		t.Errorf("0x41 for an unlisted city moved the selection to %d", c.Selected)
	}
	c.Select(3)
	if c.Selected != 3 {
		t.Errorf("0x41 selection %d, want 3", c.Selected)
	}

	// A rename (0x1C for a listed id) moves the entry to the end and
	// rebuilds the list box, which drops every bubble.
	c.Announce(3, "Alpha2")
	if got := []int32{c.Rows[0].ID, c.Rows[1].ID, c.Rows[2].ID}; got[0] != 5 || got[1] != 9 || got[2] != 3 {
		t.Errorf("order after rename %v, want [5 9 3]", got)
	}
	if c.Rows[2].Name != "Alpha2" || c.Selected != 3 || len(c.Rows[0].Bubbles) != 0 {
		t.Errorf("after rename: %+v selected %d", c.Rows, c.Selected)
	}

	// 0x4C drops the row but leaves the selection where it was.
	c.Remove(3)
	if len(c.Rows) != 2 || c.Selected != 3 {
		t.Errorf("after 0x4C: rows %+v selected %d", c.Rows, c.Selected)
	}
}

// TestCityListBubbles: the original builds the bubbles in the order
// research, food, criminals, wish, with the click argument city << 16 | id
// and the original's tooltip choice for the food bubble (it reads the
// criminal byte).
func TestCityListBubbles(t *testing.T) {
	c := NewCityList()
	c.Announce(2, "Alpha")
	c.SetStatus(2, sim.CityStatus{Research: true, Lab: 1234, Food: true, Crime: 10, Wish: true})
	b := c.Rows[0].Bubbles
	want := []struct {
		sprite string
		tip    uint32
		arg    uint32
	}{
		{"FORSCHBUBBLE", 190, 2<<16 | 1234},
		{"NAHRUNG", 0x103, 2<<16 | 0xFFFF}, // criminal byte 10 < 50
		{"CRIMINAL", 0x104, 2<<16 | 0xFFFF},
		{"WISH", 0x105, 2<<16 | 0xFFFF},
	}
	if len(b) != len(want) {
		t.Fatalf("bubbles %+v", b)
	}
	for i, w := range want {
		if b[i].Sprite != w.sprite || b[i].Tip != w.tip || b[i].Arg != w.arg {
			t.Errorf("bubble %d = %+v, want %+v", i, b[i], w)
		}
	}
	c.SetStatus(2, sim.CityStatus{Food: true, Crime: 60, Lab: 0xFFFF})
	if b := c.Rows[0].Bubbles; len(b) != 2 || b[0].Tip != 0x102 || b[1].Sprite != "CRIMINAL" {
		t.Errorf("crime 60: %+v, want food tip 0x102 and a criminal bubble", b)
	}
	c.SetStatus(2, sim.CityStatus{Lab: 0xFFFF})
	if len(c.Rows[0].Bubbles) != 0 {
		t.Errorf("an all-clear status left %+v", c.Rows[0].Bubbles)
	}
}

// TestCityListGeometry pins the original's rectangle: five rows from y 200,
// the arrows right aligned to x 140, and the bubbles' placement.
func TestCityListGeometry(t *testing.T) {
	if got := CityListBox.Visible(); got != 5 {
		t.Fatalf("visible rows %d, want (270-200+1)/14 = 5", got)
	}
	r, err := NewRenderer(testdata.EN("Data"), "Sajiki")
	if err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	c := NewCityList()
	for i := int32(0); i < 7; i++ {
		c.Announce(i, "City")
	}
	// Row 0 has no bubble: x 20..122 (inclusive), one line high from y 200.
	row0, b0 := r.cityRowLayout(c.Rows[0], 0)
	if row0 != image.Rect(PanelX+20, 200, PanelX+123, 214) || len(b0) != 0 {
		t.Errorf("row 0 = %v bubbles %v", row0, b0)
	}
	// Row 1: FORSCHBUBBLE (11x14) at x 122, then NAHRUNG (12x12) w+2 = 13
	// further left; the row ends where the next bubble would start.
	c.SetStatus(1, sim.CityStatus{Research: true, Lab: 9, Food: true})
	row1, b1 := r.cityRowLayout(c.Rows[1], 1)
	wantB := []image.Rectangle{
		image.Rect(PanelX+122, 216, PanelX+122+11, 216+14),
		image.Rect(PanelX+122-13, 216, PanelX+122-13+12, 216+12),
	}
	if len(b1) != 2 || b1[0] != wantB[0] || b1[1] != wantB[1] {
		t.Errorf("row 1 bubbles %v, want %v", b1, wantB)
	}
	if row1 != image.Rect(PanelX+20, 214, PanelX+122-13-14+1, 228) {
		t.Errorf("row 1 = %v", row1)
	}

	// Hit testing: the bubble wins over the row, rows map to list indices.
	if h := r.CityListAt(c, PanelX+125, 220); h.Kind != CityHitBubble || h.Arg != 1<<16|9 || h.Tip == "" {
		t.Errorf("bubble hit %+v", h)
	}
	if h := r.CityListAt(c, PanelX+30, 220); h.Kind != CityHitRow || h.Row != 1 {
		t.Errorf("row hit %+v", h)
	}
	if h := r.CityListAt(c, PanelX+30, 200+5*14); h.Kind != CityHitNone {
		t.Errorf("below the five rows: %+v", h)
	}
	// Scrolled by two, row k shows list item k+2.
	c.Offset = 2
	if h := r.CityListAt(c, PanelX+30, 201); h.Kind != CityHitRow || h.Row != 2 {
		t.Errorf("scrolled row hit %+v", h)
	}
	// 7 rows, 5 visible: the down arrow shows at offset 0, the up arrow once
	// scrolled; both are right aligned to x 140.
	if r.ScrollAt(CityListBox, 7, 0, PanelX+140-5, 258) != 1 || r.ScrollAt(CityListBox, 7, 0, PanelX+140-5, 205) != 0 {
		t.Error("offset 0: want the down arrow only")
	}
	if r.ScrollAt(CityListBox, 7, 2, PanelX+140-5, 205) != -1 || r.ScrollAt(CityListBox, 7, 2, PanelX+140-5, 258) != 0 {
		t.Error("offset 2 of 7: want the up arrow only")
	}
}
