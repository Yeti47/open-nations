package main

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/engine"
)

// TestAmbienceStep: the first call starts the timer, a call after the saved
// interval re-draws it (5..30 s) and starts one ambience layer of an active
// building from frame 0; an inactive one or a playing one-shot starts
// nothing.
func TestAmbienceStep(t *testing.T) {
	layers := []engine.SpriteLayer{
		{Kind: engine.LayerDoor, Frames: make([][]byte, 5), FPS: 7},
		{Kind: engine.LayerAmbient, Frames: make([][]byte, 9), FPS: 7, Mode: 2},
	}
	a := newAmbience(1)
	st := a.of(1, 6000)
	a.step(st, 10, true, false, layers)
	if st.timer != 10 || len(st.started) != 0 {
		t.Fatalf("first call: timer %v started %v", st.timer, st.started)
	}
	a.step(st, 15, true, false, layers) // 5 s < 6 s
	if len(st.started) != 0 {
		t.Fatal("started before the interval")
	}
	if !a.step(st, 16.5, true, false, layers) { // the start plays .odb +0x08
		t.Fatal("step did not report the started layer")
	}
	if st.timer != -1 || st.interval < 5 || st.interval >= 30 || st.started[1] != 16.5 {
		t.Fatalf("after the interval: timer %v interval %v started %v", st.timer, st.interval, st.started)
	}
	if f := st.frame(1, layers[1], 16.5+0.5); f != 3 {
		t.Errorf("0.5 s at 7 fps: frame %d, want 3", f)
	}
	if f := st.frame(1, layers[1], 100); f != 8 {
		t.Errorf("mode 2 holds the last frame: %d", f)
	}
	idle := a.of(2, 5000)
	a.step(idle, 0, false, false, layers)
	a.step(idle, 6, false, false, layers)
	busy := a.of(3, 5000)
	a.step(busy, 0, true, false, layers)
	a.step(busy, 6, true, true, layers)
	if len(idle.started) != 0 || len(busy.started) != 0 || busy.timer != -1 {
		t.Errorf("inactive %v, one-shot %v (timer %v)", idle.started, busy.started, busy.timer)
	}
}
