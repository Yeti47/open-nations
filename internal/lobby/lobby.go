package lobby

import (
	"crypto/rand"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// lobby phases.
const (
	phaseLobby   = iota // seats, factions, ready
	phaseLoading        // start record sent, waiting for loaded (0x51 barrier)
	phaseRunning        // turns relayed
	phasePaused         // a player paused, a seat dropped or the hashes differ
	phaseResync         // a rejoin's snapshot reload
)

// maxSnapChunks bounds a snapshot (12 MiB compressed).
const maxSnapChunks = netproto.MaxSnapChunks

type lobby struct {
	srv           *Server
	id, name      string
	max           int
	options       netproto.Options
	build, digest string
	packs         []string // the host's content packs, named in a mismatch

	seats   []*client // by slot; nil = free (or dropped)
	faction []int     // by slot; -1 = not picked
	ready   []bool
	host    int
	started bool
	phase   int
	reason  string // why phasePaused
	pauser  int    // the slot whose Pause key paused the game

	// Membership of the started game (B.7), by slot.
	member    []bool   // plays this game: not left, not taken over by the AI
	dropped   []bool   // a member whose connection dropped; its grace runs
	rejoining []bool   // reseated after a drop, waiting for the snapshot
	tickets   []string // the seats' rejoin tickets
	graceGen  []int    // invalidates a running grace timer
	startMsg  netproto.Msg
	inject    []sim.Command // the server's commands for the next released turn
	rs        *resync
	names     []string // the seats' player names (a dropped seat's last)

	// Server-side saves (B.11): the game's lineage id, the turn it
	// started at (a resumed game's save turn), a resume lobby's save, its
	// unclaimed wait seats, the save in flight, a save file being
	// written, and the autosave's last turn and timer generation.
	game     string
	base     uint32
	fromSave *resumeState
	open     []bool
	sv       *capture
	writing  bool
	autoTurn uint32
	autoGen  int

	// Running game.
	loaded  []bool
	next    uint32                     // next turn to release
	expect  []uint32                   // next batch turn per slot
	batches map[uint32][][]sim.Command // turn → per slot
	have    map[uint32][]bool
	hashes  map[uint32][]string
}

// resync is a rejoin's reload (B.7): every target reloads the donor's
// snapshot of turn (the World at tick turn·turn_ticks).
type resync struct {
	turn    uint32
	donor   int
	targets []bool // the seats that reload
	hashes  []string
	chunks  [][]byte
	got     int
	sent    bool // the snapshot went out: targets reload it whatever happens
	loaded  []bool
}

func newLobby(s *Server, id, name string, max int, o netproto.Options, build, digest string) *lobby {
	l := &lobby{srv: s, id: id, name: name, max: max, options: o, build: build, digest: digest,
		seats: make([]*client, max), faction: make([]int, max), ready: make([]bool, max)}
	for i := range l.faction {
		l.faction[i] = -1
	}
	return l
}

func (l *lobby) players() int {
	n := 0
	for _, c := range l.seats {
		if c != nil {
			n++
		}
	}
	return n
}

// live reports whether slot plays the game with a World: seated, a
// member, not waiting for a snapshot.
func (l *lobby) live(slot int) bool {
	return l.started && slot >= 0 && l.seats[slot] != nil && l.member[slot] && !l.rejoining[slot]
}

func (l *lobby) anyDropped() bool {
	for _, d := range l.dropped {
		if d {
			return true
		}
	}
	return false
}

func (l *lobby) anyRejoining() bool {
	for _, r := range l.rejoining {
		if r {
			return true
		}
	}
	return false
}

func (l *lobby) add(c *client) {
	for i, s := range l.seats {
		if s == nil {
			l.seats[i], c.lobby, c.slot = c, l, i
			if l.players() == 1 {
				l.host = i
			}
			l.faction[i], l.ready[i] = -1, false
			l.preselect(i, c.name)
			l.broadcastState()
			return
		}
	}
}

// remove frees c's seat. Before the start the seat opens again (and the
// host passes on). In a game, a player who leaves on purpose (leave true:
// the leave message) is gone for good: the others are told, the turn
// barrier stops waiting for the seat and the host passes on. A dropped
// connection pauses the game until the player rejoins or the grace runs
// out (B.7).
func (l *lobby) remove(c *client, leave bool) {
	slot := c.slot
	if slot < 0 || slot >= len(l.seats) || l.seats[slot] != c {
		return
	}
	l.seats[slot], c.lobby, c.slot = nil, nil, -1
	if l.players() == 0 {
		delete(l.srv.lobbies, l.id) // nobody left to hand a snapshot on
		return
	}
	// [deviation] The host role passes to the next seated player; the
	// original's session ends with its host (B.8).
	if l.host == slot {
		for i, s := range l.seats {
			if s != nil {
				l.host = i
				break
			}
		}
	}
	if !l.started {
		l.faction[slot], l.ready[slot] = -1, false
		l.broadcastState()
		return
	}
	l.rejoining[slot] = false
	l.saveLost(slot)
	if leave || !l.member[slot] {
		l.member[slot], l.tickets[slot] = false, ""
		l.broadcast(netproto.Msg{T: netproto.TLeft, Slot: slot, Host: l.host, Reason: netproto.ReasonLeave})
		switch {
		case l.phase == phaseLoading:
			l.loadedBy(nil) // the barrier may be complete without the seat
		case l.phase == phaseResync:
			l.resyncLost()
		case l.phase == phasePaused && l.reason == netproto.ReasonPlayer && l.pauser == slot:
			l.resume(slot)
		}
		l.settle(slot)
		l.compareAll()
		l.flush()
		return
	}
	l.dropped[slot] = true
	l.broadcast(netproto.Msg{T: netproto.TLeft, Slot: slot, Host: l.host, Reason: netproto.ReasonDisconnect})
	l.dropPause(slot)
	switch l.phase {
	case phaseResync:
		l.resyncLost()
	case phaseLoading:
		l.loadedBy(nil) // it starts without the seat, which rejoins by a resync
	}
	l.armGrace(slot)
	l.settle(slot)
	l.compareAll()
}

// dropPause pauses for a dropped seat; it replaces a player pause, a
// desync stays.
func (l *lobby) dropPause(slot int) {
	switch {
	case l.phase == phaseRunning:
		l.phase, l.reason, l.pauser = phasePaused, netproto.ReasonDisconnect, slot
	case l.phase == phasePaused && l.reason == netproto.ReasonDesync:
		return
	case l.phase == phasePaused:
		l.reason, l.pauser = netproto.ReasonDisconnect, slot
	}
	l.broadcast(netproto.Msg{T: netproto.TPaused, Reason: netproto.ReasonDisconnect, From: slot,
		Grace: int(l.srv.cfg.Grace / time.Second)})
}

// armGrace starts slot's rejoin grace; when it runs out the AI takes the
// faction over.
func (l *lobby) armGrace(slot int) {
	l.graceGen[slot]++
	gen, s := l.graceGen[slot], l.srv
	time.AfterFunc(s.cfg.Grace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.lobbies[l.id] == l {
			l.expire(slot, gen)
		}
	})
}

