package main

// The multiplayer front end: the port's connection, session list, new
// session and lobby screens in place of the original's DirectPlay screens
// (A.4). The connection runs from the Multi-player button to the end of
// the network game; the game part is netgame.go.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/clipboard"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/ui"
)

const (
	// chatSound is Sfx 67: a chat line in the game and sessions
	// found.
	chatSound = 67
	// playerListSound is Sfx 43: a lobby player joined, picked a nation
	// or left.
	playerListSound = selectSound

	dialTimeout  = 10 * time.Second
	netServerMax = 200 // bytes of the typed server address and secret
)

// netSession is the connection to the relay server.
type netSession struct {
	conn    *netclient.Conn
	dialing chan dialResult
	cancel  context.CancelFunc
	// lobby is the last lobby state (nil outside a lobby); sessions the
	// last session list.
	lobby    *netproto.Msg
	sessions []ui.NetSession
	// dial is the connection function (tests replace it).
	dial func(ctx context.Context, server, secret string) (*netclient.Conn, error)
	// rejoin is the start record of a game being rejoined from the
	// session list (or resumed from a save), until its snapshot arrives
	// (B.7, B.11).
	rejoin *netproto.Msg

	// Server-side saves (B.11): the server keeps saves (welcome), the
	// last saves list, and a resumed game's open seat being claimed
	// (faction, lobby; no lobby: none).
	storage    bool
	saves      []netproto.SaveInfo
	claim      int
	claimLobby string
}

type dialResult struct {
	conn   *netclient.Conn
	digest string
	err    error
}

// netDigest is hello's game data check: the pinned gameplay digest (equal
// for every language) and the art the simulation decides on. The content
// packs' sim digest and the sim-affecting enhancements are appended only
// when not empty, so the vanilla digest is unchanged.
func netDigest(dataDir, packs, enh string) (string, error) {
	art, err := engine.SimArtDigest(dataDir)
	if err != nil {
		return "", err
	}
	d := assets.GameplaySHA256 + "+" + art
	if packs != "" {
		d += "+packs:" + packs // [enhancement] content_packs
	}
	if enh != "" {
		d += "+enh:" + enh
	}
	return d, nil
}

func (s *netSession) send(m netproto.Msg) {
	if s == nil || s.conn == nil {
		return
	}
	if err := s.conn.Send(m); err != nil {
		log.Printf("net: send %s: %v", m.T, err)
	}
}

