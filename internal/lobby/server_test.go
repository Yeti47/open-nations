package lobby

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

const testSecret = "0123456789abcdef-test"

func newTestServer(t *testing.T, cfg Config) (*Server, *httptest.Server) {
	t.Helper()
	if cfg.Secret == "" {
		cfg.Secret = testSecret
	}
	cfg.Logf = t.Logf
	if cfg.Seed == nil {
		cfg.Seed = func() (int32, uint32) { return 4242, 77 }
	}
	s := New(cfg)
	hs := httptest.NewServer(s)
	t.Cleanup(hs.Close)
	return s, hs
}

func get(t *testing.T, url, auth, xff string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url+netproto.Path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// TestAuthGate: no secret or a wrong one is 401 before any upgrade and
// leaves no state; five failures block the address (429), others are not
// affected.
func TestAuthGate(t *testing.T) {
	s, hs := newTestServer(t, Config{TrustProxy: true})
	if c := get(t, hs.URL, "", "10.0.0.1"); c != http.StatusUnauthorized {
		t.Fatalf("no secret: %d", c)
	}
	if c := get(t, hs.URL, "Bearer wrong-secret-xxxxxxxx", "10.0.0.1"); c != http.StatusUnauthorized {
		t.Fatalf("wrong secret: %d", c)
	}
	if c := get(t, hs.URL, testSecret, "10.0.0.1"); c != http.StatusUnauthorized {
		t.Fatalf("secret without Bearer: %d", c)
	}
	for range 2 {
		get(t, hs.URL, "Bearer nope", "10.0.0.1")
	}
	if c := get(t, hs.URL, "Bearer "+testSecret, "10.0.0.1"); c != http.StatusTooManyRequests {
		t.Fatalf("blocked address with the right secret: %d", c)
	}
	// The right secret from another address reaches the upgrade (a plain
	// GET is not a WebSocket handshake, so the upgrade itself fails).
	if c := get(t, hs.URL, "Bearer "+testSecret, "10.0.0.2"); c == http.StatusUnauthorized || c == http.StatusTooManyRequests {
		t.Fatalf("other address: %d", c)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.lobbies) != 0 || s.conns != 0 {
		t.Fatalf("state after refused requests: %d lobbies, %d conns", len(s.lobbies), s.conns)
	}
}

type tc struct {
	t *testing.T
	c *netclient.Conn
}

func dial(t *testing.T, hs *httptest.Server, name, build string) *tc {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := netclient.Dial(ctx, hs.URL, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	x := &tc{t, c}
	x.send(netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: build, Digest: "d", Name: name})
	x.want(netproto.TWelcome)
	return x
}

func (x *tc) send(m netproto.Msg) {
	x.t.Helper()
	if err := x.c.Send(m); err != nil {
		x.t.Fatal(err)
	}
}

// want returns the next message of type typ, skipping lobby updates.
func (x *tc) want(typ string) netproto.Msg {
	x.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-x.c.Msgs:
			if !ok {
				x.t.Fatalf("connection closed waiting for %s: %v", typ, x.c.Err())
			}
			if m.T == typ {
				return m
			}
			if m.T == netproto.TError && typ != netproto.TError {
				x.t.Fatalf("waiting for %s: error %s %s", typ, m.Code, m.Text)
			}
		case <-timeout:
			x.t.Fatalf("timeout waiting for %s", typ)
		}
	}
}

// waitReady waits for a lobby state with n ready players (messages from
// different connections reach the server in any order).
func (x *tc) waitReady(n int) {
	x.t.Helper()
	for {
		ready := 0
		for _, s := range x.want(netproto.TLobby).Slots {
			if s.Ready {
				ready++
			}
		}
		if ready == n {
			return
		}
	}
}

func (x *tc) turn() netclient.Turn {
	x.t.Helper()
	select {
	case tr, ok := <-x.c.Turns:
		if !ok {
			x.t.Fatalf("closed: %v", x.c.Err())
		}
		return tr
	case <-time.After(5 * time.Second):
		x.t.Fatal("timeout waiting for a turn")
	}
	return netclient.Turn{}
}

var testOptions = &netproto.Options{MapSize: 7, Tech: 1, Wealth: 1, Density: 1}

