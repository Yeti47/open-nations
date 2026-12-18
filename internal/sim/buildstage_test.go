package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestSiteStagesReplay: the work step's display event 6 advances a site's
// frame +0x1E4 once per HP step. Replaying a save pair, every site whose
// HP the port reproduces must also show the later save's stage and set 0;
// at least one site must have gained stages.
func TestSiteStagesReplay(t *testing.T) {
	advanced := 0
	for _, pair := range [][2]string{
		{"SAVEGAME.034", "SAVEGAME.033"},
		{"SAVEGAME.071", "SAVEGAME.070"},
		{"SAVEGAME.029", "SAVEGAME.028"},
	} {
		s, tables, odb := researchFixture(t, pair[0])
		want, _, _ := researchFixture(t, pair[1])
		before := map[uint16]uint8{}
		for _, e := range s.Entities {
			if e.Kind == 1 && e.BodyDecoded && e.BuildingState == assets.BuildingConstructing {
				before[e.ID] = e.Frame
			}
		}
		w := NewWorld(s, testTiles(t))
		w.SetResearchTables(tables, odb)
		for w.sched.Ticks < want.Ticks {
			w.Update(TickSeconds)
		}
		for id, f0 := range before {
			got, want := w.entity(id), wantEntity(want, id)
			if got == nil || want == nil || got.HP != want.HP || want.BuildingState != assets.BuildingConstructing {
				continue
			}
			if got.Frame != want.Frame || got.Anim.Group != 0 {
				t.Errorf("%s site %d (HP %d): stage %d set %d, want %d set 0",
					pair[0], id, got.HP, got.Frame, got.Anim.Group, want.Frame)
			}
			if want.Frame != f0 {
				advanced++
			}
		}
	}
	t.Logf("%d sites gained stages", advanced)
	if advanced == 0 {
		t.Error("no replayed site gained a stage")
	}
}

func wantEntity(s *assets.Savegame, id uint16) *assets.Entity {
	for i := range s.Entities {
		if s.Entities[i].ID == id {
			return &s.Entities[i]
		}
	}
	return nil
}

// TestFinishedSiteShowsSet1: completing a site (event 7) and founding
// a Town hall (event 0x30) switch the display to set 1.
func TestFinishedSiteShowsSet1(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.034")
	var site *assets.Entity
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind == 1 && e.BodyDecoded && e.BuildingState == assets.BuildingConstructing && e.Slot != slotTownHall {
			site = e
			break
		}
	}
	if site == nil {
		t.Fatal("034 has no site")
	}
	if site.Anim.Group != 0 {
		t.Fatalf("site %d loads in set %d, want 0", site.ID, site.Anim.Group)
	}
	obj, _ := w.object(site.Layer, site.Slot)
	id := site.ID
	w.finishConstruction(site, obj)
	if e := w.entity(id); e.Anim.Group != buildingFinishedSet {
		t.Errorf("finished building %d in set %d, want 1", id, e.Anim.Group)
	}
	f := w.entity(id).Frame
	w.showFinished(id)
	w.advanceStage(id)
	if e := w.entity(id); e.Anim.Group != 1 || e.Frame != (f+1)%buildStages {
		t.Errorf("set %d frame %d, want 1 and %d", e.Anim.Group, e.Frame, (f+1)%buildStages)
	}
}

// TestStagePlayOnScreen: event 0x30 on a Town hall in view (display
// +0xC8) plays the site stages from frame 0 at rate 5 and turns to set 1
// when a draw reads past the last stage; off screen it turns at once.
func TestStagePlayOnScreen(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.034")
	var site *assets.Entity
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind == 1 && e.BodyDecoded && e.BuildingState == assets.BuildingConstructing {
			site = e
			break
		}
	}
	if site == nil {
		t.Fatal("034 has no site")
	}
	id := site.ID
	site.Frame = 4
	w.SetOnScreen(func(got uint16) bool { return got == id })
	w.showFinished(id)
	if e := w.entity(id); e.Anim.Group != 0 || e.Frame != 0 {
		t.Fatalf("on screen: set %d frame %d, want site set 0 from frame 0", e.Anim.Group, e.Frame)
	}
	for k := 1; k < buildStages; k++ {
		w.acc = float64(k)/stagePlayFPS + 0.01
		if f, playing := w.StageFrame(id); !playing || f != k {
			t.Fatalf("at %.2fs: frame %d playing %v, want %d", w.acc, f, playing, k)
		}
	}
	w.acc = float64(buildStages)/stagePlayFPS + 0.01
	if _, playing := w.StageFrame(id); playing {
		t.Fatal("stage play runs past the last stage")
	}
	if e := w.entity(id); e.Anim.Group != buildingFinishedSet || e.Frame != 0 {
		t.Errorf("after the play: set %d frame %d, want 1, 0", e.Anim.Group, e.Frame)
	}

	w.acc = 0
	w.entity(id).Anim.Group = 0
	w.SetOnScreen(func(uint16) bool { return false })
	w.showFinished(id)
	if e := w.entity(id); e.Anim.Group != buildingFinishedSet {
		t.Errorf("off screen: set %d, want 1 at once", e.Anim.Group)
	}
	if _, playing := w.StageFrame(id); playing {
		t.Error("off screen: a stage play started")
	}
}
