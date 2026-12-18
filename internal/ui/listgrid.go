package ui

// ListGrid is one the original item grid (build, townspeople and training
// panels): Cols columns, Per items visible (Cols * rows that fit below the
// grid origin). The list panel's +0x2C is a **row** offset, not a page: the
// window shows the visible items [Cols*row, Cols*row + Per), and each pager
// click or wheel notch moves it by one row (row-- row++).
type ListGrid struct {
	Cols, Per int
}

// Clamp is the original's entry clamp of the row, min(row, (count -
// count%Cols - Per + Cols) / Cols), with C's truncating division. It can go
// negative when the list fits; Window then still starts at item 0, and the
// stored row stays negative until the next step.
func (g ListGrid) Clamp(row, count int) int {
	if g.Cols <= 0 {
		return 0
	}
	if m := (count - count%g.Cols - g.Per + g.Cols) / g.Cols; row > m {
		return m
	}
	return row
}

// Window is the half-open range of visible-item indices the original lays
// out for row: items i with Cols*row <= i < Cols*row + Per, placed in order
// from the first grid cell.
func (g ListGrid) Window(row, count int) (start, end int) {
	start, end = g.Cols*row, g.Cols*row+g.Per
	if start < 0 {
		start = 0
	}
	if end > count {
		end = count
	}
	if end < start {
		end = start
	}
	return start, end
}

// Up reports whether the original creates the PFEILRECHTS button (an
// up-pointing arrow at detail x+101, class: row--): row >= 1.
func (g ListGrid) Up(row int) bool { return row >= 1 }

// Down reports whether it creates the PFEILLINKS button (a down-pointing
// arrow at detail x+20, class: row++): row < ceil((count - Per) / Cols),
// C division.
func (g ListGrid) Down(row, count int) bool {
	if g.Cols <= 0 {
		return false
	}
	n := count - g.Per
	steps := n / g.Cols
	if n%g.Cols > 0 {
		steps++
	}
	return row < steps
}

// Step moves the row one step as the pager buttons do (dir -1 up, +1 down)
// when that button exists, then re-lays out: the button's slot 7 calls the
// panel's draw, whose entry clamp uses the count of the last layout.
func (g ListGrid) Step(row, dir, count int) int {
	switch {
	case dir < 0 && g.Up(row):
		row--
	case dir > 0 && g.Down(row, count):
		row++
	default:
		return row
	}
	return g.Clamp(row, count)
}
