package ui

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func TestAvailability(t *testing.T) {
	obj := assets.ODBObject{Slot: 37, ProducerSlot: 40, ResearchID: 4, Costs: [9]uint32{0, 5, 2}}
	if got := Availability(obj, nil, nil, nil); got != StatusUnknown {
		t.Fatalf("missing city state = %d, want Unknown", got)
	}
	if got := Availability(obj, func(int32) bool { return false }, nil, nil); got != StatusResearch {
		t.Fatalf("research lock = %d", got)
	}
	if got := Availability(obj, func(int32) bool { return true }, nil, nil); got != StatusUnknown {
		t.Fatalf("missing stock = %d, want Unknown", got)
	}
	stock := &[5]uint32{0, 4, 2}
	if got := Availability(obj, func(int32) bool { return true }, nil, stock); got != StatusResources {
		t.Fatalf("resource lock = %d", got)
	}
	stock[1] = 5
	if got := Availability(obj, func(int32) bool { return true }, nil, stock); got != StatusAvailable {
		t.Fatalf("available = %d", got)
	}
}

func TestBuildItemsAndGrid(t *testing.T) {
	objects := []assets.ODBObject{
		{Layer: 0, Kind: 1, Slot: 40, ProducerSlot: 36, Group: 0}, // not offered
		{Layer: 0, Kind: 1, Slot: 38, ProducerSlot: 40, ResearchID: -1, Group: 19},
		{Layer: 0, Kind: 1, Slot: 37, ProducerSlot: 40, ResearchID: -1, Group: 1},
		{Layer: 1, Kind: 1, Slot: 37, ProducerSlot: 40, ResearchID: -1, Group: 0},
	}
	items := BuildItems(objects, 0, nil, nil, nil)
	if len(items) != 2 || items[0].Object.Slot != 37 || items[1].Object.Slot != 38 {
		t.Fatalf("build items = %+v", items)
	}
	if got := BuildAt(items, 0, BuildOriginX, BuildOriginY); got != 0 {
		t.Fatalf("first cell = %d", got)
	}
	if got := BuildAt(items, 0, BuildOriginX+BuildStrideX, BuildOriginY); got != 1 {
		t.Fatalf("second column = %d", got)
	}
	if got := BuildAt(items, 0, BuildOriginX, BuildOriginY+BuildStrideY); got != -1 {
		t.Fatalf("missing second-row item = %d", got)
	}
}

// TestBuildRowScroll: the list row is a row offset, so row 1 starts one row
// (two items) further, not a page.
func TestBuildRowScroll(t *testing.T) {
	g := (Layout{}).BuildGrid()
	if g.Cols != 2 || g.Per != 14 {
		t.Fatalf("build grid = %+v, want 2 columns, 14 visible", g)
	}
	if got := BuildAt(make([]BuildItem, 15), 1, BuildOriginX, BuildOriginY); got != 2 {
		t.Fatalf("row 1 first item = %d, want 2", got)
	}
	if got := BuildAt(make([]BuildItem, 15), 1, BuildOriginX+BuildStrideX, BuildOriginY+6*BuildStrideY); got != -1 {
		t.Fatalf("row 1 past the last item = %d", got)
	}
}
