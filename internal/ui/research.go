package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Research is the type-0x12 event the original builds for panel 4 from the
// selected Laboratory's city (e +0x50).
type Research struct {
	// Active is +0x0F: city +0x58, the running research id (-1 = none).
	Active int32
	// Percent is +0x13: ftol(progress * 100.0f / cost) of the active entry
	// in the owner's research table (city +0x84 -> +0x10 ->); 0 when
	// Active is -1.
	Percent int32
	// Library is +0x17: the first entity of city slot 47 (+0x2EC) is a
	// finished building (+0xB0 == 2).
	Library bool
}

// NewResearch builds the research panel 4 event for city c.
func NewResearch(s *assets.Savegame, c *assets.CityState, owner *assets.PlayerState, info *assets.InfoTable) Research {
	ev := Research{Active: -1}
	if c == nil {
		return ev
	}
	ev.Active = c.ActiveResearch
	if owner != nil {
		if e, has := owner.ResearchOf(ev.Active); ev.Active >= 0 && has {
			if rec, ok := info.At(uint32(ev.Active)); ok && rec.Cost != 0 {
				// fld f32 +0x34; fmul f32 100.0; fidiv i32 +0x10; __ftol.
				ev.Percent = int32(float64(e.Progress) * 100.0 / float64(int32(rec.Cost)))
			}
		}
	}
	ev.Library = s.SlotFinished(c, assets.SlotLibrary)
	return ev
}

// History is the type-0x37 event builds inline for panel 5.
type History struct {
	Active int32 // +0x0F: city +0x58
}

// NewHistory builds the 0x37 event from the selected Laboratory's city.
func NewHistory(c *assets.CityState) History {
	if c == nil {
		return History{Active: -1}
	}
	return History{Active: c.ActiveResearch}
}

// ListRow is one the original list item: its text and its .idb id.
type ListRow struct {
	ID   int32
	Text string
}

// researchUnlocked: the id is inside the table and its progress has
// reached the cost.
func researchUnlocked(p *assets.PlayerState, info *assets.InfoTable, id int32) bool {
	e, has := p.ResearchOf(id)
	if id < 0 || !has {
		return false
	}
	rec, ok := info.At(uint32(id))
	return ok && e.Progress >= float32(int32(rec.Cost))
}

// ResearchRows ports the original's list fill: the original yields every
// id, in table order, whose flag (+0x3C) is clear, whose progress is below
// its cost, and whose three prerequisites are -1 or unlocked (an
// out-of-range prerequisite rejects the row). Each row is DV.tdb[23] "%s
// (%d)" with cost*4 points, times 2/3 (f64) with a finished Library. The
// rows walk the table in id order, so a content pack's research follows the
// original entries.
func ResearchRows(p *assets.PlayerState, info *assets.InfoTable, library bool, format string) []ListRow {
	if p == nil || info == nil {
		return nil
	}
	var rows []ListRow
	for _, rec := range info.Records() {
		i := int32(rec.ID)
		e, has := p.ResearchOf(i)
		if !has {
			continue
		}
		if e.Flag != 0 || e.Progress >= float32(int32(rec.Cost)) {
			continue
		}
		ready := true
		for _, pre := range rec.Prerequisites {
			if pre != -1 && !researchUnlocked(p, info, pre) {
				ready = false
				break
			}
		}
		if !ready {
			continue
		}
		points := int32(rec.Cost) << 2
		if library {
			points = int32(float64(points) * (2.0 / 3.0))
		}
		rows = append(rows, ListRow{ID: i, Text: fmt.Sprintf(format, rec.Name, points)})
	}
	return rows
}

// HistoryRows ports the original's list fill: the original yields the
// unlocked ids (progress >= cost) by .idb name.
func HistoryRows(p *assets.PlayerState, info *assets.InfoTable) []ListRow {
	if p == nil || info == nil {
		return nil
	}
	var rows []ListRow
	for _, rec := range info.Records() {
		if researchUnlocked(p, info, int32(rec.ID)) {
			rows = append(rows, ListRow{ID: int32(rec.ID), Text: rec.Name})
		}
	}
	return rows
}

// ListBox is the the original "LISTBOX" sprite with its the original item
// area and the original "RING" scrollbar, in screen coordinates.
type ListBox struct {
	X, Y      int // LISTBOX origin: window (1, y) = screen (PanelX+1, y)
	ItemTop   int // The original top in LISTBOX-local coordinates
	ItemBot   int // The original bottom (inclusive)
	ItemLeft  int // 8
	ItemRight int // 0x99 = 153
}

