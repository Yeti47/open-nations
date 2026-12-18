package main

import (
	"math/rand"

	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/sim"
)

// Building ambience: the original's building branch, run by the object
// placement the original for every drawn object. Every rand() % 25000 + 5000
// ms a finished building (+0x1FD) starts one random layer of its ambience
// list (+0x1D4) from frame 0 with the layer record's rate and mode. The
// start plays the building's .odb +0x08 sound (Temple, Arms factory,
// Magician's tower) through the drawn/pan-window gate.
// [deviation] The draws come from the port's own stream, not the CRT
// rand() the simulation uses.

// ambientState is a display's +0x208 interval and +0x20C timer (ms, -1
// cleared) plus the start of each ambience layer (a layer that never
// ran shows frame 0).
type ambientState struct {
	interval float64
	timer    float64
	started  map[int]float64
}

// idleDue is the display timer shared by units and building ambience.
// Busy displays reset a running timer once.
func (a *ambience) idleDue(st *ambientState, now float64, busy bool) bool {
	if busy {
		if st.timer >= 0 {
			st.interval, st.timer = a.interval(), -1
		}
		return false
	}
	if st.timer < 0 {
		st.timer = now
		return false
	}
	if now-st.timer <= st.interval {
		return false
	}
	st.interval, st.timer = a.interval(), -1
	return true
}

type ambience struct {
	rng   *rand.Rand
	state map[uint16]*ambientState
}

func newAmbience(seed int64) *ambience {
	return &ambience{rng: rand.New(rand.NewSource(seed)), state: map[uint16]*ambientState{}}
}

// interval is rand() % 25000 + 5000 ms, in seconds.
func (a *ambience) interval() float64 { return float64(a.rng.Intn(25000)+5000) / 1000 }

// of returns id's state; savedMS is the loaded +0x208 (0 for a building
// made in play, whose constructor draws one). The timer starts cleared,
// as after a load.
func (a *ambience) of(id uint16, savedMS int32) *ambientState {
	st := a.state[id]
	if st == nil {
		st = &ambientState{interval: float64(savedMS) / 1000, timer: -1, started: map[int]float64{}}
		if savedMS <= 0 {
			st.interval = a.interval()
		}
		a.state[id] = st
	}
	return st
}

// step is one the original call on a drawn building at time now (s):
// active is +0x1FD, oneShot the display's playing one-shot (+0x1F1, which
// re-draws the interval). layers are the building's layers; the started
// ambience layer's index is recorded. It reports whether a layer started.
func (a *ambience) step(st *ambientState, now float64, active, oneShot bool, layers []engine.SpriteLayer) bool {
	if !a.idleDue(st, now, oneShot) || !active {
		return false
	}
	var list []int
	for i, l := range layers {
		if l.Kind == engine.LayerAmbient {
			list = append(list, i)
		}
	}
	if len(list) == 0 {
		return false
	}
	st.started[list[a.rng.Intn(len(list))]] = now
	return true
}

// frame is the ambience layer i's the original frame at now.
func (st *ambientState) frame(i int, l engine.SpriteLayer, now float64) int {
	start, ok := st.started[i]
	if !ok {
		return 0
	}
	return sim.LayerFrame(0, int((now-start)*1000), len(l.Frames), l.FPS, l.Mode)
}