// close ends the connection; leave tells the server first (a player who
// leaves a running game on purpose is gone for good, B.7).
func (s *netSession) close(leave bool) {
	if s == nil {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	if c := s.conn; c != nil {
		if leave {
			s.send(netproto.Msg{T: netproto.TLeave})
		}
		go c.Close() // the close handshake must not stall a frame
	}
	s.conn = nil
}

// netState is the connect screen's view of the stored settings.
func (a *app) netState(st *ui.MenuState) {
	if a.cfg == nil {
		return
	}
	st.Net.Server, st.Net.SecretSet, st.Net.Name = a.cfg.port.Server, a.cfg.port.Secret != "", a.cfg.port.Name
}

// openNetConnect is the Multi-player button: server, secret and name,
// then Next (DV.tdb 92).
func (a *app) openNetConnect() {
	st := &ui.MenuState{Screen: ui.MenuNetConnect, ReturnScreen: ui.MenuMain, HoverRow: -1}
	a.netState(st)
	a.menu = st
}

func (a *app) openNetSessions() {
	st := &ui.MenuState{Screen: ui.MenuNetSessions, HoverRow: -1, SaveSelected: -1}
	if a.net != nil {
		st.Net.Sessions, st.Net.Storage = a.net.sessions, a.net.storage
	}
	a.menu = st
}

// openNetCreate is New Session (DV.tdb 108): name, player count and the
// Never-ending game's world parameters (defaults).
func (a *app) openNetCreate() {
	name := ""
	if a.cfg != nil {
		name = a.cfg.port.Name
	}
	a.menu = &ui.MenuState{Screen: ui.MenuNetCreate, HoverRow: -1, InfSize: 8, InfDensity: 2,
		Net: ui.NetMenu{SessionName: name, Players: netproto.MaxPlayers}}
}

// netEdit opens the INPUT1 box on a text row.
func (a *app) netEdit(st *ui.MenuState, field ui.MenuButtonID) {
	text := ""
	if a.cfg != nil {
		switch field {
		case ui.BtnNetServer:
			text = a.cfg.port.Server
		case ui.BtnNetSecret:
			text = a.cfg.port.Secret
		case ui.BtnNetName:
			text = a.cfg.port.Name
		}
	}
	if field == ui.BtnNetSessionName {
		text = st.Net.SessionName
	}
	st.Net.EditField, st.Net.EditText, st.Net.ShowSecret = field, text, false
}

func netEditLimit(field ui.MenuButtonID) int {
	switch field {
	case ui.BtnNetServer, ui.BtnNetSecret:
		return netServerMax
	case ui.BtnNetSaveName:
		return netproto.MaxSaveName
	}
	return netproto.MaxName
}

// netCommitEdit stores the edited text; the connect screen's fields go
// to port.json.
func (a *app) netCommitEdit(st *ui.MenuState) {
	text := strings.TrimSpace(st.Net.EditText)
	field := st.Net.EditField
	st.Net.EditField, st.Net.EditText, st.Net.ShowSecret = ui.BtnNone, "", false
	if field == ui.BtnNetSessionName {
		st.Net.SessionName = text
		return
	}
	if field == ui.BtnNetSaveName {
		a.netSaveCommit(text)
		return
	}
	if a.cfg == nil {
		return
	}
	switch field {
	case ui.BtnNetServer:
		a.cfg.port.Server = text
	case ui.BtnNetSecret:
		a.cfg.port.Secret = text
	case ui.BtnNetName:
		a.cfg.port.Name = text
	}
	a.netState(st)
	if err := savePortSettings(a.cfg.portPath, a.cfg.port); err != nil {
		a.menuNotice(st, i18n.NetNotSaved, err)
	}
}

// netConnect is Next: dial in the background (connection, replaced) with
// the stored server and secret.
func (a *app) netConnect(st *ui.MenuState) {
	if a.cfg == nil || st.Net.Busy {
		return
	}
	if err := a.cfg.packsReady(); err != nil { // [enhancement] content_packs
		a.menuNotice(st, i18n.PacksRefused, err)
		return
	}
	p := a.cfg.port
	switch {
	case p.Name == "":
		a.menuNotice(st, i18n.NetNeedName, nil)
		return
	case p.Server == "" || p.Secret == "":
		a.menuNotice(st, i18n.NetNeedServer, nil)
		return
	}
	if _, err := netclient.Endpoint(p.Server); err != nil {
		a.menuNotice(st, i18n.NetInsecure, err) // plain ws:// to another host, or no usable address
		return
	}
	s := a.net
	if s == nil {
		s = &netSession{dial: netclient.Dial}
		a.net = s
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	s.cancel = cancel
	s.dialing = make(chan dialResult, 1)
	ch, dial, dir, packs, enh := s.dialing, s.dial, a.cfg.dir, a.cfg.packDigest(), a.cfg.enh.SimDigest()
	go func() {
		digest, err := netDigest(dir, packs, enh)
		if err != nil {
			ch <- dialResult{err: err}
			return
		}
		c, err := dial(ctx, p.Server, p.Secret)
		ch <- dialResult{conn: c, digest: digest, err: err}
	}()
	st.Net.Busy = true
	st.Notice = i18n.Text(a.ui.TextLang(), i18n.NetConnecting)
}

// netDialed takes the dial's result: hello, or the reason on the notice
// line.
func (a *app) netDialed(r dialResult) {
	st := a.menu
	s := a.net
	if st != nil {
		st.Net.Busy = false
		st.Notice = ""
	}
	if r.err != nil {
		a.net = nil
		switch {
		case errors.Is(r.err, netclient.ErrRefused), errors.Is(r.err, netclient.ErrBlocked):
			a.menuNotice(st, i18n.NetRefused, r.err)
		case errors.Is(r.err, netclient.ErrInsecure):
			a.menuNotice(st, i18n.NetInsecure, r.err)
		default:
			log.Printf("net: connect: %v", r.err)
			if st != nil {
				st.Notice = a.ui.Label(99, "Connection could not be established!")
			}
		}
		return
	}
	s.conn = r.conn
	s.send(netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: netclient.BuildID(),
		Digest: r.digest, Packs: a.cfg.packHello(), Name: netproto.Latin1ToUTF8(a.cfg.port.Name)})
}

// netLost is the connection's end outside a game.
func (a *app) netLost() {
	if s := a.net; s != nil && s.conn != nil {
		log.Printf("net: connection ended: %v", s.conn.Err())
		s.close(false)
	}
	a.net = nil
	a.openNetConnect()
	a.menuNotice(a.menu, i18n.NetLost, nil)
}

// pollNet handles the connection's messages while a menu is open.
func (a *app) pollNet() {
	s := a.net
	if s == nil {
		return
	}
	if s.dialing != nil {
		select {
		case r := <-s.dialing:
			s.dialing = nil
			a.netDialed(r)
		default:
		}
		return
	}
	if s.conn == nil {
		return
	}
	if s.rejoin != nil {
		select {
		case snap, ok := <-s.conn.Snaps:
			if ok {
				a.finishNetRejoin(snap)
				return
			}
		default:
		}
	}
	for {
		select {
		case m, ok := <-s.conn.Msgs:
			if !ok {
				a.netLost()
				return
			}
			a.netMessage(m)
			if a.net != s || a.cur != nil {
				return // the session ended or the game started
			}
		default:
			return
		}
	}
}

func (a *app) netMessage(m netproto.Msg) {
	s := a.net
	switch m.T {
	case netproto.TWelcome:
		s.storage = m.Storage
		s.send(netproto.Msg{T: netproto.TList})
		a.openNetSessions()
	case netproto.TSaveList:
		a.netSaveList(m.Saves)
	case netproto.TLobbies:
		s.sessions = s.sessions[:0]
		for _, l := range m.Lobbies {
			row := ui.NetSession{ID: l.ID, Name: netproto.UTF8ToLatin1(l.Name), Players: l.Players, Max: l.Max, OpenFaction: -1}
			switch {
			case a.netRejoinable(l):
				row.Rejoin, row.RejoinLabel = true, i18n.Text(a.ui.TextLang(), i18n.NetRejoin)
			case l.Started && len(l.Open) > 0:
				row.OpenFaction, row.RejoinLabel = l.Open[0], i18n.Text(a.ui.TextLang(), i18n.NetOpenSeat)
			case l.Started || l.Players >= l.Max:
				continue
			}
			s.sessions = append(s.sessions, row)
		}
		if a.menu != nil && a.menu.Screen == ui.MenuNetSessions {
			a.menu.Net.Sessions, a.menu.Net.Busy = s.sessions, false
			if len(s.sessions) > 0 && a.cfg != nil {
				a.cfg.audio.effect(chatSound) // sessions found
			}
		}
	case netproto.TLobby:
		a.netLobby(m)
	case netproto.TChat:
		if a.menu != nil && a.menu.Screen == ui.MenuNetLobby {
			// The lobby's chat goes into the text list only (with set:,
			// no sound).
			a.netLog(fmt.Sprintf("%s: %s", a.netSlotName(m.From), netproto.UTF8ToLatin1(m.Text)))
		}
	case netproto.TError:
		a.netError(m)
	case netproto.TStart:
		if m.Rejoin || m.Resume != nil {
			a.netSeat(m)
			a.startNetRejoin(m)
		} else {
			a.startNetGame(m)
		}
	}
}

func (a *app) netSlotName(slot int) string {
	if s := a.net; s != nil && s.lobby != nil {
		for _, sl := range s.lobby.Slots {
			if sl.Slot == slot {
				return netproto.UTF8ToLatin1(sl.Name)
			}
		}
	}
	return "?"
}

func (a *app) netLog(line string) {
	if a.menu == nil {
		return
	}
	a.menu.Net.Log = append(a.menu.Net.Log, line)
	a.menu.BriefingScroll = 1 << 20 // follow the end (the layout clamps it)
}

// cFormat fills the original's %s / %d placeholders in order.
func cFormat(format string, args ...string) string {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] == '%' && i+1 < len(format) && (format[i+1] == 's' || format[i+1] == 'd') && len(args) > 0 {
			b.WriteString(args[0])
			args = args[1:]
			i++
			continue
		}
		b.WriteByte(format[i])
	}
	return b.String()
}

