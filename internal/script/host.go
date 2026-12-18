package script

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"log"
	"strings"

	"go.starlark.net/starlark"

	"github.com/Yeti47/open-nations/internal/sim"
)

// logf is the script log (tests replace it).
var logf = log.Printf

// Host binds a Program to one World (sim.ScriptHost).
type Host struct {
	prog   *Program
	stores map[string]*starlark.Dict
	rngs   map[string]*pcg
	logged map[string]bool
	w      *sim.World // the World of the running call
}

var _ sim.ScriptHost = (*Host)(nil)

// NewHost makes w's host. state is the saved script state (the sidecar's
// or a snapshot's), nil for a new game: each pack's generator is then
// seeded from w's state hash and the pack id, which every peer of a game
// shares.
func (p *Program) NewHost(w *sim.World, state []byte) (*Host, error) {
	h := &Host{prog: p, stores: map[string]*starlark.Dict{}, rngs: map[string]*pcg{}, logged: map[string]bool{}}
	for _, id := range p.packs {
		h.stores[id] = starlark.NewDict(0)
	}
	if len(state) != 0 {
		if err := h.load(state); err != nil {
			return nil, fmt.Errorf("script state: %w", err)
		}
		return h, nil
	}
	sum, err := w.StateHash()
	if err != nil {
		return nil, err
	}
	for _, id := range p.packs {
		s := sha256.Sum256(append(append(sum[:], "script-rng:"...), id...))
		h.rngs[id] = newPCG(binary.LittleEndian.Uint64(s[0:]), binary.LittleEndian.Uint64(s[8:]))
	}
	return h, nil
}

// Wants implements sim.ScriptHost.
func (h *Host) Wants(k sim.ScriptEventKind) bool {
	return int(k) < len(h.prog.handlers) && len(h.prog.handlers[k]) > 0
}

// TickDue implements sim.ScriptHost.
func (h *Host) TickDue(tick int64) bool {
	for _, t := range h.prog.handlers[sim.ScriptTick] {
		if tick%t.every == 0 {
			return true
		}
	}
	return false
}

// Dropped implements sim.ScriptHost.
func (h *Host) Dropped(n int) {
	h.logOnce("drop", fmt.Sprintf("script: %d events dropped this tick (at most %d per tick)", n, sim.MaxScriptEvents))
}

// Handle implements sim.ScriptHost: the event's handlers in registration
// order.
func (h *Host) Handle(w *sim.World, ev sim.ScriptEvent) {
	h.w = w
	defer func() { h.w = nil }()
	var arg starlark.Value
	for _, hd := range h.prog.handlers[ev.Kind] {
		switch {
		case ev.Kind == sim.ScriptTick:
			if ev.Tick%hd.every != 0 {
				continue
			}
		case hd.filter:
			if ev.Entity.Layer != hd.layer || ev.Entity.Slot != hd.slot {
				continue
			}
		}
		if arg == nil {
			arg = h.eventValue(ev)
		}
		h.call(hd, "run", starlark.Tuple{arg})
	}
}

// MissionCheck implements sim.ScriptHost: the first verdict wins.
// Handlers run read-only ("check"): actions are refused inside the ring.
func (h *Host) MissionCheck(w *sim.World, player int32) (int, bool) {
	if len(h.prog.checks) == 0 {
		return 0, false
	}
	h.w = w
	defer func() { h.w = nil }()
	for _, hd := range h.prog.checks {
		v, ok := h.call(hd, "check", starlark.Tuple{starlark.MakeInt(int(player))})
		if !ok || v == starlark.None {
			continue
		}
		switch s, _ := starlark.AsString(v); s {
		case "won":
			return sim.MissionWon, true
		case "lost":
			return sim.MissionLost, true
		default:
			h.logOnce(hd.pack+":verdict", fmt.Sprintf("script %s: mission_check returned %s, not None, \"won\" or \"lost\"", hd.pack, v))
		}
	}
	return 0, false
}

// call runs one handler with the step budget; errors are logged once per
// message. The pack's store is checked afterwards.
func (h *Host) call(hd handler, phase string, args starlark.Tuple) (starlark.Value, bool) {
	t := &starlark.Thread{Name: hd.pack}
	t.Print = func(_ *starlark.Thread, msg string) { logf("script %s: %s", hd.pack, msg) }
	t.SetLocal(localPhase, phase)
	t.SetLocal(localPack, hd.pack)
	t.SetLocal(localHost, h)
	t.SetMaxExecutionSteps(StepBudget)
	v, err := starlark.Call(t, hd.fn, args, nil)
	h.checkStore(hd.pack)
	if err != nil {
		msg := err.Error()
		if ev, ok := err.(*starlark.EvalError); ok {
			msg = strings.TrimSpace(ev.Backtrace())
		}
		h.logOnce(msg, "script "+hd.pack+": "+msg)
		return nil, false
	}
	return v, true
}

func (h *Host) logOnce(key, msg string) {
	if !h.logged[key] {
		h.logged[key] = true
		logf("%s", msg)
	}
}

// checkStore drops the store entries that cannot be saved, so the
// state stays canonical whenever it is read.
func (h *Host) checkStore(packID string) {
	s := h.stores[packID]
	if s == nil || s.Len() == 0 {
		return
	}
	for _, k := range s.Keys() {
		key, isStr := k.(starlark.String)
		var err error
		if !isStr {
			err = fmt.Errorf("key %s is not a string", k)
		} else {
			v, _, _ := s.Get(k)
			_, err = encodeValue(nil, v, 0)
		}
		if err != nil {
			_, _, _ = s.Delete(k)
			h.logOnce(packID+":store:"+string(key), fmt.Sprintf("script %s: store[%s] dropped: %v", packID, k, err))
		}
	}
}