// expire ends a dropped seat's grace: the seat leaves the game and
// CmdAITakeover in the next released turn hands its faction to the AI.
func (l *lobby) expire(slot, gen int) {
	if !l.dropped[slot] || l.graceGen[slot] != gen {
		return
	}
	l.dropped[slot], l.member[slot], l.tickets[slot] = false, false, ""
	l.inject = append(l.inject, sim.Command{Op: sim.CmdAITakeover, Player: int32(l.faction[slot])})
	l.broadcast(netproto.Msg{T: netproto.TLeft, Slot: slot, Host: l.host, Reason: netproto.ReasonAI})
	l.srv.cfg.Logf("lobby %s: slot %d's grace ran out; the AI takes faction %d", l.id, slot, l.faction[slot])
	if l.phase == phaseLoading {
		l.loadedBy(nil)
	}
	l.settle(slot)
}

// rejoin reseats a dropped member (its ticket checked). During loading it
// simply loads; in a game it waits for a resync's snapshot.
func (l *lobby) rejoin(c *client, slot int) {
	l.seats[slot], c.lobby, c.slot = c, l, slot
	l.dropped[slot], l.names[slot] = false, c.name
	l.graceGen[slot]++
	if l.phase == phaseLoading {
		l.loaded[slot] = false
		l.sendStart(c, slot)
		return
	}
	m := l.startMsg
	m.Ticket = l.tickets[slot]
	m.Rejoin, m.Turn, m.Host = true, l.next, l.host
	l.rejoining[slot] = true
	c.msg(m)
	l.srv.cfg.Logf("lobby %s: slot %d rejoins", l.id, slot)
	l.settle(slot)
}

