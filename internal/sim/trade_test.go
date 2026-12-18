package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// savedTrade decodes a saved 0x20 through the restore path.
func savedTrade(t *testing.T, s *assets.Savegame, st assets.SchedTask) *tradeTask {
	t.Helper()
	w := NewWorld(s, testTiles(t))
	tr := w.traders[uint16(i32(st.Record, 0))]
	if tr == nil {
		t.Fatalf("0x20 %d not restored", st.ID)
	}
	return tr
}

func sameTrade(a, b *tradeTask) bool {
	return a != nil && b != nil && a.home == b.home && a.target == b.target &&
		a.to == b.to && a.from == b.from && a.state == b.state
}

// TestTradeReplays runs the AI Traders (0x20) and phase 2 over the 031 →
// 029 → 028 and 033 → 032 → 031 pairs on seeds 1..9: every saved 0x20
// ends in the saved state (next city +0x30, +0x2C, +0x34) with the
// Trader's saved cargo and load, and on 031 → 029 the two stone
// purchases at player 0's market (5 × 4 gold each, AI buyers pay
// nothing) give player 0 its saved gold (the human player 2 does not
// trade; its gold is seed luck elsewhere).
func TestTradeReplays(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		gold          bool // AI gold is otherwise exact on this pair
		tables        bool // every trade table replays
	}{
		{"SAVEGAME.033", "SAVEGAME.032", true, true},
		{"SAVEGAME.032", "SAVEGAME.031", true, true},
		// p0's last phase 2 sees stone 71, not 66: the port's second
		// purchase lands 16 ticks late (unit drift).
		{"SAVEGAME.031", "SAVEGAME.029", true, false},
		// After the load player 1's planner orders a Saboteur from the
		// loaded +0x13C quirk that the session writing 028 never ordered;
		// its weapon stock and gold differ, so neither the gold nor city
		// 1's table is compared.
		{"SAVEGAME.029", "SAVEGAME.028", false, false},
	} {
		after, _, _ := researchFixture(t, tc.after)
		n := 0
		for seed := uint32(1); seed <= 9; seed++ {
			w, before := huntingWorld(t, tc.before, seed)
			replayTo(w, after)
			for _, st := range after.Scheduler.Tasks {
				if st.Type != TaskTrade || st.Dead {
					continue
				}
				n++
				want := savedTrade(t, after, st)
				got := w.traders[want.unit]
				if !sameTrade(got, want) {
					t.Errorf("%s → %s seed %d: Trader %d task %+v, saved %+v", tc.before, tc.after, seed, want.unit, got, want)
				}
				u, a := w.entity(want.unit), entityIn(after, want.unit)
				if u.Cargo != a.Cargo || u.Load != a.Load {
					t.Errorf("%s → %s seed %d: Trader %d carries %d×%d, saved %d×%d", tc.before, tc.after, seed,
						want.unit, u.Load, u.Cargo, a.Load, a.Cargo)
				}
			}
			for pi := range after.Players {
				ap := &after.Players[pi]
				bp, _ := before.PlayerByID(int(ap.ID))
				if tc.gold && ap.AI && bp.Gold != ap.Gold {
					t.Errorf("%s → %s seed %d: player %d gold %d, saved %d", tc.before, tc.after, seed, ap.ID, bp.Gold, ap.Gold)
				}
				for ci := range ap.Cities {
					bc, _ := bp.CityByID(ap.Cities[ci].ID)
					if tc.tables && bc.TradeSettings != ap.Cities[ci].TradeSettings {
						t.Errorf("%s → %s seed %d: player %d city %d table %v, saved %v", tc.before, tc.after, seed,
							ap.ID, bc.ID, bc.TradeSettings, ap.Cities[ci].TradeSettings)
					}
				}
			}
		}
		if n == 0 {
			t.Fatalf("%s: no saved 0x20", tc.after)
		}
	}
}

func entityIn(s *assets.Savegame, id uint16) *assets.Entity {
	for i := range s.Entities {
		if s.Entities[i].ID == id {
			return &s.Entities[i]
		}
	}
	return nil
}

