package lobby

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// sendBatches sends every client's (empty) batch for turn.
func sendBatches(t *testing.T, turn uint32, xs ...*tc) {
	t.Helper()
	for _, x := range xs {
		if err := x.c.SendBatch(turn, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// saveFrames uploads a save snapshot as the donor (packed and sent in
// the background).
func saveFrames(t *testing.T, x *tc, turn uint32, raw string) {
	t.Helper()
	if err := x.c.SendSave(turn, []byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func unpackFile(t *testing.T, st *store, id string) (saveHeader, string) {
	t.Helper()
	h, data, err := st.data(id)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := netclient.Unpack(data)
	if err != nil {
		t.Fatal(err)
	}
	return h, string(raw)
}

// TestSaveStoresVerifiedSnapshot: a player's save holds the save turn
// until every hash is in, then stores the donor's snapshot with the
// game's header and tells everyone.
func TestSaveStoresVerifiedSnapshot(t *testing.T) {
	s, hs := newTestServer(t, Config{Saves: t.TempDir()})
	a, b := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b")
	startGame(t, a, b)

	b.send(netproto.Msg{T: netproto.TSave, Name: ""})
	if m := b.want(netproto.TError); m.Code != netproto.ErrBadRequest {
		t.Fatalf("empty name: %+v", m)
	}
	b.send(netproto.Msg{T: netproto.TSave, Name: "evening"})
	var req netproto.Msg
	for _, x := range []*tc{a, b} {
		req = x.want(netproto.TSave)
		if req.Turn != netproto.TurnDelay || req.From != 0 {
			t.Fatalf("save request %+v", req)
		}
	}
	b.send(netproto.Msg{T: netproto.TSave, Name: "again"})
	if m := b.want(netproto.TError); m.Code != netproto.ErrBusy {
		t.Fatalf("second save: %+v", m)
	}
	sendBatches(t, req.Turn, a, b)
	noTurn(t, a) // held for the hashes
	b.send(netproto.Msg{T: netproto.THash, Turn: req.Turn - 1, Hash: "h", Saving: true})
	noTurn(t, a)
	a.send(netproto.Msg{T: netproto.THash, Turn: req.Turn - 1, Hash: "h", Saving: true})
	if tr := a.turn(); tr.Turn != req.Turn {
		t.Fatalf("turn %d released, want %d", tr.Turn, req.Turn)
	}
	saveFrames(t, a, req.Turn, "world")
	for _, x := range []*tc{a, b} {
		m := x.want(netproto.TSaved)
		if m.Fail || m.Name != "evening" || m.Auto || m.ID == "" {
			t.Fatalf("saved %+v", m)
		}
		req.ID = m.ID
	}
	h, raw := unpackFile(t, s.store, req.ID)
	if raw != "world" || h.Turn != req.Turn || h.Lobby != "g" || h.Reference != 0 || h.Build != "b" || h.Digest != "d" ||
		len(h.Humans) != 2 || h.Humans[1].Name != "bob" || h.Humans[1].Faction != 1 || h.Game == "" {
		t.Fatalf("header %+v, snapshot %q", h, raw)
	}
	a.send(netproto.Msg{T: netproto.TSaves})
	if l := a.want(netproto.TSaveList); len(l.Saves) != 1 || l.Saves[0].ID != req.ID || l.Saves[0].Lobby != "g" {
		t.Fatalf("save list %+v", l.Saves)
	}
}

// TestSaveHashMismatchDesyncs: differing hashes at the save turn are a
// desync and store nothing.
func TestSaveHashMismatchDesyncs(t *testing.T) {
	s, hs := newTestServer(t, Config{Saves: t.TempDir()})
	a, b := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b")
	startGame(t, a, b)
	a.send(netproto.Msg{T: netproto.TSave, Name: "x"})
	req := b.want(netproto.TSave)
	saveFrames(t, a, req.Turn, "world")
	a.send(netproto.Msg{T: netproto.THash, Turn: req.Turn - 1, Hash: "one", Saving: true})
	b.send(netproto.Msg{T: netproto.THash, Turn: req.Turn - 1, Hash: "two", Saving: true})
	if m := b.want(netproto.TSaved); !m.Fail {
		t.Fatalf("saved %+v", m)
	}
	if m := b.want(netproto.TDesync); m.Turn != req.Turn-1 {
		t.Fatalf("desync %+v", m)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(s.store.list("d")); n != 0 {
		t.Fatalf("%d saves stored", n)
	}
}

// TestSaveDonorDrops: the donor leaving before its upload abandons the
// save.
func TestSaveDonorDrops(t *testing.T) {
	s, hs := newTestServer(t, Config{Saves: t.TempDir()})
	a, b, c := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b"), dial(t, hs, "carol", "b")
	startGame(t, a, b, c)
	c.send(netproto.Msg{T: netproto.TSave, Name: "x"})
	req := c.want(netproto.TSave)
	for _, x := range []*tc{a, b, c} {
		x.send(netproto.Msg{T: netproto.THash, Turn: req.Turn - 1, Hash: "h", Saving: true})
	}
	a.c.Close()
	if m := b.want(netproto.TSaved); !m.Fail {
		t.Fatalf("saved %+v", m)
	}
	if n := len(s.store.list("d")); n != 0 {
		t.Fatalf("%d saves stored", n)
	}
	// A save is refused while the game is paused for the drop.
	b.send(netproto.Msg{T: netproto.TSave, Name: "y"})
	if m := b.want(netproto.TError); m.Code != netproto.ErrBusy {
		t.Fatalf("save during a disconnect pause: %+v", m)
	}
}

// TestAutosaveRollsSlot: the autosave runs on its timer once turns were
// released and replaces the game's one autosave.
func TestAutosaveRollsSlot(t *testing.T) {
	s, hs := newTestServer(t, Config{Saves: t.TempDir(), Autosave: 150 * time.Millisecond})
	a, b := dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b")
	startGame(t, a, b)
	noTurn(t, a)
	select {
	case m := <-a.c.Msgs:
		t.Fatalf("autosave without progress: %+v", m)
	default:
	}
	var ids []string
	turn := uint32(netproto.TurnDelay)
	for range 2 {
		sendBatches(t, turn, a, b)
		a.turn()
		b.turn()
		turn++
		req := a.want(netproto.TSave)
		b.want(netproto.TSave)
		if req.Turn != turn {
			t.Fatalf("autosave turn %d, want %d", req.Turn, turn)
		}
		for _, x := range []*tc{a, b} {
			x.send(netproto.Msg{T: netproto.THash, Turn: req.Turn - 1, Hash: "h", Saving: true})
		}
		saveFrames(t, a, req.Turn, "w")
		m := b.want(netproto.TSaved)
		if m.Fail || !m.Auto {
			t.Fatalf("saved %+v", m)
		}
		ids = append(ids, m.ID)
	}
	if ids[0] != ids[1] || len(s.store.list("d")) != 1 {
		t.Fatalf("autosave ids %v, %d saves", ids, len(s.store.list("d")))
	}
	if h, _ := s.store.header(ids[0]); h.Turn != turn || !h.Auto {
		t.Fatalf("autosave header %+v", h)
	}
}

func testHeader(id string, auto bool, created int64) saveHeader {
	return saveHeader{Version: saveVersion, ID: id, Game: "abcdef012345", Name: id, Auto: auto, Created: created,
		Lobby: "g", Digest: "d", Build: "b", TurnTicks: netproto.TurnTicks, Delay: netproto.TurnDelay,
		Humans: []netproto.Human{{Faction: 0, Name: "alice"}, {Faction: 2, Name: "bob"}, {Faction: 1, Name: "carol"}}}
}

// TestSaveStore: eviction of the oldest autosave, refusal when only named
// saves are left, the digest filter, deletion and the index across a
// restart (unreadable files skipped).
func TestSaveStore(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir, 2, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	put := func(h saveHeader) error { return st.put(h, []byte("data")) }
	if err := put(testHeader("auto-aaaaaaaa", true, 1)); err != nil {
		t.Fatal(err)
	}
	if err := put(testHeader("bbbbbbbb", false, 2)); err != nil {
		t.Fatal(err)
	}
	if err := put(testHeader("cccccccc", false, 3)); err != nil { // evicts the autosave
		t.Fatal(err)
	}
	if _, ok := st.header("auto-aaaaaaaa"); ok {
		t.Fatal("the autosave was not evicted")
	}
	if err := put(testHeader("dddddddd", false, 4)); err != errStoreFull {
		t.Fatalf("named save into a full store: %v", err)
	}
	if err := put(testHeader("../evil", false, 5)); err == nil {
		t.Fatal("a path id was accepted")
	}
	other := testHeader("eeeeeeee", false, 6)
	other.Digest = "other"
	if st.room(other.ID, false) {
		t.Fatal("room in a full store")
	}
	if l := st.list("d"); len(l) != 2 || l[0].ID != "cccccccc" {
		t.Fatalf("list %+v", l)
	}
	if !st.remove("bbbbbbbb") || st.remove("bbbbbbbb") {
		t.Fatal("remove")
	}
	if err := put(other); err != nil {
		t.Fatal(err)
	}
	if l := st.list("d"); len(l) != 1 {
		t.Fatalf("digest filter: %+v", l)
	}
	if err := os.WriteFile(filepath.Join(dir, "ffffffff"+saveExt), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := openStore(dir, 2, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.index) != 2 {
		t.Fatalf("reopened index %v", again.index)
	}
	if _, data, err := again.data("cccccccc"); err != nil || string(data) != "data" {
		t.Fatalf("data %q %v", data, err)
	}
}

// resumeFixture stores a three-player save (alice 0, bob 2, carol 1) at
// turn 120.
func resumeFixture(t *testing.T, s *Server) saveHeader {
	t.Helper()
	h := testHeader("0123456789ab", false, 10)
	h.Turn, h.Reference, h.Options = 120, 2, *testOptions
	packed, err := netclient.Pack([]byte("saved world"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.put(h, packed); err != nil {
		t.Fatal(err)
	}
	return h
}

// resumeStart creates the resume lobby with alice (host) and bob, sets
// carol's faction to AI or wait and starts: both get the start record and
// the stored snapshot and load it.
func resumeStart(t *testing.T, hs *httptest.Server, h saveHeader, ai bool) (id string, a, b *tc) {
	t.Helper()
	a, b = dial(t, hs, "alice", "b"), dial(t, hs, "bob", "b")
	a.send(netproto.Msg{T: netproto.TCreate, Save: h.ID})
	lb := a.want(netproto.TLobby)
	if lb.Max != 3 || lb.Resume == nil || lb.Resume.Turn != 120 || len(lb.Resume.Humans) != 3 || *lb.Options != *testOptions {
		t.Fatalf("resume lobby %+v", lb)
	}
	if lb.Slots[0].Faction != 0 {
		t.Fatalf("alice's faction not preselected: %+v", lb.Slots)
	}
	id = lb.Lobby
	b.send(netproto.Msg{T: netproto.TJoin, Lobby: id})
	if s := b.want(netproto.TLobby).Slots; len(s) != 2 || s[1].Faction != 2 {
		t.Fatalf("bob's faction not preselected: %+v", s)
	}
	b.send(netproto.Msg{T: netproto.TSeat, Faction: 1, AI: true})
	if m := b.want(netproto.TError); m.Code != netproto.ErrNotHost {
		t.Fatalf("guest's seat: %+v", m)
	}
	a.send(netproto.Msg{T: netproto.TSeat, Faction: 1, AI: ai})
	for _, x := range []*tc{a, b} {
		x.send(netproto.Msg{T: netproto.TReady, Ready: true})
	}
	a.waitReady(2)
	a.send(netproto.Msg{T: netproto.TStart})
	for _, x := range []*tc{a, b} {
		st := x.want(netproto.TStart)
		if st.Resume == nil || st.Turn != 120 || st.Reference != 2 || len(st.Humans) != 3 || !st.Humans[2].Away ||
			st.Humans[2].Faction != 1 || st.Humans[2].Name != "carol" || st.Ticket == "" {
			t.Fatalf("start %+v", st)
		}
		select {
		case snap := <-x.c.Snaps:
			raw, err := netclient.Unpack(snap.Data)
			if err != nil || string(raw) != "saved world" || snap.Turn != 120 {
				t.Fatalf("snapshot %q %v", raw, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no snapshot")
		}
		x.send(netproto.Msg{T: netproto.TLoaded})
	}
	return id, a, b
}

// TestResumeLobby: a resume lobby limits the factions, preselects by
// name, loads every seat from the save; an AI seat is taken over in the
// save turn, a wait seat pauses the game until a latecomer claims it
// without a ticket.
func TestResumeLobby(t *testing.T) {
	s, hs := newTestServer(t, Config{Saves: t.TempDir(), Grace: 5 * time.Second})
	h := resumeFixture(t, s)

	// An unknown save is refused.
	x := dial(t, hs, "zed", "b")
	x.send(netproto.Msg{T: netproto.TCreate, Save: "deadbeef00"})
	if m := x.want(netproto.TError); m.Code != netproto.ErrNotFound {
		t.Fatalf("unknown save: %+v", m)
	}

	_, a, b := resumeStart(t, hs, h, true)
	for _, x := range []*tc{a, b} {
		tr := x.turn()
		if tr.Turn != 120 || len(tr.Commands) != 1 || tr.Commands[0].Op != sim.CmdAITakeover || tr.Commands[0].Player != 1 {
			t.Fatalf("first turn %+v: want carol's takeover", tr)
		}
		x.turn()
		x.turn()
	}
	sendBatches(t, 123, a, b)
	if tr := a.turn(); tr.Turn != 123 {
		t.Fatalf("turn %d after the resume", tr.Turn)
	}
	a.send(netproto.Msg{T: netproto.TLeave})
	b.send(netproto.Msg{T: netproto.TLeave})

	// Wait: carol's seat is a dropped member; dave claims it.
	id, a, b := resumeStart(t, hs, h, false)
	for _, x := range []*tc{a, b} {
		if m := x.want(netproto.TPaused); m.Reason != netproto.ReasonDisconnect || m.From != 2 {
			t.Fatalf("paused %+v", m)
		}
		for range netproto.TurnDelay {
			if tr := x.turn(); len(tr.Commands) != 0 {
				t.Fatalf("turn %+v", tr)
			}
		}
	}
	d := dial(t, hs, "dave", "b")
	d.send(netproto.Msg{T: netproto.TList})
	var info netproto.LobbyInfo
	for _, l := range d.want(netproto.TLobbies).Lobbies {
		if l.ID == id {
			info = l
		}
	}
	if !info.Started || !info.Resume || len(info.Open) != 1 || info.Open[0] != 1 {
		t.Fatalf("lobby row %+v", info)
	}
	d.send(netproto.Msg{T: netproto.TRejoin, Lobby: id, Faction: 0})
	if m := d.want(netproto.TError); m.Code != netproto.ErrRejoin {
		t.Fatalf("claim of a seated faction: %+v", m)
	}
	d.send(netproto.Msg{T: netproto.TRejoin, Lobby: id, Faction: 1})
	if st := d.want(netproto.TStart); !st.Rejoin || st.Ticket == "" || st.Turn != 123 {
		t.Fatalf("claim start %+v", st)
	}
	if m := a.want(netproto.TResync); m.Turn != 123 || m.From != 0 {
		t.Fatalf("resync %+v", m)
	}
}

// TestResumeWaitSeatExpires: an unclaimed wait seat goes to the AI when
// its grace runs out.
func TestResumeWaitSeatExpires(t *testing.T) {
	s, hs := newTestServer(t, Config{Saves: t.TempDir(), Grace: 300 * time.Millisecond})
	h := resumeFixture(t, s)
	_, a, b := resumeStart(t, hs, h, false)
	for _, x := range []*tc{a, b} {
		for range netproto.TurnDelay {
			x.turn()
		}
	}
	if l := a.want(netproto.TLeft); l.Slot != 2 || l.Reason != netproto.ReasonAI {
		t.Fatalf("left %+v", l)
	}
	a.want(netproto.TResumed)
	sendBatches(t, 123, a, b)
	if tr := a.turn(); tr.Turn != 123 || len(tr.Commands) != 1 || tr.Commands[0].Op != sim.CmdAITakeover || tr.Commands[0].Player != 1 {
		t.Fatalf("turn %+v: want carol's takeover", tr)
	}
}
