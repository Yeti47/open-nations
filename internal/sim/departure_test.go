package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// leaveFully steps until unit stands outside (its leave task is done).
func leaveFully(t *testing.T, w *World, unit uint16) {
	t.Helper()
	for i := 0; i < 200 && (w.leaving[unit] != nil || w.entity(unit).Unit.Target != -1); i++ {
		w.Update(TickSeconds)
	}
	if w.leaving[unit] != nil || w.units[unit] == nil {
		t.Fatalf("unit %d never came out", unit)
	}
}

// TestSendOutResidentDeactivates037: the player's "Send out of building"
// (event 0x3A) on Maggot culturing 1400 sends its registered resident,
// Grower 1376, out with the slot-8 flag set, so the original deactivates
// the building: state 0, no resident, the spawner killed, the upkeep
// returned. The Grower faces away from the door. Ordered back in (0x15 on
// its building), it is admitted as the resident and the original finishes
// the building again.
func TestSendOutResidentDeactivates037(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.037")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	b := w.entity(1400)
	if b == nil || b.Resident != 1376 || b.BuildingState != assets.BuildingFinished || w.spawners[1400] == nil {
		t.Fatal("037: Maggot culturing 1400 with resident 1376 and a spawner expected")
	}
	obj, _ := w.object(b.Layer, b.Slot)
	_, c, _ := w.ownerCity(b)
	charges := c.StandingCharges
	if n := w.SendOut(1400, SlotCriminal); n != 0 {
		t.Fatal("a Criminal slot was sent out")
	}
	if n := w.SendOut(1400, int(obj.ResidentSlot)); n != 1 || !w.leaving[1376].player {
		t.Fatalf("SendOut = %d", n)
	}
	leaveFully(t, w, 1376)
	b = w.entity(1400)
	if b.BuildingState != assets.BuildingInactive || b.Resident != -1 || w.spawners[1400] != nil {
		t.Fatalf("state %d resident %d spawner %v", b.BuildingState, b.Resident, w.spawners[1400] != nil)
	}
	if c.StandingCharges != charges-obj.Upkeep {
		t.Errorf("standing charges %d, want %d", c.StandingCharges, charges-obj.Upkeep)
	}
	want := uint8(5)
	if obj.DoorDX < 0 {
		want = 3
	}
	if d := w.entity(1376).Direction; d != want {
		t.Errorf("facing %d, want %d", d, want)
	}

	u := w.entity(1376)
	if n := w.OrderTarget([]uint16{1376}, u.Owner, 1400, true); n != 1 {
		t.Fatalf("order back: %d", n)
	}
	for i := 0; i < 1500 && w.entity(1400).BuildingState != assets.BuildingFinished; i++ {
		w.Update(TickSeconds)
	}
	if b = w.entity(1400); b.BuildingState != assets.BuildingFinished || b.Resident != 1376 {
		t.Fatalf("not reactivated: state %d resident %d", b.BuildingState, b.Resident)
	}
	if c.StandingCharges != charges {
		t.Errorf("standing charges %d after reactivation, want %d", c.StandingCharges, charges)
	}
}

// TestGameSendOutKeepsResident037: the game's own send-out (slot 8 with
// flag 0) of the registered resident leaves the building active.
func TestGameSendOutKeepsResident037(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.037")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	w.sendOut(1376, 1400)
	leaveFully(t, w, 1376)
	if b := w.entity(1400); b.BuildingState != assets.BuildingFinished || b.Resident != 1376 {
		t.Fatalf("state %d resident %d", b.BuildingState, b.Resident)
	}
}

// TestPlantingCutShortDeactivates034: a planting (0x21) killed before it
// finishes (stage < 4) runs the planting's destructor: the grower's building loses its
// resident and is deactivated; the grower lives, so nothing is requested.
func TestPlantingCutShortDeactivates034(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var p *plantingTask
	for _, q := range w.plantings {
		if q.stage < 4 && w.entity(q.building).BuildingState == assets.BuildingFinished {
			p = q
			break
		}
	}
	if p == nil {
		t.Skip("034: no running planting")
	}
	b := w.entity(p.building)
	u := w.entity(p.unit)
	pl, c, _ := w.ownerCity(u)
	before := len(w.cityDispatcher(pl, c).requests)
	w.retire(p.unit)
	for i := 0; i < 600; i++ {
		if _, queued := w.sched.Due(p.task); !queued {
			break
		}
		w.Update(TickSeconds)
	}
	if b = w.entity(b.ID); b.BuildingState != assets.BuildingInactive || b.Resident != -1 {
		t.Fatalf("building %d state %d resident %d", b.ID, b.BuildingState, b.Resident)
	}
	if n := len(w.cityDispatcher(pl, c).requests); n != before {
		t.Errorf("requests %d -> %d for a living grower", before, n)
	}
}

