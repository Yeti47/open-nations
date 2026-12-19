package lobby

import (
	"strings"
	"time"

	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// capture is a save in progress (B.11): the live members run to the save
// turn's tick and hash, the donor uploads its snapshot. Turn release is
// held until the hashes agree.
type capture struct {
	id, name string
	auto     bool
	turn     uint32
	donor    int
	targets  []bool // the live members at the start: each sends its hash
	hashes   []string
	held     bool // turn release waits for the hashes
	chunks   [][]byte
	got      int
	header   saveHeader
}

// resumeState is a resume lobby's save.
type resumeState struct {
	h    saveHeader
	ai   map[int]bool // factions the host set to AI; the others wait
	data []byte       // the snapshot, read at the start until every seat loaded
}

func (r *resumeState) factions() map[int]bool {
	out := map[int]bool{}
	for _, h := range r.h.Humans {
		out[h.Faction] = true
	}
	return out
}

func (r *resumeState) info() *netproto.ResumeInfo {
	ri := &netproto.ResumeInfo{Save: r.h.Name, Turn: r.h.Turn, Humans: r.h.Humans}
	for _, h := range r.h.Humans {
		if r.ai[h.Faction] {
			ri.AI = append(ri.AI, h.Faction)
		}
	}
	return ri
}

// requestSave is a player's save{name}.
//
// [deviation] A network game is saved on the server; the original has no
// save in a network game (its in-game menu leaves Save out under
// DirectPlay, F12 is skipped).
func (l *lobby) requestSave(c *client, name string) {
	st := l.srv.store
	name = strings.TrimSpace(name)
	switch {
	case st == nil:
		c.fail(netproto.ErrNoStorage, "this server keeps no saves")
	case !l.started || !l.live(c.slot):
		c.fail(netproto.ErrState, "not in a running game")
	case !netproto.ValidText(name, netproto.MaxSaveName):
		c.fail(netproto.ErrBadRequest, "save name")
	case !l.canCapture(false):
		c.fail(netproto.ErrBusy, "the game cannot be saved now")
	default:
		id := randomID()
		if !st.room(id, false) {
			c.fail(netproto.ErrFull, "the server's save store is full")
			return
		}
		l.startCapture(id, name, false)
	}
}

// canCapture: a running game, or one paused by a player (an autosave only
// while running), with no resync or other save in flight.
func (l *lobby) canCapture(auto bool) bool {
	if l.sv != nil || l.writing || l.rs != nil {
		return false
	}
	switch {
	case l.phase == phaseRunning:
		return true
	case l.phase == phasePaused && l.reason == netproto.ReasonPlayer:
		return !auto
	}
	return false
}

// startCapture holds turn l.next and asks the live members for the save.
func (l *lobby) startCapture(id, name string, auto bool) bool {
	donor := -1
	for i := range l.seats {
		if l.live(i) {
			donor = i
			break
		}
	}
	if donor < 0 {
		return false
	}
	cp := &capture{id: id, name: name, auto: auto, turn: l.next, donor: donor,
		targets: make([]bool, l.max), hashes: make([]string, l.max), held: true}
	var humans []netproto.Human
	for i := range l.seats {
		if l.member[i] {
			humans = append(humans, netproto.Human{Faction: l.faction[i], Slot: -1, Name: l.names[i]})
		}
	}
	cp.header = saveHeader{Version: saveVersion, ID: id, Game: l.game, Name: name, Auto: auto,
		Lobby: l.name, Options: l.options, Build: l.build, Digest: l.digest, Packs: l.packs,
		Reference: l.startMsg.Reference, Turn: cp.turn, TurnTicks: netproto.TurnTicks, Delay: netproto.TurnDelay,
		Humans: humans}
	l.sv = cp
	for i, c := range l.seats {
		if l.live(i) {
			cp.targets[i] = true
			c.msg(netproto.Msg{T: netproto.TSave, Turn: cp.turn, From: donor})
		}
	}
	if auto {
		l.autoTurn = cp.turn
	}
	l.srv.cfg.Logf("lobby %s: saving %q at turn %d (donor %d)", l.id, name, cp.turn, donor)
	return true
}

// held reports whether turn release waits for a save's hashes.
func (l *lobby) held() bool {
	return l.sv != nil && l.sv.held && l.next >= l.sv.turn
}

// saveHash takes a member's hash of the save turn.
func (l *lobby) saveHash(c *client, m netproto.Msg) {
	cp := l.sv
	if cp == nil || !cp.held || m.Turn+1 != cp.turn || !cp.targets[c.slot] || m.Hash == "" || cp.hashes[c.slot] != "" {
		return
	}
	cp.hashes[c.slot] = m.Hash
	first := ""
	for i := range l.seats {
		if !cp.targets[i] {
			continue
		}
		switch h := cp.hashes[i]; {
		case h == "":
			return
		case first == "":
			first = h
		case h != first:
			l.saveFail()
			l.desync(cp.turn - 1)
			return
		}
	}
	cp.held = false
	l.saveStep()
	l.flush()
}

// saveUp takes a chunk of the donor's save snapshot.
func (l *lobby) saveUp(c *client, data []byte) {
	cp := l.sv
	if cp == nil || c.slot != cp.donor {
		return // a chunk of an abandoned save
	}
	ch, err := netproto.DecodeSnap(netproto.FrameSaveUp, data)
	if err != nil || ch.Turn != cp.turn || int(ch.Count) > maxSnapChunks ||
		(cp.chunks != nil && int(ch.Count) != len(cp.chunks)) {
		l.saveFail()
		c.fail(netproto.ErrBadRequest, "malformed save snapshot")
		return
	}
	if cp.chunks == nil {
		cp.chunks = make([][]byte, ch.Count)
	}
	if cp.chunks[ch.Index] == nil {
		cp.chunks[ch.Index] = append([]byte(nil), ch.Data...)
		cp.got++
	}
	l.saveStep()
}

// saveStep writes the save once the hashes agreed and the upload is
// complete. The file is written outside the server's lock.
func (l *lobby) saveStep() {
	cp := l.sv
	if cp == nil || cp.held || cp.chunks == nil || cp.got < len(cp.chunks) {
		return
	}
	var data []byte
	for _, b := range cp.chunks {
		data = append(data, b...)
	}
	l.sv, l.writing = nil, true
	h := cp.header
	h.Created = l.srv.now().Unix()
	s := l.srv
	go func() {
		err := s.store.put(h, data)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			s.cfg.Logf("lobby %s: save %q: %v", l.id, h.Name, err)
		} else {
			s.cfg.Logf("lobby %s: saved %q (%s, %d bytes)", l.id, h.Name, h.ID, len(data))
		}
		if s.lobbies[l.id] != l {
			return
		}
		l.writing = false
		l.broadcast(netproto.Msg{T: netproto.TSaved, ID: h.ID, Name: h.Name, Auto: h.Auto, Fail: err != nil})
	}()
}

