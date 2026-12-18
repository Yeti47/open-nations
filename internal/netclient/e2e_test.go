package netclient_test

import (
	"context"
	"errors"
	"math/rand"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/lobby"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
)

const secret = "e2e-secret-0123456789"

func TestEndpoint(t *testing.T) {
	for in, want := range map[string]string{
		"https://lobby.example.org":     "wss://lobby.example.org/v1/ws",
		"wss://lobby.example.org:7480/": "wss://lobby.example.org:7480/v1/ws",
		"http://localhost:7480":         "ws://localhost:7480/v1/ws",
		"ws://127.0.0.1:7480":           "ws://127.0.0.1:7480/v1/ws",
		"ws://[::1]:7480":               "ws://[::1]:7480/v1/ws",
	} {
		if got, err := netclient.Endpoint(in); err != nil || got != want {
			t.Errorf("Endpoint(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"ws://lobby.example.org", "http://192.168.1.5:7480", "ftp://x"} {
		if _, err := netclient.Endpoint(in); err == nil {
			t.Errorf("Endpoint(%q) accepted", in)
		}
	}
	if _, err := netclient.Endpoint("http://10.0.0.1"); !errors.Is(err, netclient.ErrInsecure) {
		t.Errorf("plain LAN address: %v, want ErrInsecure", err)
	}
}

type gameData struct {
	tiles *assets.GlobalTiles
	odb   *assets.ODB
	idb   map[int32]*assets.InfoTable
	wdb   *assets.WDB
	tdb   *assets.TextTable
	mdb   *assets.MDB
}

func loadGameData(t *testing.T) gameData {
	t.Helper()
	dir := filepath.Join(testdata.EN(), "Data")
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	var g gameData
	var err error
	if g.odb, err = assets.LoadODB(filepath.Join(dir, "dv.odb")); err != nil {
		t.Fatal(err)
	}
	if g.tiles, err = assets.LoadGlobalTiles(dir); err != nil {
		t.Fatal(err)
	}
	g.idb = map[int32]*assets.InfoTable{}
	for id, f := range []string{"Amazons", "Pimons", "Sajiki"} {
		it, err := assets.LoadInfoTable(filepath.Join(dir, f, "DV.idb"))
		if err != nil {
			t.Fatal(err)
		}
		g.idb[int32(id)] = it
	}
	if g.wdb, err = assets.LoadWDB(filepath.Join(dir, "dv.wdb")); err != nil {
		t.Fatal(err)
	}
	if g.tdb, err = assets.LoadTextTable(filepath.Join(dir, "DV.tdb")); err != nil {
		t.Fatal(err)
	}
	if g.mdb, err = assets.LoadMDB(filepath.Join(dir, "Infinite.mdb")); err != nil {
		t.Fatal(err)
	}
	return g
}

// peer is one headless client: a connection, a World and its driver.
type peer struct {
	name    string
	conn    *netclient.Conn
	faction int
	w       *sim.World
	ls      *netclient.Lockstep
	rng     *rand.Rand
	msgs    []netproto.Msg
}

func (p *peer) send(t *testing.T, m netproto.Msg) {
	t.Helper()
	if err := p.conn.Send(m); err != nil {
		t.Fatal(err)
	}
}

func (p *peer) want(t *testing.T, typ string) netproto.Msg {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-p.conn.Msgs:
			if !ok {
				t.Fatalf("%s: closed: %v", p.name, p.conn.Err())
			}
			if m.T == typ {
				return m
			}
			if m.T == netproto.TError {
				t.Fatalf("%s: waiting for %s: %s %s", p.name, typ, m.Code, m.Text)
			}
		case <-deadline:
			t.Fatalf("%s: timeout waiting for %s", p.name, typ)
		}
	}
}

