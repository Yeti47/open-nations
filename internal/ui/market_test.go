package ui

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func testMarket(buy bool) Market {
	c := &assets.CityState{ID: 2, StorageCap: 75}
	for r := range c.TradeSettings {
		c.TradeSettings[r] = [6]int32{25 + int32(r), 5, 0, 10 + int32(r), 6, 1}
	}
	c.Resources[1] = 40
	return NewMarket(buy, assets.Entity{ID: 233}, c, 2)
}

func price(int) int32 { return 5 }

// TestMarketViewSync: the first draw selects the row global; sale
// sliders show columns 3 and 4, purchase 0 and 1, the price slider runs
// to twice the .odb price; SetValue places the knob at travel·v/range.
func TestMarketViewSync(t *testing.T) {
	for _, buy := range []bool{false, true} {
		ev := testMarket(buy)
		v := NewMarketView()
		v.NewPanel()
		v.Sync(ev, price)
		c1, c2 := int32(11), int32(6)
		if buy {
			c1, c2 = 26, 5
		}
		if v.Row != 1 || v.Building != 233 || v.Label != [2]int32{c1, c2} || v.Range != [2]int32{75, 10} {
			t.Fatalf("buy %v: view %+v", buy, v)
		}
		if v.Pos[0] != marketTravel*int(c1)/75 || v.Pos[1] != marketTravel*int(c2)/10 {
			t.Fatalf("buy %v: knobs %v", buy, v.Pos)
		}
		if v.Trading == buy { // sell flag 1, buy flag 0
			t.Fatalf("buy %v: trading %v", buy, v.Trading)
		}
	}
}

// TestMarketCapChange: a new storage cap recreates slider 1 and sets it to
// column 0 even on the sale panel; its label stays.
func TestMarketCapChange(t *testing.T) {
	ev := testMarket(false)
	v := NewMarketView()
	v.NewPanel()
	v.Sync(ev, price)
	ev.Cap = 100
	v.Sync(ev, price)
	if v.Range[0] != 100 || v.Value[0] != ev.Table[1][0] || v.Label[0] != ev.Table[1][3] {
		t.Fatalf("view %+v", v)
	}
}

// TestMarketDrag: the original's v = (travel/2 + range·p)/travel; the
// value goes to the event copy's column and the row is returned for
// event 0x45; an unchanged value posts nothing.
func TestMarketDrag(t *testing.T) {
	ev := testMarket(false)
	v := NewMarketView()
	v.NewPanel()
	v.Sync(ev, price)
	p0 := v.Pos[1] // 70·6/10
	v.StartDrag(1, 500)
	row, vals, changed := v.DragTo(&ev, 500+marketTravel-p0)
	if !changed || row != 1 || vals[4] != 10 || ev.Table[1][4] != 10 || v.Pos[1] != marketTravel {
		t.Fatalf("row %d vals %v changed %v pos %d", row, vals, changed, v.Pos[1])
	}
	if _, _, changed := v.DragTo(&ev, 500+marketTravel); changed {
		t.Fatal("clamped drag changed the value")
	}
	_, vals, _ = v.DragTo(&ev, 500-p0+3)
	if want := int32((marketTravel/2 + 10*3) / marketTravel); vals[4] != want || v.Pos[1] != 3 {
		t.Fatalf("value %d at p=%d, want %d at 3", vals[4], v.Pos[1], want)
	}
	v.EndDrag()
	if v.Drag != -1 {
		t.Fatal("drag not ended")
	}
}

// TestMarketWidgets: resource buttons on a 4-wide 45-px grid from
// (5,160), black when the row is not traded; another faction's panel has
// no start/stop and disabled knobs.
func TestMarketWidgets(t *testing.T) {
	ev := testMarket(true) // buy flags 0: every button black
	v := NewMarketView()
	v.NewPanel()
	v.Sync(ev, price)
	ws := ev.Widgets(v, 2)
	if w, ok := MarketAt(ws, DetailX+5+45*3+1, DetailY+160+45+1); !ok || w.Kind != MarketResource || w.ID != 8 || !w.Black {
		t.Fatalf("widget %+v", w)
	}
	for _, w := range ev.Widgets(v, 0) {
		if w.Kind == MarketStart || w.Kind == MarketStop || w.Kind == MarketKnob && !w.Disabled {
			t.Fatalf("foreign widget %+v", w)
		}
	}
}
