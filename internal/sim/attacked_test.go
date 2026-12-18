package sim

import (
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func attackedWorld(t *testing.T, name string) *World {
	t.Helper()
	s, tables, odb := researchFixture(t, name)
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.SetWeapons(loadWeapons(t))
	return w
}

// TestThreatClassMatchesSaves checks the original against the saved entity
// +0x20 of every unit and building.
func TestThreatClassMatchesSaves(t *testing.T) {
	for _, name := range []string{"SAVEGAME.003", "SAVEGAME.028", "SAVEGAME.034", "SAVEGAME.070", "SAVEGAME.089"} {
		w := attackedWorld(t, name)
		checked := 0
		for i := range w.save.Entities {
			e := &w.save.Entities[i]
			if e.Kind != 0 && e.Kind != 1 {
				continue
			}
			if got := w.threat(e); int32(got) != e.Threat {
				t.Errorf("%s: entity %d (layer %d slot %d) threat %d, saved %d", name, e.ID, e.Layer, e.Slot, got, e.Threat)
			}
			checked++
		}
		if checked == 0 {
			t.Fatalf("%s: no entities checked", name)
		}
	}
}

// TestRestoreParkChains restores the saved +0x20 chains: the unit's top
// task is the interrupting one and the parked task waits (+0x04 = 5) until
// it ends.
func TestRestoreParkChains(t *testing.T) {
	for _, c := range []struct {
		save        string
		unit        uint16
		top, parked int32
		topType     int32
	}{
		{"SAVEGAME.003", 30, 71851, 71628, TaskFlee},     // flee over flee
		{"SAVEGAME.034", 1631, 68788, 68751, TaskAttack}, // defend over attack
		{"SAVEGAME.040", 1382, 24306, 24026, TaskFlee},   // flee over carry
	} {
		w := attackedWorld(t, c.save)
		top := w.currentTask(c.unit)
		if top == nil || top.ID != c.top || w.topType(c.unit) != c.topType {
			t.Fatalf("%s: unit %d top %+v type %#x, want %d", c.save, c.unit, top, w.topType(c.unit), c.top)
		}
		chain := w.parks[c.unit]
		if len(chain) == 0 || chain[len(chain)-1].by != top || chain[len(chain)-1].task == nil ||
			chain[len(chain)-1].task.ID != c.parked {
			t.Fatalf("%s: unit %d park chain %+v, want %d under %d", c.save, c.unit, chain, c.parked, c.top)
		}
		if p := chain[len(chain)-1].task; p.Override != assignDelay {
			t.Errorf("%s: parked %d +0x04 = %d, want 5", c.save, p.ID, p.Override)
		}
	}
}

// TestParkedFleeResumes003 runs SAVEGAME.003's flee chain (unit 30, flee
// 71851 over flee 71628, both from attacker 1644) until both have ended:
// the inner flee's end resumes the outer one.
func TestParkedFleeResumes003(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.003")
	w.Seed(1)
	chain := w.parks[30]
	outer := chain[len(chain)-1].task
	resumed := false
	for i := 0; i < 3000 && (w.flees[30] != nil || len(w.parks[30]) > 0); i++ {
		w.Update(TickSeconds)
		if top := w.currentTask(30); top == outer && outer.Override == 0 {
			resumed = true
		}
	}
	if !resumed {
		t.Fatalf("outer flee %d never resumed", outer.ID)
	}
	if w.flees[30] != nil || len(w.parks[30]) != 0 {
		t.Fatalf("unit 30 still fleeing after 3000 ticks")
	}
}

// TestFleeTarget: R0 + 3 cells from the attacker along the unit's
// direction, nothing at R0 + 2 or more.
func TestFleeTarget(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.028")
	a, u := w.entity(12), w.entity(30)
	ao, _ := w.object(a.Layer, a.Slot)
	r0 := int(ao.Radius)
	if r0 <= 0 {
		t.Fatalf("attacker radius %d", r0)
	}
	n := w.n()
	ax, ay, ux, uy := a.X, a.Y, u.X, u.Y
	defer func() { a.X, a.Y, u.X, u.Y = ax, ay, ux, uy }()
	a.X, a.Y = 100, 100
	for _, c := range []struct {
		dx, dy int
		want   Point
		ok     bool
	}{
		{2, 1, Point{100 + (r0 + 3), 100 + int(float64(r0+3)*0.5)}, true}, // d = 2
		{0, -1, Point{100, 100 - (r0 + 3)}, true},
		{-3, 0, Point{100 - (r0 + 3), 100}, true},
		{r0 + 2, 0, Point{}, false},
		{0, 0, Point{100, 100}, true}, // 0/0: __ftol's 0x80000000 wraps to 0
	} {
		u.X, u.Y = wrap(100+c.dx, n), wrap(100+c.dy, n)
		got, ok := w.fleeTarget(u, a)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("unit at (%+d,%+d): %v %v, want %v %v", c.dx, c.dy, got, ok, c.want, c.ok)
		}
	}
	// The x quotient goes through a 32-bit float (fstp DWORD): dx 1, dy 3
	// gives d = 3 and x offset trunc((R0+3) · float32(1/3)).
	u.X, u.Y = wrap(101, n), wrap(103, n)
	got, _ := w.fleeTarget(u, a)
	fx := float32(1.0 / 3.0)
	if wantX := wrap(100+int(float64(r0+3)*float64(fx)), n); got.X != wantX {
		t.Errorf("x %d, want %d", got.X, wantX)
	}
}

