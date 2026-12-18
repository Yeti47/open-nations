package ui

import (
	"testing"
	"time"
)

func TestMinimapGrabRelativeDrag(t *testing.T) {
	var g MinimapGrab
	t0 := time.Unix(0, 0)
	g.Start(10, 10, 100, 50, t0)
	if _, _, ok := g.Drag(12, 13, 256, 128, t0.Add(100*time.Millisecond)); ok {
		t.Fatal("moves of <=3 px within 500 ms must not drag")
	}
	// 4 px right, 6 px down: camera moves opposite, 2 cells per px, wrapped.
	r, c, ok := g.Drag(14, 16, 256, 128, t0.Add(100*time.Millisecond))
	if !ok || r != 100-12 || c != 50-8 {
		t.Fatalf("drag = (%d,%d,%v), want (88,42)", r, c, ok)
	}
	// After 500 ms even a stationary cursor drags (to the grab camera).
	if r, c, ok = g.Drag(10, 10, 256, 128, t0.Add(600*time.Millisecond)); !ok || r != 100 || c != 50 {
		t.Fatalf("timed drag = (%d,%d,%v)", r, c, ok)
	}
	// Wraps below zero.
	if r, _, _ = g.Drag(10, 70, 256, 128, t0.Add(600*time.Millisecond)); r != (100-120)&255 {
		t.Fatalf("wrap row = %d", r)
	}
}

func TestMinimapGrabClickLeaveCancel(t *testing.T) {
	var g MinimapGrab
	t0 := time.Unix(0, 0)
	g.Start(10, 10, 7, 9, t0)
	if !g.Release(13, 14, t0.Add(100*time.Millisecond)) {
		t.Fatal("short, small press is a click")
	}
	g.Start(10, 10, 7, 9, t0)
	if g.Release(10, 15, t0.Add(100*time.Millisecond)) {
		t.Fatal("5 px travel is not a click")
	}
	g.Start(10, 10, 7, 9, t0)
	if g.Release(10, 10, t0.Add(500*time.Millisecond)) {
		t.Fatal("500 ms press is not a click")
	}
	g.Start(10, 10, 7, 9, t0)
	if r, c, ok := g.Leave(); !ok || r != 7 || c != 9 || g.Active {
		t.Fatalf("leave = (%d,%d,%v)", r, c, ok)
	}
	if _, _, ok := g.Leave(); ok {
		t.Fatal("leave without a grab restores nothing")
	}
	g.Start(1, 1, 0, 0, t0)
	g.Cancel()
	if g.Active {
		t.Fatal("cancel ends the grab")
	}
}
