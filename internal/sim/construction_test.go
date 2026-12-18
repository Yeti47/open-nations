package sim

import (
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestConstructionFinishes070 runs SAVEGAME.070 on: builder 548 works the
// last three steps of Dwellings 579 (+0x54 4 -> 1), the queue completes
// and the builder walks to the exit cell and ends its task.
func TestConstructionFinishes070(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	q := w.sites[579]
	if q == nil || w.builds[548] == nil {
		t.Fatal("saved construction queue / build task not restored")
	}
	site := w.entity(579)
	obj, _ := w.object(site.Layer, site.Slot)
	_, c, _ := w.ownerCity(site)
	charges, hp := c.StandingCharges, site.HP
	cons, fin := c.Constructing, c.Finished
	for i := 0; i < 600 && w.builds[548] != nil; i++ {
		w.Update(TickSeconds)
	}
	if w.builds[548] != nil {
		t.Fatal("build task did not end in 600 ticks")
	}
	site = w.entity(579)
	if w.sites[579] != nil || !q.task.Dead {
		t.Fatal("construction queue still live")
	}
	// Three work steps and the completion step, capped at .odb +0xAC.
	if want := min(hp+4*q.hpStep, obj.MaxHP); site.HP != want {
		t.Fatalf("HP %d, want %d", site.HP, want)
	}
	if obj.ResidentSlot != -1 {
		t.Fatalf("Dwellings has resident slot %d", obj.ResidentSlot)
	}
	if site.BuildingState != assets.BuildingFinished || c.StandingCharges != charges+obj.Upkeep {
		t.Fatalf("state %d charges %d, want 2 and %d", site.BuildingState, c.StandingCharges, charges+obj.Upkeep)
	}
	// display set 1 (+0x40) and the city counters.
	if site.Anim.Group != buildingFinishedSet || c.Constructing != cons-1 || c.Finished != fin+1 {
		t.Fatalf("set %d, sites %d finished %d, want %d %d %d", site.Anim.Group,
			c.Constructing, c.Finished, buildingFinishedSet, cons-1, fin+1)
	}
	u := w.entity(548)
	if ex := w.exitCell(site); u.Unit.Task != -1 || u.X != ex.X || u.Y != ex.Y {
		t.Fatalf("builder task %d at (%d,%d), want none at exit %v", u.Unit.Task, u.X, u.Y, ex)
	}
}

// TestBuilderRequests083: SAVEGAME.083's two dispatchers each hold a
// Master builder request for their School site, and each city has one idle
// builder (+0x48 == 0, no task, no target). The original finds it, the
// builder gets a build task (0x0C) straight into +0x30 and joins the
// queue's builders, and the request is dropped.
func TestBuilderRequests083(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.083")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	if len(w.dispatchers) != 2 {
		t.Fatalf("%d dispatchers", len(w.dispatchers))
	}
	for _, d := range w.dispatchers {
		if len(d.requests) != 1 || d.requests[0][0] != slotBuilder {
			t.Fatalf("requests %v", d.requests)
		}
		site := uint16(d.requests[0][1])
		e := w.entity(site)
		builder, ok := w.findWorker(d.city, Point{e.X, e.Y}, slotBuilder, 0)
		if !ok {
			t.Fatal("no idle builder")
		}
		if _, ok := w.findWorker(d.city, Point{e.X, e.Y}, slotBuilder, aiUnitMode); ok {
			t.Fatal("mode 0x32 found a mode-0 builder")
		}
		w.runRequests(d)
		b := w.builds[builder]
		if len(d.requests) != 0 || b == nil || b.building != site || b.stage != buildStageWait {
			t.Fatalf("requests %v, build task %+v", d.requests, b)
		}
		if q := w.sites[site]; q == nil || q.builders[len(q.builders)-1] != builder {
			t.Fatal("builder not on the queue's builder list")
		}
		if w.entity(builder).Unit.Task != b.task.ID {
			t.Fatal("unit +0x30 not set")
		}
	}
}

// TestWorkStepDecile covers the original's set-up and the decile gate of
// orders over 10 units: HP only rises when the consumed decile changes.
func TestWorkStepDecile(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	site := w.entity(579)
	obj, _ := w.object(site.Layer, site.Slot)
	site.HP = 35
	q := &constructionQueue{task: &Task{}, building: 579, init: true,
		orders: []*constructionOrder{{total: 20, remaining: 20, inputs: [][2]int32{{1, 20}}}}}
	b := &buildTask{w: w, stage: buildStageWork}
	site.Stock[1] = 20
	if d := w.step(q, b); d != workPeriod || q.per != 1 || q.span != 20 || q.count != 21 || q.rem != 0 {
		t.Fatalf("set-up: delay %d per %d span %d count %d rem %d", d, q.per, q.span, q.count, q.rem)
	}
	if q.hpStep != (obj.MaxHP-35)/9 || b.stage != buildStageStep || site.Stock[1] != 19 || q.orders[0].remaining != 19 {
		t.Fatalf("consume: hpStep %d stage %d stock %d remaining %d", q.hpStep, b.stage, site.Stock[1], q.orders[0].remaining)
	}
	// One consumed of 20 is decile 0, equal to +0x40: no HP.
	w.step(q, b)
	if site.HP != 35 || b.stage != buildStageMove || q.count != 20 {
		t.Fatalf("step 1: HP %d stage %d count %d", site.HP, b.stage, q.count)
	}
	b.stage = buildStageWork
	w.step(q, b) // second unit: 2/20 is decile 1
	w.step(q, b)
	if site.HP != 35+q.hpStep || q.decile != 1 {
		t.Fatalf("step 2: HP %d decile %d", site.HP, q.decile)
	}
}

