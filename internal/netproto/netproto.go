// Package netproto is the multiplayer wire protocol: JSON control
// messages in WebSocket text frames and binary turn frames carrying
// sim.Command encodings. It does no networking.
package netproto

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/Yeti47/open-nations/internal/sim"
)

// Version is the protocol version sent in hello and welcome (2: the
// server-side saves of B.11).
const Version = 2

// Path is the WebSocket endpoint.
const Path = "/v1/ws"

// Limits and defaults.
const (
	MaxMessage = 64 << 10
	MaxChat    = 200
	MaxName    = 32
	// MaxPacks and MaxPackRef bound hello's content-pack list
	// (id@version each).
	MaxPacks     = 32
	MaxPackRef   = 96
	MinPlayers   = 2
	MaxPlayers   = 3
	TurnTicks    = 2
	TurnDelay    = 3
	HashInterval = 50 // turns
	// Grace is the default rejoin grace in seconds (B.7).
	Grace = 120
	// MaxSnapChunk is the most snapshot bytes in one frame.
	MaxSnapChunk = 48 << 10
	// MaxSnapChunks bounds a snapshot or save (12 MiB compressed).
	MaxSnapChunks = 256
	// MaxSaveName is the longest save name in characters.
	MaxSaveName = 40
)

// Control message types.
const (
	THello   = "hello"
	TList    = "list"
	TCreate  = "create"
	TJoin    = "join"
	TLeave   = "leave"
	TFaction = "faction"
	TReady   = "ready"
	TStart   = "start"
	TChat    = "chat"
	TLoaded  = "loaded"
	THash    = "hash"
	TPause   = "pause"  // the Pause key: pause true / false (DV.tdb 199/200)
	TRejoin  = "rejoin" // lobby, slot, ticket: back into a started game (B.7); lobby, faction: an open seat (B.11)
	TSave    = "save"   // client: name; server: turn, from (the donor) (B.11)
	TSaves   = "saves"  // the stored saves of the client's game data
	TDelSave = "delsave"
	TSeat    = "seat" // faction, ai: the host sets an empty faction of a resume lobby

	TWelcome  = "welcome"
	TError    = "error"
	TLobbies  = "lobbies"
	TLobby    = "lobby"
	TDesync   = "desync"
	TLeft     = "left"
	TPaused   = "paused"
	TResumed  = "resumed"
	TResync   = "resync" // turn, from (the donor): run to turn·turn_ticks, hash, reload (B.7)
	TSaved    = "saved"  // id, name, auto, fail: a save was stored or abandoned (B.11)
	TSaveList = "savelist"
)

// Error codes.
const (
	ErrBadRequest = "bad_request"
	ErrMismatch   = "mismatch"
	ErrNotFound   = "not_found"
	ErrFull       = "full"
	ErrStarted    = "started"
	ErrNotHost    = "not_host"
	ErrNotReady   = "not_ready"
	ErrState      = "state"
	ErrRejoin     = "rejoin" // no dropped seat with that ticket (B.7)
	ErrBusy       = "busy"   // a save cannot start now (B.11)
	ErrNoStorage  = "no_storage"
)

// ValidText reports whether s is a name or chat line the protocol
// carries: valid UTF-8, 1..max characters, no control characters.
// Clients convert their Windows-1252 text (Latin1ToUTF8) before sending.
func ValidText(s string, max int) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7F {
			return false
		}
	}
	return true
}

// Latin1ToUTF8 is a client's typed text (single bytes U+0020..U+00FF,
// cmd/game appendTyped) as UTF-8 for the wire.
func Latin1ToUTF8(s string) string {
	r := make([]rune, len(s))
	for i := 0; i < len(s); i++ {
		r[i] = rune(s[i])
	}
	return string(r)
}

// UTF8ToLatin1 is wire text as the original fonts' single bytes; other
// characters become '?'.
func UTF8ToLatin1(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			r = '?'
		}
		b = append(b, byte(r))
	}
	return string(b)
}

// Options are the Infinite.mdb game options of a lobby.
type Options struct {
	MapSize uint32 `json:"map_size"` // log2 of the side: 7..9 (small, medium, large)
	Tech    int    `json:"tech"`     // 0..2
	Wealth  int    `json:"wealth"`   // 0..2
	Density int    `json:"density"`  // 0..2
}

// Valid reports whether o is in range.
func (o Options) Valid() bool {
	return o.MapSize >= 7 && o.MapSize <= 9 && o.Tech >= 0 && o.Tech <= 2 &&
		o.Wealth >= 0 && o.Wealth <= 2 && o.Density >= 0 && o.Density <= 2
}

// Slot is one lobby seat; Faction is -1 until picked.
type Slot struct {
	Slot    int    `json:"slot"`
	Name    string `json:"name"`
	Faction int    `json:"faction"`
	Ready   bool   `json:"ready"`
}