// TestTradeTable checks the original's rows on player 0's city 0 of 029
// (cap 75, price wood 5, iron 25, luxury 20): a short resource is bought
// up to 75 %, a full one sold down to 25 %, the own luxury (resource 6)
// sold above 8 at (pct + 50) %.
func TestTradeTable(t *testing.T) {
	w, s := huntingWorld(t, "SAVEGAME.029", 1)
	p, _ := s.PlayerByID(0)
	c, _ := p.CityByID(0)
	var e *aiEconomy
	for _, a := range w.aiEconomies {
		if a.city == c {
			e = a
		}
	}
	if e == nil || c.StorageCap != 75 {
		t.Fatalf("no 0x33 for player 0 city 0 (cap %d)", c.StorageCap)
	}
	c.Resources[resWood], c.Resources[resIron], c.Resources[6] = 0, 70, 30
	e.trade()
	if got := c.TradeSettings[resWood]; got[tBuyFlag] != 1 || got[tSellFlag] != 0 || got[tBuyTarget] != 56 || got[tBuyPrice] != 5 {
		t.Errorf("wood row %v, want buy 56 at 5", got)
	}
	// room 5, pct 6: 25 * 94 / 100 = 23.
	if got := c.TradeSettings[resIron]; got[tBuyFlag] != 0 || got[tSellFlag] != 1 || got[tSellReserve] != 18 || got[tSellPrice] != 23 {
		t.Errorf("iron row %v, want sell above 18 at 23", got)
	}
	// room 45, pct 60: 20 * 110 / 100 = 22.
	if got := c.TradeSettings[6]; got[tBuyFlag] != 0 || got[tSellFlag] != 1 || got[tSellReserve] != 5 || got[tSellPrice] != 22 {
		t.Errorf("luxury row %v, want sell above 5 at 22", got)
	}
}

// tradeWorld is 029 with Trader 1401 (home player 0 city 0, target
// player 1 city 1) and the two markets.
func tradeWorld(t *testing.T) (*World, *tradeTask, *assets.CityState, *assets.CityState) {
	t.Helper()
	w, s := huntingWorld(t, "SAVEGAME.029", 1)
	tr := w.traders[1401]
	if tr == nil {
		t.Fatal("Trader 1401 not restored")
	}
	_, home := w.city(tr.home)
	_, target := w.city(tr.target)
	if home == nil || target == nil || s == nil {
		t.Fatal("trade cities missing")
	}
	return w, tr, home, target
}

// TestExchangeSells: at the target's market the load goes into the city
// up to its buy target, without gold; nothing is bought when the market
// sells nothing the home city buys.
func TestExchangeSells(t *testing.T) {
	w, tr, _, target := tradeWorld(t)
	u := w.entity(tr.unit)
	u.Cargo, u.Load = resStone, 5
	stone := target.Resources[resStone] // 7, buy target 18
	gold := [3]int32{}
	for i := range w.save.Players {
		gold[i] = w.save.Players[i].Gold
	}
	w.exchange(tr, w.entity(1465))
	if u.Load != 0 || target.Resources[resStone] != stone+5 {
		t.Fatalf("load %d, stone %d → %d", u.Load, stone, target.Resources[resStone])
	}
	for i := range w.save.Players {
		if w.save.Players[i].Gold != gold[i] {
			t.Fatalf("player %d gold %d → %d on a sale", i, gold[i], w.save.Players[i].Gold)
		}
	}
}