// TestLobbyFlowAndRelay: the lobby rules, the start barrier, the
// server's attribution (a spoofed player is overwritten), the host-only
// speed and the turn order.
func TestLobbyFlowAndRelay(t *testing.T) {
	_, hs := newTestServer(t, Config{})
	a := dial(t, hs, "alice", "b1")
	b := dial(t, hs, "bob", "b1")
	odd := dial(t, hs, "eve", "b2")

	a.send(netproto.Msg{T: netproto.TCreate, Name: "game", Max: 2, Options: testOptions})
	st := a.want(netproto.TLobby)
	if st.Host != 0 || st.You != 0 {
		t.Fatalf("creator state %+v", st)
	}
	odd.send(netproto.Msg{T: netproto.TJoin, Lobby: st.Lobby})
	if e := odd.want(netproto.TError); e.Code != netproto.ErrMismatch {
		t.Fatalf("other build joined: %+v", e)
	}
	b.send(netproto.Msg{T: netproto.TJoin, Lobby: st.Lobby})
	b.want(netproto.TLobby)

	a.send(netproto.Msg{T: netproto.TFaction, Faction: 2})
	for st := b.want(netproto.TLobby); st.Slots[0].Faction != 2; st = b.want(netproto.TLobby) {
	}
	b.send(netproto.Msg{T: netproto.TFaction, Faction: 2})
	if e := b.want(netproto.TError); e.Code != netproto.ErrState {
		t.Fatalf("taken faction: %+v", e)
	}
	b.send(netproto.Msg{T: netproto.TFaction, Faction: 0})
	a.send(netproto.Msg{T: netproto.TStart})
	if e := a.want(netproto.TError); e.Code != netproto.ErrNotReady {
		t.Fatalf("start before ready: %+v", e)
	}
	a.send(netproto.Msg{T: netproto.TReady, Ready: true})
	b.send(netproto.Msg{T: netproto.TReady, Ready: true})
	a.waitReady(2)
	b.waitReady(2)
	b.send(netproto.Msg{T: netproto.TStart})
	if e := b.want(netproto.TError); e.Code != netproto.ErrNotHost {
		t.Fatalf("guest started: %+v", e)
	}
	a.send(netproto.Msg{T: netproto.TStart})
	sa, sb := a.want(netproto.TStart), b.want(netproto.TStart)
	if sa.Seed != 4242 || sb.Seed != sa.Seed || sa.Reference != 2 || len(sa.Humans) != 2 || sa.Delay != netproto.TurnDelay {
		t.Fatalf("start records %+v / %+v", sa, sb)
	}

	a.send(netproto.Msg{T: netproto.TLoaded})
	select {
	case <-a.c.Turns:
		t.Fatal("turn released before every player loaded")
	case <-time.After(100 * time.Millisecond):
	}
	b.send(netproto.Msg{T: netproto.TLoaded})
	for want := uint32(0); want < netproto.TurnDelay; want++ {
		if tr := a.turn(); tr.Turn != want || len(tr.Commands) != 0 {
			t.Fatalf("a: turn %+v, want empty %d", tr, want)
		}
		b.turn()
	}

	// Alice (host, faction 2) claims to be faction 0 and sets the speed;
	// Bob (faction 0) claims faction 2 and also sets the speed. Nobody
	// sets the speed in a network game (B.8).
	spoofA := sim.Command{Op: sim.CmdMove, Player: 0, IDs: []uint16{5}, Args: []int32{1, 2}}
	speed := sim.Command{Op: sim.CmdSpeed, Player: 2, Args: []int32{50}}
	if err := a.c.SendBatch(3, []sim.Command{spoofA, speed}); err != nil {
		t.Fatal(err)
	}
	if err := b.c.SendBatch(4, nil); err != nil { // out of order
		t.Fatal(err)
	}
	if e := b.want(netproto.TError); e.Code != netproto.ErrBadRequest {
		t.Fatalf("out-of-order batch: %+v", e)
	}
	spoofB := sim.Command{Op: sim.CmdMove, Player: 2, IDs: []uint16{6}, Args: []int32{3, 4}}
	if err := b.c.SendBatch(3, []sim.Command{spoofB, speed}); err != nil {
		t.Fatal(err)
	}
	tr := a.turn()
	if tr.Turn != 3 || len(tr.Commands) != 2 {
		t.Fatalf("turn 3: %+v", tr)
	}
	got := tr.Commands
	if got[0].Op != sim.CmdMove || got[0].Player != 2 || got[1].Op != sim.CmdMove || got[1].Player != 0 {
		t.Fatalf("turn 3 commands (slot order, stamped, speed dropped): %+v", got)
	}
	if tb := b.turn(); tb.Turn != 3 || len(tb.Commands) != 2 {
		t.Fatalf("b turn 3: %+v", tb)
	}

	// Chat to one player.
	a.send(netproto.Msg{T: netproto.TChat, To: 1, Text: "hello bob"})
	if m := b.want(netproto.TChat); m.From != 0 || m.Text != "hello bob" {
		t.Fatalf("chat %+v", m)
	}
}

