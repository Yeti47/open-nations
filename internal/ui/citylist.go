package ui

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/sim"
)

// The side panel's city listbox (widget +0x78): the local faction's cities
// with their status bubbles.

// CityListBox is the original's the original list at panel coordinates
// (0x14, 200)–(0x8C, 0x10E): five rows of ListLineHeight.
var CityListBox = ListBox{X: PanelX, Y: 0, ItemLeft: 0x14, ItemTop: 200, ItemRight: 0x8C, ItemBot: 0x10E}

// cityRing is the the original RING scrollbar rectangle (0xAC, 0xCF)–(0xCA,
// 0x122) in panel coordinates.
var cityRing = image.Rect(0xAC, 0xCF, 0xCA, 0x122)

// CityBubble is one status item: its sprite, DV.tdb tooltip and the click
// argument city << 16 | object id.
type CityBubble struct {
	Sprite   string
	Tip      uint32
	Fallback string
	Arg      uint32
}

// CityRow is one list item with its bubbles.
type CityRow struct {
	ID      int32
	Name    string
	Bubbles []CityBubble
}

// CityList is the list box state: the local faction's entries in list
// order, the scroll offset +0x64 and the selection +0x68.
type CityList struct {
	Rows     []CityRow
	Offset   int
	Selected int32
}

// NewCityList is an empty list with no selection (+0x68 = -1).
func NewCityList() *CityList { return &CityList{Selected: -1} }

func (c *CityList) find(id int32) int {
	for i := range c.Rows {
		if c.Rows[i].ID == id {
			return i
		}
	}
	return -1
}

// Announce is event 0x1C for the local faction: an entry with the id is
// dropped, the new one is appended, the list box is rebuilt (every bubble is
// gone) and the announced city is selected.
func (c *CityList) Announce(id int32, name string) {
	if i := c.find(id); i >= 0 {
		c.Rows = append(c.Rows[:i], c.Rows[i+1:]...)
	}
	for i := range c.Rows {
		c.Rows[i].Bubbles = nil
	}
	c.Rows = append(c.Rows, CityRow{ID: id, Name: name})
	c.Selected = id
}

// Select is event 0x41: the id is selected when listed.
func (c *CityList) Select(id int32) {
	if c.find(id) >= 0 {
		c.Selected = id
	}
}

// Remove is event 0x4C: the entry goes, the selection stays.
func (c *CityList) Remove(id int32) {
	if i := c.find(id); i >= 0 {
		c.Rows = append(c.Rows[:i], c.Rows[i+1:]...)
	}
}

// SetStatus is event 0x5E: the city's bubbles are replaced by the ones its
// flags select; a city without a row gets none.
func (c *CityList) SetStatus(id int32, st sim.CityStatus) {
	i := c.find(id)
	if i < 0 {
		return
	}
	hi := uint32(id) << 16
	var b []CityBubble
	if st.Research {
		b = append(b, CityBubble{"FORSCHBUBBLE", 190, "No research", hi + uint32(st.Lab)})
	}
	if st.Food {
		// The original picks 0x102 + (byte < 0x32) with the criminal byte
		// (st.Crime), not the food percentage: an original quirk.
		tip, fb := uint32(0x102), "Food is scarce"
		if st.Crime < 0x32 {
			tip, fb = 0x103, "Your nation is suffering from hunger"
		}
		b = append(b, CityBubble{"NAHRUNG", tip, fb, hi + 0xFFFF})
	}
	if st.Crime != 0 {
		b = append(b, CityBubble{"CRIMINAL", 0x104, "There are criminals", hi + 0xFFFF})
	}
	if st.Wish {
		b = append(b, CityBubble{"WISH", 0x105, "Not all wishes are fulfilled", hi + 0xFFFF})
	}
	c.Rows[i].Bubbles = b
}