// startWorld builds the World from the start record exactly as every peer
// must: the same options, the reference faction as LocalFaction.
func startWorld(t *testing.T, g gameData, st netproto.Msg) *sim.World {
	t.Helper()
	ms, ok := g.mdb.ByID(uint32(st.Reference))
	if !ok {
		t.Fatalf("no Infinite record %d", st.Reference)
	}
	humans := make([]int32, 0, len(st.Humans))
	for _, h := range st.Humans {
		humans = append(humans, int32(h.Faction))
	}
	w, err := sim.StartMission(sim.MissionOptions{
		Campaign: 4, Mission: *ms, LocalFaction: int32(st.Reference), Humans: humans, Network: true,
		MapSize: st.Options.MapSize, Seed: st.Seed, ClusterSeed: st.ClusterSeed,
		ResourceDensity: st.Options.Density, TechLevel: st.Options.Tech, WealthLevel: st.Options.Wealth,
		Tiles: g.tiles, ODB: g.odb, IDB: g.idb, Weapons: g.wdb, Texts: g.tdb,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.OnMessage = func(sim.Message) {} // every peer installs a sink (B.6a)
	return w
}

// randomOrder is a local order for p's own faction; the player field is
// left wrong on purpose (the server stamps it).
func (p *peer) randomOrder() sim.Command {
	var own, any []uint16
	for _, e := range p.w.Savegame().Entities {
		if !e.Active {
			continue
		}
		any = append(any, e.ID)
		if e.Owner == int32(p.faction) && e.Kind == 0 {
			own = append(own, e.ID)
		}
	}
	pick := func(ids []uint16) uint16 {
		if len(ids) == 0 {
			return 0xFFFF
		}
		return ids[p.rng.Intn(len(ids))]
	}
	n := int32(p.w.Savegame().N)
	c := sim.Command{Player: 2 - int32(p.faction)}
	switch p.rng.Intn(4) {
	case 0, 1:
		c.Op, c.IDs, c.Args = sim.CmdMove, []uint16{pick(own), pick(own)}, []int32{p.rng.Int31n(n), p.rng.Int31n(n)}
	case 2:
		c.Op, c.IDs, c.Args = sim.CmdTarget, []uint16{pick(own)}, []int32{int32(pick(any))}
	default:
		c.Op, c.Args = sim.CmdPlace, []int32{p.rng.Int31n(64), p.rng.Int31n(n), p.rng.Int31n(n)}
	}
	return c
}

// TestThreePeersStayInSync: three clients start an Infinite game through
// the relay, play random orders for 3,000 turns (6,000 ticks) and end with
// equal state hashes; the server compares a hash every 50 turns and never
// reports a desync.
func TestThreePeersStayInSync(t *testing.T) {
	g := loadGameData(t)
	turns := uint32(3000)
	if testing.Short() {
		turns = 300
	}
	srv := lobby.New(lobby.Config{Secret: secret, Logf: t.Logf})
	hs := httptest.NewServer(srv)
	defer hs.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	peers := make([]*peer, 3)
	for i := range peers {
		c, err := netclient.Dial(ctx, hs.URL, secret)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		peers[i] = &peer{name: []string{"amazon", "pimmon", "sajiki"}[i], conn: c, faction: i, rng: rand.New(rand.NewSource(int64(i + 1)))}
		peers[i].send(t, netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: "test", Digest: "test", Name: peers[i].name})
		peers[i].want(t, netproto.TWelcome)
	}
	host := peers[1] // the Pimmons host: reference faction 1
	host.send(t, netproto.Msg{T: netproto.TCreate, Name: "e2e", Max: 3, Options: &netproto.Options{MapSize: 7, Tech: 2, Wealth: 2, Density: 1}})
	id := host.want(t, netproto.TLobby).Lobby
	for _, p := range peers {
		if p != host {
			p.send(t, netproto.Msg{T: netproto.TJoin, Lobby: id})
		}
	}
	for _, p := range peers {
		p.send(t, netproto.Msg{T: netproto.TFaction, Faction: p.faction})
		p.send(t, netproto.Msg{T: netproto.TReady, Ready: true})
	}
	// Wait until the host sees everyone ready.
	for {
		st := host.want(t, netproto.TLobby)
		ready := 0
		for _, s := range st.Slots {
			if s.Ready {
				ready++
			}
		}
		if ready == 3 {
			break
		}
	}
	host.send(t, netproto.Msg{T: netproto.TStart})
	accepted := 0
	for _, p := range peers {
		st := p.want(t, netproto.TStart)
		p.w = startWorld(t, g, st)
		p.ls = netclient.NewLockstep(p.w, p.conn, st.TurnTicks, st.Delay)
		if p == peers[0] {
			p.ls.OnApply = func(c sim.Command, r int32) {
				if r > 0 {
					accepted++
				}
				if c.Player < 0 || c.Player > 2 {
					t.Errorf("command with player %d", c.Player)
				}
			}
		}
		p.send(t, netproto.Msg{T: netproto.TLoaded})
	}

	issued := 0
	target := int64(turns) * netproto.TurnTicks
	deadline := time.Now().Add(5 * time.Minute)
	for {
		done := true
		for _, p := range peers {
			for drained := false; !drained; {
				select {
				case tr, ok := <-p.conn.Turns:
					if !ok {
						t.Fatalf("%s: closed: %v", p.name, p.conn.Err())
					}
					p.ls.Released(tr)
				case m := <-p.conn.Msgs:
					if m.T == netproto.TDesync || m.T == netproto.TPaused || m.T == netproto.TError {
						t.Fatalf("%s: %+v at tick %d", p.name, m, p.w.Tick())
					}
				default:
					drained = true
				}
			}
			if p.w.Tick() < target {
				if p.rng.Intn(4) == 0 {
					p.ls.Issue(p.randomOrder())
					issued++
				}
				p.ls.AdvanceTo(target)
				if err := p.ls.Err(); err != nil {
					t.Fatalf("%s: %v", p.name, err)
				}
				done = false
			}
		}
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout at ticks %d/%d/%d", peers[0].w.Tick(), peers[1].w.Tick(), peers[2].w.Tick())
		}
		time.Sleep(time.Millisecond)
	}
	var want [32]byte
	for i, p := range peers {
		h, err := p.w.StateHash()
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			want = h
		} else if h != want {
			t.Fatalf("%s ends with a different state at tick %d", p.name, p.w.Tick())
		}
	}
	players := peers[0].w.Savegame().Players
	humans := 0
	for _, pl := range players {
		if !pl.AI {
			humans++
		}
	}
	if humans != 3 {
		t.Errorf("%d human players, want 3", humans)
	}
	if accepted == 0 {
		t.Error("no relayed order was accepted")
	}
	t.Logf("%d ticks, %d local orders issued, %d accepted", target, issued, accepted)
}
