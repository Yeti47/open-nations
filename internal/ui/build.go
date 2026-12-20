package ui

import (
	"sort"

	"github.com/Yeti47/open-nations/internal/assets"
)

// BuildStatus is the availability result consumed by the original. Unknown is
// a port-only state for M3 when the save's city/research stock is unavailable;
// it is never confused with the original's Available result.
type BuildStatus int16

const (
	StatusUnknown      BuildStatus = -2
	StatusNotOffered   BuildStatus = -1
	StatusAvailable    BuildStatus = 1
	StatusResearch     BuildStatus = 2
	StatusResources    BuildStatus = 3
	StatusAlreadyBuilt BuildStatus = 4
)

// BuildItem is one packed object/availability pair in the building panel.
type BuildItem struct {
	Object assets.ODBObject
	Status BuildStatus
}

// Availability implements the build status without inventing missing city state.
// Nil research/unique/stock probes produce StatusUnknown only when that probe
// is needed. The original -1/1/2/3/4 results are preserved when data is known.
func Availability(obj assets.ODBObject, researchDone func(int32) bool,
	alreadyBuilt func(int) bool, stock *[5]uint32) BuildStatus {
	if obj.ProducerSlot < 0x25 {
		return StatusNotOffered
	}
	if obj.ResearchID != -1 {
		if researchDone == nil {
			return StatusUnknown
		}
		if !researchDone(obj.ResearchID) {
			return StatusResearch
		}
	}
	if obj.Flags&assets.FlagUnique != 0 {
		if alreadyBuilt == nil {
			return StatusUnknown
		}
		if alreadyBuilt(obj.Slot) {
			return StatusAlreadyBuilt
		}
	}
	for i := 0; i < 5; i++ {
		if obj.Costs[i] != 0 {
			if stock == nil {
				return StatusUnknown
			}
			if stock[i] < obj.Costs[i] {
				return StatusResources
			}
		}
	}
	return StatusAvailable
}

// BuildItems filters and stably groups the current faction's building records,
// matching the object+0x124 bucketing.
func BuildItems(objects []assets.ODBObject, player int, researchDone func(int32) bool,
	alreadyBuilt func(int) bool, stock *[5]uint32) []BuildItem {
	items := make([]BuildItem, 0)
	for _, obj := range objects {
		if obj.Layer != player || obj.Kind != 1 {
			continue
		}
		status := Availability(obj, researchDone, alreadyBuilt, stock)
		if status != StatusNotOffered {
			items = append(items, BuildItem{Object: obj, Status: status})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Object.Group < items[j].Object.Group })
	return items
}

const (
	BuildColumns = 2
	BuildStrideX = 86
	BuildStrideY = 50
	BuildOriginX = DetailX + 10
	BuildOriginY = DetailY + 55
)

// BuildGrid is the build panel's the original grid (2 columns from
// (10, 55), 50-px rows).
func (l Layout) BuildGrid() ListGrid {
	return ListGrid{Cols: BuildColumns, Per: BuildColumns * l.panelRows(BuildOriginY-DetailY, BuildStrideY)}
}

// BuildAt returns the absolute item index at a detail-panel point for the
// list row offset row.
func BuildAt(items []BuildItem, row, x, y int) int {
	return (Layout{}).BuildAt(items, row, x, y)
}

func (l Layout) BuildAt(items []BuildItem, row, x, y int) int {
	g := l.BuildGrid()
	start, end := g.Window(row, len(items))
	if x < BuildOriginX || y < BuildOriginY {
		return -1
	}
	col := (x - BuildOriginX) / BuildStrideX
	r := (y - BuildOriginY) / BuildStrideY
	if col < 0 || col >= BuildColumns || r < 0 || r >= g.Per/BuildColumns {
		return -1
	}
	localX := (x - BuildOriginX) % BuildStrideX
	localY := (y - BuildOriginY) % BuildStrideY
	if localX >= BuildStrideX || localY >= BuildStrideY {
		return -1
	}
	index := start + r*BuildColumns + col
	if index < start || index >= end {
		return -1
	}
	return index
}

// BuildEntryEnabled preserves the original's available/resource-short click
// path (statuses 1 and 3). Research/unique locks are disabled. Unknown is an
// explicit M3 preview state, not an availability assertion.
func BuildEntryEnabled(status BuildStatus) bool {
	return status != StatusResearch && status != StatusAlreadyBuilt && status != StatusNotOffered
}