// settle moves a paused game on once nothing holds it: pending rejoiners
// get a resync first, a dropped seat keeps the pause, else the game
// resumes.
func (l *lobby) settle(from int) {
	if l.phase != phasePaused && l.phase != phaseRunning {
		return
	}
	if l.phase == phasePaused && l.reason == netproto.ReasonDesync {
		return
	}
	if l.anyRejoining() {
		l.beginResync()
		return
	}
	if l.anyDropped() {
		if l.phase == phaseRunning {
			l.phase, l.reason = phasePaused, netproto.ReasonDisconnect
		}
		return
	}
	if l.phase == phasePaused && l.reason == netproto.ReasonDisconnect {
		l.phase, l.reason = phaseRunning, ""
		l.broadcast(netproto.Msg{T: netproto.TResumed, From: from})
		l.flush()
	}
}

// beginResync asks every live member to run to the next turn's tick,
// hash and (the donor, the lowest live slot) send its snapshot.
func (l *lobby) beginResync() {
	donor := -1
	for i := range l.seats {
		if l.live(i) {
			donor = i
			break
		}
	}
	if donor < 0 {
		return
	}
	if l.sv != nil && l.sv.held {
		l.saveFail()
	}
	rs := &resync{turn: l.next, donor: donor, targets: make([]bool, l.max), hashes: make([]string, l.max),
		loaded: make([]bool, l.max)}
	for i, c := range l.seats {
		if c != nil && l.member[i] {
			rs.targets[i] = true
		}
	}
	l.rs, l.phase = rs, phaseResync
	for i, c := range l.seats {
		if l.live(i) {
			c.msg(netproto.Msg{T: netproto.TResync, Turn: rs.turn, From: donor})
		}
	}
}

// resyncLost handles a target leaving or dropping mid-resync: before the
// snapshot went out nobody reloaded, so it starts over (settle); after,
// the others still reload it.
func (l *lobby) resyncLost() {
	if !l.rs.sent {
		l.rs, l.phase = nil, phasePaused
		if l.reason == "" {
			l.reason = netproto.ReasonDisconnect
		}
		return
	}
	l.resyncDone()
}

// resyncHash takes a live member's hash of the resync turn.
func (l *lobby) resyncHash(c *client, m netproto.Msg) {
	rs := l.rs
	if l.phase != phaseResync || rs.sent || m.Turn+1 != rs.turn || !l.live(c.slot) || m.Hash == "" {
		return
	}
	rs.hashes[c.slot] = m.Hash
	l.resyncStep()
}

// snapUp takes a chunk of the donor's snapshot.
func (l *lobby) snapUp(c *client, data []byte) {
	rs := l.rs
	if l.phase != phaseResync || c.slot != rs.donor || rs.sent {
		return // a chunk of an abandoned resync
	}
	ch, err := netproto.DecodeSnap(netproto.FrameSnapUp, data)
	if err != nil || ch.Turn != rs.turn || int(ch.Count) > maxSnapChunks ||
		(rs.chunks != nil && int(ch.Count) != len(rs.chunks)) {
		c.fail(netproto.ErrBadRequest, "malformed snapshot")
		return
	}
	if rs.chunks == nil {
		rs.chunks = make([][]byte, ch.Count)
	}
	if rs.chunks[ch.Index] == nil {
		rs.chunks[ch.Index] = append([]byte(nil), ch.Data...)
		rs.got++
	}
	l.resyncStep()
}

// resyncStep sends the snapshot to every target once every live member's
// hash agrees and the snapshot is complete.
func (l *lobby) resyncStep() {
	rs := l.rs
	first := ""
	for i := range l.seats {
		if !rs.targets[i] || !l.live(i) {
			continue
		}
		switch h := rs.hashes[i]; {
		case h == "":
			return
		case first == "":
			first = h
		case h != first:
			l.rs = nil
			l.desync(rs.turn - 1)
			return
		}
	}
	if rs.chunks == nil || rs.got < len(rs.chunks) {
		return
	}
	rs.sent = true
	for i, c := range l.seats {
		if c == nil || !rs.targets[i] {
			continue
		}
		for k, data := range rs.chunks {
			c.send(frame{binary: true, data: netproto.EncodeSnap(netproto.FrameSnapDown,
				netproto.SnapChunk{Turn: rs.turn, Index: uint16(k), Count: uint16(len(rs.chunks)), Data: data})})
		}
	}
}

// resyncLoaded is a target's loaded after the snapshot.
func (l *lobby) resyncLoaded(c *client) {
	if l.phase != phaseResync || !l.rs.sent || !l.rs.targets[c.slot] {
		return
	}
	l.rs.loaded[c.slot] = true
	l.resyncDone()
}

