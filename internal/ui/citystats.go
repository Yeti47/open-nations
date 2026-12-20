package ui

import (
	"fmt"
	"image"
	"image/color"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
)

// CityStats is the type-0x11 panel-state event built by the original for
// panel 3 ("Finances").
type CityStats struct {
	MotivationRate uint8 // (char) city +0x3C
	// MotivationSpent is rate == 0 || city +0x78 != 0. When false the panel
	// shows the motivation money in parentheses and charges 0.
	MotivationSpent bool
	ResearchRate    uint8 // (char) city +0x40
	// ResearchActive is rate == 0 || city +0x58 != -1 (a research is
	// selected). When false the research money is parenthesised and charged 0.
	ResearchActive  bool
	Income          int32 // city +0x494 after
	MotivationMoney int32 // city +0x498
	ResearchMoney   int32 // city +0x49C
	StandingCharges int32 // city +0x4A0
	// OtherEarnings is what sim scripts paid through the city in the last
	// income period (sim.World.CityEarnings); the row is drawn only with
	// ShowOther, which no original city has.
	// [enhancement] sim_scripts
	OtherEarnings int32
	ShowOther     bool
}

// NewCityStats builds the city statistics event from a city and the finance
// block the panel recomputes (sim.UpdateFinance, which
// also stores the city's cached +0x494..+0x49C as the original does).
func NewCityStats(c *assets.CityState, f sim.Finance) CityStats {
	if c == nil {
		return CityStats{}
	}
	mr, rr := uint8(c.MotivationRate), uint8(c.ResearchRate)
	return CityStats{
		MotivationRate:  mr,
		MotivationSpent: mr == 0 || c.MotivationSpent != 0,
		ResearchRate:    rr,
		ResearchActive:  rr == 0 || c.ActiveResearch != -1,
		Income:          f.Income,
		MotivationMoney: f.MotivationMoney,
		ResearchMoney:   f.ResearchMoney,
		StandingCharges: f.StandingCharges,
	}
}

// panelText is one point or box text call in
// detail-panel-local coordinates. Label >= 0 selects a DV.tdb id; otherwise
// Text is drawn literally.
type panelText struct {
	Label  int
	Text   string
	Title  bool // dv10pt; otherwise dv7pts2
	X, Y   int
	Box    bool
	X1, Y1 int
	H      Horizontal
	V      Vertical
	Color  color.RGBA
}

// colorRef converts the original's Win32 COLORREF (0x00BBGGRR) text colour.
// [inferred] The byte order is not traced through the surface code; it makes
// the original's negative balance (0x0000FF) red and positive (0x00FF00) green.
func colorRef(c uint32) color.RGBA {
	return color.RGBA{R: uint8(c), G: uint8(c >> 8), B: uint8(c >> 16), A: 0xFF}
}

// City statistics geometry (panel-local).
const (
	cityStatsValueX   = 150 // "%5d" / "%+5d" column (0x96)
	cityStatsPendingX = 110 // "(%5d)" column (0x6E) for not-spent amounts
	cityStatsLabelX   = 5

	// The two sliders: a SLIDERHANDEL track at (20, 185/225) with a RING
	// knob widget at track-relative (10,5)..(100,35), range 0..100.
	cityStatsSliderX     = 20
	cityStatsMotivationY = 185 // 0xB9
	cityStatsResearchY   = 225 // 0xE1
	sliderX0, sliderY0   = 10, 5
	sliderX1             = 100
	sliderKnobW          = 21
	sliderTravel         = (sliderX1 - sliderKnobW) - sliderX0 + 1
)

// PercentSlider tracks an active drag on a 0..100 the original slider. The
// zero value is idle.
type PercentSlider struct {
	dragging bool
	id       int
	dragP0   int
	dragX0   int
}

// Dragging reports whether a drag is active.
func (s PercentSlider) Dragging() bool { return s.dragging }

