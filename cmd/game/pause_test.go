package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestPauseKey pins the original mode 1: the first press freezes and
// posts a line that outlives every expiry, the second removes it and
// posts "Continue!" for five seconds; Esc resumes but leaves the line
// (only mode 1 removes it).
func TestPauseKey(t *testing.T) {
	now := time.Now()
	g := &game{messages: ui.NewMessageLog(nil), msgEpoch: now}
	g.togglePause(now)
	if !g.keyPaused || len(g.messages.Lines()) != 1 {
		t.Fatalf("paused %v lines %q", g.keyPaused, g.messages.Lines())
	}
	paused := g.messages.Lines()[0]
	g.messages.Expire(24 * 3600 * 1000)
	if len(g.messages.Lines()) != 1 {
		t.Fatalf("pause line expired: %q", g.messages.Lines())
	}
	g.togglePause(now.Add(time.Second))
	lines := g.messages.Lines()
	if g.keyPaused || len(lines) != 1 || lines[0] == paused {
		t.Fatalf("paused %v lines %q", g.keyPaused, lines)
	}
	g.messages.Expire(1000 + 5001)
	if len(g.messages.Lines()) != 0 {
		t.Fatalf("continue line kept: %q", g.messages.Lines())
	}
	// Esc: resumes, the pause line stays.
	g.togglePause(now)
	g.resumeFromEsc()
	if g.keyPaused || len(g.messages.Lines()) != 1 {
		t.Fatalf("after Esc: paused %v lines %q", g.keyPaused, g.messages.Lines())
	}
}

// TestQuickSave pins F12: the message, then SAVEGAME.001 under the quick
// save name; the file reloads.
func TestQuickSave(t *testing.T) {
	dir := testdata.EN("Data")
	savePath := testdata.EN("Savegames", "SAVEGAME.000")
	if _, err := os.Stat(savePath); err != nil {
		t.Skipf("original save not present (%v)", err)
	}
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		t.Fatal(err)
	}
	sg, err := assets.LoadSavegameODB(savePath, odb)
	if err != nil {
		t.Fatal(err)
	}
	g := &game{save: sg, odb: odb, sim: sim.NewWorld(sg, testTiles(t)), player: int(sg.LocalFaction)}
	now := time.Now()
	g.messages = ui.NewMessageLog(nil)
	g.msgEpoch = now
	g.requestQuickSave(now)
	if !g.quickSave || len(g.messages.Lines()) != 1 {
		t.Fatalf("request %v lines %q", g.quickSave, g.messages.Lines())
	}
	root := t.TempDir()
	a := &app{cur: g, cfg: &sessionConfig{dir: filepath.Join(root, "Data")}}
	a.quickSave()
	path := filepath.Join(root, "Savegames", "SAVEGAME.001")
	name, err := assets.LoadSaveName(path)
	if err != nil {
		t.Fatalf("saved file: %v", err)
	}
	if name != ".Quick save." {
		t.Fatalf("name %q", name)
	}
	if _, err := assets.LoadSavegameODB(path, odb); err != nil {
		t.Fatalf("reload: %v", err)
	}
}
