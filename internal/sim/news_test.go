package sim

import (
	"slices"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Save facts ("Police and jail"): Town crier 1531 of Newsstand 1545 runs
// round 69377; Criminal 1492 sits in Police 1501 with jail task 70050.
const (
	newsCrier     = 1531
	newsStand     = 1545
	newsRound     = 69377
	jailCriminal  = 1492
	jailPolice    = 1501
	jailTaskSaved = 70050
)

func newsWorld(t *testing.T, name string) (*World, *assets.Savegame) {
	t.Helper()
	s, tables, odb := researchFixture(t, name)
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	return w, s
}

// savedNews is the saved 0x1A record with the given id: +0x24 and the
// approach child's target.
func savedNews(t *testing.T, s *assets.Savegame, id int32) (next int32, target int32, dead bool) {
	t.Helper()
	for _, st := range s.Scheduler.Tasks {
		if st.ID == id && st.Type == TaskNews {
			return i32(st.Record, 2), i32(st.Record.Child, 3), st.Dead
		}
	}
	t.Fatalf("task %d not saved", id)
	return
}

// TestNewsRoundReplays029To028: 186 ticks on, the round has moved from
// Dwelling 1614 (+0x24 = 8) on to Dwelling 26 (+0x24 = 9).
func TestNewsRoundReplays029To028(t *testing.T) {
	w, _ := newsWorld(t, "SAVEGAME.029")
	want, _, _ := researchFixture(t, "SAVEGAME.028")
	n := w.news[newsCrier]
	if n == nil || n.task.ID != newsRound || n.next != 8 {
		t.Fatalf("restored round = %+v", n)
	}
	replayTo(w, want)
	wantNext, wantTarget, _ := savedNews(t, want, newsRound)
	n = w.news[newsCrier]
	if n == nil {
		t.Fatal("round ended early")
	}
	a, _ := n.sub.(*approach)
	if n.next != wantNext || a == nil || int32(a.target) != wantTarget {
		t.Fatalf("round +0x24 %d child %+v, want %d approaching %d", n.next, n.sub, wantNext, wantTarget)
	}
}

// TestNewsRoundEnds028To030: the crier announces at the last dwelling,
// walks home and goes in; the round stays in the ring dead with +0x04 =
// 10 and an unrun approach home, and the Newsstand's spawner restarts.
func TestNewsRoundEnds028To030(t *testing.T) {
	w, _ := newsWorld(t, "SAVEGAME.028")
	want, _, _ := researchFixture(t, "SAVEGAME.030")
	task := w.news[newsCrier].task
	replayTo(w, want)
	u := w.entity(newsCrier)
	g, _ := want.EntityByID(newsCrier)
	if u.Unit.Target != newsStand || u.Unit.Task != -1 || g.Unit.Target != newsStand {
		t.Fatalf("crier inside %d task %d, want %d -1", u.Unit.Target, u.Unit.Task, newsStand)
	}
	if !task.Dead || task.Override != insideParked {
		t.Fatalf("finished round dead %v +0x04 %d, want dead with 10", task.Dead, task.Override)
	}
	if _, ok := w.sched.Due(task); !ok {
		t.Fatal("finished round left the ring")
	}
	if w.news[newsCrier] != nil {
		t.Fatal("finished round still tracked")
	}
	if b := w.entity(newsStand); !slices.Contains(b.Occupants, uint32(newsCrier)) || b.Resident != newsCrier {
		t.Fatalf("Newsstand occupants %v resident %d", b.Occupants, b.Resident)
	}
	sp := w.spawners[newsStand]
	if sp == nil {
		t.Fatal("no spawner")
	}
	for _, st := range want.Scheduler.Tasks {
		if st.Type == TaskSpawner && i32(st.Record, 0) == newsStand {
			// The port enters one tick early: the approach's facing turn
			// (stage 3) is not applied (carry.go).
			if got, d := w.sched.Due(sp.task); abs(got-want.Scheduler.Delay(st)) > 1 || !d {
				t.Errorf("spawner due %d, want %d", got, want.Scheduler.Delay(st))
			}
		}
	}
}

// TestSpawnerSendsNewsRound: the spawner sends the resident crier out on
// a new round from the first dwelling.
func TestSpawnerSendsNewsRound(t *testing.T) {
	w, s := newsWorld(t, "SAVEGAME.030")
	sp := w.spawners[newsStand]
	if sp == nil {
		t.Fatal("no spawner")
	}
	due, _ := w.sched.Due(sp.task)
	for i := 0; i < due; i++ {
		w.sched.Step()
	}
	n := w.news[newsCrier]
	if n == nil || n.next != 0 || n.building != newsStand {
		t.Fatalf("round = %+v", n)
	}
	if w.leaving[newsCrier] == nil || slices.Contains(w.entity(newsStand).Occupants, uint32(newsCrier)) {
		t.Fatal("crier not sent out")
	}
	if a := w.Describe(newsCrier); a.Text != -1 {
		t.Errorf("leaving crier describes %d, want the leave task's empty text", a.Text)
	}
	replayTo(w, &assets.Savegame{Ticks: s.Ticks + 200})
	n = w.news[newsCrier]
	if n == nil || n.next == 0 {
		t.Fatalf("round did not start: %+v", n)
	}
	if a := w.Describe(newsCrier); a.Text != TextNews {
		t.Errorf("crier describes %d, want %d", a.Text, TextNews)
	}
}

// TestJailReleases030: the 599-tick sentence ends 18 ticks after 030 and
// the Criminal leaves the Police as a Transporter.
func TestJailReleases030(t *testing.T) {
	w, s := newsWorld(t, "SAVEGAME.030")
	j := w.jails[jailCriminal]
	if j == nil || j.task.ID != jailTaskSaved {
		t.Fatal("jail task not restored")
	}
	if due, _ := w.sched.Due(j.task); due != 18 {
		t.Fatalf("jail due %d, want 18", due)
	}
	_, c, _ := w.ownerCity(w.entity(jailCriminal))
	crim := len(c.BuildingSlots[SlotCriminal])
	for i := 0; i < 17; i++ {
		w.sched.Step()
	}
	if w.entity(jailCriminal).Slot != SlotCriminal {
		t.Fatal("released early")
	}
	w.sched.Step()
	u := w.entity(jailCriminal)
	if u.Slot != SlotTransporter {
		t.Fatalf("slot %d after the sentence", u.Slot)
	}
	if len(c.BuildingSlots[SlotCriminal]) != crim-1 || !slices.Contains(c.BuildingSlots[SlotTransporter], uint32(jailCriminal)) {
		t.Fatal("city lists not updated")
	}
	if w.leaving[jailCriminal] == nil || slices.Contains(w.entity(jailPolice).Occupants, uint32(jailCriminal)) {
		t.Fatal("not sent out")
	}
	replayTo(w, &assets.Savegame{Ticks: s.Ticks + 60})
	if u := w.entity(jailCriminal); u.Unit.Target != -1 || !u.HasArt || w.jails[jailCriminal] != nil {
		t.Fatalf("still inside %d", u.Unit.Target)
	}
}
