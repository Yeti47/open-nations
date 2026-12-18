package sim

import "github.com/Yeti47/open-nations/internal/assets"

// The autosave task 0x39 is a stub: returns 0, so the ring deletes it on
// its first run, and its destructor clears the singleton (World.autosave).
// Its +0x20 (* 10) is never read. Creating one still takes a task id,
// which shifts every later id.

// armAutosave creates the stub unless one is live and queues it at delay 1
// (at mission start on resume).
func (w *World) armAutosave() {
	if w.autosave != nil {
		return
	}
	t := &Task{ID: w.nextTaskID(), Type: assets.TaskAutosave, Save: func(*assets.TaskRecord) {}}
	t.Run = func() int { return 0 }
	t.Free = func() {
		if w.autosave == t {
			w.autosave = nil
		}
	}
	w.autosave = t
	w.sched.Schedule(t, autosaveFirstDelay)
}

// ResumeFromPause: with an autosave interval (an.cfg field 8) and no
// DirectPlay session it re-creates the stub when none is live; with interval
// 0 it marks a live one dead (+0x18) and drops the singleton.
func (w *World) ResumeFromPause(autosaveInterval uint32) {
	if autosaveInterval != 0 {
		w.armAutosave()
		return
	}
	if w.autosave != nil {
		w.autosave.Dead = true
		w.autosave = nil
	}
}
