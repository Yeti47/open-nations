package main

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/lobby"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/ui"
)

// TestNetworkGameSaveResume: Alice saves the running network game from
// the in-game menu (the game goes on behind it), both players end the
// game; two new apps find the save under Load game, resume it in a lobby
// that gives each player their saved nation, and play on in sync from the
// saved turn.
func TestNetworkGameSaveResume(t *testing.T) {
	srv := lobby.New(lobby.Config{Secret: netTestSecret, Logf: t.Logf, Saves: t.TempDir()})
	hs := httptest.NewServer(srv)
	defer hs.Close()
	alice := netTestApp(t, hs.URL, "Alice")
	bob := netTestApp(t, hs.URL, "Böb")
	startTwoClients(t, alice, bob)
	if err := alice.triggerMenuButton(ui.BtnNetStart); err != nil {
		t.Fatal(err)
	}
	pump(t, "both games", func() bool { return alice.cur != nil && bob.cur != nil }, alice, bob)
	ga, gb := alice.cur, bob.cur

	until := func(what string, cond func() bool, gs ...*game) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timeout waiting for %s", what)
			}
			for _, g := range gs {
				drive(g, 1<<40)
				if g.net.stopped {
					t.Fatalf("faction %d stopped:\n%s", g.player, lines(g))
				}
			}
			time.Sleep(time.Millisecond)
		}
	}
	insync := func(what string, gs ...*game) {
		t.Helper()
		target := gs[0].sim.Tick() + 300
		until(what, func() bool {
			for _, g := range gs {
				if g.sim.Tick() < target {
					return false
				}
			}
			return true
		}, gs...)
		for _, g := range gs {
			drive(g, target)
		}
		ha, _ := gs[0].sim.StateHash()
		for _, g := range gs[1:] {
			if hb, _ := g.sim.StateHash(); hb != ha {
				t.Fatalf("%s: the peers differ at tick %d", what, target)
			}
		}
	}
	insync("start", ga, gb)

	// Alice saves from the in-game menu.
	alice.openPauseMenu()
	if b := mustButton(t, ui.BuildMenuLayout(nil, alice.menu), ui.BtnSaveGame); b.Disabled {
		t.Fatal("Save game is disabled on a server that keeps saves")
	}
	if b := mustButton(t, ui.BuildMenuLayout(nil, alice.menu), ui.BtnLoadGame); !b.Disabled {
		t.Fatal("Load game is enabled in a network game")
	}
	alice.triggerMenuButton(ui.BtnSaveGame)
	if alice.menu.Screen != ui.MenuNetSave || !alice.menu.NetEditing() || alice.menu.Net.EditText == "" {
		t.Fatalf("save prompt %+v", alice.menu.Net)
	}
	alice.menu.Net.EditText = ""
	alice.netTyping(alice.menu, []rune("Abend"), false, true, false)
	if alice.menu.Screen != ui.MenuPause {
		t.Fatalf("after the prompt: screen %v", alice.menu.Screen)
	}
	until("the save", func() bool { return ga.net.notice != "" && gb.net.notice != "" }, ga, gb)
	if ga.net.notice != "Game is saved" {
		t.Fatalf("notice %q", ga.net.notice)
	}
	insync("after the save", ga, gb)

	// Both end the game.
	for _, a := range []*app{alice, bob} {
		if a.cur != nil {
			a.openPauseMenu()
		}
		a.triggerMenuButton(ui.BtnEndGame)
		a.triggerMenuButton(ui.BtnYes)
	}

	// Two new apps resume it.
	alice2 := netTestApp(t, hs.URL, "Alice")
	bob2 := netTestApp(t, hs.URL, "Böb")
	alice2.triggerMenuButton(ui.BtnNetConnect)
	pump(t, "alice's session list", func() bool { return alice2.menu.Screen == ui.MenuNetSessions }, alice2)
	if !alice2.menu.Net.Storage {
		t.Fatal("the session screen does not know the server keeps saves")
	}
	alice2.triggerMenuButton(ui.BtnNetSaves)
	pump(t, "the saves list", func() bool {
		return alice2.menu.Screen == ui.MenuNetSaves && len(alice2.menu.Net.Saves) == 1 && !alice2.menu.Net.Busy
	}, alice2)
	if b := mustButton(t, ui.BuildMenuLayout(nil, alice2.menu), ui.BtnNetLoad); !b.Disabled {
		t.Fatal("Load without a selection")
	}
	alice2.menu.SaveSelected = 0
	alice2.triggerMenuButton(ui.BtnNetLoad)
	pump(t, "the resume lobby", func() bool { return alice2.menu.Screen == ui.MenuNetLobby }, alice2)
	lb := alice2.menu.Net.Lobby
	if lb.Resume == nil || lb.Resume.Save != "Abend" || lb.Faction != 1 || !lb.Host {
		t.Fatalf("resume lobby %+v", lb)
	}
	bob2.triggerMenuButton(ui.BtnNetConnect)
	pump(t, "bob's session row", func() bool {
		return bob2.menu.Screen == ui.MenuNetSessions && len(bob2.menu.Net.Sessions) == 1
	}, bob2)
	bob2.netSessionRow(bob2.menu, 0)
	pump(t, "bob's lobby", func() bool { return bob2.menu.Screen == ui.MenuNetLobby && bob2.menu.Net.Lobby.Faction == 0 }, alice2, bob2)
	alice2.triggerMenuButton(ui.BtnNetReady)
	bob2.triggerMenuButton(ui.BtnNetReady)
	pump(t, "start enabled", func() bool { return alice2.menu.Net.Lobby.CanStart }, alice2, bob2)
	alice2.triggerMenuButton(ui.BtnNetStart)
	pump(t, "both resumed games", func() bool { return alice2.cur != nil && bob2.cur != nil }, alice2, bob2)
	ga2, gb2 := alice2.cur, bob2.cur
	if ga2.player != 1 || gb2.player != 0 {
		t.Fatalf("resumed as factions %d / %d", ga2.player, gb2.player)
	}
	if ga2.sim.Tick() != gb2.sim.Tick() || ga2.sim.Tick()%netproto.TurnTicks != 0 || ga2.sim.Tick() == 0 {
		t.Fatalf("resumed at ticks %d / %d", ga2.sim.Tick(), gb2.sim.Tick())
	}
	if stored := loadPortSettings(bob2.cfg.portPath).Rejoin; stored == nil || stored.Slot != gb2.net.you {
		t.Fatalf("no seat ticket after the resume: %+v", stored)
	}
	insync("after the resume", ga2, gb2)
}
