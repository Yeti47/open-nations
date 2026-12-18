package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// TestLayerFrameModes is the original's mode bits on a three-frame layer
// at 1 fps: 0 loops, 2 holds the last frame, 0x43's ping-pong-once plays
// there and back and ends on frame 0, 4 counts backward.
func TestLayerFrameModes(t *testing.T) {
	for _, c := range []struct {
		mode int
		want []int // seconds 0..7
	}{
		{0, []int{0, 1, 2, 0, 1, 2, 0, 1}},
		{2, []int{0, 1, 2, 2, 2, 2, 2, 2}},
		{3, []int{0, 1, 2, 2, 1, 0, 0, 0}},
		{4, []int{2, 1, 0, 2, 1, 0, 2, 1}},
		{6, []int{2, 1, 0, 0, 0, 0, 0, 0}},
	} {
		for s, want := range c.want {
			if got := LayerFrame(0, s*1000, 3, 1, c.mode); got != want {
				t.Errorf("mode %d at %ds: frame %d, want %d", c.mode, s, got, want)
			}
		}
	}
}

// TestWorkLayersRestore is the original's rule on SAVEGAME.033: every
// finished building that neither trains nor produces runs its work layers
// from the load; the Maggotist 178 (a producer) and the sites do not.
func TestWorkLayersRestore(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.033")
	running, still := 0, 0
	for _, e := range w.save.Entities {
		if e.Kind != 1 || !e.BodyDecoded {
			continue
		}
		o, _ := w.object(e.Layer, e.Slot)
		want := e.BuildingState == assets.BuildingFinished && o.Class != classTraining && o.ProductionID == -1
		if got := w.work[e.ID].running; got != want {
			t.Errorf("building %d (slot %d, state %d): work layers running %v, want %v", e.ID, e.Slot, e.BuildingState, got, want)
		}
		if want {
			running++
		} else {
			still++
		}
	}
	if running == 0 || still == 0 || w.work[178].running {
		t.Fatalf("%d running, %d still, Maggotist %v", running, still, w.work[178])
	}
}

// TestWorkLayersFollowProduction: the Maggotist on SAVEGAME.031 is one run
// from completing (event 0x40 at) and starts its next batch (0x2D at) once
// the inputs are in; deactivation (0x2F) stops and holds.
func TestWorkLayersFollowProduction(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.031")
	w.startWork(178) // as if its batch had started in this session
	q := w.productions[178]
	due, _ := w.sched.Due(q.task)
	for i := 0; i < due; i++ {
		w.sched.Step()
	}
	if w.work[178].running {
		t.Fatal("completion did not stop the work layers")
	}
	b := w.entity(178)
	bobj, _ := w.object(b.Layer, b.Slot)
	for _, in := range q.orders[0].inputs {
		*w.stockOf(b, bobj, int(in[0])) += in[1]
	}
	q.run()
	if !w.work[178].running {
		t.Fatal("the next batch did not start the work layers")
	}
	w.tick += 100
	f := w.WorkFrame(178, 16, 7, 0)
	w.deactivate(w.entity(178))
	if w.work[178].running {
		t.Fatal("deactivation did not stop the work layers")
	}
	w.tick += 100
	if g := w.WorkFrame(178, 16, 7, 0); g != f {
		t.Errorf("stopped layer moved from %d to %d", f, g)
	}
}
