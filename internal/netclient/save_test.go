package netclient_test

import (
	"math/rand"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/lobby"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// playUntil plays the peers with random orders up to tick target (or
// until cond holds, when set).
func playUntil(t *testing.T, env *sim.SnapshotEnv, target int64, cond func() bool, ps ...*rpeer) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		done := true
		for _, p := range ps {
			p.pump(t, *env)
			if p.ls == nil {
				done = false
				continue
			}
			if p.w.Tick() < target {
				if p.rng.Intn(4) == 0 {
					p.ls.Issue(p.randomOrder())
				}
				p.ls.AdvanceTo(target)
				if err := p.ls.Err(); err != nil {
					t.Fatalf("%s: %v", p.name, err)
				}
				done = false
			}
		}
		if cond != nil && cond() || cond == nil && done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(time.Millisecond)
	}
}

func sameState(t *testing.T, ps ...*rpeer) {
	t.Helper()
	want, _ := ps[0].w.StateHash()
	for _, p := range ps[1:] {
		if h, _ := p.w.StateHash(); h != want || p.w.Tick() != ps[0].w.Tick() {
			t.Fatalf("%s differs at tick %d/%d", p.name, p.w.Tick(), ps[0].w.Tick())
		}
	}
}

func (p *rpeer) find(typ string) (netproto.Msg, bool) {
	for _, m := range p.log {
		if m.T == typ {
			return m, true
		}
	}
	return netproto.Msg{}, false
}

