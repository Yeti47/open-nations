// Package lobby is the multiplayer relay server: an access gate on a
// shared secret, lobbies, the start barrier (event 0x51's semantics) and
// the lockstep turn relay with hash comparison. It never simulates.
package lobby

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Yeti47/open-nations/internal/netproto"
)

// Config configures a Server.
type Config struct {
	// Secret is the shared access secret (Authorization: Bearer).
	Secret string
	// TrustProxy takes the client address from X-Forwarded-For (behind a
	// reverse proxy) for the failure backoff.
	TrustProxy bool
	// MaxLobbies and MaxConns bound the server's state (0: 64 / 256).
	MaxLobbies, MaxConns int
	// PingInterval and Timeout (0: 15 s / 45 s).
	PingInterval, Timeout time.Duration
	// Grace is how long a dropped player may rejoin before the AI takes
	// its faction over; 0 is netproto.Grace seconds.
	Grace time.Duration
	// Saves is the directory of the server-side saves (empty: none);
	// Autosave the autosave interval (0: none); MaxSaves bounds the
	// store (0: 100).
	Saves    string
	Autosave time.Duration
	MaxSaves int
	// Seed draws the start seeds (nil: crypto/rand). Tests set it.
	Seed func() (int32, uint32)
	// Logf logs server events (nil: log.Printf).
	Logf func(format string, args ...any)
}

// MinSecret is the shortest secret cmd/lobby accepts.
const MinSecret = 16

// Failure backoff (B.6b): 5 failed authentications in a minute block the
// address for a minute.
const (
	failLimit  = 5
	failWindow = time.Minute
	failBlock  = time.Minute
)

// Server is the relay. It implements http.Handler.
//
// [deviation] The relay lobby server (WebSocket, server secret) replaces
// DirectPlay's service providers, session enumeration and messages.
type Server struct {
	cfg Config
	now func() time.Time

	store *store // nil: no saves

	mu      sync.Mutex
	lobbies map[string]*lobby
	conns   int
	fails   map[string]*failState
}

type failState struct {
	count        int
	since, until time.Time
}

// New returns a Server.
func New(cfg Config) *Server {
	if cfg.MaxLobbies <= 0 {
		cfg.MaxLobbies = 64
	}
	if cfg.MaxConns <= 0 {
		cfg.MaxConns = 256
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = 15 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 45 * time.Second
	}
	if cfg.Grace <= 0 {
		cfg.Grace = netproto.Grace * time.Second
	}
	if cfg.Seed == nil {
		cfg.Seed = randomSeeds
	}
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	if cfg.MaxSaves <= 0 {
		cfg.MaxSaves = 100
	}
	s := &Server{cfg: cfg, now: time.Now, lobbies: map[string]*lobby{}, fails: map[string]*failState{}}
	if cfg.Saves != "" {
		st, err := openStore(cfg.Saves, cfg.MaxSaves, cfg.Logf)
		if err != nil {
			cfg.Logf("lobby: saves disabled: %v", err)
		} else {
			s.store = st
		}
	}
	return s
}

// Storage reports whether the server keeps saves (B.11).
func (s *Server) Storage() bool { return s.store != nil }

func randomSeeds() (int32, uint32) {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int32(binary.LittleEndian.Uint32(b[:]) & 0x7FFFFFFF), binary.LittleEndian.Uint32(b[4:])
}

func randomID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ServeHTTP authenticates before upgrading: a request without the secret
// is answered 401 and creates no state.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != netproto.Path {
		http.NotFound(w, r)
		return
	}
	ip := s.clientIP(r)
	if s.blocked(ip) {
		http.Error(w, "too many failed attempts", http.StatusTooManyRequests)
		return
	}
	if !s.authorized(r) {
		s.fail(ip)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	if s.conns >= s.cfg.MaxConns {
		s.mu.Unlock()
		http.Error(w, "server full", http.StatusServiceUnavailable)
		return
	}
	s.conns++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.conns--
		s.mu.Unlock()
	}()
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(netproto.MaxMessage)
	c := &client{srv: s, conn: conn, id: randomID(), out: make(chan frame, 512), slot: -1}
	c.run(r.Context())
}

func (s *Server) authorized(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || s.cfg.Secret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.Secret)) == 1
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			first, _, _ := strings.Cut(f, ",")
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) blocked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fails[ip]
	return f != nil && s.now().Before(f.until)
}

