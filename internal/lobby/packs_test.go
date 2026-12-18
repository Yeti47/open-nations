package lobby

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
)

// dialPacks is dial with a digest and a content-pack list in hello.
func dialPacks(t *testing.T, url, name, digest string, packs []string) *tc {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := netclient.Dial(ctx, url, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	x := &tc{t, c}
	x.send(netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: "b1", Digest: digest, Packs: packs, Name: name})
	x.want(netproto.TWelcome)
	return x
}

// TestMismatchNamesPacks: a peer with other content packs is refused, and
// the refusal names the session's packs.
func TestMismatchNamesPacks(t *testing.T) {
	_, hs := newTestServer(t, Config{Secret: testSecret})
	host := dialPacks(t, hs.URL, "host", "d+packs:aa", []string{"bow_rebalance@1.0.0"})
	plain := dialPacks(t, hs.URL, "plain", "d", nil)
	same := dialPacks(t, hs.URL, "same", "d+packs:aa", []string{"bow_rebalance@1.0.0"})

	host.send(netproto.Msg{T: netproto.TCreate, Name: "modded", Max: 3, Options: testOptions})
	st := host.want(netproto.TLobby)
	plain.send(netproto.Msg{T: netproto.TJoin, Lobby: st.Lobby})
	e := plain.want(netproto.TError)
	if e.Code != netproto.ErrMismatch || len(e.Packs) != 1 || e.Packs[0] != "bow_rebalance@1.0.0" ||
		!strings.Contains(e.Text, "bow_rebalance@1.0.0") {
		t.Fatalf("mismatch = %+v", e)
	}
	same.send(netproto.Msg{T: netproto.TJoin, Lobby: st.Lobby})
	same.want(netproto.TLobby)

	tooMany := make([]string, netproto.MaxPacks+1)
	for i := range tooMany {
		tooMany[i] = "p"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := netclient.Dial(ctx, hs.URL, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	x := &tc{t, c}
	x.send(netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: "b1", Digest: "d", Packs: tooMany, Name: "x"})
	if e := x.want(netproto.TError); e.Code != netproto.ErrBadRequest {
		t.Fatalf("too many packs: %+v", e)
	}
}