// saveFail abandons the save in flight and releases a held turn.
func (l *lobby) saveFail() {
	cp := l.sv
	if cp == nil {
		return
	}
	l.sv = nil
	l.broadcast(netproto.Msg{T: netproto.TSaved, Name: cp.name, Auto: cp.auto, Fail: true})
	l.srv.cfg.Logf("lobby %s: save %q abandoned", l.id, cp.name)
}

// saveLost: a seat left or dropped. During the hold every target counts;
// afterwards only the donor's upload is missing.
func (l *lobby) saveLost(slot int) {
	if cp := l.sv; cp != nil && (cp.held && cp.targets[slot] || slot == cp.donor) {
		l.saveFail()
	}
}

// armAutosave starts the lobby's autosave timer; it re-arms itself until
// the lobby ends.
func (l *lobby) armAutosave() {
	s := l.srv
	if s.store == nil || s.cfg.Autosave <= 0 {
		return
	}
	l.autoGen++
	gen := l.autoGen
	time.AfterFunc(s.cfg.Autosave, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.lobbies[l.id] != l || l.autoGen != gen {
			return
		}
		if l.canCapture(true) && l.next != l.autoTurn {
			l.startCapture("auto-"+l.game, l.name, true)
		}
		l.armAutosave()
	})
}

// newResumeLobby is create{save}: a lobby limited to the save's factions.
func (s *Server) newResumeLobby(c *client, m netproto.Msg) {
	if s.store == nil {
		c.fail(netproto.ErrNoStorage, "this server keeps no saves")
		return
	}
	h, ok := s.store.header(m.Save)
	switch {
	case !ok:
		c.fail(netproto.ErrNotFound, "no such save")
		return
	case h.Digest != c.digest:
		c.mismatch(&lobby{packs: h.Packs})
		return
	case len(h.Humans) < netproto.MinPlayers || len(h.Humans) > netproto.MaxPlayers:
		c.fail(netproto.ErrBadRequest, "the save has too few human players")
		return
	case h.TurnTicks != netproto.TurnTicks || h.Delay != netproto.TurnDelay:
		c.fail(netproto.ErrMismatch, "the save's turn timing differs")
		return
	}
	name := strings.TrimSpace(m.Name)
	if name == "" {
		name = h.Lobby
	}
	if !netproto.ValidText(name, netproto.MaxName) {
		c.fail(netproto.ErrBadRequest, "lobby settings")
		return
	}
	l := newLobby(s, randomID(), name, len(h.Humans), h.Options, c.build, c.digest)
	l.packs = c.packs
	l.fromSave = &resumeState{h: h, ai: map[int]bool{}}
	s.lobbies[l.id] = l
	l.add(c)
}