// TestDesyncPauses: different hashes for a turn pause the game, and no
// turn is released after it.
func TestDesyncPauses(t *testing.T) {
	_, hs := newTestServer(t, Config{})
	a := dial(t, hs, "alice", "b")
	b := dial(t, hs, "bob", "b")
	a.send(netproto.Msg{T: netproto.TCreate, Name: "g", Max: 2, Options: testOptions})
	id := a.want(netproto.TLobby).Lobby
	b.send(netproto.Msg{T: netproto.TJoin, Lobby: id})
	for i, x := range []*tc{a, b} {
		x.send(netproto.Msg{T: netproto.TFaction, Faction: i})
		x.send(netproto.Msg{T: netproto.TReady, Ready: true})
	}
	a.waitReady(2)
	a.send(netproto.Msg{T: netproto.TStart})
	for _, x := range []*tc{a, b} {
		x.want(netproto.TStart)
		x.send(netproto.Msg{T: netproto.TLoaded})
	}
	// A client sends batches only once turn 0 is released (Lockstep).
	for _, x := range []*tc{a, b} {
		for range netproto.TurnDelay {
			x.turn()
		}
	}
	last := uint32(netproto.HashInterval - 1)
	for turn := uint32(netproto.TurnDelay); turn <= last+netproto.TurnDelay; turn++ {
		for _, x := range []*tc{a, b} {
			if err := x.c.SendBatch(turn, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	for {
		if tr := a.turn(); tr.Turn == last+netproto.TurnDelay {
			break
		}
	}
	a.send(netproto.Msg{T: netproto.THash, Turn: last, Hash: "aa"})
	b.send(netproto.Msg{T: netproto.THash, Turn: last, Hash: "bb"})
	if m := a.want(netproto.TDesync); m.Turn != last {
		t.Fatalf("desync %+v", m)
	}
	if m := b.want(netproto.TPaused); !strings.Contains(m.Reason, "desync") {
		t.Fatalf("paused %+v", m)
	}
	next := last + netproto.TurnDelay + 1
	for _, x := range []*tc{a, b} {
		if err := x.c.SendBatch(next, nil); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case tr := <-a.c.Turns:
		t.Fatalf("turn %d released after the desync", tr.Turn)
	case <-time.After(150 * time.Millisecond):
	}
}

// startGame seats the clients in a new lobby (the first is the host),
// gives them factions 0, 1, … and starts the game through the 0x51
// barrier; it returns after the empty turns 0 … delay−1.
func startGame(t *testing.T, xs ...*tc) (id string, starts []netproto.Msg) {
	t.Helper()
	xs[0].send(netproto.Msg{T: netproto.TCreate, Name: "g", Max: len(xs), Options: testOptions})
	id = xs[0].want(netproto.TLobby).Lobby
	for _, x := range xs[1:] { // one at a time: the seat order is the join order
		x.send(netproto.Msg{T: netproto.TJoin, Lobby: id})
		x.want(netproto.TLobby)
	}
	for i, x := range xs {
		x.send(netproto.Msg{T: netproto.TFaction, Faction: i})
		x.send(netproto.Msg{T: netproto.TReady, Ready: true})
	}
	xs[0].waitReady(len(xs))
	xs[0].send(netproto.Msg{T: netproto.TStart})
	for _, x := range xs {
		starts = append(starts, x.want(netproto.TStart))
		x.send(netproto.Msg{T: netproto.TLoaded})
	}
	for _, x := range xs {
		for range netproto.TurnDelay {
			x.turn()
		}
	}
	return id, starts
}

func noTurn(t *testing.T, x *tc) {
	t.Helper()
	select {
	case tr := <-x.c.Turns:
		t.Fatalf("turn %d released", tr.Turn)
	case <-time.After(150 * time.Millisecond):
	}
}

// TestPlayerPause: the Pause key pauses every player (DV.tdb 199) and any
// player resumes (200); a dropped connection is not lifted by it.
func TestPlayerPause(t *testing.T) {
	_, hs := newTestServer(t, Config{})
	a, b := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b")
	startGame(t, a, b)
	b.send(netproto.Msg{T: netproto.TPause, Pause: true})
	for _, x := range []*tc{a, b} {
		if m := x.want(netproto.TPaused); m.Reason != netproto.ReasonPlayer || m.From != 1 {
			t.Fatalf("paused %+v", m)
		}
	}
	for _, x := range []*tc{a, b} {
		if err := x.c.SendBatch(netproto.TurnDelay, nil); err != nil {
			t.Fatal(err)
		}
	}
	noTurn(t, a)
	a.send(netproto.Msg{T: netproto.TPause, Pause: false})
	if m := b.want(netproto.TResumed); m.From != 0 {
		t.Fatalf("resumed %+v", m)
	}
	if tr := a.turn(); tr.Turn != netproto.TurnDelay {
		t.Fatalf("turn after resume: %d", tr.Turn)
	}
	b.turn()

	// A player pause, then a drop: the Pause key no longer resumes.
	a.send(netproto.Msg{T: netproto.TPause, Pause: true})
	a.want(netproto.TPaused)
	b.c.Close()
	if m := a.want(netproto.TLeft); m.Slot != 1 || m.Reason != netproto.ReasonDisconnect {
		t.Fatalf("left %+v", m)
	}
	if m := a.want(netproto.TPaused); m.Reason != netproto.ReasonDisconnect {
		t.Fatalf("paused %+v", m)
	}
	a.send(netproto.Msg{T: netproto.TPause, Pause: false})
	if err := a.c.SendBatch(netproto.TurnDelay+1, nil); err != nil {
		t.Fatal(err)
	}
	noTurn(t, a)
}

// TestLeaveDuringGame: a player who leaves on purpose is gone for good;
// the others go on without a pause and the host passes on.
func TestLeaveDuringGame(t *testing.T) {
	_, hs := newTestServer(t, Config{})
	a, b, c := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b"), dial(t, hs, "carol", "b")
	startGame(t, a, b, c)
	// Turn 3: everyone's batch; turn 4: only b and c, then the host leaves.
	for _, x := range []*tc{a, b, c} {
		if err := x.c.SendBatch(3, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []*tc{a, b, c} {
		x.turn()
	}
	for _, x := range []*tc{b, c} {
		if err := x.c.SendBatch(4, nil); err != nil {
			t.Fatal(err)
		}
	}
	noTurn(t, b)
	a.send(netproto.Msg{T: netproto.TLeave})
	for _, x := range []*tc{b, c} {
		if m := x.want(netproto.TLeft); m.Slot != 0 || m.Host != 1 || m.Reason != netproto.ReasonLeave {
			t.Fatalf("left %+v", m)
		}
		if tr := x.turn(); tr.Turn != 4 {
			t.Fatalf("turn %d after the leave, want 4", tr.Turn)
		}
	}
	// The remaining players' commands keep their attribution; the speed
	// is dropped even from the new host.
	speed := sim.Command{Op: sim.CmdSpeed, Args: []int32{50}}
	move := sim.Command{Op: sim.CmdMove, IDs: []uint16{7}, Args: []int32{1, 1}}
	if err := b.c.SendBatch(5, []sim.Command{speed, move}); err != nil {
		t.Fatal(err)
	}
	if err := c.c.SendBatch(5, []sim.Command{speed}); err != nil {
		t.Fatal(err)
	}
	tr := b.turn()
	if len(tr.Commands) != 1 || tr.Commands[0].Op != sim.CmdMove || tr.Commands[0].Player != 1 {
		t.Fatalf("turn 5 %+v: want only the new host's move", tr)
	}
	// Hashes: the left player is not waited for.
	for turn := uint32(6); turn < netproto.HashInterval; turn++ {
		for _, x := range []*tc{b, c} {
			if err := x.c.SendBatch(turn, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	last := uint32(netproto.HashInterval - 1)
	for {
		if tr := b.turn(); tr.Turn == last-netproto.TurnDelay {
			break
		}
	}
	b.send(netproto.Msg{T: netproto.THash, Turn: last - netproto.TurnDelay, Hash: "x"}) // not a hash turn: ignored
	for {
		if tr := b.turn(); tr.Turn == last {
			break
		}
	}
	for _, x := range []*tc{b, c} {
		x.send(netproto.Msg{T: netproto.THash, Turn: last, Hash: "same"})
	}
	if err := b.c.SendBatch(netproto.HashInterval, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.c.SendBatch(netproto.HashInterval, nil); err != nil {
		t.Fatal(err)
	}
	for {
		if tr := c.turn(); tr.Turn == netproto.HashInterval {
			break
		}
	}
}

// TestResyncDonorDrops: the donor dropping before its snapshot restarts
// the resync with the next live slot; the rejoiner reloads, the still
// dropped donor keeps the game paused until its grace runs out, and then
// CmdAITakeover (never a client's) is in the next turn.
func TestResyncDonorDrops(t *testing.T) {
	_, hs := newTestServer(t, Config{Grace: 600 * time.Millisecond})
	a, b, c := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b"), dial(t, hs, "carol", "b")
	id, starts := startGame(t, a, b, c)

	c.c.Close()
	for _, x := range []*tc{a, b} {
		if m := x.want(netproto.TPaused); m.Reason != netproto.ReasonDisconnect || m.From != 2 || m.Grace != 0 {
			t.Fatalf("paused %+v", m) // Grace is whole seconds: 0 for 600 ms
		}
	}
	c = dial(t, hs, "carol", "b")
	c.send(netproto.Msg{T: netproto.TRejoin, Lobby: id, Slot: 2, Ticket: starts[0].Ticket})
	if m := c.want(netproto.TError); m.Code != netproto.ErrRejoin {
		t.Fatalf("another seat's ticket: %+v", m)
	}
	c.send(netproto.Msg{T: netproto.TRejoin, Lobby: id, Slot: 2, Ticket: starts[2].Ticket})
	if st := c.want(netproto.TStart); !st.Rejoin || st.Turn != netproto.TurnDelay {
		t.Fatalf("rejoin start %+v", st)
	}
	if m := b.want(netproto.TResync); m.From != 0 || m.Turn != netproto.TurnDelay {
		t.Fatalf("resync %+v", m)
	}
	a.want(netproto.TResync)
	a.c.Close() // the donor goes before its snapshot
	m := b.want(netproto.TResync)
	if m.From != 1 {
		t.Fatalf("restarted resync %+v, want donor 1", m)
	}
	b.send(netproto.Msg{T: netproto.THash, Turn: m.Turn - 1, Hash: "h", Resync: true})
	if err := b.c.SendSnapshot(m.Turn, []byte("snapshot")); err != nil {
		t.Fatal(err)
	}
	for _, x := range []*tc{b, c} {
		select {
		case s := <-x.c.Snaps:
			raw, err := netclient.Unpack(s.Data)
			if err != nil || string(raw) != "snapshot" || s.Turn != m.Turn {
				t.Fatalf("snapshot %q %v", raw, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no snapshot")
		}
		x.send(netproto.Msg{T: netproto.TLoaded})
	}
	// Alice is still out: no turns, until her grace ends.
	takeover := sim.Command{Op: sim.CmdAITakeover, Player: 1}
	for turn := m.Turn; turn < m.Turn+netproto.TurnDelay; turn++ {
		if err := b.c.SendBatch(turn, []sim.Command{takeover}); err != nil { // dropped: the server's own
			t.Fatal(err)
		}
	}
	l := c.want(netproto.TLeft)
	if l.Reason == netproto.ReasonDisconnect { // Alice's drop, before the takeover
		l = c.want(netproto.TLeft)
	}
	if l.Slot != 0 || l.Reason != netproto.ReasonAI || l.Host != 1 {
		t.Fatalf("left %+v", l)
	}
	if r := c.want(netproto.TResumed); r.From != 0 {
		t.Fatalf("resumed %+v", r)
	}
	tr := c.turn()
	if tr.Turn != m.Turn || len(tr.Commands) != 1 || tr.Commands[0].Op != sim.CmdAITakeover || tr.Commands[0].Player != 0 {
		t.Fatalf("turn %+v: want only the server's takeover of faction 0", tr)
	}
	// The rejoiner's driver sends its first batch, R+delay, starting turn R.
	if err := c.c.SendBatch(m.Turn+netproto.TurnDelay, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.c.SendBatch(m.Turn+netproto.TurnDelay, nil); err != nil {
		t.Fatal(err)
	}
	if tr := c.turn(); tr.Turn != m.Turn+1 {
		t.Fatalf("turn %d, want %d", tr.Turn, m.Turn+1)
	}
}