func (s *Server) fail(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	f := s.fails[ip]
	if f == nil || now.Sub(f.since) > failWindow {
		if len(s.fails) > 4096 { // bound the table
			for k, v := range s.fails {
				if now.After(v.until) && now.Sub(v.since) > failWindow {
					delete(s.fails, k)
				}
			}
		}
		f = &failState{since: now}
		s.fails[ip] = f
	}
	if f.count++; f.count >= failLimit {
		f.until = now.Add(failBlock)
		s.cfg.Logf("lobby: %s blocked after %d failed authentications", ip, f.count)
	}
}

// frame is one outgoing WebSocket message.
type frame struct {
	binary bool
	data   []byte
}

// client is one connection.
type client struct {
	srv  *Server
	conn *websocket.Conn
	id   string
	out  chan frame

	// Guarded by srv.mu.
	hello         bool
	name          string
	build, digest string
	packs         []string // hello's content packs (id@version)
	lobby         *lobby
	slot          int
	closed        bool
}

func (c *client) run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go c.writeLoop(ctx, cancel)
	go c.pingLoop(ctx, cancel)
	for {
		typ, data, err := c.conn.Read(ctx)
		if err != nil {
			break
		}
		c.srv.mu.Lock()
		if typ == websocket.MessageText {
			c.control(data)
		} else {
			c.game(data)
		}
		c.srv.mu.Unlock()
	}
	c.srv.mu.Lock()
	c.drop(false)
	c.srv.mu.Unlock()
	c.conn.Close(websocket.StatusNormalClosure, "")
}

func (c *client) writeLoop(ctx context.Context, cancel func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-c.out:
			typ := websocket.MessageText
			if f.binary {
				typ = websocket.MessageBinary
			}
			wctx, done := context.WithTimeout(ctx, c.srv.cfg.Timeout)
			err := c.conn.Write(wctx, typ, f.data)
			done()
			if err != nil {
				cancel()
				return
			}
		}
	}
}

func (c *client) pingLoop(ctx context.Context, cancel func()) {
	t := time.NewTicker(c.srv.cfg.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, done := context.WithTimeout(ctx, c.srv.cfg.Timeout)
			err := c.conn.Ping(pctx)
			done()
			if err != nil {
				cancel()
				return
			}
		}
	}
}

// send queues a message; a client that cannot keep up is dropped.
func (c *client) send(f frame) {
	if c.closed {
		return
	}
	select {
	case c.out <- f:
	default:
		c.closed = true
		go c.conn.Close(websocket.StatusPolicyViolation, "too slow")
	}
}

func (c *client) msg(m netproto.Msg) { c.send(frame{data: m.Encode()}) }

// mismatch refuses a join or rejoin with other game data, naming the
// session's content packs.
func (c *client) mismatch(l *lobby) {
	text := "different build or game data"
	if strings.Join(l.packs, ",") != strings.Join(c.packs, ",") {
		packs := "none"
		if len(l.packs) > 0 {
			packs = strings.Join(l.packs, ", ")
		}
		text += "; the session's content packs: " + packs
	}
	c.msg(netproto.Msg{T: netproto.TError, Code: netproto.ErrMismatch, Text: text, Packs: l.packs})
}

func (c *client) fail(code, text string) {
	c.msg(netproto.Msg{T: netproto.TError, Code: code, Text: text})
}