// resyncDone ends the resync once every seated target reloaded: the
// rejoiners' missed batches up to turn+delay−1 count as empty.
func (l *lobby) resyncDone() {
	rs := l.rs
	for i, c := range l.seats {
		if c != nil && rs.targets[i] && !rs.loaded[i] {
			return
		}
	}
	end := rs.turn + netproto.TurnDelay
	for i := range l.seats {
		if !rs.targets[i] || !rs.loaded[i] || !l.rejoining[i] || l.seats[i] == nil {
			continue
		}
		for t := l.expect[i]; t < end; t++ {
			if l.batches[t] == nil {
				l.batches[t] = make([][]sim.Command, l.max)
				l.have[t] = make([]bool, l.max)
			}
			l.have[t][i] = true
		}
		l.expect[i] = max(l.expect[i], end)
		l.rejoining[i] = false
	}
	l.rs, l.phase = nil, phasePaused
	if l.reason == "" {
		l.reason = netproto.ReasonDisconnect
	}
	l.srv.cfg.Logf("lobby %s: resync of turn %d done", l.id, rs.turn)
	l.settle(rs.donor)
}

// desync stops the game for good: the peers' states differ at turn.
func (l *lobby) desync(turn uint32) {
	l.broadcast(netproto.Msg{T: netproto.TDesync, Turn: turn})
	l.phase, l.reason, l.pauser = phasePaused, netproto.ReasonDesync, -1
	l.broadcast(netproto.Msg{T: netproto.TPaused, Reason: netproto.ReasonDesync, From: -1})
	l.srv.cfg.Logf("lobby %s: desync at turn %d", l.id, turn)
}

// pause is the Pause key's: it pauses a running game.
func (l *lobby) pause(reason string, slot int) {
	if l.phase != phaseRunning {
		return
	}
	l.phase, l.reason, l.pauser = phasePaused, reason, slot
	l.broadcast(netproto.Msg{T: netproto.TPaused, Reason: reason, From: slot})
}

// resume lifts a player pause.
func (l *lobby) resume(slot int) {
	if l.phase != phasePaused || l.reason != netproto.ReasonPlayer {
		return
	}
	l.phase, l.reason = phaseRunning, ""
	l.broadcast(netproto.Msg{T: netproto.TResumed, From: slot})
	l.flush()
}

func (l *lobby) broadcast(m netproto.Msg) {
	b := m.Encode()
	for _, c := range l.seats {
		if c != nil {
			c.send(frame{data: b})
		}
	}
}

func (l *lobby) broadcastState() {
	slots := make([]netproto.Slot, 0, l.max)
	for i, c := range l.seats {
		if c != nil {
			slots = append(slots, netproto.Slot{Slot: i, Name: c.name, Faction: l.faction[i], Ready: l.ready[i]})
		}
	}
	o := l.options
	var ri *netproto.ResumeInfo
	if l.fromSave != nil {
		ri = l.fromSave.info()
	}
	for i, c := range l.seats {
		if c != nil {
			c.msg(netproto.Msg{T: netproto.TLobby, Lobby: l.id, Name: l.name, Host: l.host, Max: l.max,
				Options: &o, Slots: slots, You: i, Resume: ri})
		}
	}
}

// control handles a lobby message from c.
func (l *lobby) control(c *client, m netproto.Msg) {
	switch m.T {
	case netproto.TFaction:
		if l.started {
			c.fail(netproto.ErrStarted, "game already started")
			return
		}
		if m.Faction < 0 || m.Faction > 2 || l.fromSave != nil && !l.fromSave.factions()[m.Faction] {
			c.fail(netproto.ErrBadRequest, "faction")
			return
		}
		for i, f := range l.faction {
			if i != c.slot && l.seats[i] != nil && f == m.Faction {
				c.fail(netproto.ErrState, "faction taken")
				return
			}
		}
		l.faction[c.slot], l.ready[c.slot] = m.Faction, false
		l.broadcastState()
	case netproto.TReady:
		if l.started {
			return
		}
		if m.Ready && l.faction[c.slot] < 0 {
			c.fail(netproto.ErrNotReady, "pick a faction first")
			return
		}
		l.ready[c.slot] = m.Ready
		l.broadcastState()
	case netproto.TStart:
		l.start(c)
	case netproto.TChat:
		text := strings.TrimSpace(m.Text)
		if !netproto.ValidText(text, netproto.MaxChat) {
			c.fail(netproto.ErrBadRequest, "chat text")
			return
		}
		out := netproto.Msg{T: netproto.TChat, From: c.slot, Text: text}
		if m.To < 0 {
			l.broadcast(out)
		} else if m.To < len(l.seats) && l.seats[m.To] != nil {
			l.seats[m.To].msg(out)
			if m.To != c.slot {
				c.msg(out)
			}
		}
	case netproto.TLoaded:
		if l.phase == phaseResync {
			l.resyncLoaded(c)
		} else {
			l.loadedBy(c)
		}
	case netproto.TPause:
		// The original (the Pause key): any player pauses, any player
		// resumes; DV.tdb 199 / 200 on every screen.
		if m.Pause {
			l.pause(netproto.ReasonPlayer, c.slot)
		} else {
			l.resume(c.slot)
		}
	case netproto.THash:
		l.hash(c, m)
	case netproto.TSave:
		l.requestSave(c, m.Name)
	case netproto.TSeat:
		l.seatMode(c, m)
	default:
		c.fail(netproto.ErrBadRequest, "unknown message "+m.T)
	}
}

