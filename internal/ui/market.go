package ui

import (
	"image"
	"strconv"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Market is event 0x34 (sale, panel 11) or 0x33 (purchase, panel 12) for
// a Marketplace.
type Market struct {
	Buy      bool
	Table    [9][6]int32 // +0x0F: the city's trade table (+0x4EC)
	Stock    [11]int32   // +0xE7: the city's stocks (+0x88)
	Cap      int32       // +0x113: storage (+0x54)
	Building uint16      // +0x115: the market's id
	Faction  int         // +0x117: the owner's faction (+0x84 -> +0x10)
}

// NewMarket builds the event from market b of city c owned by faction.
func NewMarket(buy bool, b assets.Entity, c *assets.CityState, faction int32) Market {
	return Market{Buy: buy, Table: c.TradeSettings, Stock: c.Resources, Cap: int32(uint16(c.StorageCap)),
		Building: b.ID, Faction: int(faction)}
}

// Trade-table columns the two panels edit: sliders 1 and 2 and the flag.
func (ev Market) columns() (slider1, slider2, flag int) {
	if ev.Buy {
		return 0, 1, 2 // target, buy price, buy flag
	}
	return 3, 4, 5 // reserve, sell price, sell flag
}

// FlagColumn is the trade-table column the start/stop buttons set.
func (ev Market) FlagColumn() int { _, _, f := ev.columns(); return f }

// Panel-local geometry.
const (
	marketTrackX     = 10
	marketTrack1Y    = 85
	marketTrack2Y    = 125
	marketStartX     = 123
	marketStopX      = 153
	marketButtonY    = 40
	marketButton     = 30
	marketResX0      = 5
	marketResY0      = 160
	marketResStep    = 45
	marketResPerLine = 4
	marketKnob       = 21 // RING
)

// marketTravel is the slider's +0x38 with the RING knob.
const marketTravel = (sliderX1 - marketKnob) - sliderX0 + 1

// MarketView is the panel state the original keeps in globals and in the
// panel's widgets.
type MarketView struct {
	// Row and Building are the sale or purchase panel's selection: they
	// outlive the panel.
	Row      int
	Building int32
	// Open: the value labels exist (+0x44), i.e. the row was selected
	// once in this panel instance.
	Open bool
	// Range, Value and Pos are the two sliders' +0x3C, +0x40 and knob
	// position after x0; Label the two value labels.
	Range [2]int32
	Value [2]int32
	Pos   [2]int
	Label [2]int32
	// Trading is the start/stop state: start disabled, stop enabled.
	Trading bool
	// Drag is the slider being dragged (-1 none), from knob position
	// dragP0 and mouse x dragX0.
	Drag           int
	dragP0, dragX0 int
}

// NewMarketView is the globals' .data values: row 1, no market.
func NewMarketView() MarketView { return MarketView{Row: 1, Building: -1, Drag: -1} }

// NewPanel drops the per-instance state: a command click creates a new
// panel object, the globals stay.
func (v *MarketView) NewPanel() {
	v.Open, v.Range, v.Value, v.Pos, v.Drag = false, [2]int32{-1, -1}, [2]int32{}, [2]int{}, -1
}

// setValue is the slider's SetValue.
func (v *MarketView) setValue(k int, val int32) {
	if v.Value[k] == val {
		return
	}
	v.Value[k] = val
	if v.Range[k] != 0 {
		v.Pos[k] = int(int32(marketTravel) * val / v.Range[k])
	}
}

// newSlider makes a slider with range 0..max (value 0, knob at x0).
func (v *MarketView) newSlider(k int, max int32) {
	v.Range[k], v.Value[k], v.Pos[k] = max, 0, 0
	if v.Drag == k {
		v.Drag = -1
	}
}

// Sync is the draw the original on a build or 0x2F refresh; price
// is the layer-6 .odb +0xD4 of a resource.
func (v *MarketView) Sync(ev Market, price func(r int) int32) {
	_, _, f := ev.columns()
	if v.Range[0] != ev.Cap {
		v.newSlider(0, ev.Cap)
		v.setValue(0, ev.Table[v.row()][0]) // column 0 on both panels
	}
	if !v.Open || v.Building != int32(ev.Building) {
		v.SelectRow(ev, v.Row, price)
		v.Building = int32(ev.Building)
	}
	v.Trading = ev.Table[v.row()][f] != 0
}

func (v *MarketView) row() int {
	if v.Row < 0 || v.Row > 8 {
		return 0
	}
	return v.Row
}

// SelectRow selects a market panel row.
func (v *MarketView) SelectRow(ev Market, row int, price func(r int) int32) {
	v.Row = row
	r := v.row()
	c1, c2, f := ev.columns()
	v.setValue(0, ev.Table[r][c1])
	var p int32
	if price != nil {
		p = price(r)
	}
	v.newSlider(1, p<<1)
	v.setValue(1, ev.Table[r][c2])
	v.Label = [2]int32{ev.Table[r][c1], ev.Table[r][c2]}
	v.Trading = ev.Table[r][f] != 0
	v.Open = true
}

// StartDrag is the knob's left-down (0x201).
func (v *MarketView) StartDrag(k, mouseX int) {
	v.Drag, v.dragP0, v.dragX0 = k, v.Pos[k], mouseX
}

// DragTo is a mouse move while dragging (0x200 then slot 7): it reports
// the new value when it changed. The slider callback then stores it in
// the event copy and posts event 0x45.
func (v *MarketView) DragTo(ev *Market, mouseX int) (row int, values [6]int32, changed bool) {
	k := v.Drag
	if k < 0 {
		return 0, values, false
	}
	p := min(max(v.dragP0+mouseX-v.dragX0, 0), marketTravel)
	v.Pos[k] = p
	val := (marketTravel/2 + v.Range[k]*int32(p)) / marketTravel
	if val == v.Value[k] {
		return 0, values, false
	}
	v.Value[k] = val
	v.Label[k] = val
	c1, c2, _ := ev.columns()
	col := c1
	if k == 1 {
		col = c2
	}
	r := v.row()
	ev.Table[r][col] = val
	return r, ev.Table[r], true
}

// EndDrag is the knob's left-up (0x202): the knob stays.
func (v *MarketView) EndDrag() { v.Drag = -1 }

// MarketWidgetKind tells the panel's clickable widgets apart.
type MarketWidgetKind int

const (
	MarketResource MarketWidgetKind = iota // ID: resource row (row select)
	MarketStart                            // event 0x58 / 0x59 with 1
	MarketStop                             // event 0x58 / 0x59 with 0
	MarketKnob                             // ID: slider 0 / 1
)

// MarketWidget is one widget at screen coordinates; Disabled widgets
// (flags 0x28) take no input and are drawn on black.
type MarketWidget struct {
	Kind     MarketWidgetKind
	ID       int
	Rect     image.Rectangle
	Disabled bool
	Black    bool // flag 0x20 without 0x08: a resource the city does not trade
}

func panelRectWH(x, y, w, h int) image.Rectangle {
	return image.Rect(DetailX+x, DetailY+y, DetailX+x+w, DetailY+y+h)
}

// Widgets are the resource buttons, the knobs and, for the local
// faction, start/stop.
func (ev Market) Widgets(v MarketView, local int) []MarketWidget {
	_, _, f := ev.columns()
	var out []MarketWidget
	own := ev.Faction == local
	if own {
		out = append(out,
			MarketWidget{Kind: MarketStart, Rect: panelRectWH(marketStartX, marketButtonY, marketButton, marketButton), Disabled: v.Trading},
			MarketWidget{Kind: MarketStop, Rect: panelRectWH(marketStopX, marketButtonY, marketButton, marketButton), Disabled: !v.Trading})
	}
	for k, ty := range [2]int{marketTrack1Y, marketTrack2Y} {
		if !v.Open && k == 1 {
			break
		}
		x := marketTrackX + sliderX0 + v.Pos[k]
		out = append(out, MarketWidget{Kind: MarketKnob, ID: k,
			Rect: panelRectWH(x, ty+sliderY0, marketKnob, marketKnob), Disabled: !own})
	}
	for r := 1; r <= 8; r++ {
		x, y := marketResource(r)
		out = append(out, MarketWidget{Kind: MarketResource, ID: r,
			Rect: panelRectWH(x, y, marketButton, marketButton), Black: ev.Table[r][f] == 0})
	}
	return out
}

func marketResource(r int) (int, int) {
	i := r - 1
	return marketResX0 + marketResStep*(i%marketResPerLine), marketResY0 + marketResStep*(i/marketResPerLine)
}

// MarketAt is the enabled widget under (x, y).
func MarketAt(ws []MarketWidget, x, y int) (MarketWidget, bool) {
	for _, w := range ws {
		if !w.Disabled && image.Pt(x, y).In(w.Rect) {
			return w, true
		}
	}
	return MarketWidget{}, false
}

// drawMarket renders panel 11 or 12 (and the row widgets of).
func (r *Renderer) drawMarket(dst *ebiten.Image, ev Market, mv MarketView, v View) {
	if ev.Buy {
		r.panelTitle(dst, "EINKAUF", 49, "Purchase")
	} else {
		r.panelTitle(dst, "VERKAUF", 46, "Sale")
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+152, false)
	cap1, cap2 := uint32(44), uint32(48)
	if ev.Buy {
		cap1, cap2 = 47, 45
	}
	r.local(dst, r.small, r.label(cap1, ""), 10, 72, 0xFFFFFF)
	r.local(dst, r.small, r.label(cap2, ""), 10, 112, 0xFFFFFF)
	for _, ty := range [2]int{marketTrack1Y, marketTrack2Y} {
		r.sprite(dst, "SLIDERHANDEL", DetailX+marketTrackX, DetailY+ty, false)
	}
	if mv.Open {
		row := mv.row()
		if name, ok := r.interfaceOD.Name(ResourceLayer, uint32(row)); ok {
			r.sprite(dst, name, DetailX+5, DetailY+40, false)
		}
		if v.Objects != nil {
			if o, ok := v.Objects.At(ResourceLayer, row); ok {
				r.localBox(dst, o.Name, 37, 40, 122, 70, AlignLeft, AlignMiddle)
			}
		}
		r.localBox(dst, strconv.Itoa(int(mv.Label[0])), 130, 83, 150, 113, AlignLeft, AlignMiddle)
		r.localBox(dst, strconv.Itoa(int(mv.Label[1])), 130, 123, 150, 153, AlignLeft, AlignMiddle)
	}
	for _, w := range ev.Widgets(mv, v.Faction) {
		switch w.Kind {
		case MarketStart, MarketStop:
			name := "HANDELSTART"
			if w.Kind == MarketStop {
				name = "HANDELSTOP"
			}
			r.sprite(dst, name, w.Rect.Min.X, w.Rect.Min.Y, w.Disabled)
		case MarketKnob:
			r.sprite(dst, "RING", w.Rect.Min.X, w.Rect.Min.Y, w.Disabled)
		case MarketResource:
			r.flaggedResourceIcon(dst, w.ID, w.Rect.Min.X, w.Rect.Min.Y, tintOf(w.Black))
			x, y := marketResource(w.ID)
			r.localBox(dst, strconv.Itoa(int(ev.Stock[w.ID])), x+30, y, x+60, y+30, AlignLeft, AlignBottom)
		}
	}
}