// control handles a JSON message (srv.mu held).
func (c *client) control(data []byte) {
	m, err := netproto.DecodeMsg(data)
	if err != nil {
		c.fail(netproto.ErrBadRequest, "undecodable message")
		return
	}
	if !c.hello && m.T != netproto.THello {
		c.fail(netproto.ErrState, "hello first")
		return
	}
	s := c.srv
	switch m.T {
	case netproto.THello:
		if m.Proto != netproto.Version {
			c.fail(netproto.ErrMismatch, "protocol version")
			return
		}
		name := strings.TrimSpace(m.Name)
		if !netproto.ValidText(name, netproto.MaxName) {
			c.fail(netproto.ErrBadRequest, "name")
			return
		}
		if len(m.Packs) > netproto.MaxPacks {
			c.fail(netproto.ErrBadRequest, "packs")
			return
		}
		for _, p := range m.Packs {
			if !netproto.ValidText(p, netproto.MaxPackRef) {
				c.fail(netproto.ErrBadRequest, "packs")
				return
			}
		}
		c.hello, c.name, c.build, c.digest, c.packs = true, name, m.Build, m.Digest, m.Packs
		c.msg(netproto.Msg{T: netproto.TWelcome, Proto: netproto.Version, ID: c.id, Storage: s.store != nil})
	case netproto.TList:
		c.msg(netproto.Msg{T: netproto.TLobbies, Lobbies: s.list()})
	case netproto.TSaves:
		c.msg(netproto.Msg{T: netproto.TSaveList, Saves: s.saveList(c)})
	case netproto.TDelSave:
		if s.store == nil || !s.store.remove(m.Save) {
			c.fail(netproto.ErrNotFound, "no such save")
			return
		}
		s.cfg.Logf("lobby: save %s deleted by %s", m.Save, c.id)
		c.msg(netproto.Msg{T: netproto.TSaveList, Saves: s.saveList(c)})
	case netproto.TCreate:
		if c.lobby != nil {
			c.fail(netproto.ErrState, "already in a lobby")
			return
		}
		if len(s.lobbies) >= s.cfg.MaxLobbies {
			c.fail(netproto.ErrFull, "too many lobbies")
			return
		}
		if m.Save != "" {
			s.newResumeLobby(c, m)
			return
		}
		name := strings.TrimSpace(m.Name)
		if !netproto.ValidText(name, netproto.MaxName) || m.Options == nil || !m.Options.Valid() ||
			m.Max < netproto.MinPlayers || m.Max > netproto.MaxPlayers {
			c.fail(netproto.ErrBadRequest, "lobby settings")
			return
		}
		l := newLobby(s, randomID(), name, m.Max, *m.Options, c.build, c.digest)
		l.packs = c.packs
		s.lobbies[l.id] = l
		l.add(c)
	case netproto.TJoin:
		if c.lobby != nil {
			c.fail(netproto.ErrState, "already in a lobby")
			return
		}
		l := s.lobbies[m.Lobby]
		switch {
		case l == nil:
			c.fail(netproto.ErrNotFound, "no such lobby")
		case l.started:
			c.fail(netproto.ErrStarted, "game already started")
		case l.build != c.build || l.digest != c.digest:
			c.mismatch(l)
		case l.players() >= l.max:
			c.fail(netproto.ErrFull, "lobby full")
		default:
			l.add(c)
		}
	case netproto.TRejoin:
		if c.lobby != nil {
			c.fail(netproto.ErrState, "already in a lobby")
			return
		}
		l := s.lobbies[m.Lobby]
		switch {
		case l == nil || !l.started:
			c.fail(netproto.ErrNotFound, "no such game")
		case m.Ticket == "" && l.fromSave != nil:
			// A resumed game's open wait seat (B.11).
			if l.build != c.build || l.digest != c.digest {
				c.mismatch(l)
			} else if !l.claimOpen(c, m.Faction) {
				c.fail(netproto.ErrRejoin, "no open seat")
			}
		case m.Slot < 0 || m.Slot >= l.max || !l.dropped[m.Slot] || l.tickets[m.Slot] == "" ||
			subtle.ConstantTimeCompare([]byte(m.Ticket), []byte(l.tickets[m.Slot])) != 1:
			c.fail(netproto.ErrRejoin, "no seat to rejoin")
		case l.build != c.build || l.digest != c.digest:
			c.mismatch(l)
		default:
			l.rejoin(c, m.Slot)
		}
	case netproto.TLeave:
		c.drop(true)
	default:
		if c.lobby == nil {
			c.fail(netproto.ErrState, "not in a lobby")
			return
		}
		c.lobby.control(c, m)
	}
}

// game handles a binary frame (srv.mu held).
func (c *client) game(data []byte) {
	if c.lobby == nil {
		c.fail(netproto.ErrState, "not in a game")
		return
	}
	c.lobby.batch(c, data)
}

// drop takes the client out of its lobby (srv.mu held).
// drop takes c out of its lobby: leave is the leave message, false a
// dropped connection.
func (c *client) drop(leave bool) {
	if l := c.lobby; l != nil {
		l.remove(c, leave)
	}
}

func (s *Server) list() []netproto.LobbyInfo {
	out := make([]netproto.LobbyInfo, 0, len(s.lobbies))
	for _, l := range s.lobbies {
		out = append(out, netproto.LobbyInfo{ID: l.id, Name: l.name, Players: l.players(), Max: l.max, Started: l.started,
			Resume: l.fromSave != nil, Open: l.openFactions()})
	}
	sortLobbies(out)
	return out
}

// saveList is the stored saves of c's game data.
func (s *Server) saveList(c *client) []netproto.SaveInfo {
	if s.store == nil {
		return []netproto.SaveInfo{}
	}
	return s.store.list(c.digest)
}