// LobbyInfo is one row of the lobby list. Open lists the factions of a
// started resumed game's unclaimed wait seats (B.11).
type LobbyInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Players int    `json:"players"`
	Max     int    `json:"max"`
	Started bool   `json:"started"`
	Resume  bool   `json:"resume,omitempty"`
	Open    []int  `json:"open,omitempty"`
}

// Human is a human player of a started game; Away marks a resumed
// game's empty seat (B.11).
type Human struct {
	Faction int    `json:"faction"`
	Slot    int    `json:"slot"`
	Name    string `json:"name"`
	Away    bool   `json:"away,omitempty"`
}

// SaveInfo is one stored save (B.11). Created is in Unix seconds; Humans
// are the save's human factions and names (Slot unused).
type SaveInfo struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Lobby   string  `json:"lobby"`
	Created int64   `json:"created"`
	Turn    uint32  `json:"turn"`
	Auto    bool    `json:"auto,omitempty"`
	Humans  []Human `json:"humans"`
	Options Options `json:"options"`
}

// ResumeInfo is a resume lobby's save (B.11): its name and turn, the
// saved humans and the factions the host set to AI (the others wait).
type ResumeInfo struct {
	Save   string  `json:"save"`
	Turn   uint32  `json:"turn"`
	Humans []Human `json:"humans"`
	AI     []int   `json:"ai,omitempty"`
}

// Msg is every control message; T selects the fields that apply.
type Msg struct {
	T string `json:"t"`

	// hello / welcome
	Proto  int    `json:"proto,omitempty"`
	Build  string `json:"build,omitempty"`
	Digest string `json:"digest,omitempty"`
	// Packs are hello's content packs (id@version) and, on a mismatch
	// error, the session's.
	Packs []string `json:"packs,omitempty"`
	Name  string   `json:"name,omitempty"`
	ID    string   `json:"id,omitempty"`

	// error
	Code string `json:"code,omitempty"`
	Text string `json:"text,omitempty"` // error message or chat text

	// lobbies / lobby / join
	Lobbies []LobbyInfo `json:"lobbies,omitempty"`
	Lobby   string      `json:"lobby,omitempty"`
	Host    int         `json:"host,omitempty"`
	Max     int         `json:"max,omitempty"`
	Options *Options    `json:"options,omitempty"`
	Slots   []Slot      `json:"slots,omitempty"`
	You     int         `json:"you,omitempty"`

	// faction / ready / chat / left
	Faction int  `json:"faction,omitempty"`
	Ready   bool `json:"ready,omitempty"`
	To      int  `json:"to,omitempty"`
	From    int  `json:"from,omitempty"`
	Slot    int  `json:"slot,omitempty"`

	// start
	Seed        int32   `json:"seed,omitempty"`
	ClusterSeed uint32  `json:"cluster_seed,omitempty"`
	Humans      []Human `json:"humans,omitempty"`
	Reference   int     `json:"reference,omitempty"`
	TurnTicks   int     `json:"turn_ticks,omitempty"`
	Delay       int     `json:"delay,omitempty"`

	// start (B.7): the recipient's seat ticket; rejoin true when the record
	// is resent to a rejoining player, whose World comes from the snapshot
	// of Turn.
	Ticket string `json:"ticket,omitempty"`
	Rejoin bool   `json:"rejoin,omitempty"`

	// hash / desync / resync; Resync marks the hash of a resync's turn.
	Turn   uint32 `json:"turn,omitempty"`
	Hash   string `json:"hash,omitempty"`
	Resync bool   `json:"resync,omitempty"`
	Saving bool   `json:"saving,omitempty"` // the hash of a save's turn (B.11)

	// pause / paused / left
	Pause  bool   `json:"pause,omitempty"`
	Reason string `json:"reason,omitempty"`
	Grace  int    `json:"grace,omitempty"` // paused (disconnect): seconds to rejoin

	// Server-side saves (B.11). Storage: welcome's flag that the server
	// keeps saves. Save: create's save id (a resume lobby). Resume: a
	// resume lobby's save, in lobby and start. Auto / Fail: saved's kind
	// and outcome. AI: seat's choice. Saves: savelist.
	Storage bool        `json:"storage,omitempty"`
	Save    string      `json:"save,omitempty"`
	Resume  *ResumeInfo `json:"resume,omitempty"`
	Auto    bool        `json:"auto,omitempty"`
	Fail    bool        `json:"fail,omitempty"`
	AI      bool        `json:"ai,omitempty"`
	Saves   []SaveInfo  `json:"saves,omitempty"`
}

// Pause and leave reasons.
const (
	ReasonPlayer     = "player"     // a player's Pause key
	ReasonDisconnect = "disconnect" // a connection dropped during the game
	ReasonDesync     = "desync"     // the state hashes differ
	ReasonLeave      = "leave"      // left: the player left the game on purpose
	ReasonAI         = "ai"         // left: the grace ran out, the AI plays the faction
)

