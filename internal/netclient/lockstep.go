package netclient

import (
	"encoding/hex"
	"fmt"

	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
)

// Sender is the part of Conn the lockstep driver uses.
type Sender interface {
	SendBatch(turn uint32, cmds []sim.Command) error
	Send(m netproto.Msg) error
	SendSnapshot(turn uint32, raw []byte) error
	// SendSave uploads a save's snapshot (B.11); it may pack and send in
	// the background.
	SendSave(turn uint32, raw []byte) error
}

// Lockstep drives a World from released turns. Turn T covers ticks
// TurnTicks·T+1 … TurnTicks·(T+1); its commands are applied in BeforeTick
// of its first tick. Starting turn T the client sends its batch for
// T+Delay (local input queued since the last turn), so it sends exactly
// one batch per turn, in order. Update never runs past the last released
// turn (World.SetTickLimit).
//
// [deviation] Every peer simulates in lockstep; the original's host alone
// runs the game and sends the other players its view events.
type Lockstep struct {
	w         *sim.World
	out       Sender
	turnTicks int64
	delay     uint32

	released map[uint32][]sim.Command
	ready    uint32 // turns 0 … ready−1 are released
	pending  []sim.Command
	err      error

	// resync is the server's pending resync request (B.7): hash (and, as
	// the donor, send the snapshot) once the World stands at its turn.
	resync   *netproto.Msg
	resynced bool // this resync's hash went out

	// save is the server's pending save request (B.11): hash (and, as the
	// donor, upload the snapshot) once the World stands at its turn.
	save *netproto.Msg

	// OnApply, if set, sees every applied command with its result.
	OnApply func(c sim.Command, result int32)
}

// NewLockstep installs the driver on w, which stands at a turn boundary:
// tick 0 for a new game, turn·turnTicks for a World loaded from a rejoin
// snapshot of turn (the turns before it count as released).
func NewLockstep(w *sim.World, out Sender, turnTicks, delay int) *Lockstep {
	if turnTicks <= 0 {
		turnTicks = netproto.TurnTicks
	}
	if delay <= 0 {
		delay = netproto.TurnDelay
	}
	l := &Lockstep{w: w, out: out, turnTicks: int64(turnTicks), delay: uint32(delay), released: map[uint32][]sim.Command{}}
	l.bind(w)
	return l
}

func (l *Lockstep) bind(w *sim.World) {
	l.w = w
	l.ready = uint32(w.Tick() / l.turnTicks)
	w.BeforeTick = l.beforeTick
	l.advance()
}

// SetSender switches the driver to a new connection (a reconnect).
func (l *Lockstep) SetSender(out Sender) { l.out, l.err = out, nil }

// World is the World the driver feeds (it changes at a resync).
func (l *Lockstep) World() *sim.World { return l.w }

// Resync takes the server's resync message (B.7).
func (l *Lockstep) Resync(m netproto.Msg) {
	l.resync, l.resynced = &m, false
}

// Resyncing reports a resync in progress (the World waits for the
// snapshot).
func (l *Lockstep) Resyncing() bool { return l.resync != nil }

// StepResync sends the resync's hash, and the snapshot as the donor
// (you is the own slot), once the World stands at the resync turn; it
// reports whether they went out.
func (l *Lockstep) StepResync(you int) bool {
	m := l.resync
	if m == nil || l.resynced || l.w.Tick() != int64(m.Turn)*l.turnTicks {
		return false
	}
	l.resynced = true
	h, err := l.w.StateHash()
	if err == nil {
		err = l.out.Send(netproto.Msg{T: netproto.THash, Turn: m.Turn - 1, Hash: hex.EncodeToString(h[:]), Resync: true})
	}
	if err == nil && m.From == you {
		var raw []byte
		if raw, err = l.w.Snapshot(); err == nil {
			err = l.out.SendSnapshot(m.Turn, raw)
		}
	}
	if err != nil && l.err == nil {
		l.err = err
	}
	return true
}

// Reload replaces the World with the snapshot's (every peer of a resync
// does, B.7), keeps the queued local commands and released turns, and
// reports loaded. The caller installs its callbacks on the new World.
//
// [deviation] A rejoin reloads every peer from one snapshot, so the save's
// load artefacts (unsaved state) reach all of them at that turn; the
// original has no rejoin.
func (l *Lockstep) Reload(s Snapshot, env sim.SnapshotEnv) (*sim.World, error) {
	w, err := LoadSnapshot(s, env)
	if err != nil {
		return nil, err
	}
	if w.Tick() != int64(s.Turn)*l.turnTicks {
		return nil, fmt.Errorf("netclient: snapshot at tick %d, want turn %d", w.Tick(), s.Turn)
	}
	l.bind(w)
	l.resync, l.save = nil, nil
	return w, l.out.Send(netproto.Msg{T: netproto.TLoaded})
}

// Save takes the server's save request (B.11).
func (l *Lockstep) Save(m netproto.Msg) { l.save = &m }

