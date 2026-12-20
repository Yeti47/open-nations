package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Sim scripts (modding tier 3): event sites only queue an event, and only
// while a host wants that kind; the queue is drained at the end of
// World.Step, or after a World.Apply made between ticks, so a handler never
// runs inside a ring task's loop. The Starlark side lives in
// internal/script; this package never imports it.
// [enhancement] sim_scripts

// ScriptEventKind is one hook
type ScriptEventKind uint8

const (
	ScriptUnitCreated ScriptEventKind = iota
	ScriptUnitTrained
	ScriptUnitKilled
	ScriptBuildingFinished
	ScriptBuildingDestroyed
	ScriptResearchDone
	ScriptCityFounded
	ScriptTick
	NumScriptEvents
)

// MaxScriptEvents is the drain's cap per tick: the rest of the queue
// is dropped, the same on every peer.
const MaxScriptEvents = 10000

// ScriptEntity is a read-only snapshot of a unit or building.
type ScriptEntity struct {
	ID          uint16
	Kind        uint8
	Layer, Slot int
	Role        int
	Owner, City int32
	X, Y        int
	HP, MaxHP   int32
	State       int32 // building +0xB0 (1 site, 2 finished, 0 inactive); -1 for units
	Active      bool
	// Buildings only (zero for units): Workers is +0xB4, Occupants the
	// units inside (+0x58) in stored order, Resident the registered
	// resident +0xA8 (-1 none).
	Workers   int32
	Occupants []uint16
	Resident  int32
}

// ScriptEvent is one queued event; the fields its kind does not use are
// zero.
type ScriptEvent struct {
	Kind     ScriptEventKind
	Entity   ScriptEntity
	By       ScriptEntity // unit_killed: the attacker, when HasBy
	HasBy    bool
	FromSlot int // unit_trained
	Player   int32
	City     int32
	Research int32
	Tick     int64
}

// ScriptHost runs the scripts (internal/script.Host).
type ScriptHost interface {
	// Wants reports whether a handler is registered for kind.
	Wants(kind ScriptEventKind) bool
	// TickDue reports whether an every() handler is due at tick.
	TickDue(tick int64) bool
	// Handle runs the handlers of one event; their actions call the
	// World's Script* methods, and the events they cause are queued
	// behind the current ones.
	Handle(w *World, ev ScriptEvent)
	// MissionCheck: a verdict (MissionWon, MissionLost) for player,
	// ok false for none.
	MissionCheck(w *World, player int32) (result int, ok bool)
	// Dropped reports events the per-tick cap dropped.
	Dropped(n int)
	// State is the canonical script state (stores, generators): saved
	// in the sidecar and the snapshot, hashed by StateHash.
	State() []byte
}

// SetScripts binds the host; nil unbinds.
func (w *World) SetScripts(h ScriptHost) {
	w.scripts = h
	w.scriptQueue = nil
}

// Scripts is the bound host (nil without scripts).
func (w *World) Scripts() ScriptHost { return w.scripts }

// PendingScriptState is the script state a snapshot carried (LoadSnapshot)
// for the host built for this World; nil otherwise.
func (w *World) PendingScriptState() []byte { return w.scriptPending }

// scriptWants reports whether an event of kind would be delivered.
func (w *World) scriptWants(kind ScriptEventKind) bool {
	return w.scripts != nil && w.scripts.Wants(kind)
}

// scriptFire queues ev (callers check scriptWants first when building the
// payload costs anything).
func (w *World) scriptFire(ev ScriptEvent) {
	if w.scriptWants(ev.Kind) {
		w.scriptQueue = append(w.scriptQueue, ev)
	}
}

// scriptEntity snapshots e.
func (w *World) scriptEntity(e *assets.Entity) ScriptEntity {
	s := ScriptEntity{ID: e.ID, Kind: e.Kind, Layer: e.Layer, Slot: e.Slot, Role: w.role(e.Slot),
		Owner: e.Owner, City: e.CityID, X: e.X, Y: e.Y, HP: e.HP, State: -1, Active: e.Active}
	if o, ok := w.object(e.Layer, e.Slot); ok {
		s.MaxHP = o.MaxHP
	}
	if e.Kind == 1 {
		s.State = e.BuildingState
		s.Workers, s.Resident = e.Workers, e.Resident
		s.Occupants = make([]uint16, 0, len(e.Occupants))
		for _, id := range e.Occupants {
			s.Occupants = append(s.Occupants, uint16(id))
		}
	}
	return s
}

// scriptEntityEvent queues an entity event for e.
func (w *World) scriptEntityEvent(kind ScriptEventKind, e *assets.Entity) {
	if e != nil && w.scriptWants(kind) {
		w.scriptQueue = append(w.scriptQueue, ScriptEvent{Kind: kind, Entity: w.scriptEntity(e)})
	}
}

// drainScripts delivers the queue in firing order, events caused by
// handlers included, up to MaxScriptEvents.
func (w *World) drainScripts() {
	if w.scripts == nil || w.draining {
		return
	}
	w.draining = true
	n := 0
	for len(w.scriptQueue) > 0 {
		if n == MaxScriptEvents {
			w.scripts.Dropped(len(w.scriptQueue))
			break
		}
		ev := w.scriptQueue[0]
		w.scriptQueue = w.scriptQueue[1:]
		w.scripts.Handle(w, ev)
		n++
	}
	w.scriptQueue = nil
	w.draining = false
}

// scriptStepEnd is the end of World.Step: the due every() handlers, then
// the drain.
func (w *World) scriptStepEnd() {
	if w.scripts == nil {
		return
	}
	if w.scripts.TickDue(w.tick) {
		w.scriptQueue = append(w.scriptQueue, ScriptEvent{Kind: ScriptTick, Tick: w.tick})
	}
	w.drainScripts()
}