// TestExchangeBuys: at the home market against another faction the
// purchase is scored by the profit (buy price there less the sell price
// here), so a loss buys nothing; at zero profit 5 stone are bought, the
// seller's owner gains 5 × 4 and an AI buyer pays nothing; a human buyer
// pays and is limited by its gold.
func TestExchangeBuys(t *testing.T) {
	w, tr, home, _ := tradeWorld(t)
	u := w.entity(tr.unit)
	u.Load = 0
	market := w.entity(1488)
	hp, _ := w.city(tr.home)
	tp, _ := w.city(tr.target)
	home.TradeSettings[resStone][tSellPrice] = 5 // p1 pays 4: a loss
	w.exchange(tr, market)
	if u.Load != 0 {
		t.Fatalf("bought %d at a loss", u.Load)
	}
	home.TradeSettings[resStone][tSellPrice] = 4
	stone, hg, tg := home.Resources[resStone], hp.Gold, tp.Gold
	w.exchange(tr, market)
	if u.Cargo != resStone || u.Load != 5 || home.Resources[resStone] != stone-5 || hp.Gold != hg+20 || tp.Gold != tg {
		t.Fatalf("carries %d×%d, stone %d → %d, gold %d → %d / %d → %d", u.Load, u.Cargo, stone,
			home.Resources[resStone], hg, hp.Gold, tg, tp.Gold)
	}
	u.Load = 0
	tp.AI, tp.Gold = false, 7
	hg = hp.Gold
	w.exchange(tr, market)
	if u.Load != 1 || tp.Gold != 3 || hp.Gold != hg+4 {
		t.Fatalf("human buyer: load %d, gold %d, seller +%d", u.Load, tp.Gold, hp.Gold-hg)
	}
}

// TestTradeGoesHomeWithoutPeace: a Trader whose target belongs to a
// faction not at peace with its own drops its child and heads for its
// home market (+0x34 = 1); the task ends there.
func TestTradeGoesHomeWithoutPeace(t *testing.T) {
	w, tr, _, _ := tradeWorld(t)
	w.setRelation(0, 1, 1)
	tr.run()
	if tr.state != tradeBack || tr.carry != nil {
		t.Fatalf("state %d, carry %v", tr.state, tr.carry)
	}
	a, ok := tr.sub.(*approach)
	if !ok || a.target != 1488 {
		t.Fatalf("child %#v, want an approach to the home market 1488", tr.sub)
	}
}

// TestOrderTrade: the player's order (event) gives a Trader a new 0x20
// in +0x30 that starts from the home market.
func TestOrderTrade(t *testing.T) {
	w, tr, _, _ := tradeWorld(t)
	home, target := tr.target, tr.home // the reverse route
	if !w.OrderTrade(tr.unit, home, target) {
		t.Fatal("order refused")
	}
	nt := w.traders[tr.unit]
	if nt == nil || nt == tr || !tr.task.Dead || w.entity(tr.unit).Unit.Task != nt.task.ID {
		t.Fatal("task not replaced")
	}
	if nt.from != home || nt.to != target || nt.state != tradeOut {
		t.Fatalf("new task %+v", nt)
	}
	if w.OrderTrade(1488, home, target) {
		t.Fatal("a market took a trade order")
	}
}

// TestTradeEvents: event 0x45 overwrites a row of the selected market's
// city, 0x58 / 0x59 its sell / buy flag.
func TestTradeEvents(t *testing.T) {
	w, _, home, _ := tradeWorld(t)
	row := [6]int32{1, 2, 3, 4, 5, 6}
	w.SetTradeRow(1488, 7, row)
	if home.TradeSettings[7] != row {
		t.Fatalf("row %v", home.TradeSettings[7])
	}
	w.SetTradeFlag(1488, 2, false, false)
	w.SetTradeFlag(1488, 2, true, true)
	if home.TradeSettings[2][tSellFlag] != 0 || home.TradeSettings[2][tBuyFlag] != 1 {
		t.Fatalf("flags %v", home.TradeSettings[2])
	}
}

// TestRouteTraderEdits: event 0x46 with one city edits the running 0x20
// in place (home: +0x24/+0x2C, target: +0x28/+0x30); an id the player
// lacks sets a null city.
func TestRouteTraderEdits(t *testing.T) {
	w, tr, home, target := tradeWorld(t)
	owner := tr.target.owner
	if !w.RouteTrader(tr.unit, tr.home.owner, owner, NoRouteCity, target.ID) {
		t.Fatal("order refused")
	}
	if w.traders[tr.unit] != tr || tr.task.Dead || tr.target != (cityKey{owner, target.ID}) || tr.to != tr.target {
		t.Fatalf("target edit: %+v", tr)
	}
	w.RouteTrader(tr.unit, tr.home.owner, owner, home.ID, NoRouteCity)
	if tr.home != (cityKey{tr.home.owner, home.ID}) || tr.from != tr.home {
		t.Fatalf("home edit: %+v", tr)
	}
	w.RouteTrader(tr.unit, tr.home.owner, owner, NoRouteCity, 99)
	if tr.target != noCity || tr.to != noCity {
		t.Fatalf("unknown target id kept %+v", tr.target)
	}
	if r := w.TraderRoute(tr.unit); !r.Running || r.Target != NoRouteCity || r.TargetOwner != -1 || r.Home != home.ID {
		t.Fatalf("route %+v", r)
	}
}

