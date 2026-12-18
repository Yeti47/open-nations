package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Building doors: the door counter +0xAC opens the door layer of the
// building's display (+0x1C0) when it becomes 1, and a unit going in or
// coming out closes it.

// Door layer modes (+0x14), the original's bits: 2 plays once and holds the
// last frame, 4 plays backward.
const (
	doorOnce    = 2
	doorReverse = 4
	doorOpening = doorOnce               // The original (event 0x2B)
	doorClosing = doorOnce | doorReverse // The original (event 0x2C)
)

// doorState is the door layer's +0x14 mode and +0x20 start (the port's
// Clock instead of GetTickCount). It is display state and not saved: a
// loaded building shows frame 0, the closed door.
type doorState struct {
	mode  int
	start float64
}

// openDoor is event 0x2B (and the leave task's first run, when +0xAC
// becomes 1): play the door forward once.
func (w *World) openDoor(b uint16) { w.doors[b] = doorState{doorOpening, w.Clock()} }

// closeDoor closes a door when a unit goes inside (event 5) or is placed
// outside: play the door backward once.
func (w *World) closeDoor(b uint16) { w.doors[b] = doorState{doorClosing, w.Clock()} }

// doorIn is the door half of the building's +0xAC += 1: event 0x2B when
// the counter becomes 1.
func (w *World) doorIn(b *assets.Entity) {
	b.Door++
	if b.Door == 1 {
		w.openDoor(b.ID)
	}
}

// DoorFrame is the frame clock for building b's door layer of the given frame
// count and rate: base 0 plus elapsed ms × fps / 1000; mode 2 holds the
// last frame, mode 4 counts down from it. A door never moved shows frame 0.
func (w *World) DoorFrame(b uint16, frames, fps int) int {
	d, ok := w.doors[b]
	if !ok {
		return 0
	}
	return LayerFrame(0, int((w.Clock()-d.start)*1000), frames, fps, d.mode)
}

// LayerFrame is the layer clock the original of a running layer: frame
// base + ms × fps / 1000 over frames; mode bit 1 ping-pongs over 2·frames
// (reflected), 2 plays once and holds the last frame, 4 counts backward.
// The bit-8 end callback is the caller's business.
func LayerFrame(base, ms, frames, fps, mode int) int {
	if frames <= 0 {
		return 0
	}
	if ms < 0 || fps <= 0 {
		ms = 0
	}
	n := frames
	if mode&1 != 0 {
		n *= 2
	}
	f := ms*fps/1000 + base
	if mode&2 == 0 || f < n {
		f %= n
	} else {
		f = n - 1
	}
	if mode&4 != 0 {
		f = n - f - 1
	}
	if mode&1 != 0 && n>>1 <= f {
		f = n - f - 1
	}
	return f
}
