// Package netclient is the multiplayer client: the connection to the
// relay server and the lockstep driver that feeds released turns into a
// sim.World.
package netclient

import (
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// ErrInsecure is returned for a plain ws:// (or http://) server that is
// not on this machine: the secret would travel in clear text.
var ErrInsecure = errors.New("netclient: refusing to send the server secret without TLS to a non-local server")

// ErrRefused is the server's 401: the secret is missing or wrong.
var ErrRefused = errors.New("netclient: the server refused the secret")

// ErrBlocked is the server's 429 after repeated wrong secrets.
var ErrBlocked = errors.New("netclient: too many failed attempts; try again in a minute")

// ErrClosed is returned by a write after the connection ended or when its
// send queue is full (the peer stopped reading).
var ErrClosed = errors.New("netclient: connection closed")

// BuildID identifies the simulation build for hello's build check: the
// VCS revision ("-dirty" with local changes), else the module version.
func BuildID() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	rev, dirty := "", false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return bi.Main.Version
	}
	if dirty {
		rev += "-dirty"
	}
	return rev
}

// Endpoint normalises a server address to its WebSocket URL: http(s) maps
// to ws(s), a missing path becomes netproto.Path. Plain ws is allowed only
// to a loopback host.
func Endpoint(server string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("netclient: bad server address %q", server)
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("netclient: unsupported scheme %q", u.Scheme)
	}
	if u.Scheme == "ws" && !loopback(u.Hostname()) {
		return "", ErrInsecure
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = netproto.Path
	}
	return u.String(), nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Turn is a released lockstep turn.
type Turn struct {
	Turn     uint32
	Commands []sim.Command
}

// Snapshot is a rejoin snapshot as the server sent it: the World of
// tick Turn·turn_ticks, still compressed (Unpack).
type Snapshot struct {
	Turn uint32
	Data []byte
}

// Conn is a connection to the relay. Received control messages arrive on
// Msgs, released turns on Turns and rejoin snapshots on Snaps; all close
// when the connection ends, after which Err tells why.
type Conn struct {
	ws    *websocket.Conn
	Msgs  chan netproto.Msg
	Turns chan Turn
	Snaps chan Snapshot

	ctx    context.Context
	cancel context.CancelFunc
	out    chan outFrame // the writer's queue: a write never blocks the game loop
	quit   chan struct{} // Close: the writer drains out, then stops
	done   chan struct{} // the writer stopped
	once   sync.Once

	mu  sync.Mutex
	err error
}

// Dial connects and authenticates with the server secret.
func Dial(ctx context.Context, server, secret string) (*Conn, error) {
	ep, err := Endpoint(server)
	if err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+secret)
	ws, resp, err := websocket.Dial(ctx, ep, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		if resp != nil {
			switch resp.StatusCode {
			case http.StatusUnauthorized:
				return nil, ErrRefused
			case http.StatusTooManyRequests:
				return nil, ErrBlocked
			}
			return nil, fmt.Errorf("netclient: %s: %s", ep, resp.Status)
		}
		return nil, err
	}
	ws.SetReadLimit(netproto.MaxMessage)
	cctx, cancel := context.WithCancel(context.Background())
	c := &Conn{ws: ws, Msgs: make(chan netproto.Msg, 64), Turns: make(chan Turn, 1024), Snaps: make(chan Snapshot, 4), ctx: cctx, cancel: cancel,
		out: make(chan outFrame, 1024), quit: make(chan struct{}), done: make(chan struct{})}
	go c.readLoop()
	go c.writeLoop()
	return c, nil
}

type outFrame struct {
	typ  websocket.MessageType
	data []byte
}