// TestDiplomatReplays037To034: SAVEGAME.037's mission 51308 (Diplomat 1473
// of Embassy 1474, kind 3 to player 1, leaving its Embassy) runs to 034's
// tick: the Diplomat reaches player 1's Embassy, the treaty is accepted
// (player 1's +0x261 consent), the pair (0, 1) goes from 1 to 3 (event
// 0x5B), and the Diplomat ends home in its Embassy with the task finished
// (stage 2), as saved in 034. Its Embassy stays active.
func TestDiplomatReplays037To034(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.037")
	want, _, _ := researchFixture(t, "SAVEGAME.034")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	d := w.diplomats[1473]
	if d == nil || d.kind != 3 || d.player != 1 || d.stage != diplomatOut || d.embassy != 1474 || d.sub == nil {
		t.Fatalf("037: mission %+v", d)
	}
	if got := s.Relations.Relation(0, 1); got != 1 {
		t.Fatalf("037: relation (0,1) = %d", got)
	}
	arrived := false
	for w.sched.Ticks < want.Ticks {
		w.Update(TickSeconds)
		if d.stage != diplomatOut {
			arrived = arrived || s.Relations.Relation(0, 1) == 3
		}
	}
	if got, exp := s.Relations.Relation(0, 1), want.Relations.Relation(0, 1); got != exp || !arrived {
		t.Fatalf("relation (0,1) = %d, saved %d (arrived %v)", got, exp, arrived)
	}
	if d.stage != diplomatHome {
		t.Errorf("stage %d, saved 2", d.stage)
	}
	u := w.entity(1473)
	if u.Unit.Target != 1474 {
		t.Errorf("Diplomat in %d, saved in its Embassy 1474", u.Unit.Target)
	}
	if b := w.entity(1474); b.BuildingState != assets.BuildingFinished || b.Resident != 1473 {
		t.Errorf("Embassy state %d resident %d", b.BuildingState, b.Resident)
	}
}

// TestSendDiplomatAndDeath034: the original sends Embassy 1474's resident
// (Diplomat 1473, home in 034) on a kind-1 mission to player 1: it leaves
// with the 0x38 task as its top task. Killed on the way, its destructor
// deactivates the Embassy.
func TestSendDiplomatAndDeath034(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	if !w.SendDiplomat(1474, 1, 1) {
		t.Fatal("no mission")
	}
	d := w.diplomats[1473]
	if d == nil || d.sub == nil || w.topType(1473) != TaskDiplomat {
		t.Fatalf("mission %+v", d)
	}
	leaveFully(t, w, 1473)
	if b := w.entity(1474); b.BuildingState != assets.BuildingFinished || b.Resident != 1473 {
		t.Fatalf("leaving deactivated the Embassy: state %d resident %d", b.BuildingState, b.Resident)
	}
	for i := 0; i < 20; i++ {
		w.Update(TickSeconds)
	}
	w.killUnit(1473)
	for i := 0; i < 600; i++ {
		if _, queued := w.sched.Due(d.task); !queued {
			break
		}
		w.Update(TickSeconds)
	}
	if b := w.entity(1474); b.BuildingState != assets.BuildingInactive || b.Resident != -1 {
		t.Fatalf("Embassy state %d resident %d", b.BuildingState, b.Resident)
	}
}