// seatMode is the host's seat{faction, ai} in a resume lobby.
func (l *lobby) seatMode(c *client, m netproto.Msg) {
	switch {
	case l.fromSave == nil || l.started:
		c.fail(netproto.ErrState, "not a resume lobby")
	case c.slot != l.host:
		c.fail(netproto.ErrNotHost, "only the host sets the empty seats")
	case !l.fromSave.factions()[m.Faction]:
		c.fail(netproto.ErrBadRequest, "faction")
	default:
		if m.AI {
			l.fromSave.ai[m.Faction] = true
		} else {
			delete(l.fromSave.ai, m.Faction)
		}
		l.broadcastState()
	}
}

// preselect gives a joiner of a resume lobby the free faction saved under
// its name.
func (l *lobby) preselect(slot int, name string) {
	if l.fromSave == nil {
		return
	}
	for _, h := range l.fromSave.h.Humans {
		if h.Name != name || l.factionTaken(h.Faction, slot) {
			continue
		}
		l.faction[slot] = h.Faction
		return
	}
}

func (l *lobby) factionTaken(f, except int) bool {
	for i, g := range l.faction {
		if i != except && l.seats[i] != nil && g == f {
			return true
		}
	}
	return false
}

// startResume is a resume lobby's start: every saved faction gets a seat,
// the seated players load the stored snapshot, the empty seats go to the
// AI (CmdAITakeover in the first turn) or wait as dropped members.
func (l *lobby) startResume(c *client) {
	r := l.fromSave
	h, data, err := l.srv.store.data(r.h.ID)
	if err != nil {
		l.srv.cfg.Logf("lobby %s: resume %s: %v", l.id, r.h.ID, err)
		c.fail(netproto.ErrNotFound, "the save is gone")
		return
	}
	r.h, r.data = h, data
	for _, hu := range h.Humans {
		if l.factionTaken(hu.Faction, -1) {
			continue
		}
		for i, s := range l.seats {
			if s == nil && l.faction[i] < 0 {
				l.faction[i] = hu.Faction
				break
			}
		}
	}
	l.initGame()
	l.game, l.base = h.Game, h.Turn
	saved := map[int]string{}
	for _, hu := range h.Humans {
		saved[hu.Faction] = hu.Name
	}
	var humans []netproto.Human
	for i, s := range l.seats {
		hu := netproto.Human{Faction: l.faction[i], Slot: i, Name: saved[l.faction[i]], Away: s == nil}
		if s != nil {
			hu.Name = s.name
		}
		l.names[i] = hu.Name
		humans = append(humans, hu)
	}
	o := l.options
	l.startMsg = netproto.Msg{T: netproto.TStart, Options: &o, Humans: humans, Reference: h.Reference,
		TurnTicks: netproto.TurnTicks, Delay: netproto.TurnDelay, Resume: r.info(), Turn: h.Turn, Host: l.host}
	var wait []int
	for i, s := range l.seats {
		switch {
		case s != nil:
			l.member[i], l.tickets[i] = true, randomTicket()
			l.sendStart(s, i)
		case r.ai[l.faction[i]]:
			l.inject = append(l.inject, sim.Command{Op: sim.CmdAITakeover, Player: int32(l.faction[i])})
		default:
			l.member[i], l.dropped[i], l.open[i] = true, true, true
			wait = append(wait, i)
		}
	}
	for _, i := range wait {
		l.dropPause(i)
		l.armGrace(i)
	}
	l.srv.cfg.Logf("lobby %s: resumed %q at turn %d with %d players, %d waiting", l.id, h.Name, h.Turn, l.players(), len(wait))
}

// sendStart sends slot's start record (its ticket only) and, in a resumed
// game still loading, the saved snapshot.
func (l *lobby) sendStart(c *client, slot int) {
	m := l.startMsg
	m.Ticket = l.tickets[slot]
	c.msg(m)
	if l.fromSave == nil || l.fromSave.data == nil {
		return
	}
	for _, ch := range netproto.SplitSnap(l.base, l.fromSave.data) {
		c.send(frame{binary: true, data: netproto.EncodeSnap(netproto.FrameSnapDown, ch)})
	}
}

// claimOpen is a ticketless rejoin{lobby, faction}: a latecomer takes a
// resumed game's wait seat that nobody has held yet.
func (l *lobby) claimOpen(c *client, faction int) bool {
	for i := range l.seats {
		if l.open[i] && l.dropped[i] && l.faction[i] == faction {
			l.open[i] = false
			l.tickets[i] = randomTicket()
			l.names[i] = c.name
			l.rejoin(c, i)
			return true
		}
	}
	return false
}

// openFactions lists a started game's unclaimed wait seats.
func (l *lobby) openFactions() []int {
	var out []int
	if !l.started {
		return nil
	}
	for i := range l.seats {
		if l.open[i] && l.dropped[i] {
			out = append(out, l.faction[i])
		}
	}
	return out
}