// Start begins dragging slider id from its current 0..100 value.
func (s *PercentSlider) Start(id, value, mouseX int) {
	if value < 0 {
		value = 0
	} else if value > 100 {
		value = 100
	}
	s.dragging = true
	s.id = id
	s.dragP0 = sliderTravel * value / 100
	s.dragX0 = mouseX
}

// DragTo maps mouseX to the clamped 0..100 slider value.
func (s *PercentSlider) DragTo(mouseX int) (id int, value uint8, ok bool) {
	if !s.dragging {
		return -1, 0, false
	}
	p := min(max(s.dragP0+mouseX-s.dragX0, 0), sliderTravel)
	val := (sliderTravel/2 + 100*p) / sliderTravel
	return s.id, uint8(val), true
}

// End ends the active drag.
func (s *PercentSlider) End() { s.dragging = false }

// sliderKnobRect returns the screen rectangle of a 0..100 RING knob for a
// SLIDERHANDEL track at panel-local (trackX, trackY).
func sliderKnobRect(trackX, trackY, value int) image.Rectangle {
	kx, ky := sliderKnob(value, sliderKnobW)
	return panelRectWH(trackX+kx, trackY+ky, sliderKnobW, sliderKnobW)
}

// KnobAt returns 0 (motivation) or 1 (research) if (x, y) lies on a panel-3
// RING knob.
func (ev CityStats) KnobAt(x, y int) (int, bool) {
	pt := image.Pt(x, y)
	if pt.In(sliderKnobRect(cityStatsSliderX, cityStatsMotivationY, int(ev.MotivationRate))) {
		return 0, true
	}
	if pt.In(sliderKnobRect(cityStatsSliderX, cityStatsResearchY, int(ev.ResearchRate))) {
		return 1, true
	}
	return -1, false
}

// SetRate applies a dragged 0..100 value to slider id (0 motivation, 1
// research) with the original's mutual 100% clamp, reporting which rates
// changed.
func (ev *CityStats) SetRate(id int, val uint8) (motivChanged, resChanged bool) {
	if val > 100 {
		val = 100
	}
	switch id {
	case 0:
		if val == ev.MotivationRate {
			return false, false
		}
		ev.MotivationRate = val
		motivChanged = true
		if int(val)+int(ev.ResearchRate) > 100 {
			ev.ResearchRate = 100 - val
			resChanged = true
		}
	case 1:
		if val == ev.ResearchRate {
			return false, false
		}
		ev.ResearchRate = val
		resChanged = true
		if int(val)+int(ev.MotivationRate) > 100 {
			ev.MotivationRate = 100 - val
			motivChanged = true
		}
	}
	return motivChanged, resChanged
}