// TestFoundingReplays048To047: SAVEGAME.048's founding task 0x0E (City
// founder 1404 of the AI's new city 3, walking to Town-hall site 1431)
// runs to 047's tick: at the site's exit cell it completes the Town hall
// (full condition), then walks in; the Town hall is finished (state 2)
// with the founder inside, as saved in 047.
func TestFoundingReplays048To047(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.048")
	want, _, _ := researchFixture(t, "SAVEGAME.047")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	f := w.founds[1404]
	if f == nil || f.done || f.sub == nil {
		t.Fatalf("048: founding task %+v", f)
	}
	for w.sched.Ticks < want.Ticks {
		w.Update(TickSeconds)
	}
	th, saved := w.entity(1431), func() assets.Entity { e, _ := want.EntityByID(1431); return e }()
	if th.BuildingState != saved.BuildingState || th.HP != saved.HP {
		t.Errorf("Town hall state %d HP %d, saved %d %d", th.BuildingState, th.HP, saved.BuildingState, saved.HP)
	}
	if u := w.entity(1404); u.Unit.Target != 1431 {
		t.Errorf("founder in %d, saved in 1431", u.Unit.Target)
	}
	if got, exp := th.Occupants, saved.Occupants; len(got) != len(exp) || len(got) == 0 || got[0] != 1404 {
		t.Errorf("Town hall occupants %v, saved %v", got, exp)
	}
	if !f.done {
		t.Error("the founding never completed the Town hall")
	}
}

// TestPriestHeals037: a Priest (slot 0x16, a converted Transporter) ordered
// onto a hurt unit of its faction (0x15) gets the healing task 0x29: its
// attack child heals with the Priest's weapon until the patient is at full
// condition, then the original finds the next hurt unit within .odb +0xB0
// and heals it too.
func TestPriestHeals037(t *testing.T) {
	healed := false
	for seed := uint32(1); seed <= 4 && !healed; seed++ {
		s, tables, odb := researchFixture(t, "SAVEGAME.037")
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		w.SetWeapons(loadWeapons(t))
		w.Seed(seed)
		var trs []uint16
		for i := range s.Entities {
			e := &s.Entities[i]
			if e.Kind == 0 && e.Active && e.Owner == 2 && e.Slot == SlotTransporter && e.Unit.Target == -1 && w.units[e.ID] != nil {
				trs = append(trs, e.ID)
			}
		}
		if len(trs) < 3 {
			t.Skip("need three Transporters outside")
		}
		priest := trs[0]
		w.retire(priest)
		w.convert(priest, slotPriest)
		po, _ := w.object(w.entity(priest).Layer, slotPriest)
		if w.weaponOf(w.entity(priest)) == nil || po.Radius <= 0 {
			t.Fatalf("Priest weapon %v radius %d", w.weaponOf(w.entity(priest)), po.Radius)
		}
		// The nearest other Transporter is the patient, the next one the
		// second patient (moved beside the Priest so the search finds it).
		patient, second := trs[1], trs[2]
		for _, id := range []uint16{patient, second} {
			w.retire(id) // idle patients: no chase after a walking unit
			e := w.entity(id)
			o, _ := w.object(e.Layer, e.Slot)
			e.HP = o.MaxHP / 2
		}
		if n := w.OrderTarget([]uint16{priest}, 2, patient, true); n != 1 {
			t.Fatalf("OrderTarget = %d", n)
		}
		h := w.heals[priest]
		if h == nil || h.patient != int32(patient) || !h.search || !h.task.Order {
			t.Fatalf("heal task %+v", h)
		}
		full := func(id uint16) bool {
			e := w.entity(id)
			o, _ := w.object(e.Layer, e.Slot)
			return e.HP >= o.MaxHP
		}
		for i := 0; i < 3000 && !full(patient); i++ {
			w.Update(TickSeconds)
		}
		healed = full(patient)
		if healed {
			// the next hurt unit within the radius, if any.
			pe, se := w.entity(priest), w.entity(second)
			near := mapDistance(w.n(), pe.X, pe.Y, se.X, se.Y)
			for i := 0; i < 20 && w.heals[priest] != nil && (h.patient == -1 || h.patient == int32(patient)); i++ {
				w.Update(TickSeconds)
			}
			if near*near < int(po.Radius*po.Radius) && h.patient != int32(second) && !full(second) {
				t.Errorf("seed %d: second patient %d at %d not found (patient %d)", seed, second, near, h.patient)
			}
		}
	}
	if !healed {
		t.Fatal("no seed healed the patient")
	}
}