// TestSaveAndResume: three peers save a running game on the server and
// play on in sync; after every player left and the server restarted on
// the same directory, two of them resume it (the third faction set to
// AI): both load the saved turn and stay in sync for ten hash windows.
func TestSaveAndResume(t *testing.T) {
	g := loadGameData(t)
	dir := t.TempDir()
	srv := lobby.New(lobby.Config{Secret: secret, Logf: t.Logf, Saves: dir})
	hs := httptest.NewServer(srv)

	names := []string{"amazon", "pimmon", "sajiki"}
	peers := make([]*rpeer, 3)
	for i := range peers {
		peers[i] = &rpeer{peer: peer{name: names[i], faction: i, rng: rand.New(rand.NewSource(int64(i + 1)))}}
		peers[i].dial(t, hs.URL)
	}
	host := peers[1]
	host.send(t, netproto.Msg{T: netproto.TCreate, Name: "campaign night", Max: 3, Options: &netproto.Options{MapSize: 7, Tech: 2, Wealth: 2, Density: 1}})
	lb := host.want(t, netproto.TLobby)
	host.slot = lb.You
	for _, p := range peers {
		if p != host {
			p.send(t, netproto.Msg{T: netproto.TJoin, Lobby: lb.Lobby})
			p.slot = p.want(t, netproto.TLobby).You
		}
	}
	for _, p := range peers {
		p.send(t, netproto.Msg{T: netproto.TFaction, Faction: p.faction})
		p.send(t, netproto.Msg{T: netproto.TReady, Ready: true})
	}
	for ready := 0; ready < 3; {
		ready = 0
		for _, s := range host.want(t, netproto.TLobby).Slots {
			if s.Ready {
				ready++
			}
		}
	}
	host.send(t, netproto.Msg{T: netproto.TStart})
	for _, p := range peers {
		p.st = p.want(t, netproto.TStart)
		p.w = startWorld(t, g, p.st)
		p.ls = netclient.NewLockstep(p.w, p.conn, p.st.TurnTicks, p.st.Delay)
		p.send(t, netproto.Msg{T: netproto.TLoaded})
	}
	ms, _ := g.mdb.ByID(uint32(host.st.Reference))
	env := &sim.SnapshotEnv{Tiles: g.tiles, ODB: g.odb, IDB: g.idb, Weapons: g.wdb, Texts: g.tdb, Mission: ms}

	playUntil(t, env, 600, nil, peers...)
	peers[2].send(t, netproto.Msg{T: netproto.TSave, Name: "before the war"})
	playUntil(t, env, 1<<40, func() bool {
		for _, p := range peers {
			if _, ok := p.find(netproto.TSaved); !ok {
				return false
			}
		}
		return true
	}, peers...)
	saved, _ := peers[0].find(netproto.TSaved)
	req, _ := peers[0].find(netproto.TSave)
	if saved.Fail || saved.ID == "" {
		t.Fatalf("saved %+v", saved)
	}
	// The game goes on in sync after the save.
	at := peers[0].w.Tick()
	playUntil(t, env, at+400, nil, peers...)
	sameState(t, peers...)
	for _, p := range peers {
		p.conn.Close()
	}
	hs.Close()

	// A new server on the same directory: two players resume.
	srv = lobby.New(lobby.Config{Secret: secret, Logf: t.Logf, Saves: dir})
	hs = httptest.NewServer(srv)
	defer hs.Close()
	back := []*rpeer{
		{peer: peer{name: "amazon", faction: 0, rng: rand.New(rand.NewSource(11))}},
		{peer: peer{name: "pimmon", faction: 1, rng: rand.New(rand.NewSource(12))}},
	}
	for _, p := range back {
		p.dial(t, hs.URL)
		defer func(p *rpeer) { p.conn.Close() }(p)
	}
	back[0].send(t, netproto.Msg{T: netproto.TSaves})
	list := back[0].want(t, netproto.TSaveList)
	if len(list.Saves) != 1 || list.Saves[0].ID != saved.ID || list.Saves[0].Name != "before the war" || list.Saves[0].Turn != req.Turn {
		t.Fatalf("save list %+v", list.Saves)
	}
	back[0].send(t, netproto.Msg{T: netproto.TCreate, Save: saved.ID})
	lb = back[0].want(t, netproto.TLobby)
	back[0].slot = lb.You
	back[1].send(t, netproto.Msg{T: netproto.TJoin, Lobby: lb.Lobby})
	back[1].slot = back[1].want(t, netproto.TLobby).You
	back[0].send(t, netproto.Msg{T: netproto.TSeat, Faction: 2, AI: true})
	for _, p := range back {
		p.send(t, netproto.Msg{T: netproto.TReady, Ready: true})
	}
	for {
		m := back[0].want(t, netproto.TLobby)
		ok := len(m.Slots) == 2
		for _, s := range m.Slots {
			ok = ok && s.Ready && s.Faction == []int{0, 1}[s.Slot]
		}
		if ok {
			break
		}
	}
	back[0].send(t, netproto.Msg{T: netproto.TStart})
	for _, p := range back {
		p.st = p.want(t, netproto.TStart)
		if p.st.Resume == nil || p.st.Turn != req.Turn || p.st.Reference != host.st.Reference {
			t.Fatalf("resume start %+v", p.st)
		}
	}
	playUntil(t, env, 1<<40, func() bool { return back[0].ls != nil && back[1].ls != nil }, back...)
	if tick := back[0].w.Tick(); tick != int64(req.Turn)*netproto.TurnTicks {
		t.Fatalf("resumed at tick %d, want %d", tick, int64(req.Turn)*netproto.TurnTicks)
	}
	sameState(t, back...)
	start := back[0].w.Tick()
	playUntil(t, env, start+10*netproto.HashInterval*netproto.TurnTicks, nil, back...)
	sameState(t, back...)
	for _, p := range back {
		if pl, ok := p.w.Savegame().PlayerByID(2); !ok || !pl.AI {
			t.Fatalf("%s: the Sajiki are not AI after the resume", p.name)
		}
		if pl, ok := p.w.Savegame().PlayerByID(0); !ok || pl.AI {
			t.Fatalf("%s: the Amazons are AI after the resume", p.name)
		}
	}
	t.Logf("saved at turn %d, resumed and played to tick %d", req.Turn, back[0].w.Tick())
}
