package ui

import "time"

// Minimap grab thresholds (message 0x200 / 0x202).
const (
	minimapDragTime  = 500 * time.Millisecond
	minimapDragStart = 3 // 0x200: a move of more than 3 px starts the drag
	minimapClickMax  = 5 // 0x202: a release within <5 px and <500 ms is a click
)

// MinimapGrab is the minimap's left-button state (+0x74 grabbed, +0x78/+0x7C
// grab point, +0x80 time, +0x84/+0x88 camera at the grab). Cells are (row,
// col) = the camera's +0x24/+0x28.
type MinimapGrab struct {
	Active         bool
	x, y           int
	camRow, camCol int
	at             time.Time
}

// Start is WM_LBUTTONDOWN (0x201): remember the grab point, camera and time.
func (g *MinimapGrab) Start(x, y, camRow, camCol int, now time.Time) {
	*g = MinimapGrab{Active: true, x: x, y: y, camRow: camRow, camCol: camCol, at: now}
}

// Cancel ends the grab without touching the camera (right press, 0x204).
func (g *MinimapGrab) Cancel() { g.Active = false }

// Leave is the hover-leave event (0x401): a grab restores the camera it saved.
func (g *MinimapGrab) Leave() (row, col int, restore bool) {
	restore = g.Active
	g.Active = false
	return g.camRow, g.camCol, restore
}

// Drag is WM_MOUSEMOVE (0x200) with the thumb grabbed. After 500 ms or more
// than 3 px of travel the camera follows the cursor relative to the grab
// point, opposite to the motion, scaled n/size cells per pixel (C division,
// truncating) and wrapped to the n×n world (n a power of two).
func (g *MinimapGrab) Drag(x, y, n, size int, now time.Time) (row, col int, ok bool) {
	if !g.Active || size <= 0 {
		return 0, 0, false
	}
	if now.Sub(g.at) < minimapDragTime && absInt(g.x-x) <= minimapDragStart &&
		absInt(g.y-y) <= minimapDragStart {
		return 0, 0, false
	}
	row = (g.camRow - (y-g.y)*n/size) & (n - 1)
	col = (g.camCol - (x-g.x)*n/size) & (n - 1)
	return row, col, true
}

// Release is WM_LBUTTONUP (0x202). A press shorter than 500 ms that moved under
// 5 px is a click and the caller centres the camera on the pressed cell;
// otherwise the drag already placed it.
func (g *MinimapGrab) Release(x, y int, now time.Time) (click bool) {
	was := g.Active
	g.Active = false
	return was && now.Sub(g.at) < minimapDragTime &&
		absInt(g.x-x) < minimapClickMax && absInt(g.y-y) < minimapClickMax
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
