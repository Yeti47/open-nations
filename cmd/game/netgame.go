package main

// A running network game: the lockstep driver between the relay and the
// World, the server's notices, the F1-F4 chat line and the Pause key.

import (
	"fmt"
	"log"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

const (
	chatLineMax  = 0x28 // 40 characters
	chatAll      = 3    //  for F4
	chatShowMS   = 4000 // The original
	leftShowMS   = 5000 // The original system message 5: DV.tdb 194 for 5000 ms
	textLeft     = 194  // "Player %s has exited the game!"
	catchUpTicks = 12   // a backlog beyond this runs at double pace
)

// chatPrompts are the chat line's
// prompt per F1..F4.
var chatPrompts = [4]struct {
	id       uint32
	fallback string
}{{201, "Message for Amazons:"}, {244, "Message for Pimmons:"}, {245, "Message for Sajkhi:"}, {246, "Message for all players:"}}

// issuedResult is what game.issue returns in a network game: the command
// is on its way, its result comes when the turn runs (as for the
// original's clients, whose events run on the host).
const issuedResult = 1

// netGame is the network part of a running game.
type netGame struct {
	sess   *netSession
	ls     *netclient.Lockstep
	humans []netproto.Human
	you    int // own slot
	host   int // the host's slot (speed, idle turns)
	// paused is the server's pause reason ("" while running); stopped
	// a game that cannot go on (desync, connection lost).
	paused  string
	stopped bool
	// The chat line (open target 0..3, the text).
	chatOpen bool
	chatTo   int
	chatText string

	// Rejoin (B.7): the session's settings, the snapshot's game data, the
	// reconnect in progress, the waiting notices per dropped slot and
	// leaving (an intentional leave never reconnects).
	cfg     *sessionConfig
	env     sim.SnapshotEnv
	redial  *redial
	waiting map[int]string
	leaving bool
	reloads int // resyncs taken (diagnostics, tests)
	// notice is a save's outcome for the in-game menu, if it is open
	// (B.11).
	notice string
}

func (n *netGame) isHost() bool { return n.you == n.host }

// humanName is a slot's player name in the original's bytes.
func (n *netGame) humanName(slot int) string {
	for _, h := range n.humans {
		if h.Slot == slot {
			return netproto.UTF8ToLatin1(h.Name)
		}
	}
	return "?"
}

// startNetGame is the start record (the port's 0x51): every peer builds
// the same World and reports loaded.
func (a *app) startNetGame(m netproto.Msg) {
	s := a.net
	fail := func(err error) {
		log.Printf("net: start: %v", err)
		s.close(true)
		a.net = nil
		a.openNetConnect()
		a.menuNotice(a.menu, i18n.StartFailed, nil)
	}
	if a.cfg == nil || s.lobby == nil || m.Options == nil {
		fail(fmt.Errorf("start without a lobby"))
		return
	}
	you, faction := s.lobby.You, -1
	humans := make([]int32, 0, len(m.Humans))
	for _, h := range m.Humans {
		humans = append(humans, int32(h.Faction))
		if h.Slot == you {
			faction = h.Faction
		}
	}
	if faction < 0 || faction >= len(factionNames) {
		fail(fmt.Errorf("no faction for slot %d", you))
		return
	}
	g, err := a.cfg.startNetMission(m, faction, humans)
	if err != nil {
		fail(err)
		return
	}
	env, _, err := a.cfg.snapshotEnv(m.Reference)
	if err != nil {
		fail(err)
		return
	}
	n := &netGame{sess: s, humans: m.Humans, you: you, host: s.lobby.Host, cfg: a.cfg, env: env}
	n.ls = netclient.NewLockstep(g.sim, s.conn, m.TurnTicks, m.Delay)
	a.cfg.setTicket(&rejoinTicket{Server: a.cfg.port.Server, Lobby: s.lobby.Lobby, Slot: you, Ticket: m.Ticket})
	n.ls.OnApply = g.netApplied
	g.net = n
	s.send(netproto.Msg{T: netproto.TLoaded})
	a.net = nil // the game owns the connection now
	a.cur, a.paused, a.menu, a.ui = g, nil, nil, g.uiRenderer
	log.Printf("net: game started: faction %d of %d humans, reference %d, seed %d", faction, len(humans), m.Reference, m.Seed)
}

// startNetMission is missionWorld with the start record: Infinite.mdb's
// record of the reference faction, the server's seeds and options.
func (c *sessionConfig) startNetMission(m netproto.Msg, faction int, humans []int32) (*game, error) {
	o := m.Options
	c.ensureTables()
	w, mdb, err := missionWorld(c.dir, c.tables, c.glob, 4, uint32(m.Reference), missionFlags{
		seed: int(m.Seed), tech: o.Tech, wealth: o.Wealth, density: o.Density, mapSize: int(o.MapSize), noAutosave: true,
		net: &netMissionStart{clusterSeed: m.ClusterSeed, humans: humans, reference: int32(m.Reference)},
	})
	if err != nil {
		return nil, err
	}
	g, err := c.newGame(w.Savegame(), w, faction, factionNames[faction])
	if err != nil {
		return nil, err
	}
	g.campaign, g.missionID, g.missionCount = 4, uint32(m.Reference), len(mdb.Records)
	return g, nil
}

// netApplied sees every command when its turn runs: the player's own
// orders refresh the build list and the open panel, as the direct call
// did in single player.
func (g *game) netApplied(c sim.Command, result int32) {
	if int(c.Player) != g.player {
		return
	}
	switch c.Op {
	case sim.CmdPlace, sim.CmdFoundCity:
		g.refreshBuildItems()
	case sim.CmdIdleTurn, sim.CmdMove, sim.CmdTarget:
		return
	}
	g.refreshPanel(int32(g.player))
}

// netPoll takes the released turns and the server's messages.
func (g *game) netPoll(now time.Time) {
	n := g.net
	if n == nil {
		return
	}
	if n.redial != nil {
		g.netRedial(now)
	}
	if n.sess.conn == nil {
		return
	}
	c := n.sess.conn
	for {
		select {
		case t, ok := <-c.Turns:
			if !ok {
				g.netLost()
				return
			}
			n.ls.Released(t)
			continue
		default:
		}
		break
	}
	for {
		select {
		case m, ok := <-c.Msgs:
			if !ok {
				g.netLost()
				return
			}
			g.netMessage(m, now)
			if n.sess.conn != c {
				return // the game ended or lost its connection
			}
			continue
		default:
		}
		break
	}
	for {
		select {
		case s, ok := <-c.Snaps:
			if !ok {
				g.netLost()
				return
			}
			g.netReload(s)
			continue
		default:
		}
		break
	}
	if err := n.ls.Err(); err != nil {
		log.Printf("net: %v", err)
		g.netLost()
	}
}

// netLost is a connection that ended: with a ticket the game reconnects
// (B.7), else it stops.
func (g *game) netLost() {
	n := g.net
	if n.stopped {
		return
	}
	if c := n.sess.conn; c != nil {
		log.Printf("net: connection ended: %v", c.Err())
	}
	n.sess.close(false)
	if n.redial != nil || g.netReconnect(time.Now()) {
		return
	}
	g.netStop(i18n.NetLost)
}

func (g *game) netMessage(m netproto.Msg, now time.Time) {
	n := g.net
	clock := g.msgClock(now)
	lang := g.uiRenderer.TextLang()
	switch m.T {
	case netproto.TChat:
		// The original message 0x109: the text for 4000 ms with Sfx 67.
		// The sender's own line is not echoed (DirectPlay delivers chat to
		// the others only).
		if m.From == n.you {
			return
		}
		g.messages.PostText(fmt.Sprintf("%s: %s", n.humanName(m.From), netproto.UTF8ToLatin1(m.Text)), clock+chatShowMS)
		g.audio.effect(chatSound)
	case netproto.TLeft:
		n.host = m.Host
		if m.Slot == n.you {
			return
		}
		g.netUnwait(m.Slot)
		if m.Reason == netproto.ReasonAI {
			g.messages.PostText(fmt.Sprintf(i18n.Text(lang, i18n.NetTakenOver), n.humanName(m.Slot)), clock+leftShowMS)
			return
		}
		// System message 5: DV.tdb 194 for 5000 ms.
		g.messages.PostText(cFormat(g.label(textLeft, "Player %s has exited the game!"), n.humanName(m.Slot)), clock+leftShowMS)
	case netproto.TPaused:
		n.paused = m.Reason
		switch m.Reason {
		case netproto.ReasonPlayer:
			g.messages.PostText(g.label(textPaused, "One player has activated the pause mode!"), ui.NeverExpires)
		case netproto.ReasonDesync:
			g.netStop(i18n.NetDesync)
		case netproto.ReasonDisconnect:
			if m.From != n.you {
				g.netUnwait(m.From)
				text := fmt.Sprintf(i18n.Text(lang, i18n.NetWaiting), n.humanName(m.From), m.Grace)
				if n.waiting == nil {
					n.waiting = map[int]string{}
				}
				n.waiting[m.From] = text
				g.messages.PostText(text, ui.NeverExpires)
			}
		default:
			g.messages.PostText(i18n.Text(lang, i18n.NetDropped), ui.NeverExpires)
		}
	case netproto.TResync:
		n.ls.Resync(m)
	case netproto.TSave:
		n.ls.Save(m)
	case netproto.TSaved:
		g.netSaved(m, clock)
	case netproto.TResumed:
		n.paused = ""
		for slot := range n.waiting {
			g.netUnwait(slot)
		}
		g.messages.RemoveText(g.label(textPaused, "One player has activated the pause mode!"))
		g.messages.PostText(g.label(textContinue, "Continue!"), clock+5000)
	case netproto.TWelcome:
		// A reconnect's new connection: ask for the seat back.
		if t := n.cfg.port.Rejoin; n.redial != nil && t != nil {
			n.sess.send(netproto.Msg{T: netproto.TRejoin, Lobby: t.Lobby, Slot: t.Slot, Ticket: t.Ticket})
		}
	case netproto.TDesync:
		log.Printf("net: desync at turn %d", m.Turn)
	case netproto.TError:
		log.Printf("net: server error %s: %s", m.Code, m.Text)
		switch m.Code {
		case netproto.ErrBusy, netproto.ErrFull, netproto.ErrNoStorage:
			g.netSaved(netproto.Msg{Fail: true}, clock) // a refused save (B.11)
		}
		if n.redial != nil && (m.Code == netproto.ErrRejoin || m.Code == netproto.ErrNotFound || m.Code == netproto.ErrMismatch) {
			g.netGiveUp()
		}
	}
}

// netUnwait removes a slot's waiting notice.
func (g *game) netUnwait(slot int) {
	if text, ok := g.net.waiting[slot]; ok {
		g.messages.RemoveText(text)
		delete(g.net.waiting, slot)
	}
}

// netAdvance runs the World under the driver's tick limit; a backlog of
// released ticks (a slow frame, a dragged window) runs at double pace so
// this peer does not hold the others back.
func (g *game) netAdvance(now time.Time, dt float64) {
	g.netPoll(now)
	n := g.net
	if n.stopped {
		return
	}
	if n.ls.Backlog() > catchUpTicks {
		dt *= 2
	}
	g.sim.Update(dt)
	n.ls.StepResync(n.you)
	n.ls.StepSave(n.you)
	g.syncSim()
	if tick := g.sim.GameTicks(); tick != g.minimapTick {
		g.minimapTick = tick
		g.minimapDirty = true
	}
}

// netBackground keeps a network game running behind the in-game menu:
// the others wait for this peer's turns otherwise.
func (g *game) netBackground() {
	now := time.Now()
	dt := 1.0 / 60
	if !g.lastUpdate.IsZero() {
		dt = min(max(now.Sub(g.lastUpdate).Seconds(), 0), 0.1)
	}
	g.lastUpdate = now
	g.messages.Expire(g.msgClock(now))
	g.netAdvance(now, dt)
}

// netKeys are the network game's own keys: F1-F4 open the chat line
// (keydown 0x70..0x73 with), Pause pauses every player through the
// server.
func (g *game) netKeys() {
	n := g.net
	for k, key := range []ebiten.Key{ebiten.KeyF1, ebiten.KeyF2, ebiten.KeyF3, ebiten.KeyF4} {
		if inpututil.IsKeyJustPressed(key) {
			n.chatOpen, n.chatTo, n.chatText = true, k, ""
			return
		}
	}
	if keyPauseReleased() && !n.stopped {
		n.sess.send(netproto.Msg{T: netproto.TPause, Pause: n.paused != netproto.ReasonPlayer})
	}
}

// netChatInput is the open chat line: characters up to 40, Backspace,
// and Enter, which sends a non-empty line (F1-F3 to that nation's
// player; F4 to all) and closes it. Key bindings are off meanwhile
// (keyup 0x101 returns at once).
func (g *game) netChatInput() {
	g.runesBuf = ebiten.AppendInputChars(g.runesBuf[:0])
	g.netChatType(g.runesBuf, inpututil.IsKeyJustPressed(ebiten.KeyBackspace),
		inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter))
}