// cityRowLayout: the bubbles from x = right − 0x12 leftwards, each w + 2
// further left, and the row rectangle ending where the next bubble would
// start.
func (r *Renderer) cityRowLayout(row CityRow, k int) (image.Rectangle, []image.Rectangle) {
	l := CityListBox
	top := l.Y + l.ItemTop + k*ListLineHeight
	x := l.X + l.ItemRight - 0x12
	var bubbles []image.Rectangle
	for _, b := range row.Bubbles {
		w, h := 0, 0
		if img := r.sprites.Image(b.Sprite, 0); img != nil {
			w, h = img.Bounds().Dx(), img.Bounds().Dy()
		}
		bubbles = append(bubbles, image.Rect(x, top+2, x+w, top+2+h))
		x -= w + 2
	}
	return image.Rect(l.X+l.ItemLeft, top, x+1, top+ListLineHeight), bubbles
}

// CityHitKind is what the point is over.
type CityHitKind uint8

const (
	CityHitNone   CityHitKind = iota
	CityHitRow                // a city row (Row is the list index)
	CityHitBubble             // a status bubble (Arg is its click argument)
)

// CityHit is the widget under a point.
type CityHit struct {
	Kind CityHitKind
	Row  int
	Arg  uint32
	Tip  string
}

// CityListAt returns the row or bubble at (x, y), bubbles first.
func (r *Renderer) CityListAt(c *CityList, x, y int) CityHit {
	if c == nil {
		return CityHit{}
	}
	pt := image.Pt(x, y)
	l := CityListBox
	offset := l.ClampOffset(len(c.Rows), c.Offset)
	for k := 0; k < l.Visible() && offset+k < len(c.Rows); k++ {
		row := c.Rows[offset+k]
		rowRect, bubbles := r.cityRowLayout(row, k)
		for i, rc := range bubbles {
			if pt.In(rc) {
				b := row.Bubbles[i]
				return CityHit{Kind: CityHitBubble, Row: offset + k, Arg: b.Arg, Tip: r.label(b.Tip, b.Fallback)}
			}
		}
		if pt.In(rowRect) {
			return CityHit{Kind: CityHitRow, Row: offset + k}
		}
	}
	return CityHit{}
}

// drawCityList draws the list box: rows with the selected / hover colours,
// the bubbles, the scroll arrows and the ring.
func (r *Renderer) drawCityList(dst *ebiten.Image, c *CityList, hover int) {
	if c == nil {
		return
	}
	l := CityListBox
	offset := l.ClampOffset(len(c.Rows), c.Offset)
	for k := 0; k < l.Visible() && offset+k < len(c.Rows); k++ {
		row := c.Rows[offset+k]
		rowRect, bubbles := r.cityRowLayout(row, k)
		for i, rc := range bubbles {
			r.sprite(dst, row.Bubbles[i].Sprite, rc.Min.X, rc.Min.Y, false)
		}
		col := uint32(listNormal)
		switch {
		case row.ID == c.Selected:
			col = listSelected
		case offset+k == hover:
			col = listHover
		}
		r.small.DrawBox(dst, row.Name, rowRect.Min.X, rowRect.Min.Y, rowRect.Max.X-1, rowRect.Max.Y-1,
			AlignLeft, AlignMiddle, colorRef(col))
	}
	up, down := r.listArrows(l)
	if offset > 0 {
		r.sprite(dst, "SIDE_PFEILOBEN", up.Min.X, up.Min.Y, false)
	}
	if offset+l.Visible() < len(c.Rows) {
		r.sprite(dst, "SIDE_PFEILUNTEN", down.Min.X, down.Min.Y, false)
	}
	r.drawRing(dst, image.Rect(PanelX+cityRing.Min.X, cityRing.Min.Y, PanelX+cityRing.Max.X, cityRing.Max.Y),
		len(c.Rows), l.Visible(), offset)
}

// cityListTooltip is the hovered bubble's DV.tdb text.
func (r *Renderer) cityListTooltip(c *CityList, pt image.Point) string {
	if hit := r.CityListAt(c, pt.X, pt.Y); hit.Kind == CityHitBubble {
		return hit.Tip
	}
	return ""
}
