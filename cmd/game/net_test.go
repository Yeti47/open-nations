package main

import (
	"math/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/lobby"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

const netTestSecret = "net-test-secret-0123456789"

func TestCFormat(t *testing.T) {
	if got := cFormat("Player %s selects %s and enters game.", "Bob", "Amazons"); got != "Player Bob selects Amazons and enters game." {
		t.Fatal(got)
	}
	if got := cFormat("Wait for %d player", "2"); got != "Wait for 2 player" {
		t.Fatal(got)
	}
	if got := cFormat("100% %s", "x"); got != "100% x" {
		t.Fatal(got)
	}
}

// netTestApp is an app with the English data, its port.json in a temp
// directory and the relay's address and secret stored; typed is the
// player name as typed (Unicode runes).
func netTestApp(t *testing.T, server, typed string) *app {
	t.Helper()
	dataDir, err := filepath.Abs(testdata.EN("Data"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "Infinite.mdb")); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	cfg := testSessionConfig(t, dataDir)
	cfg.portPath = filepath.Join(t.TempDir(), "port.json")
	cfg.port = portSettings{Server: server, Secret: netTestSecret}
	a := &app{cfg: cfg, menu: newMainMenu()}
	if err := a.triggerMenuButton(ui.BtnMultiPlayer); err != nil {
		t.Fatal(err)
	}
	if a.menu.Screen != ui.MenuNetConnect {
		t.Fatalf("screen %v", a.menu.Screen)
	}
	// The name row: INPUT1, typed text, Enter.
	if err := a.triggerMenuButton(ui.BtnNetName); err != nil {
		t.Fatal(err)
	}
	name := netproto.UTF8ToLatin1(typed)
	if !a.menu.NetEditing() || !a.netTyping(a.menu, []rune(typed), false, true, false) {
		t.Fatal("name edit")
	}
	if a.menu.NetEditing() || a.cfg.port.Name != name || a.menu.Net.Name != name {
		t.Fatalf("name %q / %+v", a.cfg.port.Name, a.menu.Net)
	}
	return a
}

// pump polls the app's connection until cond holds.
func pump(t *testing.T, what string, cond func() bool, apps ...*app) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		for _, a := range apps {
			a.pollNet()
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func lines(g *game) string { return strings.Join(g.messages.Lines(), "\n") }

// startTwoClients takes Alice (host, Pimmons) and Bob (Amazons) from the
// connect screen into a started-ready lobby room: session, nations, ready.
func startTwoClients(t *testing.T, alice, bob *app) {
	t.Helper()
	// Alice connects and creates a two-player session.
	if err := alice.triggerMenuButton(ui.BtnNetConnect); err != nil {
		t.Fatal(err)
	}
	pump(t, "alice's session list", func() bool { return alice.menu.Screen == ui.MenuNetSessions }, alice)
	if err := alice.triggerMenuButton(ui.BtnNetNew); err != nil {
		t.Fatal(err)
	}
	if alice.menu.Screen != ui.MenuNetCreate || alice.menu.Net.SessionName != "Alice" {
		t.Fatalf("create %+v", alice.menu.Net)
	}
	for _, b := range []ui.MenuButtonID{ui.BtnNetPlayers, ui.BtnInfSize} { // 3 → 2 players, size 8 → 9 → 7
		if err := alice.triggerMenuButton(b); err != nil {
			t.Fatal(err)
		}
	}
	alice.triggerMenuButton(ui.BtnInfSize)
	if alice.menu.Net.Players != 2 || alice.menu.InfSize != 7 {
		t.Fatalf("players %d size %d", alice.menu.Net.Players, alice.menu.InfSize)
	}
	if err := alice.triggerMenuButton(ui.BtnOK); err != nil {
		t.Fatal(err)
	}
	pump(t, "alice's lobby", func() bool { return alice.menu.Screen == ui.MenuNetLobby }, alice)
	if lb := alice.menu.Net.Lobby; !lb.Host || lb.Max != 2 || lb.Size != 7 || len(lb.Slots) != 1 {
		t.Fatalf("alice's lobby %+v", lb)
	}

	// Bob connects, sees the session and joins it.
	if err := bob.triggerMenuButton(ui.BtnNetConnect); err != nil {
		t.Fatal(err)
	}
	pump(t, "bob's session row", func() bool {
		return bob.menu.Screen == ui.MenuNetSessions && len(bob.menu.Net.Sessions) == 1
	}, bob)
	if s := bob.menu.Net.Sessions[0]; s.Name != "Alice" || s.Players != 1 || s.Max != 2 {
		t.Fatalf("session row %+v", s)
	}
	bob.netSessionRow(bob.menu, 0)
	pump(t, "bob's lobby", func() bool { return bob.menu.Screen == ui.MenuNetLobby }, bob)

	// Nations: Alice the Pimmons, Bob the Amazons; then ready.
	alice.triggerMenuButton(ui.BtnNetFaction1)
	pump(t, "alice's nation on bob's screen", func() bool {
		return slices.ContainsFunc(bob.menu.Net.Lobby.Slots, func(s ui.NetSlot) bool { return !s.You && s.Faction == 1 })
	}, alice, bob)
	layout := ui.BuildMenuLayout(nil, bob.menu)
	if b, _ := layout.Button(ui.BtnNetFaction1); !b.Disabled {
		t.Fatal("bob can pick alice's nation")
	}
	bob.triggerMenuButton(ui.BtnNetFaction0)
	pump(t, "bob's nation", func() bool { return bob.menu.Net.Lobby.Faction == 0 }, alice, bob)
	alice.triggerMenuButton(ui.BtnNetReady)
	bob.triggerMenuButton(ui.BtnNetReady)
	pump(t, "start enabled", func() bool { return alice.menu.Net.Lobby.CanStart }, alice, bob)
	if !slices.Contains(alice.menu.Net.Log, "Player B\xf6b selects Amazons and enters game.") {
		t.Fatalf("alice's log %q", alice.menu.Net.Log)
	}

}

// TestNetworkGameTwoClients drives two apps through the multiplayer
// screens against an in-process relay, starts the game and plays it in
// lockstep: equal state hashes, chat, the Pause key, and one player
// leaving while the other goes on.
func TestNetworkGameTwoClients(t *testing.T) {
	srv := lobby.New(lobby.Config{Secret: netTestSecret, Logf: t.Logf})
	hs := httptest.NewServer(srv)
	defer hs.Close()

	alice := netTestApp(t, hs.URL, "Alice")
	bob := netTestApp(t, hs.URL, "Böb") // stored as Windows-1252 "B\xf6b"
	info, err := os.Stat(alice.cfg.portPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("port.json %v %v: want mode 0600 (it holds the secret)", info, err)
	}

	startTwoClients(t, alice, bob)

	// Lobby chat (line, to everyone).
	bob.netTyping(bob.menu, []rune("hallo"), false, true, false)
	pump(t, "lobby chat", func() bool { return slices.Contains(alice.menu.Net.Log, "B\xf6b: hallo") }, alice, bob)

	// Start (0x51): both build the World and report loaded.
	if err := alice.triggerMenuButton(ui.BtnNetStart); err != nil {
		t.Fatal(err)
	}
	pump(t, "both games", func() bool { return alice.cur != nil && bob.cur != nil }, alice, bob)
	ga, gb := alice.cur, bob.cur
	if ga.player != 1 || gb.player != 0 || ga.save.LocalFaction != 1 || gb.save.LocalFaction != 1 {
		t.Fatalf("players %d/%d, reference %d/%d", ga.player, gb.player, ga.save.LocalFaction, gb.save.LocalFaction)
	}
	if !ga.net.isHost() || gb.net.isHost() || alice.net != nil || bob.net != nil {
		t.Fatal("host or session ownership")
	}
	for _, g := range []*game{ga, gb} {
		for _, p := range g.save.Players {
			if want := p.ID != 0 && p.ID != 1; p.AI != want {
				t.Fatalf("player %d AI=%v", p.ID, p.AI)
			}
		}
	}

	// In game: commands go out instead of running at once.
	own := func(g *game) uint16 {
		for _, id := range g.sim.Units() {
			if e, ok := g.save.EntityByID(id); ok && e.Kind == 0 && int(e.Owner) == g.player {
				return id
			}
		}
		t.Fatalf("faction %d has no unit", g.player)
		return 0
	}
	if r := gb.issue(sim.Command{Op: sim.CmdMove, IDs: []uint16{own(gb)}, Args: []int32{5, 5}}); r != issuedResult {
		t.Fatalf("issue returned %d", r)
	}
	ga.issue(sim.Command{Op: sim.CmdMove, IDs: []uint16{own(ga)}, Args: []int32{9, 9}})
	ga.issue(sim.Command{Op: sim.CmdSpeed, Args: []int32{sim.Speed50}}) // even the host's is dropped (B.8)

	run := func(target int64, gs ...*game) {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for {
			done := true
			for _, g := range gs {
				g.netPoll(time.Now())
				g.net.ls.AdvanceTo(target)
				if g.sim.Tick() < target {
					done = false
				}
				if g.net.paused != "" || g.net.stopped {
					t.Fatalf("faction %d: paused %q stopped %v\n%s", g.player, g.net.paused, g.net.stopped, lines(g))
				}
			}
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timeout at tick %d", gs[0].sim.Tick())
			}
			time.Sleep(time.Millisecond)
		}
	}
	run(402, ga, gb) // four hash windows
	ha, _ := ga.sim.StateHash()
	hb, _ := gb.sim.StateHash()
	if ha != hb {
		t.Fatal("the peers differ at tick 402")
	}
	if ga.sim.SpeedMS() != 95 || gb.sim.SpeedMS() != 95 {
		t.Fatalf("speed %d/%d ms: a network game keeps the normal speed", ga.sim.SpeedMS(), gb.sim.SpeedMS())
	}

	// F1 on Alice's side: the chat line to the Amazons (Bob).
	ga.net.chatOpen, ga.net.chatTo = true, 0
	if got := ga.netChatLine(); !strings.HasSuffix(got, ":_") {
		t.Fatalf("chat line %q", got)
	}
	ga.netChatType([]rune("hi"), false, false)
	if got := ga.netChatLine(); !strings.HasSuffix(got, ":hi_") {
		t.Fatalf("chat line %q", got)
	}
	ga.netChatType(nil, false, true)
	if ga.net.chatOpen {
		t.Fatal("Enter left the line open")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(lines(gb), "Alice: hi") {
		if time.Now().After(deadline) {
			t.Fatalf("bob's messages %q", lines(gb))
		}
		gb.netPoll(time.Now())
		time.Sleep(time.Millisecond)
	}

	// The Pause key: everyone sees DV.tdb 199, then 200.
	ga.net.sess.send(netproto.Msg{T: netproto.TPause, Pause: true})
	for gb.net.paused != netproto.ReasonPlayer {
		gb.netPoll(time.Now())
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(lines(gb), "pause") {
		t.Fatalf("bob's messages %q", lines(gb))
	}
	gb.net.sess.send(netproto.Msg{T: netproto.TPause, Pause: false})
	for ga.net.paused != "" || gb.net.paused != "" {
		ga.netPoll(time.Now())
		gb.netPoll(time.Now())
		time.Sleep(time.Millisecond)
	}

	// Bob ends the game through the in-game menu; Alice goes on alone.
	bob.openPauseMenu()
	if layout := ui.BuildMenuLayout(nil, bob.menu); !mustButton(t, layout, ui.BtnSaveGame).Disabled || !mustButton(t, layout, ui.BtnRestart).Disabled {
		t.Fatal("save/restart enabled in a network game")
	}
	bob.paused.netBackground()
	bob.triggerMenuButton(ui.BtnEndGame)
	bob.triggerMenuButton(ui.BtnYes)
	if bob.paused != nil || bob.menu.Screen != ui.MenuMain {
		t.Fatalf("bob after End game: %+v", bob.menu)
	}
	deadline = time.Now().Add(5 * time.Second)
	for !strings.Contains(lines(ga), "B\xf6b has exited the game") {
		if time.Now().After(deadline) {
			t.Fatalf("alice's messages %q", lines(ga))
		}
		ga.netPoll(time.Now())
		time.Sleep(time.Millisecond)
	}
	run(ga.sim.Tick()+200, ga)
}

func mustButton(t *testing.T, l ui.MenuLayout, id ui.MenuButtonID) ui.MenuButton {
	t.Helper()
	b, ok := l.Button(id)
	if !ok {
		t.Fatalf("no button %v", id)
	}
	return b
}

// TestNetConnectRefusals: a wrong secret and a plain ws:// to another host
// end on the notice line, not in a session.
func TestNetConnectRefusals(t *testing.T) {
	srv := lobby.New(lobby.Config{Secret: netTestSecret, Logf: t.Logf})
	hs := httptest.NewServer(srv)
	defer hs.Close()
	a := netTestApp(t, hs.URL, "Eve")
	a.cfg.port.Secret = "wrong-secret-wrong-secret"
	a.triggerMenuButton(ui.BtnNetConnect)
	pump(t, "the refusal", func() bool { return !a.menu.Net.Busy }, a)
	if a.net != nil || a.menu.Screen != ui.MenuNetConnect || !strings.Contains(a.menu.Notice, "refused") {
		t.Fatalf("after a wrong secret: %+v %q", a.net, a.menu.Notice)
	}
	a.cfg.port.Server = "ws://lobby.example.org"
	a.triggerMenuButton(ui.BtnNetConnect)
	if a.net != nil || !strings.Contains(a.menu.Notice, "https://") {
		t.Fatalf("plain ws:// to another host: %q", a.menu.Notice)
	}
	if _, err := netclient.Endpoint(a.cfg.port.Server); err == nil {
		t.Fatal("Endpoint accepted it")
	}
}

// drive polls a network game and runs it to target (stepping a pending
// resync as netAdvance does).
func drive(g *game, target int64) {
	g.netPoll(time.Now())
	if g.net.stopped {
		return
	}
	g.net.ls.AdvanceTo(target)
	g.net.ls.StepResync(g.net.you)
	g.net.ls.StepSave(g.net.you)
}

// TestNetworkGameRejoin: Bob's connection drops and his game reconnects
// on its own; later his game dies and a new app rejoins from the session
// list with the ticket in port.json. Both times every peer reloads one
// snapshot and the game goes on in sync.
func TestNetworkGameRejoin(t *testing.T) {
	srv := lobby.New(lobby.Config{Secret: netTestSecret, Logf: t.Logf})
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
	if stored := loadPortSettings(bob.cfg.portPath).Rejoin; stored == nil || stored.Ticket == "" || stored.Slot != gb.net.you {
		t.Fatalf("stored ticket %+v", stored)
	}

	until := func(what string, cond func() bool, gs ...*game) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timeout waiting for %s\nalice:\n%s", what, lines(ga))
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
			drive(g, target) // all at the same tick
		}
		ha, _ := gs[0].sim.StateHash()
		for _, g := range gs[1:] {
			if hb, _ := g.sim.StateHash(); hb != ha {
				t.Fatalf("%s: the peers differ at tick %d", what, target)
			}
		}
	}
	insync("start", ga, gb)

	// The connection drops: Bob's game reconnects by itself.
	gb.net.sess.conn.Close()
	until("the reconnect", func() bool {
		return ga.net.reloads == 1 && gb.net.reloads == 1 && gb.net.redial == nil && ga.net.paused == "" && gb.net.paused == ""
	}, ga, gb)
	if strings.Contains(lines(ga), "Waiting for B\xf6b") {
		t.Fatalf("the waiting notice stayed:\n%s", lines(ga))
	}
	insync("after the reconnect", ga, gb)

	// Bob's game dies; a new app finds the game in the session list.
	gb.net.sess.conn.Close()
	until("the drop", func() bool { return ga.net.paused == "disconnect" }, ga)
	if !strings.Contains(lines(ga), "Waiting for B\xf6b") {
		t.Fatalf("no waiting notice:\n%s", lines(ga))
	}
	cfg := testSessionConfig(t, alice.cfg.dir)
	cfg.portPath = bob.cfg.portPath
	cfg.port = loadPortSettings(cfg.portPath)
	bob2 := &app{cfg: cfg, menu: newMainMenu()}
	bob2.triggerMenuButton(ui.BtnMultiPlayer)
	bob2.triggerMenuButton(ui.BtnNetConnect)
	pump(t, "the session list", func() bool {
		return bob2.menu.Screen == ui.MenuNetSessions && len(bob2.menu.Net.Sessions) == 1
	}, bob2)
	if row := bob2.menu.Net.Sessions[0]; !row.Rejoin {
		t.Fatalf("the started game is not offered for a rejoin: %+v", row)
	}
	bob2.netSessionRow(bob2.menu, 0)
	deadline := time.Now().Add(30 * time.Second)
	for bob2.cur == nil {
		if time.Now().After(deadline) {
			t.Fatalf("no rejoin: %+v", bob2.menu)
		}
		bob2.pollNet()
		drive(ga, 1<<40)
		time.Sleep(time.Millisecond)
	}
	gb2 := bob2.cur
	// Alice may already run on: the resync ends with Bob's loaded.
	if gb2.player != 0 || gb2.net.you != gb.net.you || gb2.sim.Tick() > ga.sim.Tick() || gb2.sim.Tick()%netproto.TurnTicks != 0 {
		t.Fatalf("rejoined as faction %d slot %d at tick %d (alice %d)", gb2.player, gb2.net.you, gb2.sim.Tick(), ga.sim.Tick())
	}
	until("the resumed game", func() bool { return ga.net.reloads == 2 && ga.net.paused == "" }, ga, gb2)
	insync("after the rejoin", ga, gb2)

	// Ending the game clears the ticket.
	bob2.openPauseMenu()
	bob2.triggerMenuButton(ui.BtnEndGame)
	bob2.triggerMenuButton(ui.BtnYes)
	if loadPortSettings(cfg.portPath).Rejoin != nil {
		t.Fatal("the ticket outlived the game")
	}
}

// TestSecretShowToggle: the secret is masked while typed unless Show is
// on; the toggle is off again whenever the edit box opens.
func TestSecretShowToggle(t *testing.T) {
	a := netTestApp(t, "http://127.0.0.1:1", "Eve")
	field := func() string {
		t.Helper()
		l := ui.BuildMenuLayout(nil, a.menu)
		if l.Input == nil {
			t.Fatal("no edit box")
		}
		return l.Input.Text
	}
	a.triggerMenuButton(ui.BtnNetSecret)
	a.menu.Net.EditText = ""
	a.netTyping(a.menu, []rune("abc"), false, false, false)
	if got := field(); got != "***" {
		t.Fatalf("masked field %q", got)
	}
	a.triggerMenuButton(ui.BtnNetShowSecret)
	if got := field(); got != "abc" {
		t.Fatalf("shown field %q", got)
	}
	if _, ok := ui.BuildMenuLayout(nil, a.menu).Button(ui.BtnNetShowSecret); !ok {
		t.Fatal("no toggle")
	}
	a.triggerMenuButton(ui.BtnOK)
	if a.cfg.port.Secret != "abc" {
		t.Fatalf("secret %q", a.cfg.port.Secret)
	}
	a.triggerMenuButton(ui.BtnNetSecret)
	if got := field(); got != "***" {
		t.Fatalf("reopened field %q: the toggle must reset", got)
	}
	a.triggerMenuButton(ui.BtnBack)
	a.triggerMenuButton(ui.BtnNetName)
	if _, ok := ui.BuildMenuLayout(nil, a.menu).Button(ui.BtnNetShowSecret); ok {
		t.Fatal("the name field has a Show toggle")
	}
}

// TestNetworkGameFramePace runs two clients through their frame path
// (netAdvance with syncSim) at different, jittery frame rates: the view
// clocks differ, the simulation must not (an animal's walk frame on the
// display clock once desynced every fresh map). Bob, the non-reference
// player, starts on his own city.
func TestNetworkGameFramePace(t *testing.T) {
	srv := lobby.New(lobby.Config{Secret: netTestSecret, Logf: t.Logf})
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

	x, y, ok := ownStartCell(gb.save, gb.odb, gb.player)
	if !ok {
		t.Fatal("Bob has no city or unit")
	}
	want := *gb
	want.jumpToCell(x, y)
	if gb.camX != want.camX || gb.camY != want.camY || ga.camX == gb.camX && ga.camY == gb.camY {
		t.Fatalf("cameras alice %.0f,%.0f bob %.0f,%.0f, want bob on his start %.0f,%.0f",
			ga.camX, ga.camY, gb.camX, gb.camY, want.camX, want.camY)
	}

	// The server compares the state hashes every 50 turns and pauses with
	// "desync" on a mismatch (the failure the players saw).
	rng := rand.New(rand.NewSource(7))
	deadline := time.Now().Add(120 * time.Second)
	for ga.sim.Tick() < 6000 || gb.sim.Tick() < 6000 {
		if time.Now().After(deadline) {
			t.Fatalf("timeout at ticks %d/%d", ga.sim.Tick(), gb.sim.Tick())
		}
		for i, g := range []*game{ga, gb} {
			dt := 1.0 / 60 * 6 // many ticks per frame on one side,
			if i == 1 {
				dt = (1.0/30 + rng.Float64()*0.06) * 8 // jittery on the other
			}
			g.netAdvance(time.Now(), dt)
			if g.net.stopped || g.net.paused != "" {
				t.Fatalf("faction %d at tick %d: stopped %v paused %q\n%s", g.player, g.sim.Tick(), g.net.stopped, g.net.paused, lines(g))
			}
		}
	}
	target := max(ga.sim.Tick(), gb.sim.Tick()) + 100
	for ga.sim.Tick() < target || gb.sim.Tick() < target {
		if time.Now().After(deadline) {
			t.Fatal("timeout aligning the peers")
		}
		for _, g := range []*game{ga, gb} {
			drive(g, target)
		}
	}
	ha, _ := ga.sim.StateHash()
	hb, _ := gb.sim.StateHash()
	if ha != hb {
		t.Fatalf("the peers differ at tick %d", target)
	}
}

// TestNetMenuActions covers the session screens' remaining actions
// (inventory ui-callbacks Search game name Enter player count Back and the
// nation screen's Back): a guest's Back leaves the room, the host's hands
// the room to the next player.
func TestNetMenuActions(t *testing.T) {
	srv := lobby.New(lobby.Config{Secret: netTestSecret, Logf: t.Logf})
	hs := httptest.NewServer(srv)
	defer hs.Close()
	alice := netTestApp(t, hs.URL, "Alice")
	bob := netTestApp(t, hs.URL, "Bob")
	for _, a := range []*app{alice, bob} {
		a.triggerMenuButton(ui.BtnNetConnect)
	}
	pump(t, "session lists", func() bool {
		return alice.menu.Screen == ui.MenuNetSessions && bob.menu.Screen == ui.MenuNetSessions
	}, alice, bob)

	// Create: the game name's Enter, the player count both ways, Back.
	alice.triggerMenuButton(ui.BtnNetNew)
	alice.triggerMenuButton(ui.BtnNetSessionName)
	alice.menu.Net.EditText = ""
	alice.netTyping(alice.menu, []rune("Duel"), false, true, false)
	if alice.menu.NetEditing() || alice.menu.Net.SessionName != "Duel" {
		t.Fatalf("game name %q", alice.menu.Net.SessionName)
	}
	counts := []int{alice.menu.Net.Players}
	for range 2 {
		alice.triggerMenuButton(ui.BtnNetPlayers)
		counts = append(counts, alice.menu.Net.Players)
	}
	if !slices.Equal(counts, []int{3, 2, 3}) {
		t.Fatalf("player counts %v, want 3 2 3", counts)
	}
	alice.triggerMenuButton(ui.BtnBack)
	if alice.menu.Screen != ui.MenuNetSessions {
		t.Fatalf("create Back: screen %v", alice.menu.Screen)
	}
	alice.triggerMenuButton(ui.BtnNetNew)
	alice.triggerMenuButton(ui.BtnOK)
	pump(t, "alice's room", func() bool { return alice.menu.Screen == ui.MenuNetLobby }, alice)

	// Search finds the new session.
	if len(bob.menu.Net.Sessions) != 0 {
		t.Fatalf("stale list %+v", bob.menu.Net.Sessions)
	}
	bob.triggerMenuButton(ui.BtnNetSearch)
	pump(t, "the search", func() bool { return len(bob.menu.Net.Sessions) == 1 }, bob)
	if s := bob.menu.Net.Sessions[0]; s.Name != "Alice" || s.Max != 3 {
		t.Fatalf("session %+v", s)
	}

	// A guest's Back leaves the room.
	bob.netSessionRow(bob.menu, 0)
	pump(t, "bob in the room", func() bool { return len(alice.menu.Net.Lobby.Slots) == 2 }, alice, bob)
	bob.triggerMenuButton(ui.BtnBack)
	pump(t, "bob gone", func() bool {
		return len(alice.menu.Net.Lobby.Slots) == 1 && bob.menu.Screen == ui.MenuNetSessions
	}, alice, bob)

	// The host's Back hands the room to the remaining player.
	pump(t, "the list again", func() bool { return len(bob.menu.Net.Sessions) == 1 }, bob)
	bob.netSessionRow(bob.menu, 0)
	pump(t, "bob back in", func() bool { return len(alice.menu.Net.Lobby.Slots) == 2 }, alice, bob)
	if bob.menu.Net.Lobby.Host {
		t.Fatal("bob is host too early")
	}
	alice.triggerMenuButton(ui.BtnBack)
	pump(t, "bob hosts", func() bool {
		return bob.menu.Net.Lobby.Host && len(bob.menu.Net.Lobby.Slots) == 1 && alice.menu.Screen == ui.MenuNetSessions
	}, alice, bob)
}
