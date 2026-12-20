package ui

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
)

func TestCityStatsRouteIsReadOnly(t *testing.T) {
	if got := RouteCommand(CommandCityStats, 0); got.Panel != PanelCityStats || got.EventType != 0x11 || got.RulesPending {
		t.Fatalf("RouteCommand(CityStats) = %+v", got)
	}
}

func TestNewCityStatsFlags(t *testing.T) {
	c := &assets.CityState{Residents: 10, MotivationRate: 20, ResearchRate: 30, ActiveResearch: -1,
		StandingCharges: 5}
	ev := NewCityStats(c, sim.CityFinance(c, 300, false))
	want := CityStats{MotivationRate: 20, ResearchRate: 30, Income: 70, MotivationMoney: 14,
		ResearchMoney: 21, StandingCharges: 5}
	if ev != want {
		t.Fatalf("event = %+v, want %+v", ev, want)
	}
	// city +0x78 set / a research selected / zero rates all mean "charged".
	c.MotivationSpent, c.ActiveResearch = 1, 3
	if ev := NewCityStats(c, sim.CityFinance(c, 300, false)); !ev.MotivationSpent || !ev.ResearchActive {
		t.Fatalf("spent/active flags = %v/%v, want true/true", ev.MotivationSpent, ev.ResearchActive)
	}
	c.MotivationSpent, c.ActiveResearch, c.MotivationRate, c.ResearchRate = 0, -1, 0, 0
	if ev := NewCityStats(c, sim.CityFinance(c, 300, false)); !ev.MotivationSpent || !ev.ResearchActive {
		t.Fatalf("zero-rate flags = %v/%v, want true/true", ev.MotivationSpent, ev.ResearchActive)
	}
}

// literalAt returns the literal text drawn at a panel-local point.
func literalAt(texts []panelText, x, y int) (panelText, bool) {
	for _, t := range texts {
		if t.Label < 0 && t.X == x && t.Y == y {
			return t, true
		}
	}
	return panelText{}, false
}

func TestCityStatsTextsFUN00419A90(t *testing.T) {
	// Not-spent motivation and inactive research: amounts in parentheses at
	// x=110, charged as 0, balance shown unadjusted in parentheses first.
	ev := CityStats{MotivationRate: 20, ResearchRate: 30, Income: 70, MotivationMoney: 14,
		ResearchMoney: 21, StandingCharges: 5}
	texts := cityStatsTexts(ev, "")
	for _, want := range []struct {
		x, y int
		text string
	}{
		{150, 185, "20%"}, {150, 225, "30%"},
		{150, 50, "   70"},
		{110, 65, "(   14)"}, {150, 65, "    0"},
		{110, 80, "(   21)"}, {150, 80, "    0"},
		{150, 95, "    5"},
		{110, 110, "(  +30)"}, {150, 110, "  +65"},
	} {
		got, ok := literalAt(texts, want.x, want.y)
		if !ok || got.Text != want.text {
			t.Errorf("text at (%d,%d) = %q (found %v), want %q", want.x, want.y, got.Text, ok, want.text)
		}
	}
	if got, _ := literalAt(texts, 150, 110); got.Color != colorRef(0x00FF00) {
		t.Errorf("positive balance colour = %v, want green", got.Color)
	}

	// Everything charged: no parentheses, negative balance in 0x0000FF.
	ev.MotivationSpent, ev.ResearchActive, ev.StandingCharges = true, true, 50
	texts = cityStatsTexts(ev, "")
	if _, ok := literalAt(texts, 110, 110); ok {
		t.Error("balance parentheses drawn although everything is charged")
	}
	got, _ := literalAt(texts, 150, 110)
	if got.Text != "  -15" || got.Color != colorRef(0x0000FF) {
		t.Errorf("negative balance = %q %v, want \"  -15\" red", got.Text, got.Color)
	}

	// A zero amount is never parenthesised, but an uncharged flag still
	// parenthesises the balance (tests only the flags there).
	texts = cityStatsTexts(CityStats{MotivationRate: 10, StandingCharges: 3, ResearchActive: true}, "")
	if _, ok := literalAt(texts, 110, 65); ok {
		t.Error("zero motivation money parenthesised")
	}
	if got, ok := literalAt(texts, 110, 110); !ok || got.Text != "(   -3)" {
		t.Errorf("balance parentheses = %q (found %v), want \"(   -3)\"", got.Text, ok)
	}
}

