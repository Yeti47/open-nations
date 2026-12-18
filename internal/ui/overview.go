package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// BuildingOverview is the type-0x44 event the original builds inline for
// panel 18 ("Building overview").
type BuildingOverview struct {
	Finished int32 // +0x0F: city +0x4C
	Sites    int32 // +0x13: city +0x50
	// Entries is the +0x17 array, indexed by .odb +0x124 group, one per
	// kind-1 object of the faction's layer.
	Entries []ResidentEntry
}

// NewBuildingOverview builds panel case 0x0E for city c: for every
// building object of the player's layer entry[group] = (slot, size of the
// city's slot list).
func NewBuildingOverview(c *assets.CityState, objects []assets.ODBObject, layer int) BuildingOverview {
	ev := BuildingOverview{}
	if c == nil {
		return ev
	}
	ev.Finished, ev.Sites = c.Finished, c.Constructing
	entries, index := groupEntries(objects, layer, 1)
	for _, i := range index {
		entries[i].Count = uint16(len(c.Slot(entries[i].Slot)))
	}
	ev.Entries = entries
	return ev
}

// Visible is the filter: the entries with a non-zero count.
func (ev BuildingOverview) Visible() []ResidentEntry {
	return Residents{Entries: ev.Entries}.Visible()
}

// OverviewGrid is the panel's the original grid, the same as the
// townspeople panel's.
func (l Layout) OverviewGrid() ListGrid {
	return ListGrid{Cols: ResidentsColumns, Per: ResidentsColumns * l.panelRows(ResidentsOriginY, ResidentsStrideY)}
}

// OverviewItemAt is the visible entry under (x, y) for the row offset row,
// or -1: the item's icon button at its grid cell.
func (l Layout) OverviewItemAt(ev BuildingOverview, row, x, y int) int {
	n := len(ev.Visible())
	start, end := l.OverviewGrid().Window(row, n)
	for i := start; i < end; i++ {
		local := i - start
		ix := DetailX + ResidentsOriginX + (local%ResidentsColumns)*ResidentsStrideX
		iy := DetailY + ResidentsOriginY + (local/ResidentsColumns)*ResidentsStrideY
		if image.Pt(x, y).In(image.Rect(ix, iy, ix+residentsIcon, iy+residentsIcon)) {
			return i
		}
	}
	return -1
}

func (r *Renderer) drawOverview(dst *ebiten.Image, ev BuildingOverview, v View) {
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+30, false)
	r.title.Draw(dst, r.label(41, "Buildings"), DetailX+35, DetailY+10, white)
	r.sprite(dst, "GEBAEUDEINFO", DetailX+2, DetailY, false)
	r.local(dst, r.small, r.label(42, "Buildings:"), 8, 40, 0xFFFFFF)
	r.local(dst, r.small, fmt.Sprintf("%5d", ev.Finished), 55, 40, 0xFFFFFF)
	r.local(dst, r.small, r.label(43, "Constr. sites:"), 100, 40, 0xFFFFFF)
	r.local(dst, r.small, fmt.Sprintf("%5d", ev.Sites), 155, 40, 0xFFFFFF)
	items := ev.Visible()
	grid := v.Layout.OverviewGrid()
	start, end := grid.Window(v.ListRow, len(items))
	for i := start; i < end; i++ {
		local := i - start
		x := ResidentsOriginX + (local%ResidentsColumns)*ResidentsStrideX
		y := ResidentsOriginY + (local/ResidentsColumns)*ResidentsStrideY
		r.icon(dst, v, v.Faction, int(items[i].Slot), DetailX+x, DetailY+y, false)
		r.local(dst, r.small, fmt.Sprintf("%d", items[i].Count), x+45, y+35, 0xFFFFFF)
	}
	r.drawPager(dst, v.Layout, grid, v.ListRow, len(items))
}

// overviewTooltip is the item's name tooltip (.odb +0x14C).
func (r *Renderer) overviewTooltip(v View, pt image.Point) string {
	ev := v.Overview
	if ev == nil {
		return ""
	}
	idx := v.Layout.OverviewItemAt(*ev, v.ListRow, pt.X, pt.Y)
	items := ev.Visible()
	if idx < 0 || idx >= len(items) {
		return ""
	}
	return objectName(v.Objects, v.Faction, int(items[idx].Slot))
}
