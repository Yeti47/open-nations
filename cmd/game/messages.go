package main

import (
	"time"

	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
)

// msgClock is the message clock in ms (the original's GetTickCount).
func (g *game) msgClock(now time.Time) int64 {
	return now.Sub(g.msgEpoch).Milliseconds()
}

// onMessage takes the sim's posts for the local player: a mark or a
// post through the sink (event 0x4D).
func (g *game) onMessage(m sim.Message) {
	if int(m.Player) != g.player {
		return
	}
	now := g.msgClock(time.Now())
	if m.Script { // [enhancement] sim_scripts: a script's text and sound, no speech
		if m.Text != nil {
			g.messages.PostScript(now, string(m.Text), m.X, m.Y)
		}
		if m.Sound > 0 {
			g.audio.effect(m.Sound)
		}
		return
	}
	if m.Mark {
		g.messages.Mark(now, m.ID, m.Throttle)
		return
	}
	if g.messages.Post(now, m.ID, m.Throttle, m.X, m.Y) {
		g.audio.mentor(m.ID, m.Flag)
	}
}

// jumpToMessage is the Space key: the camera cell moves to the first
// shown message with a position.
func (g *game) jumpToMessage() {
	x, y, ok := g.messages.Jump()
	if !ok {
		return
	}
	g.camX = float64(y-x) * gfx.TileStepX
	g.camY = float64(x+y) * gfx.TileStepY
}
