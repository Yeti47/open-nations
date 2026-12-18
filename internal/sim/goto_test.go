package sim

import (
	"path/filepath"
	"sort"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestGotoTasksRestored: the 17 saved go-to tasks (0x3C) are restored; the
// 15 whose approach finished (child +0x04 = 1) succeeded, are dead with
// +0x04 = 10 and their unit is inside the target (+0x6C), listed as an
// occupant (one trainee excepted, below).
func TestGotoTasksRestored(t *testing.T) {
	ref := testdata.EN()
	odb, err := assets.LoadODB(filepath.Join(ref, "Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present (%v)", err)
	}
	files, _ := filepath.Glob(filepath.Join(ref, "Savegames", "SAVEGAME.*"))
	sort.Strings(files)
	total, arrived := 0, 0
	for _, f := range files {
		s, err := assets.LoadSavegameODB(f, odb)
		if err != nil {
			continue
		}
		saved := 0
		for _, st := range s.Scheduler.Tasks {
			if st.Type == TaskGoto {
				saved++
			}
		}
		w := NewWorld(s, testTiles(t))
		ring := 0
		for b := range w.sched.buckets {
			for _, q := range w.sched.buckets[b] {
				if q.Type == TaskGoto {
					ring++
				}
			}
		}
		if ring != saved {
			t.Errorf("%s: %d go-tos restored, %d saved", filepath.Base(f), ring, saved)
		}
		// Only a go-to the unit's +0x30 still references is its task; a
		// dead leftover (the resident path of cleared +0x30 and the unit
		// has moved on) stays inert in the ring.
		for _, st := range s.Scheduler.Tasks {
			if st.Type != TaskGoto {
				continue
			}
			unit := uint16(i32(st.Record, 0))
			g := w.gotos[unit]
			if g == nil || g.task.ID != st.ID {
				if e, _ := s.EntityByID(unit); !st.Dead || e.Unit.Task == st.ID {
					t.Errorf("%s: go-to %d of %d not restored", filepath.Base(f), st.ID, unit)
				}
				continue
			}
		}
		for unit, g := range w.gotos {
			if !g.done {
				continue
			}
			arrived++
			b := w.entity(g.building)
			// A trainee leaving a School whose queue is gone (SAVEGAME.079
			// unit 1202, 055 unit 1185) has a leave task (0x0D) parking
			// its go-to; the original already dropped it from +0x58.
			inList := listed(b.Occupants, unit) || w.leaving[unit] != nil
			// A building's registered resident (+0xA8) can be out working
			// with its finished go-to still parked (SAVEGAME.044/002:
			// Mushroom grower 1372 of farm 1387, outside, +0x6C -1).
			outResident := b.Resident == int32(unit) && w.entity(unit).Unit.Target == -1
			if !g.task.Dead || g.task.Override != insideParked || !g.success ||
				!outResident && (w.entity(unit).Unit.Target != int32(g.building) || !inList) {
				t.Errorf("%s: arrived go-to of %d: dead %v +0x04 %d success %v", filepath.Base(f), unit, g.task.Dead, g.task.Override, g.success)
			}
		}
		total += saved
	}
	// 116 further arrived go-tos are dead leftovers no unit references.
	if total != 558 || arrived != 377 {
		t.Fatalf("%d saved go-tos (%d arrived), want 558 (377)", total, arrived)
	}
}

func listed(l []uint32, id uint16) bool {
	for _, v := range l {
		if v == uint32(id) {
			return true
		}
	}
	return false
}

// TestGotoArrives070: in SAVEGAME.070 Transporter 581 is on its way to
// School 559 as a trainee. It enters (training building: admitted) and ends
// in the state every arrived go-to is saved in: inside the School (+0x6C),
// listed as an occupant, +0x30 still the go-to, which is dead with +0x04 =
// 10; the door is closed again and the entry queue empty.
func TestGotoArrives070(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	g := w.gotos[581]
	if g == nil || g.done || g.building != 559 {
		t.Fatalf("go-to of 581 not restored: %+v", g)
	}
	for i := 0; i < 200 && !g.done; i++ {
		w.Update(TickSeconds)
	}
	for i := 0; i < 20; i++ {
		w.Update(TickSeconds)
	}
	u, school := w.entity(581), w.entity(559)
	if !g.done || !g.success || !g.task.Dead || g.task.Override != insideParked {
		t.Fatalf("go-to done %v success %v dead %v +0x04 %d", g.done, g.success, g.task.Dead, g.task.Override)
	}
	if u.Unit.Target != 559 || u.Unit.Task != g.task.ID || w.units[581] != nil || !listed(school.Occupants, 581) {
		t.Fatalf("unit +0x6C %d task %d on map %v, occupants %v", u.Unit.Target, u.Unit.Task, w.units[581] != nil, school.Occupants)
	}
	if school.Door != 0 || len(school.EntryQueue) != 0 {
		t.Fatalf("door %d queue %v", school.Door, school.EntryQueue)
	}
}

// TestResidentFinishesLab085: SAVEGAME.085's Laboratory 1304 is complete
// but waits in state 0 for its resident (posted a Scholar request). With a
// Scholar standing in the city, the dispatcher gives it a go-to; at the
// Laboratory it is admitted (resident slot, state 0), the building
// finishes (state 2, standing charge) and the Scholar stays inside as an
// occupant; the request is gone.
func TestResidentFinishesLab085(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.085")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	lab := w.entity(1304)
	d := w.dispatchers[cityKey{0, 0}]
	if lab == nil || lab.BuildingState != assets.BuildingInactive || d == nil || len(d.requests) != 1 {
		t.Fatal("085: Laboratory 1304 with a pending resident request expected")
	}
	p, c, _ := w.ownerCity(lab)
	charges := c.StandingCharges
	id, _ := s.NextEntityID()
	at, ok := w.nearestFree(Point{lab.X + 6, lab.Y + 6}, 0)
	if !ok {
		t.Fatal("no free cell")
	}
	sch := assets.Entity{ID: id, Kind: 0, Layer: int(p.ID), Slot: 23, Owner: p.ID, CityID: c.ID,
		BuildingState: -1, Active: true, BodyDecoded: true, W: 1, H: 1, Resident: -1,
		Unit: assets.UnitState{Active: true, Task: -1, Target: -1, Workplace: -1}}
	s.AddEntity(sch)
	w.entIdx[id] = len(s.Entities) - 1
	w.place(id, at, lab.Z)
	c.BuildingSlots[23] = append(c.BuildingSlots[23], uint32(id))
	for i := 0; i < 1500 && lab.BuildingState != assets.BuildingFinished; i++ {
		w.Update(TickSeconds)
		lab = w.entity(1304)
	}
	obj, _ := w.object(lab.Layer, lab.Slot)
	if lab.BuildingState != assets.BuildingFinished || c.StandingCharges != charges+obj.Upkeep {
		t.Fatalf("state %d, charges %d (was %d, upkeep %d)", lab.BuildingState, c.StandingCharges, charges, obj.Upkeep)
	}
	if !listed(lab.Occupants, id) || w.units[id] != nil || w.entity(id).Unit.Target != 1304 || len(d.requests) != 0 {
		t.Fatalf("occupants %v, on map %v, requests %v", lab.Occupants, w.units[id] != nil, d.requests)
	}
}

// TestAdmission: the original's branches for units without a carry.
func TestAdmission(t *testing.T) {
	_, _, odb := researchFixture(t, "SAVEGAME.085")
	w := NewWorld(&assets.Savegame{}, nil)
	w.objects = odb
	lab := &assets.Entity{ID: 1, Kind: 1, Slot: 46, BuildingState: assets.BuildingInactive, Resident: -1}
	school := &assets.Entity{ID: 2, Kind: 1, Slot: 55, BuildingState: assets.BuildingFinished, Resident: -1}
	home := &assets.Entity{ID: 3, Kind: 1, Slot: 37, BuildingState: assets.BuildingFinished, Resident: -1}
	scholar := &assets.Entity{ID: 10, Slot: 23}
	transporter := &assets.Entity{ID: 11, Slot: SlotTransporter}
	pimon := &assets.Entity{ID: 12, Layer: 1, Slot: SlotTransporter}
	cases := []struct {
		b, u *assets.Entity
		want bool
	}{
		{lab, scholar, true},        // resident slot, not finished
		{lab, transporter, false},   // nothing applies
		{school, transporter, true}, // training building
		{home, transporter, true},   // .odb +0xB8 & 8
		{home, scholar, false},
		{school, pimon, false}, // another layer without task 0x38/0x20
	}
	for i, c := range cases {
		if got := w.admits(c.b, c.u); got != c.want {
			t.Errorf("case %d: admits = %v, want %v", i, got, c.want)
		}
	}
	lab.BuildingState = assets.BuildingFinished
	if w.admits(lab, scholar) {
		t.Error("finished Laboratory admits a Scholar that is not its resident")
	}
	lab.Resident = 10
	if !w.admits(lab, scholar) {
		t.Error("finished Laboratory refuses its resident")
	}
}