// netLobby shows a lobby state. Like the original it compares every seat
// with the last copy: a new nation is DV.tdb 119 "Player %s selects %s
// and enters game.", a seat that emptied DV.tdb 120 "Player %s exits
// game", both with Sfx 43.
func (a *app) netLobby(m netproto.Msg) {
	s := a.net
	prev := s.lobby
	s.lobby = &m
	if a.menu == nil || a.menu.Screen != ui.MenuNetLobby || prev == nil {
		a.menu = &ui.MenuState{Screen: ui.MenuNetLobby, HoverRow: -1}
		prev = &netproto.Msg{}
	}
	st := a.menu
	tdb := func(id uint32, fallback string) string { return a.ui.Label(id, fallback) }
	changed := false
	for _, sl := range m.Slots {
		old, ok := findSlot(prev.Slots, sl.Slot)
		if sl.Faction >= 0 && (!ok || old.Faction != sl.Faction || old.Name != sl.Name) {
			a.netLog(cFormat(tdb(119, "Player %s selects %s and enters game."), netproto.UTF8ToLatin1(sl.Name), ui.NetFactionName(tdb, sl.Faction)))
			changed = true
		}
	}
	for _, old := range prev.Slots {
		if sl, ok := findSlot(m.Slots, old.Slot); !ok || sl.Name != old.Name {
			a.netLog(cFormat(tdb(120, "Player %s exits game"), netproto.UTF8ToLatin1(old.Name)))
			changed = true
		}
	}
	if changed && a.cfg != nil {
		a.cfg.audio.effect(playerListSound)
	}
	lb := ui.NetLobby{Name: netproto.UTF8ToLatin1(m.Name), Max: m.Max, Faction: -1, Host: m.You == m.Host}
	if o := m.Options; o != nil {
		lb.Size, lb.Density, lb.Tech, lb.Wealth = int(o.MapSize), o.Density, o.Tech, o.Wealth
	}
	ready, factions := 0, map[int]bool{}
	for _, sl := range m.Slots {
		lb.Slots = append(lb.Slots, ui.NetSlot{Name: netproto.UTF8ToLatin1(sl.Name), Faction: sl.Faction, Ready: sl.Ready,
			Host: sl.Slot == m.Host, You: sl.Slot == m.You})
		if sl.Slot == m.You {
			lb.Faction, lb.Ready = sl.Faction, sl.Ready
		}
		if sl.Ready && sl.Faction >= 0 && !factions[sl.Faction] {
			ready++
			factions[sl.Faction] = true
		}
	}
	lb.CanStart = lb.Host && len(m.Slots) >= netproto.MinPlayers && ready == len(m.Slots)
	if r := m.Resume; r != nil {
		lb.Resume = &ui.NetResume{Save: netproto.UTF8ToLatin1(r.Save)}
		for _, f := range r.AI {
			if f >= 0 && f < 3 {
				lb.Resume.AI[f] = true
			}
		}
		lang := a.ui.TextLang()
		for _, h := range r.Humans {
			lb.Resume.Factions = append(lb.Resume.Factions, h.Faction)
			if h.Faction < 0 || h.Faction > 2 {
				continue
			}
			k := i18n.NetSeatWait
			if lb.Resume.AI[h.Faction] {
				k = i18n.NetSeatAI
			}
			who := ui.NetFactionName(tdb, h.Faction) + " (" + netproto.UTF8ToLatin1(h.Name) + ")"
			lb.Resume.SeatLabels[h.Faction] = fmt.Sprintf(i18n.Text(lang, k), who)
		}
	}
	st.Net.Lobby = lb
}

