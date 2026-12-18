package sim

import "testing"

// fakeScripts re-queues events from its handler.
type fakeScripts struct {
	handled, dropped int
	fanout           int
	kinds            []ScriptEventKind
}

func (f *fakeScripts) Wants(ScriptEventKind) bool { return true }
func (f *fakeScripts) TickDue(tick int64) bool    { return tick%2 == 0 }
func (f *fakeScripts) Handle(w *World, ev ScriptEvent) {
	f.handled++
	f.kinds = append(f.kinds, ev.Kind)
	for i := 0; i < f.fanout; i++ {
		w.scriptFire(ScriptEvent{Kind: ScriptCityFounded})
	}
}
func (f *fakeScripts) MissionCheck(*World, int32) (int, bool) { return 0, false }
func (f *fakeScripts) Dropped(n int)                          { f.dropped += n }
func (f *fakeScripts) State() []byte                          { return nil }

// TestScriptQueueCap: a drain delivers at most MaxScriptEvents and drops
// the rest; the queue is empty between ticks.
func TestScriptQueueCap(t *testing.T) {
	w, _ := testWorld(16, nil)
	f := &fakeScripts{fanout: 2}
	w.SetScripts(f)
	w.Step() // tick 1: not due
	if f.handled != 0 {
		t.Fatalf("tick 1 handled %d", f.handled)
	}
	w.Step()
	if f.handled != MaxScriptEvents || f.dropped == 0 || len(w.scriptQueue) != 0 {
		t.Fatalf("handled %d, dropped %d, queue %d", f.handled, f.dropped, len(w.scriptQueue))
	}
}

// TestScriptApplyDrains: a command between ticks delivers its events at
// once; inside a tick they wait for the end of Step.
func TestScriptApplyDrains(t *testing.T) {
	w, _ := testWorld(16, nil)
	f := &fakeScripts{}
	w.SetScripts(f)
	w.scriptFire(ScriptEvent{Kind: ScriptUnitCreated})
	w.Apply(Command{Op: CmdMove, Player: 0})
	if f.handled != 1 || len(w.scriptQueue) != 0 {
		t.Fatalf("between ticks: handled %d, queue %d", f.handled, len(w.scriptQueue))
	}
	w.BeforeTick = func(int64) {
		w.scriptFire(ScriptEvent{Kind: ScriptUnitKilled})
		w.Apply(Command{Op: CmdMove, Player: 0})
		if f.handled != 1 {
			t.Fatal("a command inside a tick drained the queue")
		}
	}
	w.Step()
	if f.handled != 2 || f.kinds[1] != ScriptUnitKilled {
		t.Fatalf("after the tick: %v", f.kinds)
	}
}
