package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestResumeRearmsAutosave follows the original's autosave: each resume with an
// autosave interval re-creates the 0x39 stub (one task id), which runs at
// delay 1 and is deleted; interval 0 kills a live stub.
func TestResumeRearmsAutosave(t *testing.T) {
	w := &World{sched: NewScheduler(0, 0), save: &assets.Savegame{}}
	w.armAutosave() // The original
	w.ResumeFromPause(1)
	if w.save.Scheduler.NextTaskID != 1 {
		t.Fatalf("a live stub must not be re-created: next id %d", w.save.Scheduler.NextTaskID)
	}
	w.sched.Step()
	w.sched.Step()
	if w.autosave != nil {
		t.Fatal("the stub's run returns 0: deleted, singleton cleared")
	}
	w.ResumeFromPause(1)
	if w.autosave == nil || w.autosave.ID != 1 || w.save.Scheduler.NextTaskID != 2 {
		t.Fatalf("resume must re-create the stub with the next task id: %+v", w.autosave)
	}
	stub := w.autosave
	w.ResumeFromPause(0)
	if w.autosave != nil || !stub.Dead {
		t.Fatal("interval 0 marks the live stub dead and clears the singleton")
	}
	w.sched.Step()
	w.sched.Step()
	if w.save.Scheduler.NextTaskID != 2 {
		t.Fatalf("interval 0 takes no task id: next %d", w.save.Scheduler.NextTaskID)
	}
}
