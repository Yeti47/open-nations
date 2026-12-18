package main

import (
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/ui"
)

// Pause key and F12 ("Pause, Esc and F12").
//
// The Pause key (keyup 0x13) toggles the original: the scheduler and the
// map view stop, a DV.tdb[199] line stays in the message list until the
// resume removes it and posts DV.tdb[200] for five seconds. No menu opens;
// Esc resumes the same pause, which leaves the DV.tdb[199] line behind
// (only mode 1 removes it).

const (
	textQuickSaved = 188 // DV.tdb +0x2F0 "Game is saved"
	textPaused     = 199 // DV.tdb +0x31C
	textContinue   = 200 // DV.tdb +0x320
	textQuickName  = 314 // DV.tdb +0x4E8 ".Quick save."
	textAutoName   = 313 // DV.tdb +0x4E4 ".Automatic save."
	textSaveFailed = 234 // DV.tdb +0x3A8, the original's error box
	textNoName     = 72  // DV.tdb +0x120, the original's empty-name default
	quickSaveSlot  = 1   // SAVEGAME.001
)

// keyPause is the Pause key's up edge.
func keyPauseReleased() bool { return inpututil.IsKeyJustReleased(ebiten.KeyPause) }

// togglePause is the Pause key: the original when running, the
// original when paused.
func (g *game) togglePause(now time.Time) {
	clock := g.msgClock(now)
	if !g.keyPaused {
		g.keyPaused = true
		g.messages.PostText(g.label(textPaused, "One player has activated the pause mode!"), ui.NeverExpires)
		return
	}
	g.keyPaused = false
	g.messages.RemoveText(g.label(textPaused, "One player has activated the pause mode!"))
	g.messages.PostText(g.label(textContinue, "Continue!"), clock+5000)
}

// resumeFromEsc is Esc while paused without a menu: the original.
func (g *game) resumeFromEsc() { g.keyPaused = false }

// requestQuickSave is F12: the message, then the save to SAVEGAME.001 under
// the DV.tdb name, which the app performs (it owns the save folder).
func (g *game) requestQuickSave(now time.Time) {
	g.messages.PostText(g.label(textQuickSaved, "Game is saved"), g.msgClock(now)+5000)
	g.quickSave = true
}