func findSlot(slots []netproto.Slot, slot int) (netproto.Slot, bool) {
	for _, s := range slots {
		if s.Slot == slot {
			return s, true
		}
	}
	return netproto.Slot{}, false
}

// netError shows a refused request.
func (a *app) netError(m netproto.Msg) {
	log.Printf("net: server error %s: %s", m.Code, m.Text)
	st := a.menu
	if st == nil {
		return
	}
	st.Net.Busy = false
	switch m.Code {
	case netproto.ErrMismatch:
		if len(m.Packs) > 0 || len(a.cfg.packHello()) > 0 {
			// [enhancement] content_packs: name the session's packs.
			packs := "-"
			if len(m.Packs) > 0 {
				packs = netproto.UTF8ToLatin1(strings.Join(m.Packs, ", "))
			}
			st.Notice = i18n.Text(a.ui.TextLang(), i18n.NetMismatchPacks) + ": " + packs
		} else {
			a.menuNotice(st, i18n.NetMismatch, nil)
		}
	case netproto.ErrFull:
		a.menuNotice(st, i18n.NetFull, nil)
	case netproto.ErrStarted:
		a.menuNotice(st, i18n.NetStarted, nil)
	case netproto.ErrNotFound:
		st.Notice = a.ui.Label(103, "Not able to enter session!")
	case netproto.ErrRejoin:
		if a.net.claimLobby != "" {
			a.net.claimLobby = "" // a free seat someone else took (B.11): the stored ticket is another game's
		} else {
			a.cfg.setTicket(nil) // the seat is gone (taken over, or the game ended)
		}
		a.menuNotice(st, i18n.NetRejoinRefused, nil)
	}
	if st.Screen == ui.MenuNetSessions {
		a.net.send(netproto.Msg{T: netproto.TList}) // the list is stale
	}
}