// start is the host's Start: every seated player has a distinct faction
// and is ready, and there are at least two. The server draws the seeds
// (A.1's host seed and 0xFD) and sends the start record.
func (l *lobby) start(c *client) {
	switch {
	case l.started:
		c.fail(netproto.ErrStarted, "game already started")
		return
	case c.slot != l.host:
		c.fail(netproto.ErrNotHost, "only the host starts")
		return
	case l.players() < netproto.MinPlayers:
		c.fail(netproto.ErrNotReady, "not enough players")
		return
	}
	var humans []netproto.Human
	for i, s := range l.seats {
		if s == nil {
			continue
		}
		if l.faction[i] < 0 || !l.ready[i] {
			c.fail(netproto.ErrNotReady, "every player must pick a faction and be ready")
			return
		}
		humans = append(humans, netproto.Human{Faction: l.faction[i], Slot: i, Name: s.name})
	}
	if l.fromSave != nil {
		l.startResume(c)
		return
	}
	l.initGame()
	l.game = randomID()
	seed, cluster := l.srv.cfg.Seed()
	o := l.options
	l.startMsg = netproto.Msg{T: netproto.TStart, Seed: seed, ClusterSeed: cluster, Options: &o, Humans: humans,
		Reference: l.faction[l.host], TurnTicks: netproto.TurnTicks, Delay: netproto.TurnDelay}
	for i, s := range l.seats {
		if s == nil {
			continue
		}
		l.member[i], l.tickets[i], l.names[i] = true, randomTicket(), s.name
		l.sendStart(s, i) // the ticket is the recipient's only
	}
	l.srv.cfg.Logf("lobby %s: started with %d players", l.id, len(humans))
}

// initGame sets up a started game's membership state.
func (l *lobby) initGame() {
	l.started, l.phase = true, phaseLoading
	l.loaded = make([]bool, l.max)
	l.member, l.dropped, l.rejoining = make([]bool, l.max), make([]bool, l.max), make([]bool, l.max)
	l.tickets, l.graceGen = make([]string, l.max), make([]int, l.max)
	l.names, l.open = make([]string, l.max), make([]bool, l.max)
}

// loadedBy is 0x51's barrier: when every player has loaded, turns 0 …
// delay−1 are released empty (a resumed game's save turn S … S+delay−1).
// c is nil for a re-check after a player left.
func (l *lobby) loadedBy(c *client) {
	if l.phase != phaseLoading {
		return
	}
	if c != nil {
		l.loaded[c.slot] = true
	}
	any := false
	for i := range l.seats {
		if l.live(i) {
			if !l.loaded[i] {
				return
			}
			any = true
		}
	}
	if !any {
		return // every member dropped: wait for a rejoin
	}
	l.phase = phaseRunning
	l.expect = make([]uint32, l.max)
	l.batches = map[uint32][][]sim.Command{}
	l.have = map[uint32][]bool{}
	l.hashes = map[uint32][]string{}
	end := l.base + netproto.TurnDelay
	for i := range l.expect {
		l.expect[i] = end
	}
	for t := l.base; t < end; t++ {
		var cmds []sim.Command
		if t == l.base {
			cmds, l.inject = l.inject, nil // a takeover during loading or a resumed game's AI seats
		}
		l.release(t, cmds)
	}
	l.next, l.autoTurn = end, end
	if l.fromSave != nil {
		l.fromSave.data = nil // a later rejoin reloads through a resync
	}
	l.armAutosave()
	// A member that dropped while loading has no World: it rejoins
	// through a resync of turn delay.
	l.settle(-1)
}