// ListLineHeight: ftol(height("A..Z") * 1.2f) for dv7pts2, 14 (measured
// in the original, 2026-12-05: research rows at y 461/476/490, history
// rows at 418/433/446).
const ListLineHeight = 14

// The research (0x1B9) and history (0x191) list boxes at 1024x768.
var (
	ResearchList = ListBox{X: PanelX + 1, Y: 0x1B9, ItemLeft: 8, ItemTop: 0x0E, ItemRight: 0x99, ItemBot: 0x3F}
	HistoryList  = ListBox{X: PanelX + 1, Y: 0x191, ItemLeft: 8, ItemTop: 0x0B, ItemRight: 0x99, ItemBot: 0x3A}
)

// Contains reports whether (x, y) is on the LISTBOX: its item area and
// the RING scrollbar column (to 0xBC).
func (l ListBox) Contains(x, y int) bool {
	return image.Pt(x, y).In(image.Rect(l.X, l.Y, l.X+0xBD, l.Y+l.ItemBot+1))
}

// Visible is the original's +0x60 row count.
func (l ListBox) Visible() int { return (l.ItemBot - l.ItemTop + 1) / ListLineHeight }

// RowRect is the the original rectangle of visible row k: x from +0x40 to
// +0x48-0x12, one line high.
func (l ListBox) RowRect(k int) image.Rectangle {
	top := l.Y + l.ItemTop + k*ListLineHeight
	return image.Rect(l.X+l.ItemLeft, top, l.X+l.ItemRight-0x12+1, top+ListLineHeight)
}

// RowAt returns the list index under (x, y) at scroll offset, or -1.
func (l ListBox) RowAt(rows []ListRow, offset, x, y int) int {
	pt := image.Pt(x, y)
	for k := 0; k < l.Visible(); k++ {
		if offset+k >= len(rows) {
			break
		}
		if pt.In(l.RowRect(k)) {
			return offset + k
		}
	}
	return -1
}

// arrowRects are the original's SIDE_PFEILOBEN (offset > 0) and
// SIDE_PFEILUNTEN (visible + offset < count) buttons, right-aligned to the
// item area's right edge; the up arrow's top is the item top, the down
// arrow's bottom the last row's bottom. w/h are the sprite content sizes.
func (l ListBox) arrowRects(upW, upH, downW, downH int) (image.Rectangle, image.Rectangle) {
	right := l.X + l.ItemRight
	top := l.Y + l.ItemTop
	bottom := top + l.Visible()*ListLineHeight - 1
	return image.Rect(right-upW, top, right, top+upH),
		image.Rect(right-downW, bottom-downH, right, bottom)
}

// ScrollAt returns -1/+1 when (x, y) hits a shown scroll arrow, else 0.
func (r *Renderer) ScrollAt(l ListBox, count, offset, x, y int) int {
	up, down := r.listArrows(l)
	pt := image.Pt(x, y)
	if offset > 0 && pt.In(up) {
		return -1
	}
	if offset+l.Visible() < count && pt.In(down) {
		return 1
	}
	return 0
}

func (r *Renderer) listArrows(l ListBox) (image.Rectangle, image.Rectangle) {
	var uw, uh, dw, dh int
	if img := r.sprites.Image("SIDE_PFEILOBEN", 0); img != nil {
		uw, uh = img.Bounds().Dx(), img.Bounds().Dy()
	}
	if img := r.sprites.Image("SIDE_PFEILUNTEN", 0); img != nil {
		dw, dh = img.Bounds().Dx(), img.Bounds().Dy()
	}
	return l.arrowRects(uw, uh, dw, dh)
}