// Encode marshals a control message.
func (m Msg) Encode() []byte {
	b, _ := json.Marshal(m)
	return b
}

// DecodeMsg unmarshals a control message.
func DecodeMsg(b []byte) (Msg, error) {
	var m Msg
	if err := json.Unmarshal(b, &m); err != nil {
		return Msg{}, err
	}
	if m.T == "" {
		return Msg{}, errors.New("netproto: message without type")
	}
	return m, nil
}

// Binary frame kinds.
const (
	FrameBatch    byte = 0x01 // client → server: one turn's commands
	FrameTurn     byte = 0x02 // server → client: a released turn
	FrameSnapUp   byte = 0x03 // donor → server: a snapshot chunk (B.7)
	FrameSnapDown byte = 0x04 // server → client: a snapshot chunk
	FrameSaveUp   byte = 0x05 // donor → server: a save's snapshot chunk (B.11)
)

// SnapChunk is one frame of a compressed rejoin snapshot.
type SnapChunk struct {
	Turn         uint32
	Index, Count uint16
	Data         []byte
}

// EncodeSnap writes a snapshot chunk frame of kind FrameSnapUp,
// FrameSnapDown or FrameSaveUp.
func EncodeSnap(kind byte, c SnapChunk) []byte {
	b := binary.LittleEndian.AppendUint32([]byte{kind}, c.Turn)
	b = binary.LittleEndian.AppendUint16(b, c.Index)
	b = binary.LittleEndian.AppendUint16(b, c.Count)
	return append(b, c.Data...)
}

// DecodeSnap reads a snapshot chunk frame of kind.
func DecodeSnap(kind byte, b []byte) (SnapChunk, error) {
	if len(b) < 9 || b[0] != kind {
		return SnapChunk{}, ErrFrame
	}
	c := SnapChunk{Turn: binary.LittleEndian.Uint32(b[1:]), Index: binary.LittleEndian.Uint16(b[5:]),
		Count: binary.LittleEndian.Uint16(b[7:]), Data: b[9:]}
	if c.Count == 0 || c.Index >= c.Count || len(c.Data) > MaxSnapChunk {
		return SnapChunk{}, ErrFrame
	}
	return c, nil
}

// SplitSnap cuts a compressed snapshot into chunks.
func SplitSnap(turn uint32, data []byte) []SnapChunk {
	n := max((len(data)+MaxSnapChunk-1)/MaxSnapChunk, 1)
	out := make([]SnapChunk, 0, n)
	for i := range n {
		end := min((i+1)*MaxSnapChunk, len(data))
		out = append(out, SnapChunk{Turn: turn, Index: uint16(i), Count: uint16(n), Data: data[i*MaxSnapChunk : end]})
	}
	return out
}

// ErrFrame reports a malformed binary frame.
var ErrFrame = errors.New("netproto: malformed frame")

// EncodeBatch is a client's commands for turn.
func EncodeBatch(turn uint32, cmds []sim.Command) ([]byte, error) {
	b := binary.LittleEndian.AppendUint32([]byte{FrameBatch}, turn)
	var err error
	for _, c := range cmds {
		if b, err = c.AppendBinary(b); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// EncodeTurn is a released turn.
func EncodeTurn(turn uint32, cmds []sim.Command) ([]byte, error) {
	if len(cmds) > 0xFFFF {
		return nil, ErrFrame
	}
	b := binary.LittleEndian.AppendUint32([]byte{FrameTurn}, turn)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(cmds)))
	var err error
	for _, c := range cmds {
		if b, err = c.AppendBinary(b); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// DecodeBatch reads a FrameBatch.
func DecodeBatch(b []byte) (uint32, []sim.Command, error) {
	if len(b) < 5 || b[0] != FrameBatch {
		return 0, nil, ErrFrame
	}
	turn := binary.LittleEndian.Uint32(b[1:])
	cmds, err := decodeCommands(b[5:], -1)
	return turn, cmds, err
}

// DecodeTurn reads a FrameTurn.
func DecodeTurn(b []byte) (uint32, []sim.Command, error) {
	if len(b) < 7 || b[0] != FrameTurn {
		return 0, nil, ErrFrame
	}
	turn := binary.LittleEndian.Uint32(b[1:])
	n := int(binary.LittleEndian.Uint16(b[5:]))
	cmds, err := decodeCommands(b[7:], n)
	return turn, cmds, err
}

// decodeCommands reads commands to the end of b (want < 0) or exactly want.
func decodeCommands(b []byte, want int) ([]sim.Command, error) {
	var out []sim.Command
	for len(b) > 0 {
		c, rest, err := sim.DecodeCommand(b)
		if err != nil {
			return nil, ErrFrame
		}
		out = append(out, c)
		b = rest
	}
	if want >= 0 && len(out) != want {
		return nil, ErrFrame
	}
	return out, nil
}