func (c *Conn) writeLoop() {
	defer close(c.done)
	put := func(f outFrame) bool {
		if err := c.ws.Write(c.ctx, f.typ, f.data); err != nil {
			c.setErr(err)
			c.cancel()
			return false
		}
		return true
	}
	for {
		select {
		case f := <-c.out:
			if !put(f) {
				return
			}
		case <-c.quit:
			for {
				select {
				case f := <-c.out:
					if !put(f) {
						return
					}
				default:
					return
				}
			}
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *Conn) readLoop() {
	defer close(c.Msgs)
	defer close(c.Turns)
	defer close(c.Snaps)
	var snap [][]byte // the snapshot being received
	var snapTurn uint32
	got := 0
	for {
		typ, data, err := c.ws.Read(c.ctx)
		if err != nil {
			c.setErr(err)
			return
		}
		if typ == websocket.MessageText {
			m, err := netproto.DecodeMsg(data)
			if err != nil {
				c.setErr(err)
				return
			}
			select {
			case c.Msgs <- m:
			case <-c.ctx.Done():
				return
			}
			continue
		}
		if len(data) > 0 && data[0] == netproto.FrameSnapDown {
			ch, err := netproto.DecodeSnap(netproto.FrameSnapDown, data)
			if err != nil {
				c.setErr(err)
				return
			}
			if snap == nil || ch.Turn != snapTurn || int(ch.Count) != len(snap) {
				snap, snapTurn, got = make([][]byte, ch.Count), ch.Turn, 0
			}
			if snap[ch.Index] == nil {
				snap[ch.Index] = ch.Data
				got++
			}
			if got < len(snap) {
				continue
			}
			var all []byte
			for _, b := range snap {
				all = append(all, b...)
			}
			snap = nil
			select {
			case c.Snaps <- Snapshot{Turn: snapTurn, Data: all}:
			case <-c.ctx.Done():
				return
			}
			continue
		}
		turn, cmds, err := netproto.DecodeTurn(data)
		if err != nil {
			c.setErr(err)
			return
		}
		select {
		case c.Turns <- Turn{turn, cmds}:
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *Conn) setErr(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
}

// Err is why the connection ended (nil while it runs).
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Send writes a control message.
func (c *Conn) Send(m netproto.Msg) error {
	return c.write(websocket.MessageText, m.Encode())
}

// SendBatch writes one turn's commands.
func (c *Conn) SendBatch(turn uint32, cmds []sim.Command) error {
	b, err := netproto.EncodeBatch(turn, cmds)
	if err != nil {
		return err
	}
	return c.write(websocket.MessageBinary, b)
}

// SendSnapshot packs a World snapshot (sim.World.Snapshot) and sends it in
// chunks as the donor of a resync of turn.
func (c *Conn) SendSnapshot(turn uint32, raw []byte) error {
	packed, err := Pack(raw)
	if err != nil {
		return err
	}
	for _, ch := range netproto.SplitSnap(turn, packed) {
		if err := c.write(websocket.MessageBinary, netproto.EncodeSnap(netproto.FrameSnapUp, ch)); err != nil {
			return err
		}
	}
	return nil
}

// SendSave packs a save's snapshot and sends it in chunks (B.11). Packing
// runs in the background so the donor's frame does not stall; a failure
// ends up as the connection's error or the server's abandoned save.
func (c *Conn) SendSave(turn uint32, raw []byte) error {
	go func() {
		packed, err := Pack(raw)
		if err != nil {
			c.setErr(err)
			return
		}
		for _, ch := range netproto.SplitSnap(turn, packed) {
			if c.write(websocket.MessageBinary, netproto.EncodeSnap(netproto.FrameSaveUp, ch)) != nil {
				return
			}
		}
	}()
	return nil
}

// maxUnpacked bounds an unpacked snapshot.
const maxUnpacked = 64 << 20

// Pack compresses a snapshot for the wire.
func Pack(raw []byte) ([]byte, error) {
	var b bytes.Buffer
	zw, err := flate.NewWriter(&b, flate.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Unpack is Pack's inverse.
func Unpack(packed []byte) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(packed)), maxUnpacked+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxUnpacked {
		return nil, errors.New("netclient: snapshot too large")
	}
	return raw, nil
}

// write queues a frame for the writer; frames go out in queue order.
func (c *Conn) write(typ websocket.MessageType, b []byte) error {
	select {
	case <-c.quit:
		return ErrClosed
	default:
	}
	if c.ctx.Err() != nil {
		return ErrClosed
	}
	select {
	case c.out <- outFrame{typ, b}:
		return nil
	default:
		return ErrClosed
	}
}

// Close ends the connection after the queued frames went out (at most
// two seconds). It can block on the close handshake: a game loop calls
// it in a goroutine.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() {
		close(c.quit)
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
		}
		err = c.ws.Close(websocket.StatusNormalClosure, "")
		c.cancel()
	})
	return err
}
