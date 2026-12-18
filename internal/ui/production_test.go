package ui

import (
	"image"
	"testing"
)

// TestProductionLayout pins the original's rows: "%dx" for the first
// printed input, "+%dx" afterwards (zero costs are skipped without leaving
// a gap), then "=1x" for the product, each with its icon above and its
// stock below, 60 px apart.
func TestProductionLayout(t *testing.T) {
	ev := Production{Percent: 40, Product: 4, Inputs: [5]uint32{2, 0, 0, 1, 0}}
	ev.Stock[0], ev.Stock[3], ev.Stock[4] = 7, 8, 9
	icons, texts := ev.layout()
	wantText := []productionText{
		{"2x", image.Rect(5, 50, 35, 80), AlignCenter, AlignMiddle},
		{"7", image.Rect(35, 210, 65, 240), AlignLeft, AlignBottom},
		{"+1x", image.Rect(65, 50, 95, 80), AlignCenter, AlignMiddle},
		{"8", image.Rect(95, 210, 125, 240), AlignLeft, AlignBottom},
		{"=1x", image.Rect(125, 50, 155, 80), AlignCenter, AlignMiddle},
		{"9", image.Rect(155, 210, 185, 240), AlignLeft, AlignBottom},
	}
	if len(texts) != len(wantText) {
		t.Fatalf("texts %+v", texts)
	}
	for i, w := range wantText {
		if texts[i] != w {
			t.Errorf("text %d = %+v, want %+v", i, texts[i], w)
		}
	}
	wantIcons := []productionIcon{
		{0, image.Pt(35, 50)}, {0, image.Pt(5, 210)},
		{3, image.Pt(95, 50)}, {3, image.Pt(65, 210)},
		{4, image.Pt(155, 50)}, {4, image.Pt(125, 210)},
	}
	if len(icons) != len(wantIcons) {
		t.Fatalf("icons %+v", icons)
	}
	for i, w := range wantIcons {
		if icons[i] != w {
			t.Errorf("icon %d = %+v, want %+v", i, icons[i], w)
		}
	}
}