// TestDefendersReplay029To028: in SAVEGAME.029 the Sajiki Hunters 206 and
// 195 stand idle while player 1's attack wave 69050 (mode 0, target
// Hunthill) chases 195; in 028 both are dead, a wave member is hurt, Iron
// biter 30 was hit (HP 44, flee 71718: the +0x44 retarget after 195/206
// died) and every wave unit has a fresh attack on Barracks 818
// (71734..71742, assigned by mode 0 after 71718). Because 029's loaded
// attacks have unsaved +0x44 cleared, 206 dies ~20 ticks later (after wave
// tick 29981, before 30031), so by 028's tick (30020) the wave has
// retargeted to 30 and switches to 818 on its next mode-0 run. rand() is not
// saved, so each seed checks that 206 took up the fight, both Hunters die
// by 028's tick, a wave unit is hurt, and the next mode-0 wave run puts
// every attacking wave unit on 818.
func TestDefendersReplay029To028(t *testing.T) {
	want, _, _ := researchFixture(t, "SAVEGAME.028")
	killed206, all818 := 0, 0
	for seed := uint32(1); seed <= 9; seed++ {
		w := attackedWorld(t, "SAVEGAME.029")
		w.Seed(seed)
		wave := w.waves[69050]
		if wave == nil {
			t.Fatal("wave 69050 not restored")
		}
		defended := false
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
			if a := w.attacks[206]; a != nil && slices.Contains(wave.units, a.target) {
				defended = true
			}
		}
		if !defended {
			t.Errorf("seed %d: 206 never defended against the wave", seed)
		}
		if e := w.entity(195); e != nil && e.HP > 0 {
			t.Errorf("seed %d: 195 alive (HP %d)", seed, e.HP)
		}
		if e := w.entity(206); e == nil || e.HP == 0 {
			killed206++
		}
		// Advance until wave 69050 runs one mode-0 pass after 195 and 206 are
		// dead, which reassigns threat-1 targets (unit 30) to 818.
		mode0Ran := false
		for i := 0; i < 600 && !mode0Ran; i++ {
			wasMode0 := wave.mode == 0
			last := wave.ctl.lastWave
			w.Update(TickSeconds)
			if wasMode0 && wave.ctl.lastWave != last {
				mode0Ran = true
			}
		}
		if !mode0Ran {
			t.Fatalf("seed %d: wave never ran mode 0 after 028's tick", seed)
		}
		hurt, on818, attacking := false, 0, 0
		for _, id := range wave.units {
			e := w.entity(id)
			if e == nil {
				continue
			}
			if o, _ := w.object(e.Layer, e.Slot); e.HP < o.MaxHP {
				hurt = true
			}
			if a := w.attacks[id]; a != nil {
				attacking++
				if a.target == 818 {
					on818++
				}
			}
		}
		if !hurt {
			t.Errorf("seed %d: no wave unit hurt", seed)
		}
		if attacking > 0 && on818 == attacking {
			all818++
		}
	}
	if killed206 < 7 {
		t.Errorf("206 died on %d of 9 seeds, want >= 7", killed206)
	}
	if all818 < 7 {
		t.Errorf("all wave attackers targeted 818 on %d of 9 seeds, want >= 7", all818)
	}
}

// TestUnarmedVictimFlees: a shot at an idle Transporter from a Criminal
// next to it (same faction: no rally) makes a flee 0x26 that runs away,
// waits fleeWait ticks and walks back, then ends.
func TestUnarmedVictimFlees(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.040")
	w.Seed(1)
	var victim *assets.Entity
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind == 0 && e.Active && e.Slot == SlotTransporter && w.currentTask(e.ID) == nil &&
			w.units[e.ID] != nil && e.Unit.Target == -1 {
			victim = e
			break
		}
	}
	attacker := w.entity(1384)
	if victim == nil || attacker == nil {
		t.Fatal("no idle Transporter or Criminal 1384")
	}
	// Only the attacker's entity position is read by the flee.
	attacker.X, attacker.Y = wrap(victim.X+1, w.n()), victim.Y
	home := Point{victim.X, victim.Y}
	w.onShot(attacker, victim)
	f := w.flees[victim.ID]
	if f == nil || victim.Unit.Task != f.task.ID || f.home != home || f.attacker != attacker.ID {
		t.Fatalf("flee %+v, unit +0x30 %d", f, victim.Unit.Task)
	}
	far := 0
	for i := 0; i < 2000 && w.flees[victim.ID] != nil; i++ {
		w.Update(TickSeconds)
		v := w.entity(victim.ID)
		if d := mapDistance(w.n(), v.X, v.Y, home.X, home.Y); d > far {
			far = d
		}
	}
	v := w.entity(victim.ID)
	if w.flees[victim.ID] != nil || v.Unit.Task != -1 {
		t.Fatalf("flee still running (unit +0x30 %d)", v.Unit.Task)
	}
	// The target is R0 + 3 from the attacker beside home: R0 + 2 from home
	// (a Criminal's .odb +0xB0 is 0).
	ao, _ := w.object(attacker.Layer, attacker.Slot)
	if want := int(ao.Radius) + 2; far < want {
		t.Errorf("fled %d cells, want %d", far, want)
	}
	if d := mapDistance(w.n(), v.X, v.Y, home.X, home.Y); d > 1 {
		t.Errorf("ended %d cells from home (%d,%d), at (%d,%d)", d, home.X, home.Y, v.X, v.Y)
	}
}