// TestFinishHiresAndBears070: the original on SAVEGAME.070's Dwellings
// site 579 first hires the city's unemployed, then, still short of
// workers and with motivation >= 80 (no rand() roll), has one Transporter
// born inside.
func TestFinishHiresAndBears070(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.070")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	site := w.entity(579)
	obj, _ := w.object(site.Layer, site.Slot)
	p, c, _ := w.ownerCity(site)
	if obj.MaxWorkers < 2 || site.Workers != 0 {
		t.Fatalf("Dwellings max workers %d, site workers %d", obj.MaxWorkers, site.Workers)
	}
	const jobless = 549
	c.ResidentList = []uint32{jobless}
	c.Motivation[4] = 80
	residents, pop := c.Residents, c.Population
	w.finishConstruction(site, obj)
	site = w.entity(579)
	if u := w.entity(jobless); u.Unit.Workplace != 579 || len(c.ResidentList) != 0 {
		t.Fatalf("unemployed workplace %d, queue %v", u.Unit.Workplace, c.ResidentList)
	}
	if site.Workers != 2 || c.Residents != residents+1 || c.Population != pop+1 {
		t.Fatalf("workers %d residents %d population %d, want 2 %d %d",
			site.Workers, c.Residents, c.Population, residents+1, pop+1)
	}
	if site.BuildingState != assets.BuildingFinished || p == nil {
		t.Fatalf("state %d", site.BuildingState)
	}
}

// TestFinishAILaboratory: the original on an AI Laboratory rewinds the
// faction table's cursor (+0x14 = 0) and starts the original's pick in
// the building's city; the pick skips the running entry (flagged), so it
// replaces the running research.
func TestFinishAILaboratory(t *testing.T) {
	files, _ := filepath.Glob(testdata.EN("Savegames", "SAVEGAME.0*"))
	for _, f := range files {
		s, tables, odb := researchFixture(t, filepath.Base(f))
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		for i := range s.Entities {
			e := &s.Entities[i]
			if e.Kind != 1 || e.Slot != assets.SlotLaboratory || e.BuildingState != assets.BuildingFinished {
				continue
			}
			p, c, ok := w.ownerCity(e)
			if !ok || !p.AI {
				continue
			}
			obj, _ := w.object(e.Layer, e.Slot)
			cur := 0
			want := nextResearch(w.table(p), p, &cur)
			if want == -1 {
				continue
			}
			*w.cursor(p.ID) = 99
			e.BuildingState = assets.BuildingInactive
			w.finishBuilding(e, obj)
			if c.ActiveResearch != want || c.ResearchTaskID == -1 || *w.cursor(p.ID) != cur {
				t.Fatalf("%s: research %d task %d cursor %d, want %d running, cursor %d",
					filepath.Base(f), c.ActiveResearch, c.ResearchTaskID, *w.cursor(p.ID), want, cur)
			}
			return
		}
	}
	t.Skip("no idle AI Laboratory in the saves")
}

// TestBuilderPlaysWorkSet: the build task posts 0x19 (set 2, repeats
// 0x4000) on its +0x44 0 -> 1 edge and 0x27 on stage 3 and in its
// destructor. SAVEGAME.083's newly assigned builders start with +0x44
// clear, so they swing the hammer on their first step. (070's builder
// 548 was saved working: the saver ended its loop and +0x44 = 1
// suppresses a new 0x19 until stage 3, as in the original.)
func TestBuilderPlaysWorkSet(t *testing.T) {
	s, tables, odb := researchFixture(t, "SAVEGAME.083")
	w := NewWorld(s, testTiles(t))
	w.SetResearchTables(tables, odb)
	var builders []uint16
	for _, d := range w.dispatchers {
		w.runRequests(d)
	}
	for id := range w.builds {
		builders = append(builders, id)
	}
	started := map[uint16]int{}
	stopped := map[uint16]int{}
	playing := map[uint16]bool{}
	for i := 0; i < 3000; i++ {
		w.Update(TickSeconds)
		for _, id := range builders {
			u := w.entity(id)
			if u == nil {
				continue
			}
			now := u.Anim.Playing && u.Anim.Group == AnimWork
			if now && !playing[id] {
				started[id]++
				if u.Anim.Repeats != buildWorkRepeats {
					t.Fatalf("repeats %d, want %d", u.Anim.Repeats, buildWorkRepeats)
				}
				if b := w.builds[id]; b == nil || !b.working {
					t.Fatalf("builder %d in the work set without +0x44", id)
				}
			}
			if !now && playing[id] {
				stopped[id]++
			}
			playing[id] = now
		}
	}
	n := 0
	for _, id := range builders {
		n += started[id]
		if started[id]-stopped[id] > 1 || (w.builds[id] == nil && playing[id]) {
			t.Fatalf("builder %d: started %d stopped %d, task live %v", id, started[id], stopped[id], w.builds[id] != nil)
		}
	}
	if n == 0 {
		t.Fatalf("no builder of %v entered the work set", builders)
	}
}