// TestCityStatsOtherEarnings: the scripts' row is absent from an original
// city's panel; shown, it follows the income, the six rows close up to 13
// apart and the balance counts it.
func TestCityStatsOtherEarnings(t *testing.T) {
	ev := CityStats{Income: 70, MotivationSpent: true, ResearchActive: true, StandingCharges: 5, OtherEarnings: 8}
	for _, tx := range cityStatsTexts(ev, "Other") {
		if tx.Text == "Other" || tx.Text == "    8" {
			t.Fatalf("row drawn without ShowOther: %+v", tx)
		}
	}
	if got, _ := literalAt(cityStatsTexts(ev, "Other"), 150, 110); got.Text != "  +65" {
		t.Errorf("balance without the row = %q, want \"  +65\"", got.Text)
	}
	ev.ShowOther = true
	texts := cityStatsTexts(ev, "Other")
	for _, want := range []struct {
		x, y int
		text string
	}{
		{150, 50, "   70"},
		{5, 63, "Other"}, {150, 63, "    8"},
		{150, 76, "    0"}, {150, 89, "    0"}, {150, 102, "    5"},
		{150, 115, "  +73"},
	} {
		got, ok := literalAt(texts, want.x, want.y)
		if !ok || got.Text != want.text {
			t.Errorf("text at (%d,%d) = %q (found %v), want %q", want.x, want.y, got.Text, ok, want.text)
		}
	}
	for _, tx := range texts {
		if tx.Label == 16 && tx.Y != 115 {
			t.Errorf("balance label at y %d, want 115", tx.Y)
		}
	}
}

func TestSliderKnobFUN00425EE0(t *testing.T) {
	// Track-relative knob widget (10,5)..(100,35); travel = 91 - knob width.
	for _, tc := range []struct{ value, w, x int }{
		{0, 21, 10}, {100, 21, 80}, {50, 21, 45}, {33, 20, 33},
	} {
		x, y := sliderKnob(tc.value, tc.w)
		if x != tc.x || y != 5 {
			t.Errorf("sliderKnob(%d,%d) = (%d,%d), want (%d,5)", tc.value, tc.w, x, y, tc.x)
		}
	}
}

func TestCityStatsSliderMutualClamp(t *testing.T) {
	ev := CityStats{MotivationRate: 60, ResearchRate: 30}
	if id, ok := ev.KnobAt(DetailX+cityStatsSliderX+sliderX0+sliderTravel*60/100+5, DetailY+cityStatsMotivationY+sliderY0+5); !ok || id != 0 {
		t.Fatalf("KnobAt motivation = (%d, %v), want (0, true)", id, ok)
	}
	if id, ok := ev.KnobAt(DetailX+cityStatsSliderX+sliderX0+sliderTravel*30/100+5, DetailY+cityStatsResearchY+sliderY0+5); !ok || id != 1 {
		t.Fatalf("KnobAt research = (%d, %v), want (1, true)", id, ok)
	}

	var sl PercentSlider
	sl.Start(0, int(ev.MotivationRate), 500)
	id, val, ok := sl.DragTo(500 + sliderTravel) // drag to 100%
	if !ok || id != 0 || val != 100 {
		t.Fatalf("DragTo = (%d, %d, %v), want (0, 100, true)", id, val, ok)
	}
	mc, rc := ev.SetRate(id, val)
	if !mc || !rc || ev.MotivationRate != 100 || ev.ResearchRate != 0 {
		t.Fatalf("mutual clamp: changed=(%v,%v) rates=(%d,%d)", mc, rc, ev.MotivationRate, ev.ResearchRate)
	}
	sl.End()
	if sl.Dragging() {
		t.Fatal("slider drag did not end")
	}
}