// StepSave sends the save turn's hash, and the snapshot as the donor (you
// is the own slot), once the World stands at the save turn; the server
// holds that turn until the hashes are in. It reports whether they went
// out.
func (l *Lockstep) StepSave(you int) bool {
	m := l.save
	if m == nil {
		return false
	}
	at := int64(m.Turn) * l.turnTicks
	if l.w.Tick() > at {
		l.save = nil // a reload moved past it: the server gave the save up
		return false
	}
	if l.w.Tick() != at {
		return false
	}
	l.save = nil
	var raw []byte
	var err error
	if m.From == you {
		raw, err = l.w.Snapshot()
	}
	if err == nil {
		var h [32]byte
		if h, err = l.w.StateHash(); err == nil {
			err = l.out.Send(netproto.Msg{T: netproto.THash, Turn: m.Turn - 1, Hash: hex.EncodeToString(h[:]), Saving: true})
		}
	}
	if err == nil && raw != nil {
		err = l.out.SendSave(m.Turn, raw)
	}
	if err != nil && l.err == nil {
		l.err = err
	}
	return true
}

// Rejoin is the rejoining player's side of a resync (B.7): the World from
// the snapshot, a driver at its turn, and loaded.
func Rejoin(out Sender, s Snapshot, env sim.SnapshotEnv, turnTicks, delay int) (*Lockstep, error) {
	w, err := LoadSnapshot(s, env)
	if err != nil {
		return nil, err
	}
	l := NewLockstep(w, out, turnTicks, delay)
	if w.Tick() != int64(s.Turn)*l.turnTicks {
		return nil, fmt.Errorf("netclient: snapshot at tick %d, want turn %d", w.Tick(), s.Turn)
	}
	return l, out.Send(netproto.Msg{T: netproto.TLoaded})
}

// LoadSnapshot unpacks and loads a received snapshot.
func LoadSnapshot(s Snapshot, env sim.SnapshotEnv) (*sim.World, error) {
	raw, err := Unpack(s.Data)
	if err != nil {
		return nil, err
	}
	return sim.LoadSnapshot(raw, env)
}

// Issue queues a local command for the next batch (the player is stamped
// by the server).
func (l *Lockstep) Issue(c sim.Command) { l.pending = append(l.pending, c) }

// Released takes a turn from the server.
func (l *Lockstep) Released(t Turn) {
	if t.Turn >= l.ready {
		l.released[t.Turn] = t.Commands
	}
	l.advance()
}

// advance moves ready over the released turns and limits the World to them.
func (l *Lockstep) advance() {
	for {
		if _, ok := l.released[l.ready]; !ok {
			break
		}
		l.ready++
	}
	l.w.SetTickLimit(int64(l.ready) * l.turnTicks)
}

// Err is the first send error.
func (l *Lockstep) Err() error { return l.err }

// Turn is the turn the World is in (the last one started).
func (l *Lockstep) Turn() uint32 {
	return uint32(max(l.w.Tick()-1, 0) / l.turnTicks)
}

func (l *Lockstep) beforeTick(tick int64) {
	if (tick-1)%l.turnTicks != 0 {
		return
	}
	turn := uint32((tick - 1) / l.turnTicks)
	if turn > 0 && turn%netproto.HashInterval == 0 {
		l.sendHash(turn - 1) // the state after turn−1, before turn's commands
	}
	if err := l.out.SendBatch(turn+l.delay, l.pending); err != nil && l.err == nil {
		l.err = err
	}
	l.pending = nil
	for _, c := range l.released[turn] {
		r := l.w.Apply(c)
		if l.OnApply != nil {
			l.OnApply(c, r)
		}
	}
	delete(l.released, turn)
}

func (l *Lockstep) sendHash(turn uint32) {
	h, err := l.w.StateHash()
	if err != nil {
		if l.err == nil {
			l.err = err
		}
		return
	}
	if err := l.out.Send(netproto.Msg{T: netproto.THash, Turn: turn, Hash: hex.EncodeToString(h[:])}); err != nil && l.err == nil {
		l.err = err
	}
}

// Advance runs every released tick at once (headless clients and tests;
// cmd/game paces through World.Update instead).
func (l *Lockstep) Advance() { l.AdvanceTo(-1) }

// AdvanceTo runs released ticks until the World reaches tick (< 0: every
// released tick) and reports whether it did.
func (l *Lockstep) AdvanceTo(tick int64) bool {
	limit := int64(l.ready) * l.turnTicks
	if tick >= 0 {
		limit = min(limit, tick)
	}
	for l.w.Tick() < limit {
		before := l.w.Tick()
		l.w.Step()
		if l.w.Tick() == before {
			break // halted
		}
	}
	return tick < 0 || l.w.Tick() >= tick
}

// Backlog is the number of released ticks the World has not run yet.
func (l *Lockstep) Backlog() int64 {
	return max(int64(l.ready)*l.turnTicks-l.w.Tick(), 0)
}