// batch takes a client's commands for its next turn, stamps them with the
// sender's faction and releases every complete turn.
func (l *lobby) batch(c *client, data []byte) {
	if len(data) > 0 && data[0] == netproto.FrameSnapUp {
		l.snapUp(c, data)
		return
	}
	if len(data) > 0 && data[0] == netproto.FrameSaveUp {
		l.saveUp(c, data)
		return
	}
	if (l.phase != phaseRunning && l.phase != phasePaused && l.phase != phaseResync) || !l.member[c.slot] || l.rejoining[c.slot] {
		c.fail(netproto.ErrState, "game not running")
		return
	}
	turn, cmds, err := netproto.DecodeBatch(data)
	if err != nil {
		c.fail(netproto.ErrBadRequest, "malformed batch")
		return
	}
	if turn != l.expect[c.slot] {
		c.fail(netproto.ErrBadRequest, "batch out of order")
		return
	}
	l.expect[c.slot]++
	kept := cmds[:0]
	for _, cmd := range cmds {
		if cmd.Op == sim.CmdSpeed {
			continue // a network game keeps the normal speed (B.8)
		}
		if cmd.Op == sim.CmdAITakeover {
			continue // the server's own (B.7)
		}
		cmd.Player = int32(l.faction[c.slot]) // the server's attribution, never the client's
		kept = append(kept, cmd)
	}
	if l.batches[turn] == nil {
		l.batches[turn] = make([][]sim.Command, l.max)
		l.have[turn] = make([]bool, l.max)
	}
	l.batches[turn][c.slot] = kept
	l.have[turn][c.slot] = true
	l.flush()
}

// flush releases turns while every seated player's batch is in.
func (l *lobby) flush() {
	for l.phase == phaseRunning && !l.held() {
		have := l.have[l.next]
		if have == nil {
			return
		}
		for i := range l.seats {
			if l.member[i] && !have[i] {
				return
			}
		}
		var all []sim.Command
		for _, b := range l.batches[l.next] { // slot order
			all = append(all, b...)
		}
		all = append(all, l.inject...) // the server's commands last
		l.inject = nil
		delete(l.batches, l.next)
		delete(l.have, l.next)
		l.release(l.next, all)
		l.next++
	}
}

func (l *lobby) release(turn uint32, cmds []sim.Command) {
	b, err := netproto.EncodeTurn(turn, cmds)
	if err != nil {
		l.srv.cfg.Logf("lobby %s: turn %d: %v", l.id, turn, err)
		return
	}
	for _, c := range l.seats {
		if c != nil {
			c.send(frame{binary: true, data: b})
		}
	}
}

// hash compares the players' state hashes for a turn; a mismatch pauses
// the game.
func (l *lobby) hash(c *client, m netproto.Msg) {
	if m.Resync {
		l.resyncHash(c, m)
		return
	}
	if m.Saving {
		l.saveHash(c, m)
		return
	}
	if !l.live(c.slot) {
		return
	}
	if (l.phase != phaseRunning && l.phase != phasePaused) || l.reason == netproto.ReasonDesync || m.Hash == "" || m.Turn >= l.next || (m.Turn+1)%netproto.HashInterval != 0 {
		return
	}
	hs := l.hashes[m.Turn]
	if hs == nil {
		hs = make([]string, l.max)
		l.hashes[m.Turn] = hs
	}
	if hs[c.slot] != "" {
		return
	}
	hs[c.slot] = m.Hash
	l.compare(m.Turn)
}

// compare checks turn's hashes once every seated player sent one.
func (l *lobby) compare(turn uint32) {
	hs := l.hashes[turn]
	first := ""
	for i := range l.seats {
		if !l.live(i) {
			continue
		}
		if hs[i] == "" {
			return
		}
		if first == "" {
			first = hs[i]
		} else if hs[i] != first {
			l.desync(turn)
			break
		}
	}
	delete(l.hashes, turn)
}

// compareAll re-checks every pending hash window after a seat went.
func (l *lobby) compareAll() {
	for turn := range l.hashes {
		l.compare(turn)
	}
}

func randomTicket() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func sortLobbies(ls []netproto.LobbyInfo) {
	sort.Slice(ls, func(i, j int) bool { return ls[i].ID < ls[j].ID })
}
