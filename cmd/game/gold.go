package main

import (
	"strconv"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/ui"
)

// goldCounter is the in-game side panel's gold display (class): target +400
// (set by the gold event 0x3F), shown +0x194 (both -1 at construction),
// chest state +0x198 and the "%d" static control +0x18C.
type goldCounter struct {
	target, shown int
	state         int // 0 none, 1 counting (chest opens), 2 settled (chest closes)
	text          string
	chest         chestAnim
}

func newGoldCounter() goldCounter { return goldCounter{target: -1, shown: -1} }

// chestAnim is the SCHATZKISTE element of the side panel's composite
// +0x68: the original restarts it at a base frame, the original reads
// frame = base + elapsed*rate/1000 under its flags.
type chestAnim struct {
	playing bool
	base    int
	rate    int // frames per second (+0x10)
	flags   int // +0x14: 1 ping-pong, 2 play once, 4 reverse (8 callback: unused here)
	start   time.Time
}

// chestFrames is SCHATZKISTE's frame count.
const chestFrames = 7

// frame picks the shown frame of a 7-frame sprite.
func (a chestAnim) frame(now time.Time) int {
	if !a.playing {
		return a.base
	}
	n := chestFrames
	f := int(now.Sub(a.start).Milliseconds())*a.rate/1000 + a.base
	if a.flags&1 != 0 {
		n *= 2
	}
	if a.flags&2 == 0 || f < n {
		f %= n
	} else {
		f = n - 1
	}
	if a.flags&4 != 0 {
		f = n - f - 1
	}
	if a.flags&1 != 0 && n/2 <= f {
		f = n - f - 1
	}
	return f
}

// restart restarts an element's animation after the caller set rate and
// flags.
func (a *chestAnim) restart(rate, flags int, now time.Time) {
	a.rate, a.flags, a.base, a.playing, a.start = rate, flags, 0, true, now
}

// setTarget is the gold event 0x3F's execute (side panel +400). The
// original posts it on every change of a non-AI player's gold, on load and
// at mission start.
func (c *goldCounter) setTarget(gold int) { c.target = gold }

// step runs once per drawn frame from the overlay draw: the shown value
// walks toward the target by 1/5/10/50/100/1000
// depending on the distance (from 10000 away it jumps to within 5000), the
// chest opens while it counts and closes once it has arrived.
func (c *goldCounter) step(now time.Time) {
	d := c.target - c.shown
	if d == 0 {
		if c.state != 2 && c.text != "" {
			c.state = 2
			c.chest.restart(5, 6, now) // play once, reversed: close
		}
		return
	}
	if c.state != 1 {
		c.state = 1
		c.chest.restart(5, 2, now) // play once: open
	}
	ad := d
	if ad < 0 {
		ad = -ad
	}
	if ad < 10000 {
		inc := 1000
		switch {
		case ad < 11:
			inc = 1
		case ad < 51:
			inc = 5
		case ad < 101:
			inc = 10
		case ad < 1001:
			inc = 50
		case ad < 5001:
			inc = 100
		}
		if c.target < c.shown {
			c.shown -= inc
		} else {
			c.shown += inc
		}
	} else if c.shown < c.target {
		c.shown = c.target - 5000
	} else {
		c.shown = c.target + 5000
	}
	c.text = strconv.Itoa(c.shown)
}

func (c *goldCounter) view(now time.Time) ui.GoldView {
	return ui.GoldView{ChestFrame: c.chest.frame(now), Text: c.text}
}

// localGold is the local player's gold when it has a message sink (not
// AI-flagged): only such a player's gold changes post event 0x3F.
func localGold(s *assets.Savegame, player int) (int, bool) {
	if s == nil {
		return 0, false
	}
	for i := range s.Players {
		if p := &s.Players[i]; int(p.ID) == player {
			return int(p.Gold), !p.AI
		}
	}
	return 0, false
}
