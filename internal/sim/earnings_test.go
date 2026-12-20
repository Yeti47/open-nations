package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestScriptEarnings: earn pays the owner and books the gold on the city;
// the finances panel's sum covers one income period, the row stays once a
// script has earned there, and the booking is in the state hash and the
// snapshot.
func TestScriptEarnings(t *testing.T) {
	a := loadMissionTestAssets(t)
	w, env := startNetWorld(t, a)
	foundHumanCities(t, w)
	w.Step()
	p, _ := w.save.PlayerByID(0)
	var c *assets.CityState
	for _, cc := range p.Cities {
		if cc != nil && cc.Founded {
			c = cc
		}
	}
	if c == nil {
		t.Fatal("player 0 has no founded city")
	}
	if g, shown := w.CityEarnings(c); shown || g != 0 {
		t.Fatalf("before any earning: %d, shown %v", g, shown)
	}
	h0, err := w.StateHash()
	if err != nil {
		t.Fatal(err)
	}
	if w.ScriptEarn(0, c.ID, -1) || w.ScriptEarn(0, 9999, 5) {
		t.Fatal("earn took a negative amount or an unknown city")
	}
	gold := p.Gold
	if !w.ScriptEarn(0, c.ID, 8) || !w.ScriptEarn(0, c.ID, 2) {
		t.Fatal("earn refused")
	}
	if p.Gold != gold+10 {
		t.Fatalf("gold %d, want %d", p.Gold, gold+10)
	}
	if len(c.Earnings) != 1 {
		t.Fatalf("one tick, %d entries", len(c.Earnings))
	}
	if h1, _ := w.StateHash(); h1 == h0 {
		t.Fatal("the state hash ignores the earnings")
	}
	for range incomePeriod - 1 {
		w.Step()
	}
	w.ScriptEarn(0, c.ID, 5)
	if g, _ := w.CityEarnings(c); g != 15 {
		t.Fatalf("within the period: %d, want 15", g)
	}
	w.Step()
	if g, _ := w.CityEarnings(c); g != 5 {
		t.Fatalf("a period later: %d, want 5", g)
	}

	snap, err := w.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	r, err := LoadSnapshot(snap, env)
	if err != nil {
		t.Fatal(err)
	}
	rp, _ := r.save.PlayerByID(0)
	rc, _ := rp.CityByID(c.ID)
	if g, shown := r.CityEarnings(rc); !shown || g != 5 || len(rc.Earnings) != len(c.Earnings) {
		t.Fatalf("snapshot: %d, shown %v, %d entries", g, shown, len(rc.Earnings))
	}

	for range incomePeriod {
		w.Step()
	}
	if g, shown := w.CityEarnings(c); !shown || g != 0 {
		t.Fatalf("an idle period later: %d, shown %v (want 0, shown)", g, shown)
	}
	w.ScriptEarn(0, c.ID, 1)
	if len(c.Earnings) != 1 {
		t.Fatalf("old entries kept: %v", c.Earnings)
	}
}