// TestRecallDiplomat034 (event 0x60): a mission sent from Embassy 1474 and
// walking is recalled: the resident's top task becomes an approach (0x07)
// to the Embassy queued with delay 1, its +0x78 kept, and once the ring
// deletes the killed mission (child still set) the Embassy loses its
// resident and is deactivated.
func TestRecallDiplomat034(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.034")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	if w.RecallDiplomat(1474) {
		t.Fatal("recalled without a mission")
	}
	if !w.SendDiplomat(1474, 1, 1) {
		t.Fatal("no mission")
	}
	if p, k, ok := w.Mission(1474); !ok || p != 1 || k != 1 {
		t.Fatalf("Mission = %d %d %v", p, k, ok)
	}
	leaveFully(t, w, 1473)
	for i := 0; i < 20; i++ {
		w.Update(TickSeconds)
	}
	d := w.diplomats[1473]
	u := w.entity(1473)
	u.Unit.Job = 7
	if !w.RecallDiplomat(1474) {
		t.Fatal("not recalled")
	}
	if _, _, ok := w.Mission(1474); ok || !d.task.Dead {
		t.Fatal("mission still running")
	}
	ao := w.approaches[1473]
	if ao == nil || ao.target != 1474 || ao.task.Order || u.Unit.Task != ao.task.ID || u.Unit.Job != 7 {
		t.Fatalf("approach %+v task %d job %d", ao, u.Unit.Task, u.Unit.Job)
	}
	// Schedule(t, 1): bucket slot + 1, which Due counts as 2.
	if due, ok := w.sched.Due(ao.task); !ok || due != 2 {
		t.Fatalf("approach due %d %v", due, ok)
	}
	for i := 0; i < 600; i++ {
		if _, queued := w.sched.Due(d.task); !queued {
			break
		}
		w.Update(TickSeconds)
	}
	if b := w.entity(1474); b.BuildingState != assets.BuildingInactive || b.Resident != -1 {
		t.Fatalf("Embassy state %d resident %d", b.BuildingState, b.Resident)
	}
}

// TestToggleConsent (event 0x5A, +0x0D == 0): id 1 flips +0x261 + faction,
// id 0 flips +0x264 + faction.
func TestToggleConsent(t *testing.T) {
	s, _, _ := researchFixture(t, "SAVEGAME.034")
	w := NewWorld(s, testTiles(t))
	p, _ := s.PlayerByID(0)
	before := p.Diplomacy[1]
	w.ToggleConsent(0, 1, true)
	w.ToggleConsent(0, 1, false)
	w.ToggleConsent(0, 1, false)
	if p.Diplomacy[1][0] == before[0] || p.Diplomacy[1][1] != before[1] {
		t.Fatalf("consent %v -> %v", before, p.Diplomacy[1])
	}
}

func TestRelationFogUpdates(t *testing.T) {
	_, _, odb := researchFixture(t, "SAVEGAME.034")
	s := &assets.Savegame{
		N:            16,
		LocalFaction: 0,
		Cells:        make([]assets.Cell, 16*16),
		Relations:    assets.Relations{Head: 1, Pairs: []assets.Relation{{A: 0, B: 1, State: 0}}},
		Entities: []assets.Entity{
			{ID: 1, Kind: 1, Layer: 1, Slot: slotEmbassy, X: 4, Y: 4, Active: true, BuildingState: assets.BuildingFinished, DisplayActive: true},
			{ID: 2, Kind: 1, Layer: 1, Slot: slotMarket, X: 10, Y: 10, Active: true, BuildingState: assets.BuildingFinished, DisplayActive: true},
		},
	}
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(nil, odb)

	// 0 -> 1 (war): Embassy reveals, Market stays hidden.
	w.setRelation(0, 1, 1)
	if !s.At(4, 4).FogVisible() || s.At(10, 10).FogVisible() {
		t.Fatalf("at relation 1: embassy=%v market=%v", s.At(4, 4).FogVisible(), s.At(10, 10).FogVisible())
	}
	// 1 -> 3 (peace): Market reveals too.
	w.setRelation(0, 1, 3)
	if !s.At(4, 4).FogVisible() || !s.At(10, 10).FogVisible() {
		t.Fatalf("at relation 3: embassy=%v market=%v", s.At(4, 4).FogVisible(), s.At(10, 10).FogVisible())
	}
	// 3 -> 1 (war): Market hides, Embassy stays visible.
	w.setRelation(0, 1, 1)
	if !s.At(4, 4).FogVisible() || s.At(10, 10).FogVisible() {
		t.Fatalf("back to relation 1: embassy=%v market=%v", s.At(4, 4).FogVisible(), s.At(10, 10).FogVisible())
	}
}