func (g *game) netChatType(runes []rune, backspace, enter bool) {
	n := g.net
	n.chatText = appendTyped(n.chatText, runes, chatLineMax)
	if backspace && n.chatText != "" {
		n.chatText = n.chatText[:len(n.chatText)-1]
	}
	if !enter {
		return
	}
	n.chatOpen = false
	text := n.chatText
	n.chatText = ""
	if text == "" {
		return
	}
	to := -1
	if n.chatTo != chatAll {
		to = -2
		for _, h := range n.humans {
			if h.Faction == n.chatTo {
				to = h.Slot
			}
		}
		if to < 0 {
			return // no player of that nation
		}
	}
	n.sess.send(netproto.Msg{T: netproto.TChat, To: to, Text: netproto.Latin1ToUTF8(text)})
}

// netChatLine is the HUD's chat line: prompt, text and the "_" caret
// (0x5F).
func (g *game) netChatLine() string {
	n := g.net
	if n == nil || !n.chatOpen {
		return ""
	}
	p := chatPrompts[n.chatTo]
	return g.label(p.id, p.fallback) + n.chatText + "_"
}

// netLeave ends this player's part in the game on purpose: the others go
// on without a pause (B.7).
func (g *game) netLeave() {
	if g.net == nil {
		return
	}
	n := g.net
	n.leaving = true
	if r := n.redial; r != nil && r.cancel != nil {
		r.cancel()
	}
	n.redial = nil
	n.sess.close(true)
	n.stopped = true
	n.cfg.setTicket(nil)
}