// netButton handles the multiplayer screens' buttons; false leaves the
// button to the shared switch.
func (a *app) netButton(st *ui.MenuState, btn ui.MenuButtonID) bool {
	s := a.net
	if st.Screen == ui.MenuNetSave {
		return a.netSaveButton(st, btn)
	}
	if st.NetEditing() {
		switch btn {
		case ui.BtnOK:
			a.netCommitEdit(st)
		case ui.BtnBack:
			st.Net.EditField, st.Net.EditText, st.Net.ShowSecret = ui.BtnNone, "", false
		case ui.BtnNetShowSecret:
			st.Net.ShowSecret = !st.Net.ShowSecret
		case ui.BtnNetPaste:
			a.netPaste(st)
		}
		return true
	}
	switch st.Screen {
	case ui.MenuNetConnect:
		switch btn {
		case ui.BtnNetServer, ui.BtnNetSecret, ui.BtnNetName:
			a.netEdit(st, btn)
		case ui.BtnNetConnect:
			a.netConnect(st)
		case ui.BtnBack:
			a.net.close(false)
			a.net = nil
			a.menu = newMainMenu()
		default:
			return false
		}
	case ui.MenuNetSaves:
		switch btn {
		case ui.BtnNetLoad:
			if i := st.SaveSelected; i >= 0 && i < len(st.Net.Saves) {
				s.send(netproto.Msg{T: netproto.TCreate, Save: st.Net.Saves[i].ID})
				st.Net.Busy = true
			}
		case ui.BtnNetDelete:
			if i := st.SaveSelected; i >= 0 && i < len(st.Net.Saves) {
				a.menu = &ui.MenuState{Screen: ui.MenuConfirm, ReturnScreen: ui.MenuNetSaves,
					ConfirmAction: ui.ConfirmNetDeleteSave, HoverRow: -1, Net: ui.NetMenu{SaveID: st.Net.Saves[i].ID}}
			}
		case ui.BtnBack:
			a.openNetSessions()
			s.send(netproto.Msg{T: netproto.TList})
		default:
			return false
		}
	case ui.MenuNetSessions:
		switch btn {
		case ui.BtnNetSearch:
			s.send(netproto.Msg{T: netproto.TList})
		case ui.BtnNetSaves:
			a.openNetSaves()
		case ui.BtnNetNew:
			a.openNetCreate()
		case ui.BtnBack:
			a.net.close(false)
			a.net = nil
			a.openNetConnect()
		default:
			return false
		}
	case ui.MenuNetCreate:
		switch btn {
		case ui.BtnNetSessionName:
			a.netEdit(st, btn)
		case ui.BtnNetPlayers:
			st.Net.Players++
			if st.Net.Players > netproto.MaxPlayers {
				st.Net.Players = netproto.MinPlayers
			}
		case ui.BtnOK:
			name := st.Net.SessionName
			if name == "" && a.cfg != nil {
				name = a.cfg.port.Name
			}
			s.send(netproto.Msg{T: netproto.TCreate, Name: netproto.Latin1ToUTF8(name), Max: st.Net.Players,
				Options: &netproto.Options{MapSize: uint32(st.InfSize), Tech: st.InfTech, Wealth: st.InfWealth, Density: st.InfDensity}})
			st.Net.Busy = true
		case ui.BtnBack:
			a.openNetSessions()
			s.send(netproto.Msg{T: netproto.TList})
		default:
			return false // the world parameters' shared buttons
		}
	case ui.MenuNetLobby:
		switch btn {
		case ui.BtnNetFaction0, ui.BtnNetFaction1, ui.BtnNetFaction2:
			s.send(netproto.Msg{T: netproto.TFaction, Faction: int(btn - ui.BtnNetFaction0)})
		case ui.BtnNetSeat0, ui.BtnNetSeat1, ui.BtnNetSeat2:
			if r := st.Net.Lobby.Resume; r != nil {
				f := int(btn - ui.BtnNetSeat0)
				s.send(netproto.Msg{T: netproto.TSeat, Faction: f, AI: !r.AI[f]})
			}
		case ui.BtnNetReady:
			s.send(netproto.Msg{T: netproto.TReady, Ready: !st.Net.Lobby.Ready})
		case ui.BtnNetStart:
			s.send(netproto.Msg{T: netproto.TStart})
		case ui.BtnBack:
			s.send(netproto.Msg{T: netproto.TLeave})
			s.lobby = nil
			a.openNetSessions()
			s.send(netproto.Msg{T: netproto.TList})
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// netSessionRow is a session list click: join it.
func (a *app) netSessionRow(st *ui.MenuState, row int) {
	if a.net == nil || row < 0 || row >= len(st.Net.Sessions) || st.Net.Busy {
		return
	}
	st.SaveSelected = row
	st.Net.Busy = true
	if f := st.Net.Sessions[row].OpenFaction; f >= 0 {
		// A resumed game's free seat (B.11): no ticket yet.
		a.net.claim, a.net.claimLobby = f, st.Net.Sessions[row].ID
		a.net.send(netproto.Msg{T: netproto.TRejoin, Lobby: st.Net.Sessions[row].ID, Faction: f})
		return
	}
	if t := a.cfg.port.Rejoin; st.Net.Sessions[row].Rejoin && t != nil {
		a.net.send(netproto.Msg{T: netproto.TRejoin, Lobby: t.Lobby, Slot: t.Slot, Ticket: t.Ticket})
		return
	}
	a.net.send(netproto.Msg{T: netproto.TJoin, Lobby: st.Net.Sessions[row].ID})
}

// netTyping takes the typed text of the multiplayer screens: the INPUT1
// box, or the lobby's chat line (Enter sends it to every player). It
// reports whether the keyboard belongs to a text field.
func (a *app) netTyping(st *ui.MenuState, runes []rune, backspace, enter, paste bool) bool {
	switch {
	case st.NetEditing():
		if paste {
			a.netPaste(st)
		}
		st.Net.EditText = appendTyped(st.Net.EditText, runes, netEditLimit(st.Net.EditField))
		if backspace && st.Net.EditText != "" {
			st.Net.EditText = st.Net.EditText[:len(st.Net.EditText)-1]
		}
		if enter {
			a.netCommitEdit(st)
		}
		return true
	case st.Screen == ui.MenuNetLobby:
		st.Net.Chat = appendTyped(st.Net.Chat, runes, netproto.MaxChat)
		if backspace && st.Net.Chat != "" {
			st.Net.Chat = st.Net.Chat[:len(st.Net.Chat)-1]
		}
		if enter && strings.TrimSpace(st.Net.Chat) != "" {
			a.net.send(netproto.Msg{T: netproto.TChat, To: -1, Text: netproto.Latin1ToUTF8(strings.TrimSpace(st.Net.Chat))})
			st.Net.Chat = ""
		}
		return true
	}
	return false
}

// readClipboard reads the system clipboard (a variable for the tests).
var readClipboard = clipboard.Read

// netPaste appends the clipboard's first line to the edit box, as typed
// text: characters outside Windows-1252's single bytes are dropped and the
// field's limit holds.
func (a *app) netPaste(st *ui.MenuState) {
	text, err := readClipboard()
	if err != nil {
		a.menuNotice(st, i18n.NetPasteFailed, err)
		return
	}
	st.Net.EditText = appendTyped(st.Net.EditText, []rune(clipboard.FirstLine(text)), netEditLimit(st.Net.EditField))
}

// pastePressed: Ctrl+V, Shift+Insert, or Cmd+V on macOS.
func pastePressed() bool {
	switch {
	case inpututil.IsKeyJustPressed(ebiten.KeyV):
		return ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	case inpututil.IsKeyJustPressed(ebiten.KeyInsert):
		return ebiten.IsKeyPressed(ebiten.KeyShift)
	}
	return false
}

func isNetScreen(s ui.MenuScreenID) bool {
	switch s {
	case ui.MenuNetConnect, ui.MenuNetSessions, ui.MenuNetCreate, ui.MenuNetLobby, ui.MenuNetSave, ui.MenuNetSaves:
		return true
	}
	return false
}

// closeNet ends any connection when the program exits; a running game is
// left on purpose so the others go on.
func (a *app) closeNet() {
	for _, s := range []*netSession{a.net, a.netOf(a.cur), a.netOf(a.paused)} {
		if s != nil && s.conn != nil {
			c := s.conn
			s.send(netproto.Msg{T: netproto.TLeave})
			s.conn = nil
			c.Close()
		}
	}
}

func (a *app) netOf(g *game) *netSession {
	if g == nil || g.net == nil {
		return nil
	}
	return g.net.sess
}

// pauseMenu is the in-game menu; a network game disables loading and
// restarting, and saving unless the server keeps saves (B.11).
func (a *app) pauseMenu() *ui.MenuState {
	st := &ui.MenuState{Screen: ui.MenuPause, InGame: true, HoverRow: -1}
	a.netPauseFlags(st)
	return st
}

// netPauseFlags marks the in-game menu of a network game.
func (a *app) netPauseFlags(st *ui.MenuState) {
	if g := a.paused; g != nil && g.net != nil {
		st.NetGame, st.NetSave = true, g.net.sess.storage && !g.net.stopped
	}
}