// cityStatsTexts lists the original's text calls for one event, after the
// panelTitle header (STADTSTATISTIK, DV.tdb[10], LEISTE). other is the
// label of the scripts' "other earnings" row, drawn only with ev.ShowOther.
func cityStatsTexts(ev CityStats, other string) []panelText {
	white := colorRef(0xFFFFFF)
	point := func(label int, text string, x, y int) panelText {
		return panelText{Label: label, Text: text, X: x, Y: y, Color: white}
	}
	box := func(label int, text string, x0, y0, x1, y1 int, h Horizontal) panelText {
		return panelText{Label: label, Text: text, X: x0, Y: y0, Box: true, X1: x1, Y1: y1,
			H: h, V: AlignTop, Color: white}
	}
	out := []panelText{
		// Slider value labels (wsprintf "%d%%"), left/top in (150,y)..(192,y+10).
		box(-1, fmt.Sprintf("%d%%", ev.MotivationRate), cityStatsValueX, cityStatsMotivationY,
			192, cityStatsMotivationY+10, AlignLeft),
		box(-1, fmt.Sprintf("%d%%", ev.ResearchRate), cityStatsValueX, cityStatsResearchY,
			192, cityStatsResearchY+10, AlignLeft),
		// Slider captions, centred: DV.tdb[11] "Motivation", [17] "Research".
		box(11, "", 5, 170, 192, 185, AlignCenter),
		box(17, "", 5, 210, 192, 225, AlignCenter),
	}

	income, motivation, research, charges := ev.Income, ev.MotivationMoney, ev.ResearchMoney, ev.StandingCharges
	// The original's rows are 15 apart from y 50, the balance at 110.
	// [enhancement] sim_scripts: with the scripts' row after the income
	// the six rows are 13 apart, so the balance stays above the second
	// header's bar at 130.
	var earned int32
	row := func(i int) int { return 50 + 15*i }
	if ev.ShowOther {
		earned = ev.OtherEarnings
		row = func(i int) int {
			if i > 0 {
				i++
			}
			return 50 + 13*i
		}
	}
	balance := income + earned - research - motivation - charges
	out = append(out,
		point(12, "", cityStatsLabelX, row(0)),
		point(-1, fmt.Sprintf("%5d", income), cityStatsValueX, row(0)))
	if ev.ShowOther {
		y := 50 + 13
		out = append(out,
			point(-1, other, cityStatsLabelX, y),
			point(-1, fmt.Sprintf("%5d", earned), cityStatsValueX, y))
	}
	out = append(out, point(13, "", cityStatsLabelX, row(1)))
	if !ev.MotivationSpent && motivation != 0 {
		out = append(out, point(-1, fmt.Sprintf("(%5d)", motivation), cityStatsPendingX, row(1)))
		motivation = 0
	}
	out = append(out,
		point(-1, fmt.Sprintf("%5d", motivation), cityStatsValueX, row(1)),
		point(14, "", cityStatsLabelX, row(2)))
	if !ev.ResearchActive && research != 0 {
		out = append(out, point(-1, fmt.Sprintf("(%5d)", research), cityStatsPendingX, row(2)))
		research = 0
	}
	out = append(out,
		point(-1, fmt.Sprintf("%5d", research), cityStatsValueX, row(2)),
		point(15, "", cityStatsLabelX, row(3)),
		point(-1, fmt.Sprintf("%5d", charges), cityStatsValueX, row(3)))
	if !ev.MotivationSpent || !ev.ResearchActive {
		// The unadjusted balance in parentheses, then recompute with the
		// zeroed rows (sprintf "(%+5d)").
		out = append(out, point(-1, fmt.Sprintf("(%+5d)", balance), cityStatsPendingX, row(4)))
		balance = income + earned - research - motivation - charges
	}
	out = append(out, point(16, "", cityStatsLabelX, row(4)))
	balanceText := point(-1, fmt.Sprintf("%+5d", balance), cityStatsValueX, row(4))
	if balance < 0 {
		balanceText.Color = colorRef(0x0000FF)
	} else {
		balanceText.Color = colorRef(0x00FF00)
	}
	out = append(out, balanceText)
	// Second header: LEISTE (-3,130), KOSTEN (2,135), DV.tdb[128]
	// "Investments" in dv10pt, left/middle in (35,135)..(192,165).
	investments := box(128, "", 35, 135, 192, 165, AlignLeft)
	investments.Title, investments.V = true, AlignMiddle
	return append(out, investments)
}

// sliderKnob returns the RING knob's top-left relative to its SLIDERHANDEL
// track for a 0..100 value. The original places the knob at (x0,y0) and sets
// travel = (x1 - knobW) - x0 + 1; its SetValue the original moves only x, to
// x0 + travel*value/range. The original also computes a vertically centred y,
// but writes the knob rect back unchanged and never reads that y again,
// so the knob stays at y0.
func sliderKnob(value, knobW int) (int, int) {
	travel := (sliderX1 - knobW) - sliderX0 + 1
	return sliderX0 + travel*value/100, sliderY0
}