// ClampOffset keeps a list scroll offset in 0..count-visible.
func (l ListBox) ClampOffset(count, offset int) int {
	if max := count - l.Visible(); offset > max {
		offset = max
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

// ListState is a panel list's scroll offset and rows, plus the persistent
// selection global (research history, both -1 in .data).
type ListState struct {
	Rows     []ListRow
	Offset   int
	Selected int32
}

// Contains is the original's search for an item id.
func (s ListState) Contains(id int32) bool {
	for _, row := range s.Rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

// ResearchView is the panel-4 instance state the original keeps between draws.
type ResearchView struct {
	Event Research
	List  ListState
	// StopDisabled latches the original: it is set when Active is -1 or
	// Percent >= 100, and only the start callback clears it.
	StopDisabled bool
	built        bool
	rebuild      bool // +0x40: rebuild the list on the next draw
}

// NewResearchView starts a panel-4 instance keeping the selection global.
func NewResearchView(selected int32) *ResearchView {
	return &ResearchView{List: ListState{Selected: selected}}
}

// Update applies one the original draw to the panel state: the stop-button
// latch, defaulting the selection to the running research (unless it reports
// exactly 100%), and rebuilding the list on the first draw or while no
// research runs (which also resets its scroll offset).
func (v *ResearchView) Update(ev Research, rows func() []ListRow) {
	v.Event = ev
	if ev.Active == -1 || ev.Percent >= 100 {
		v.StopDisabled = true
	}
	if ev.Active != -1 && v.List.Selected == -1 && ev.Percent != 100 {
		v.List.Selected = ev.Active
	}
	if !v.built || v.rebuild || ev.Active == -1 {
		v.built, v.rebuild = true, false
		v.List.Rows = rows()
		v.List.Offset = 0
	}
}

// PressStart is the start button's callback (before its 0x09 event): it
// enables the stop button and rebuilds the list on the next draw. The
// callback's flag write on the selected entry is the same one the original
// makes, so the caller applies only the event.
func (v *ResearchView) PressStart() {
	v.StopDisabled = false
	v.rebuild = true
}

// PressStop is the stop button's callback (before its 0x0B event). It
// returns the selection whose local flag (+0x3C) it clears, disables the
// stop button, clears the selection and rebuilds the list on the next
// draw.
func (v *ResearchView) PressStop() int32 {
	sel := v.List.Selected
	v.StopDisabled = true
	v.List.Selected = -1
	v.rebuild = true
	return sel
}

// Button rectangles of FORSCHUNGEIN / FORSCHUNGSTOP (the original at
// panel (10, 0x4F) and (0x28, 0x4F), 30x30).
var (
	ResearchStartRect = image.Rect(DetailX+10, DetailY+0x4F, DetailX+10+30, DetailY+0x4F+30)
	ResearchStopRect  = image.Rect(DetailX+0x28, DetailY+0x4F, DetailX+0x28+30, DetailY+0x4F+30)
)

// DescriptionShown reports whether the original shows the selected entry:
// only when the original finds it in the list.
func (v *ResearchView) DescriptionShown() bool {
	return v.List.Selected != -1 && v.List.Contains(v.List.Selected)
}

// StartEnabled: enabled with a 0x09 event for the selected id only
// while the stop button is disabled.
func (v *ResearchView) StartEnabled() bool {
	return v.DescriptionShown() && v.StopDisabled
}

// HistoryView is the panel-5 instance state the original keeps.
type HistoryView struct {
	Event  History
	List   ListState
	active int32 // +0x3C, -1
	built  bool
}

// NewHistoryView starts a panel-5 instance keeping the selection global.
func NewHistoryView(selected int32) *HistoryView {
	return &HistoryView{List: ListState{Selected: selected}, active: -1}
}

// Update applies one the original draw: the list is rebuilt on the first
// draw and whenever the running research id changes.
func (v *HistoryView) Update(ev History, rows func() []ListRow) {
	v.Event = ev
	if v.active != ev.Active {
		v.active = ev.Active
		v.built = false
	}
	if !v.built {
		v.built = true
		v.List.Rows = rows()
		v.List.Offset = 0
	}
}

// Research/history text colours (COLORREF): the original normal/hover and
// the selected colour.
const (
	listNormal   = 0xFFFFFF
	listHover    = 0x0000FF
	listSelected = 0x00FFFF
)

func (r *Renderer) drawList(dst *ebiten.Image, l ListBox, s ListState, hover int) {
	r.sprite(dst, "LISTBOX", l.X, l.Y, false)
	offset := l.ClampOffset(len(s.Rows), s.Offset)
	for k := 0; k < l.Visible() && offset+k < len(s.Rows); k++ {
		row := s.Rows[offset+k]
		c := uint32(listNormal)
		switch {
		case row.ID == s.Selected:
			c = listSelected
		case offset+k == hover:
			c = listHover
		}
		rc := l.RowRect(k)
		r.small.DrawBox(dst, row.Text, rc.Min.X, rc.Min.Y, rc.Max.X-1, rc.Max.Y-1,
			AlignLeft, AlignMiddle, colorRef(c))
	}
	up, down := r.listArrows(l)
	if offset > 0 {
		r.sprite(dst, "SIDE_PFEILOBEN", up.Min.X, up.Min.Y, false)
	}
	if offset+l.Visible() < len(s.Rows) {
		r.sprite(dst, "SIDE_PFEILUNTEN", down.Min.X, down.Min.Y, false)
	}
	// RING in LISTBOX-local (158,12)..(188,69).
	r.drawRing(dst, image.Rect(l.X+0x9E, l.Y+0x0C, l.X+0xBC, l.Y+0x45), len(s.Rows), l.Visible(), offset)
}

// drawRing is the original's vertical slider knob of a the original
// scrollbar with the rectangle (left, top)–(right, bottom): the RING is
// centred in the width, x = left + ((right − w) − left + 1)/2, and travels
// (bottom − h) − top + 1 over the offsets 0..count−visible.
func (r *Renderer) drawRing(dst *ebiten.Image, rc image.Rectangle, count, visible, offset int) {
	ringW, ringH := 21, 21
	if img := r.sprites.Image("RING", 0); img != nil {
		ringW, ringH = img.Bounds().Dx(), img.Bounds().Dy()
	}
	travel := (rc.Max.Y - ringH) - rc.Min.Y + 1
	ry := rc.Min.Y
	if max := count - visible; max > 0 {
		ry += offset * travel / max
	}
	r.sprite(dst, "RING", rc.Min.X+((rc.Max.X-ringW)-rc.Min.X+1)/2, ry, false)
}

// drawResearch renders panel 4.
// [deviation] The scrollbar ring cannot be dragged; disabled buttons are
// drawn dimmed (the original look is not measured).
func (r *Renderer) drawResearch(dst *ebiten.Image, v *ResearchView, hover int) {
	ev := v.Event
	r.panelTitle(dst, "FORSCHUNG", 17, "Research")
	r.title.DrawBox(dst, r.label(18, "Current"), DetailX, DetailY+0x27, DetailX+0xC0, DetailY+0x33,
		AlignCenter, AlignMiddle, colorRef(0xFF))
	switch {
	case ev.Active == -1:
		r.local(dst, r.small, r.label(22, ""), 10, 0x39, 0xFFFFFF)
	case ev.Percent < 100:
		name := ""
		if r.info != nil {
			if rec, ok := r.info.At(uint32(ev.Active)); ok {
				name = rec.Name
			}
		}
		r.local(dst, r.small, name, 10, 0x39, 0xFFFFFF)
		r.local(dst, r.small, fmt.Sprintf("%d%%", ev.Percent), 0x9A, 0x39, 0xFFFFFF)
	default:
		r.local(dst, r.small, r.label(21, ""), 5, 0x39, 0xFFFFFF)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+0x4A, false)
	r.sprite(dst, "FORSCHUNGEIN", DetailX+10, DetailY+0x4F, !v.StartEnabled())
	r.sprite(dst, "FORSCHUNGSTOP", DetailX+0x28, DetailY+0x4F, v.StopDisabled)
	r.drawList(dst, ResearchList, v.List, hover)
	if v.DescriptionShown() {
		r.description(dst, v.List.Selected, 5, 0xB6, 0xB6)
	}
}

// drawHistory renders panel 5.
func (r *Renderer) drawHistory(dst *ebiten.Image, v *HistoryView, hover int) {
	r.panelTitle(dst, "HISTORY", 24, "History")
	r.drawList(dst, HistoryList, v.List, hover)
	if v.List.Selected != -1 {
		r.description(dst, v.List.Selected, 5, 0x9D, 0xAC)
	}
	r.local(dst, r.small, r.label(25, "On record:"), 10, 0x2C, 0xFFFFFF)
	r.local(dst, r.small, fmt.Sprintf(r.label(26, "%d"), len(v.List.Rows)), 100, 0x2C, 0xFFFFFF)
}

// description: the first 0x80 bytes of the .idb description, wrapped by
// the original into (x0,y0)..(x1, 0x106).
func (r *Renderer) description(dst *ebiten.Image, id int32, x0, y0, x1 int) {
	if r.info == nil || id < 0 {
		return
	}
	rec, ok := r.info.At(uint32(id))
	if !ok {
		return
	}
	r.small.DrawWrapped(dst, rec.Description128, DetailX+x0, DetailY+y0, DetailX+x1, white)
}
