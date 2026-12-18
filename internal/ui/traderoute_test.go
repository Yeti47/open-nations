package ui

import "testing"

// TestTradeRouteSync checks the original's event layout and the draw
// the original: the target's owner is the faction, lists follow the
// event's order up to the first 0xFF, and start/stop are both disabled
// for a route with equal city ids.
func TestTradeRouteSync(t *testing.T) {
	names := func(f int) []ListRow {
		return []ListRow{{ID: 1, Text: "a"}, {ID: 3, Text: "c"}, {ID: 2, Text: "b"}}
	}
	ev := NewTradeRoute(2, true, 2, 3, 0, [3][]int32{{2, 3}, nil, {2}})
	if ev.Faction != 0 || ev.Home != 2 || ev.Target != 3 || ev.Cities[1][0] != NoCity || ev.Cities[0][2] != NoCity {
		t.Fatalf("event %+v", ev)
	}
	var v TradeRouteView
	v.Sync(ev, names, 2)
	if !v.StopEnabled || v.StartEnabled {
		t.Fatalf("running route: start %v stop %v", v.StartEnabled, v.StopEnabled)
	}
	if len(v.TargetList.Rows) != 2 || v.TargetList.Rows[0].Text != "b" || v.TargetList.Selected != 3 {
		t.Fatalf("target list %+v", v.TargetList)
	}
	if len(v.HomeList.Rows) != 1 || v.HomeList.Selected != 2 {
		t.Fatalf("home list %+v", v.HomeList)
	}
	v.Sync(NewTradeRoute(2, false, 2, 2, 0, [3][]int32{{2}, nil, {2}}), names, 2)
	if v.StartEnabled || v.StopEnabled {
		t.Fatal("equal ids enable a button")
	}
	// A new home making the route valid enables start; a target equal
	// to it posts without disabling start again (only enables).
	if !v.SelectHome(3) || !v.StartEnabled {
		t.Fatalf("select home: start %v", v.StartEnabled)
	}
	if v.SelectHome(3) {
		t.Fatal("the same home posted again")
	}
	if !v.SelectTarget(3) || !v.StartEnabled {
		t.Fatalf("equal target: start %v", v.StartEnabled)
	}
	if NewTradeRoute(1, false, -1, -1, -1, [3][]int32{}).Faction != 1 {
		t.Fatal("no target: faction is the unit's")
	}
}
