package netclient_test

import (
	"context"
	"math/rand"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/lobby"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// rpeer is a headless client that survives a resync: its World comes and
// goes with the driver.
type rpeer struct {
	peer
	slot   int
	ticket string
	st     netproto.Msg // the start record
	log    []netproto.Msg
}

func (p *rpeer) dial(t *testing.T, url string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := netclient.Dial(ctx, url, secret)
	if err != nil {
		t.Fatal(err)
	}
	p.conn = c
	p.send(t, netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: "test", Digest: "test", Name: p.name})
	p.want(t, netproto.TWelcome)
}

// pump takes everything the server sent and steps a pending resync.
func (p *rpeer) pump(t *testing.T, env sim.SnapshotEnv) {
	t.Helper()
	for {
		select {
		case tr, ok := <-p.conn.Turns:
			if !ok {
				t.Fatalf("%s: closed: %v", p.name, p.conn.Err())
			}
			p.ls.Released(tr)
			continue
		case m, ok := <-p.conn.Msgs:
			if !ok {
				continue
			}
			if m.T == netproto.TDesync || m.T == netproto.TError {
				t.Fatalf("%s: %+v at tick %d", p.name, m, p.w.Tick())
			}
			p.log = append(p.log, m)
			if m.T == netproto.TResync {
				p.ls.Resync(m)
			}
			if m.T == netproto.TSave && p.ls != nil {
				p.ls.Save(m)
			}
			continue
		case s, ok := <-p.conn.Snaps:
			if !ok {
				continue
			}
			var err error
			if p.ls == nil {
				p.ls, err = netclient.Rejoin(p.conn, s, env, p.st.TurnTicks, p.st.Delay)
			} else {
				_, err = p.ls.Reload(s, env)
			}
			if err != nil {
				t.Fatalf("%s: reload: %v", p.name, err)
			}
			p.w = p.ls.World()
			p.w.OnMessage = func(sim.Message) {}
			continue
		default:
		}
		break
	}
	if p.ls != nil {
		p.ls.StepResync(p.slot)
		p.ls.StepSave(p.slot)
	}
}

func (p *rpeer) saw(typ, reason string) bool {
	for _, m := range p.log {
		if m.T == typ && (reason == "" || m.Reason == reason) {
			return true
		}
	}
	return false
}

// TestRejoinAndTakeover: a dropped player rejoins through a resync and
// the three peers go on in sync; dropped again and never back, its
// faction goes to the AI on every peer after the grace.
func TestRejoinAndTakeover(t *testing.T) {
	g := loadGameData(t)
	srv := lobby.New(lobby.Config{Secret: secret, Logf: t.Logf, Grace: 2 * time.Second})
	hs := httptest.NewServer(srv)
	defer hs.Close()

	peers := make([]*rpeer, 3)
	for i := range peers {
		peers[i] = &rpeer{peer: peer{name: []string{"amazon", "pimmon", "sajiki"}[i], faction: i, rng: rand.New(rand.NewSource(int64(i + 1)))}}
		peers[i].dial(t, hs.URL)
		defer func(p *rpeer) { p.conn.Close() }(peers[i])
	}
	host := peers[1]
	host.send(t, netproto.Msg{T: netproto.TCreate, Name: "rejoin", Max: 3, Options: &netproto.Options{MapSize: 7, Tech: 2, Wealth: 2, Density: 1}})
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
	var env sim.SnapshotEnv
	for _, p := range peers {
		p.st = p.want(t, netproto.TStart)
		p.ticket = p.st.Ticket
		if p.ticket == "" {
			t.Fatal("no ticket in the start record")
		}
		p.w = startWorld(t, g, p.st)
		p.ls = netclient.NewLockstep(p.w, p.conn, p.st.TurnTicks, p.st.Delay)
		p.send(t, netproto.Msg{T: netproto.TLoaded})
	}
	if peers[0].ticket == peers[1].ticket {
		t.Fatal("two seats share a ticket")
	}
	ms, _ := g.mdb.ByID(uint32(host.st.Reference))
	env = sim.SnapshotEnv{Tiles: g.tiles, ODB: g.odb, IDB: g.idb, Weapons: g.wdb, Texts: g.tdb, Mission: ms}

	// run plays the given peers to tick target with random orders, or
	// until cond holds (when set).
	run := func(target int64, cond func() bool, ps ...*rpeer) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Minute)
		for {
			done := true
			for _, p := range ps {
				p.pump(t, env)
				if p.ls == nil {
					done = false
					continue
				}
				if p.w.Tick() < target {
					if p.rng.Intn(4) == 0 {
						p.ls.Issue(p.randomOrder())
					}
					p.ls.AdvanceTo(target)
					done = false
				}
			}
			if cond != nil && cond() || cond == nil && done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timeout (ticks %d/%d)", ps[0].w.Tick(), ps[len(ps)-1].w.Tick())
			}
			time.Sleep(time.Millisecond)
		}
	}
	same := func(ps ...*rpeer) {
		t.Helper()
		want, _ := ps[0].w.StateHash()
		for _, p := range ps[1:] {
			if h, _ := p.w.StateHash(); h != want {
				t.Fatalf("%s differs at tick %d", p.name, p.w.Tick())
			}
		}
	}

	run(400, nil, peers...)

	// The Sajiki's connection drops: everyone pauses.
	saj := peers[2]
	saj.conn.Close()
	others := peers[:2]
	run(1<<40, func() bool {
		return others[0].saw(netproto.TPaused, netproto.ReasonDisconnect) && others[1].saw(netproto.TPaused, netproto.ReasonDisconnect)
	}, others...)

	// It comes back with its ticket; a wrong ticket is refused first.
	saj.dial(t, hs.URL)
	saj.send(t, netproto.Msg{T: netproto.TRejoin, Lobby: lb.Lobby, Slot: saj.slot, Ticket: "wrong"})
	if m := saj.want(t, netproto.TError); m.Code != netproto.ErrRejoin {
		t.Fatalf("wrong ticket: %+v", m)
	}
	saj.send(t, netproto.Msg{T: netproto.TRejoin, Lobby: lb.Lobby, Slot: saj.slot, Ticket: saj.ticket})
	if st := saj.want(t, netproto.TStart); !st.Rejoin || st.Ticket != saj.ticket {
		t.Fatalf("start record on rejoin: %+v", st)
	}
	saj.ls, saj.w, saj.log = nil, nil, nil
	for _, p := range others {
		p.log = nil
	}
	run(1<<40, func() bool {
		return saj.ls != nil && others[0].saw(netproto.TResumed, "") && others[1].saw(netproto.TResumed, "")
	}, peers...)
	same(peers...)
	t.Logf("rejoined at tick %d", saj.w.Tick())
	run(saj.w.Tick()+1200, nil, peers...) // 12 hash windows
	same(peers...)

	// Dropped again for good: the AI takes the Sajiki over.
	saj.conn.Close()
	for _, p := range others {
		p.log = nil
	}
	run(1<<40, func() bool {
		return others[0].saw(netproto.TLeft, netproto.ReasonAI) && others[1].saw(netproto.TLeft, netproto.ReasonAI)
	}, others...)
	at := others[0].w.Tick()
	run(at+600, nil, others...)
	same(others...)
	for _, p := range others {
		if pl, ok := p.w.Savegame().PlayerByID(2); !ok || !pl.AI {
			t.Fatalf("%s: the Sajiki are not AI after the grace", p.name)
		}
	}
	if !others[0].saw(netproto.TResumed, "") {
		t.Fatal("the game did not resume after the takeover")
	}
}
