package main

// Server-side saves of a network game: the in-game name prompt, the
// session screen's list of the server's saves, a resume lobby's start and
// a resumed game's free seat.

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/ui"
)

// openNetSaves is the session screen's Load game: the server's saves of
// this game data.
func (a *app) openNetSaves() {
	st := &ui.MenuState{Screen: ui.MenuNetSaves, HoverRow: -1, SaveSelected: -1}
	a.menu = st
	if s := a.net; s != nil {
		st.Net.Storage = s.storage
		a.netSaveRows(st, s.saves)
		st.Net.Busy = true
		s.send(netproto.Msg{T: netproto.TSaves})
	}
}

// netSaveList is the server's answer to saves or delsave.
func (a *app) netSaveList(saves []netproto.SaveInfo) {
	s := a.net
	s.saves = saves
	if st := a.menu; st != nil && st.Screen == ui.MenuNetSaves {
		st.Net.Busy = false
		a.netSaveRows(st, saves)
		if st.SaveSelected >= len(st.Net.Saves) {
			st.SaveSelected = -1
		}
	}
}

// netSaveRows draws each save as one row: its name (or the lobby's and
// "autosave"), the time and the saved nations.
func (a *app) netSaveRows(st *ui.MenuState, saves []netproto.SaveInfo) {
	tdb := func(id uint32, fallback string) string { return a.ui.Label(id, fallback) }
	st.Net.Saves = st.Net.Saves[:0]
	for _, sv := range saves {
		name := netproto.UTF8ToLatin1(sv.Name)
		if sv.Auto {
			name += " (" + i18n.Text(a.ui.TextLang(), i18n.NetAutosave) + ")"
		} else if sv.Lobby != "" && sv.Lobby != sv.Name {
			name += " (" + netproto.UTF8ToLatin1(sv.Lobby) + ")"
		}
		var nations []string
		for _, h := range sv.Humans {
			nations = append(nations, ui.NetFactionName(tdb, h.Faction))
		}
		when := time.Unix(sv.Created, 0).Local().Format("2006-01-02 15:04")
		st.Net.Saves = append(st.Net.Saves, ui.NetSaveRow{ID: sv.ID,
			Text: fmt.Sprintf("%s  %s  %s", name, when, strings.Join(nations, ", "))})
	}
}

// netDeleteSave is the confirmed Delete Savegame on the saves list.
func (a *app) netDeleteSave(id string) {
	a.openNetSaves()
	if s := a.net; s != nil && id != "" {
		s.send(netproto.Msg{T: netproto.TDelSave, Save: id})
	}
}

// netSeat stores the seat of a resumed game (the lobby's own slot) or of
// a claimed free seat: their tickets are new, a rejoin keeps its own.
func (a *app) netSeat(m netproto.Msg) {
	s := a.net
	if a.cfg == nil || m.Ticket == "" {
		return
	}
	lobby, slot := "", -1
	switch {
	case s.claimLobby != "": // a free seat: a rejoin, or a resumed game still loading
		for _, h := range m.Humans {
			if h.Faction == s.claim {
				lobby, slot = s.claimLobby, h.Slot
			}
		}
		s.claimLobby = ""
	case m.Resume != nil && !m.Rejoin && s.lobby != nil:
		lobby, slot = s.lobby.Lobby, s.lobby.You
	}
	if slot >= 0 {
		a.cfg.setTicket(&rejoinTicket{Server: a.cfg.port.Server, Lobby: lobby, Slot: slot, Ticket: m.Ticket})
	}
}

// openNetSave is the in-game menu's Save game in a network game: the
// name prompt, then the server saves.
//
// [deviation] A network game is saved on the server (B.11); the
// original's in-game menu has no Save game under DirectPlay.
func (a *app) openNetSave() {
	name := ""
	if g := a.paused; g != nil && g.net != nil && g.net.sess.lobby != nil {
		name = netproto.UTF8ToLatin1(g.net.sess.lobby.Name) + " "
	}
	name += time.Now().Format("2006-01-02")
	if len(name) > netproto.MaxSaveName {
		name = name[len(name)-netproto.MaxSaveName:]
	}
	a.menu = &ui.MenuState{Screen: ui.MenuNetSave, InGame: true, HoverRow: -1,
		Net: ui.NetMenu{EditField: ui.BtnNetSaveName, EditText: name}}
}

// netSaveButton is the name prompt's OK, Back and Paste.
func (a *app) netSaveButton(st *ui.MenuState, btn ui.MenuButtonID) bool {
	switch btn {
	case ui.BtnOK:
		a.netCommitEdit(st)
	case ui.BtnBack:
		a.menu = a.pauseMenu()
	case ui.BtnNetPaste:
		a.netPaste(st)
	default:
		return false
	}
	return true
}

// netSaveCommit sends the save; the answer (saved) comes while the game
// goes on.
func (a *app) netSaveCommit(name string) {
	g := a.paused
	a.menu = a.pauseMenu()
	if g == nil || g.net == nil {
		return
	}
	if name == "" {
		name = g.label(textNoName, "No name")
	}
	g.net.sess.send(netproto.Msg{T: netproto.TSave, Name: netproto.Latin1ToUTF8(name)})
}

// netSaved is the server's saved: a named save shows DV.tdb 188 "Game is
// saved" like F12; an autosave is silent unless it failed.
func (g *game) netSaved(m netproto.Msg, clock int64) {
	n := g.net
	if m.Fail {
		log.Printf("net: save %q failed", m.Name)
		if !m.Auto {
			n.notice = i18n.Text(g.uiRenderer.TextLang(), i18n.NetSaveFailed)
			g.messages.PostText(n.notice, clock+5000)
		}
		return
	}
	log.Printf("net: saved %q as %s", m.Name, m.ID)
	if !m.Auto {
		n.notice = g.label(textQuickSaved, "Game is saved")
		g.messages.PostText(n.notice, clock+5000)
	}
}