// TestRouteTraderPaused: a Trader without a 0x20 gets a new one with no
// cities, paused at 599 and queued at 599, that takes the one given city;
// start (both cities) replaces it with a running 0x20 queued at 1, and
// stop (0x47) pauses that one.
func TestRouteTraderPaused(t *testing.T) {
	w, tr, home, target := tradeWorld(t)
	unit, local, other := tr.unit, tr.home.owner, tr.target.owner
	w.retire(unit)
	w.entity(unit).Unit.Task = -1
	if r := w.TraderRoute(unit); r.Running || r.Home != NoRouteCity || r.Target != NoRouteCity {
		t.Fatalf("idle Trader route %+v", r)
	}
	w.RouteTrader(unit, local, other, home.ID, NoRouteCity)
	p := w.traders[unit]
	if p == nil || p == tr || p.task.Override != tradePaused || w.entity(unit).Unit.Task != p.task.ID {
		t.Fatal("no paused 0x20 in +0x30")
	}
	if d, ok := w.sched.Due(p.task); !ok || d != tradePaused+1 {
		t.Fatalf("paused 0x20 due in %d (%v)", d, ok)
	}
	if p.home != (cityKey{local, home.ID}) || p.target != noCity {
		t.Fatalf("paused route %+v", p)
	}
	w.RouteTrader(unit, local, other, NoRouteCity, target.ID)
	if w.traders[unit] != p || p.target != (cityKey{other, target.ID}) {
		t.Fatal("the paused 0x20 was not edited")
	}
	if r := w.TraderRoute(unit); r.Running || r.Home != home.ID || r.Target != target.ID || r.TargetOwner != other {
		t.Fatalf("paused route %+v", r)
	}
	w.RouteTrader(unit, local, other, home.ID, target.ID)
	n := w.traders[unit]
	if n == p || !p.task.Dead || n.task.Override != 0 {
		t.Fatal("start did not replace the paused 0x20")
	}
	if d, _ := w.sched.Due(n.task); d != 2 {
		t.Fatalf("started 0x20 due in %d", d)
	}
	if r := w.TraderRoute(unit); !r.Running {
		t.Fatal("started route not running")
	}
	start := *w.entity(unit)
	for i := 0; i < 60; i++ {
		w.Update(TickSeconds)
	}
	at := *w.entity(unit)
	if at.X == start.X && at.Y == start.Y {
		t.Fatal("started Trader did not walk")
	}
	w.StopTrader(unit)
	if n.task.Override != tradePaused || w.TraderRoute(unit).Running {
		t.Fatal("stop did not pause the 0x20")
	}
	for i := 0; i < 50; i++ {
		w.Update(TickSeconds)
	}
	if e := w.entity(unit); e.X != at.X || e.Y != at.Y {
		t.Fatalf("stopped Trader walked from (%d,%d) to (%d,%d)", at.X, at.Y, e.X, e.Y)
	}
	if w.RouteTrader(1488, local, other, home.ID, target.ID) {
		t.Fatal("a market took a route")
	}
}

// TestMarketCities: the original lists the owner's cities with a
// finished market, and other players' only at peace.
func TestMarketCities(t *testing.T) {
	w, tr, home, _ := tradeWorld(t)
	got := w.MarketCities(tr.home.owner)
	found := false
	for _, id := range got[tr.home.owner] {
		found = found || id == home.ID
	}
	if !found {
		t.Fatalf("own cities %v miss %d", got[tr.home.owner], home.ID)
	}
	for p := int32(0); p < 3; p++ {
		if p != tr.home.owner && w.save.Relations.Relation(tr.home.owner, p) != relationAlliance && len(got[p]) != 0 {
			t.Fatalf("player %d not at peace lists %v", p, got[p])
		}
	}
}
