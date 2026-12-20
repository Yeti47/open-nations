package script

import (
	"fmt"
	"math"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
)

// The script API. Builtins reach the running Host through the thread
// (localHost), never through a captured value, so one Program serves
// every World of a process (the network tests run three peers in one).

// commandOps are command()'s op names: every player command but the
// speed (single player presentation), the rename (text) and the AI
// takeover (the relay's).
var commandOps = map[string]sim.CommandOp{
	"deactivate": sim.CmdDeactivate, "research_start": sim.CmdResearchStart,
	"research_stop": sim.CmdResearchStop, "active_city": sim.CmdActiveCity,
	"found_city": sim.CmdFoundCity, "move": sim.CmdMove, "target": sim.CmdTarget,
	"train": sim.CmdTrain, "place": sim.CmdPlace, "move_home": sim.CmdMoveHome,
	"demolish": sim.CmdDemolish, "cancel_training": sim.CmdCancelTraining,
	"idle_turn": sim.CmdIdleTurn, "send_out": sim.CmdSendOut, "trade_row": sim.CmdTradeRow,
	"route_trader": sim.CmdRouteTrader, "stop_trader": sim.CmdStopTrader,
	"motivation_rate": sim.CmdMotivationRate, "patrol": sim.CmdPatrol,
	"patrol_point": sim.CmdPatrolPoint, "research_rate": sim.CmdResearchRate,
	"drop_cargo": sim.CmdDropCargo, "repair": sim.CmdRepair, "transform": sim.CmdTransform,
	"trade_buy_flag": sim.CmdTradeBuyFlag, "trade_sell_flag": sim.CmdTradeSellFlag,
	"diplomacy": sim.CmdDiplomacy, "build_pause": sim.CmdBuildPause, "recall": sim.CmdRecall,
}

// maxAmount bounds stock amounts and HP changes.
const maxAmount = 9999

func (p *Program) builtins() starlark.StringDict {
	b := func(name string, fn func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)) *starlark.Builtin {
		return starlark.NewBuiltin(name, fn)
	}
	return starlark.StringDict{
		"struct":        starlark.NewBuiltin("struct", starlarkstruct.Make),
		"on":            b("on", p.on),
		"every":         b("every", p.every),
		"mission_check": b("mission_check", p.missionCheck),
		"store":         b("store", p.store),
		"rand":          b("rand", p.rand),
		"tick":          b("tick", p.tick),
		"entity":        b("entity", p.entity),
		"units":         b("units", p.entities(0)),
		"buildings":     b("buildings", p.entities(1)),
		"player":        b("player", p.player),
		"city":          b("city", p.city),
		"researched":    b("researched", p.researched),
		"command":       b("command", p.command),
		"move":          b("move", p.move),
		"attack":        b("attack", p.attack),
		"train":         b("train", p.train),
		"place":         b("place", p.place),
		"give_gold":     b("give_gold", p.giveGold),
		"give_stock":    b("give_stock", p.giveStock),
		"earn":          b("earn", p.earn),
		"spawn_unit":    b("spawn_unit", p.spawnUnit),
		"damage":        b("damage", p.damage),
		"heal":          b("heal", p.heal),
		"message":       b("message", p.message),
		"end_mission":   b("end_mission", p.endMission),
	}
}

// --- registration -----------------------------------------------------

func (p *Program) on(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var event string
	var fn starlark.Callable
	var object starlark.Value = starlark.None
	if err := starlark.UnpackArgs(b.Name(), args, kw, "event", &event, "fn", &fn, "object?", &object); err != nil {
		return nil, err
	}
	kind, ok := eventNames[event]
	if !ok {
		return nil, fmt.Errorf("on: unknown event %q", event)
	}
	h := handler{fn: fn}
	if object != starlark.None {
		if !entityEvents[kind] {
			return nil, fmt.Errorf("on: %s has no entity to match object=", event)
		}
		id, ok := starlark.AsString(object)
		if !ok {
			return nil, fmt.Errorf("on: object= must be an object id string")
		}
		if h.layer, h.slot, ok = p.names.ObjectByID(id); !ok {
			return nil, fmt.Errorf("on: unknown object %q", id)
		}
		h.filter = true
	}
	return starlark.None, p.register(t, "on", kind, h, false)
}

func (p *Program) every(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var n starlark.Int
	var fn starlark.Callable
	if err := starlark.UnpackArgs(b.Name(), args, kw, "n", &n, "fn", &fn); err != nil {
		return nil, err
	}
	ticks, ok := n.Int64()
	if !ok || ticks < 1 || ticks > math.MaxInt32 {
		return nil, fmt.Errorf("every: n must be a positive tick count")
	}
	return starlark.None, p.register(t, "every", sim.ScriptTick, handler{fn: fn, every: ticks}, false)
}

func (p *Program) missionCheck(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var fn starlark.Callable
	if err := starlark.UnpackArgs(b.Name(), args, kw, "fn", &fn); err != nil {
		return nil, err
	}
	return starlark.None, p.register(t, "mission_check", 0, handler{fn: fn}, true)
}

// --- access ---------------------------------------------------------

// host is the running Host; read-only queries work in handlers and
// mission checks, not at load time.
func host(t *starlark.Thread, fn string) (*Host, error) {
	h, _ := t.Local(localHost).(*Host)
	if h == nil || h.w == nil {
		return nil, fmt.Errorf("%s: only inside a handler, not at load time", fn)
	}
	return h, nil
}

// actor is host for an action: not at load time and not in a mission
// check, which runs inside the ring (it returns its verdict).
func actor(t *starlark.Thread, fn string) (*Host, error) {
	h, err := host(t, fn)
	if err != nil {
		return nil, err
	}
	if t.Local(localPhase) != "run" {
		return nil, fmt.Errorf("%s: not in a mission check (return \"won\" or \"lost\")", fn)
	}
	return h, nil
}

func (p *Program) store(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	if err := starlark.UnpackArgs(b.Name(), args, kw); err != nil {
		return nil, err
	}
	h, err := host(t, "store")
	if err != nil {
		return nil, err
	}
	return h.stores[t.Local(localPack).(string)], nil
}

func (p *Program) rand(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var nv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "n", &nv); err != nil {
		return nil, err
	}
	n, err := intArg("rand", "n", nv, 1, math.MaxUint32)
	if err != nil {
		return nil, err
	}
	h, err := host(t, "rand")
	if err != nil {
		return nil, err
	}
	return starlark.MakeInt64(int64(h.rngs[t.Local(localPack).(string)].below(uint32(n)))), nil
}

func (p *Program) tick(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	if err := starlark.UnpackArgs(b.Name(), args, kw); err != nil {
		return nil, err
	}
	h, err := host(t, "tick")
	if err != nil {
		return nil, err
	}
	return starlark.MakeInt64(h.w.Tick()), nil
}

// --- values ---------------------------------------------------------

// intArg is an int argument in [lo, hi]; floats are refused.
func intArg(fn, name string, v starlark.Value, lo, hi int64) (int64, error) {
	i, ok := v.(starlark.Int)
	if !ok {
		return 0, fmt.Errorf("%s: %s must be an int, not %s", fn, name, v.Type())
	}
	n, ok := i.Int64()
	if !ok || n < lo || n > hi {
		return 0, fmt.Errorf("%s: %s %s is outside %d..%d", fn, name, i, lo, hi)
	}
	return n, nil
}

// idArg is an entity: an id or an entity struct.
func idArg(fn, name string, v starlark.Value) (uint16, error) {
	if s, ok := v.(*starlarkstruct.Struct); ok {
		if f, err := s.Attr("id"); err == nil && f != nil {
			v = f
		}
	}
	n, err := intArg(fn, name, v, 0, math.MaxUint16)
	return uint16(n), err
}

// idsArg is one entity or a list of them.
func idsArg(fn, name string, v starlark.Value) ([]uint16, error) {
	it, ok := v.(starlark.Indexable)
	if _, isStruct := v.(*starlarkstruct.Struct); !ok || isStruct {
		id, err := idArg(fn, name, v)
		return []uint16{id}, err
	}
	if it.Len() > 1000 {
		return nil, fmt.Errorf("%s: more than 1000 %s", fn, name)
	}
	out := make([]uint16, it.Len())
	for i := range out {
		var err error
		if out[i], err = idArg(fn, name, it.Index(i)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// cellArgs is a cell, wrapped onto the toroidal map.
func cellArgs(h *Host, fn string, xv, yv starlark.Value) (int, int, error) {
	x, err := intArg(fn, "x", xv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return 0, 0, err
	}
	y, err := intArg(fn, "y", yv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return 0, 0, err
	}
	n := int64(h.w.ScriptMapSize())
	return int(((x % n) + n) % n), int(((y % n) + n) % n), nil
}

func (p *Program) objectArg(fn string, v starlark.Value) (layer, slot int, err error) {
	s, ok := starlark.AsString(v)
	if !ok {
		return 0, 0, fmt.Errorf("%s: object must be an object id string, not %s", fn, v.Type())
	}
	layer, slot, ok = p.names.ObjectByID(s)
	if !ok {
		return 0, 0, fmt.Errorf("%s: unknown object %q", fn, s)
	}
	return layer, slot, nil
}

func (p *Program) entityValue(e sim.ScriptEntity) starlark.Value {
	kind := "unit"
	if e.Kind == 1 {
		kind = "building"
	}
	// API 2: a building's state, workers, occupants and resident; units
	// have None, 0, () and None.
	var state, resident starlark.Value = starlark.None, starlark.None
	occ := make([]starlark.Value, 0, len(e.Occupants))
	if e.Kind == 1 {
		switch e.State {
		case assets.BuildingConstructing:
			state = starlark.String("site")
		case assets.BuildingFinished:
			state = starlark.String("finished")
		default:
			state = starlark.String("inactive")
		}
		if e.Resident >= 0 {
			resident = starlark.MakeInt64(int64(e.Resident))
		}
		for _, id := range e.Occupants {
			occ = append(occ, starlark.MakeInt(int(id)))
		}
	}
	return starlarkstruct.FromStringDict(starlarkstruct.Default, starlark.StringDict{
		"state":     state,
		"workers":   starlark.MakeInt64(int64(e.Workers)),
		"occupants": starlark.Tuple(occ),
		"resident":  resident,
		"id":        starlark.MakeInt(int(e.ID)),
		"object":    starlark.String(p.names.Object(e.Layer, e.Slot)),
		"role":      starlark.String(p.names.Object(e.Layer, e.Role)),
		"kind":      starlark.String(kind),
		"owner":     starlark.MakeInt64(int64(e.Owner)),
		"city":      starlark.MakeInt64(int64(e.City)),
		"x":         starlark.MakeInt(e.X),
		"y":         starlark.MakeInt(e.Y),
		"hp":        starlark.MakeInt64(int64(e.HP)),
		"max_hp":    starlark.MakeInt64(int64(e.MaxHP)),
	})
}

// eventValue is a handler's argument.
func (h *Host) eventValue(ev sim.ScriptEvent) starlark.Value {
	p := h.prog
	d := starlark.StringDict{}
	switch ev.Kind {
	case sim.ScriptUnitCreated, sim.ScriptUnitKilled:
		d["unit"] = p.entityValue(ev.Entity)
		if ev.Kind == sim.ScriptUnitKilled {
			d["by"] = starlark.None
			if ev.HasBy {
				d["by"] = p.entityValue(ev.By)
			}
		}
	case sim.ScriptUnitTrained:
		d["unit"] = p.entityValue(ev.Entity)
		d["from_object"] = starlark.String(p.names.Object(ev.Entity.Layer, ev.FromSlot))
	case sim.ScriptBuildingFinished, sim.ScriptBuildingDestroyed:
		d["building"] = p.entityValue(ev.Entity)
	case sim.ScriptResearchDone:
		d["player"] = starlark.MakeInt64(int64(ev.Player))
		d["city"] = starlark.MakeInt64(int64(ev.City))
		d["research"] = starlark.String(p.names.Research(int(ev.Player), ev.Research))
	case sim.ScriptCityFounded:
		d["player"] = starlark.MakeInt64(int64(ev.Player))
		d["city"] = starlark.MakeInt64(int64(ev.City))
	case sim.ScriptTick:
		d["tick"] = starlark.MakeInt64(ev.Tick)
	}
	return starlarkstruct.FromStringDict(starlarkstruct.Default, d)
}

func result(ok bool) starlark.Value {
	if ok {
		return starlark.True
	}
	return starlark.None
}

// --- queries ----------------------------------------------------------

func (p *Program) entity(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var v starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "id", &v); err != nil {
		return nil, err
	}
	h, err := host(t, "entity")
	if err != nil {
		return nil, err
	}
	id, err := idArg("entity", "id", v)
	if err != nil {
		return nil, err
	}
	e, ok := h.w.ScriptEntityOf(id)
	if !ok || e.Kind > 1 {
		return starlark.None, nil
	}
	return p.entityValue(e), nil
}

func (p *Program) entities(kind uint8) func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error) {
	return func(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var pv starlark.Value
		var object starlark.Value = starlark.None
		if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "object?", &object); err != nil {
			return nil, err
		}
		h, err := host(t, b.Name())
		if err != nil {
			return nil, err
		}
		player, err := intArg(b.Name(), "player", pv, -1, math.MaxInt32)
		if err != nil {
			return nil, err
		}
		layer, slot := 0, -1
		if object != starlark.None {
			if layer, slot, err = p.objectArg(b.Name(), object); err != nil {
				return nil, err
			}
		}
		list := h.w.ScriptEntities(kind, int32(player), layer, slot)
		out := make([]starlark.Value, len(list))
		for i, e := range list {
			out[i] = p.entityValue(e)
		}
		return starlark.NewList(out), nil
	}
}

func (p *Program) player(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var v starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "id", &v); err != nil {
		return nil, err
	}
	h, err := host(t, "player")
	if err != nil {
		return nil, err
	}
	id, err := intArg("player", "id", v, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	sp, ok := h.w.ScriptPlayerOf(int32(id))
	if !ok {
		return starlark.None, nil
	}
	cities := make([]starlark.Value, len(sp.Cities))
	for i, c := range sp.Cities {
		cities[i] = starlark.MakeInt64(int64(c))
	}
	return starlarkstruct.FromStringDict(starlarkstruct.Default, starlark.StringDict{
		"id": starlark.MakeInt64(int64(sp.ID)), "gold": starlark.MakeInt64(int64(sp.Gold)),
		"ai": starlark.Bool(sp.AI), "out": starlark.Bool(sp.Out), "cities": starlark.Tuple(cities),
	}), nil
}

func (p *Program) city(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv, cv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "id", &cv); err != nil {
		return nil, err
	}
	h, err := host(t, "city")
	if err != nil {
		return nil, err
	}
	owner, err := intArg("city", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	id, err := intArg("city", "id", cv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	c, ok := h.w.ScriptCityOf(int32(owner), int32(id))
	if !ok {
		return starlark.None, nil
	}
	stock := starlark.NewDict(len(c.Stock))
	for r, n := range c.Stock {
		if name := pack.ResourceName(r); name != "" {
			_ = stock.SetKey(starlark.String(name), starlark.MakeInt64(int64(n)))
		}
	}
	stock.Freeze()
	return starlarkstruct.FromStringDict(starlarkstruct.Default, starlark.StringDict{
		"owner": starlark.MakeInt64(int64(c.Owner)), "id": starlark.MakeInt64(int64(c.ID)),
		"name": starlark.String(pack.FromCP1252(c.Name)),
		"x":    starlark.MakeInt64(int64(c.X)), "y": starlark.MakeInt64(int64(c.Y)),
		"residents": starlark.MakeInt64(int64(c.Residents)), "population": starlark.MakeInt64(int64(c.Population)),
		"stock": stock,
	}), nil
}

func (p *Program) researched(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv starlark.Value
	var research string
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "research", &research); err != nil {
		return nil, err
	}
	h, err := host(t, "researched")
	if err != nil {
		return nil, err
	}
	player, err := intArg("researched", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	fac, id, ok := p.names.ResearchByID(research)
	if !ok {
		return nil, fmt.Errorf("researched: unknown research %q", research)
	}
	return starlark.Bool(int64(fac) == player && h.w.ScriptResearched(int32(player), id)), nil
}

// --- actions ----------------------------------------------------------

func (p *Program) command(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv starlark.Value
	var op string
	var ids, cargs starlark.Value = starlark.NewList(nil), starlark.NewList(nil)
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "op", &op, "ids?", &ids, "args?", &cargs); err != nil {
		return nil, err
	}
	h, err := actor(t, "command")
	if err != nil {
		return nil, err
	}
	code, ok := commandOps[op]
	if !ok {
		return nil, fmt.Errorf("command: unknown op %q", op)
	}
	player, err := intArg("command", "player", pv, 0, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	c := sim.Command{Op: code, Player: int32(player)}
	if c.IDs, err = idsArg("command", "ids", ids); err != nil {
		return nil, err
	}
	list, ok := cargs.(starlark.Indexable)
	if !ok || list.Len() > 16 {
		return nil, fmt.Errorf("command: args must be a list of at most 16 ints")
	}
	for i := 0; i < list.Len(); i++ {
		n, err := intArg("command", "args", list.Index(i), math.MinInt32, math.MaxInt32)
		if err != nil {
			return nil, err
		}
		c.Args = append(c.Args, int32(n))
	}
	return starlark.MakeInt64(int64(h.w.ScriptCommand(c))), nil
}

// ownerOf is the owner of the first entity (the helpers act for it).
func ownerOf(h *Host, ids []uint16) (int32, bool) {
	if len(ids) == 0 {
		return 0, false
	}
	e, ok := h.w.ScriptEntityOf(ids[0])
	return e.Owner, ok
}

func (p *Program) move(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var uv, xv, yv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "units", &uv, "x", &xv, "y", &yv); err != nil {
		return nil, err
	}
	h, err := actor(t, "move")
	if err != nil {
		return nil, err
	}
	ids, err := idsArg("move", "units", uv)
	if err != nil {
		return nil, err
	}
	x, y, err := cellArgs(h, "move", xv, yv)
	if err != nil {
		return nil, err
	}
	owner, ok := ownerOf(h, ids)
	if !ok {
		return starlark.None, nil
	}
	return result(h.w.ScriptCommand(sim.Command{Op: sim.CmdMove, Player: owner, IDs: ids, Args: []int32{int32(x), int32(y)}}) > 0), nil
}

func (p *Program) attack(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var uv, tv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "units", &uv, "target", &tv); err != nil {
		return nil, err
	}
	h, err := actor(t, "attack")
	if err != nil {
		return nil, err
	}
	ids, err := idsArg("attack", "units", uv)
	if err != nil {
		return nil, err
	}
	target, err := idArg("attack", "target", tv)
	if err != nil {
		return nil, err
	}
	owner, ok := ownerOf(h, ids)
	if !ok {
		return starlark.None, nil
	}
	return result(h.w.ScriptCommand(sim.Command{Op: sim.CmdTarget, Player: owner, IDs: ids, Args: []int32{int32(target)}}) > 0), nil
}

func (p *Program) train(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var bv, ov starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "building", &bv, "object", &ov); err != nil {
		return nil, err
	}
	h, err := actor(t, "train")
	if err != nil {
		return nil, err
	}
	id, err := idArg("train", "building", bv)
	if err != nil {
		return nil, err
	}
	_, slot, err := p.objectArg("train", ov)
	if err != nil {
		return nil, err
	}
	owner, ok := ownerOf(h, []uint16{id})
	if !ok {
		return starlark.None, nil
	}
	return result(h.w.ScriptCommand(sim.Command{Op: sim.CmdTrain, Player: owner, IDs: []uint16{id}, Args: []int32{int32(slot)}}) > 0), nil
}

func (p *Program) place(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv, ov, xv, yv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "object", &ov, "x", &xv, "y", &yv); err != nil {
		return nil, err
	}
	h, err := actor(t, "place")
	if err != nil {
		return nil, err
	}
	player, err := intArg("place", "player", pv, 0, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	layer, slot, err := p.objectArg("place", ov)
	if err != nil {
		return nil, err
	}
	x, y, err := cellArgs(h, "place", xv, yv)
	if err != nil {
		return nil, err
	}
	if int64(layer) != player {
		return starlark.None, nil
	}
	site := h.w.ScriptCommand(sim.Command{Op: sim.CmdPlace, Player: int32(player), Args: []int32{int32(slot), int32(x), int32(y)}})
	if site <= 0 {
		return starlark.None, nil
	}
	return starlark.MakeInt64(int64(site)), nil
}

func (p *Program) giveGold(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv, nv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "n", &nv); err != nil {
		return nil, err
	}
	h, err := actor(t, "give_gold")
	if err != nil {
		return nil, err
	}
	player, err := intArg("give_gold", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	n, err := intArg("give_gold", "n", nv, -1_000_000, 1_000_000)
	if err != nil {
		return nil, err
	}
	return result(h.w.ScriptGiveGold(int32(player), int32(n))), nil
}

// earn pays n gold to a city's owner and books it as the city's other
// earnings (finances panel).
func (p *Program) earn(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv, cv, nv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "city", &cv, "n", &nv); err != nil {
		return nil, err
	}
	h, err := actor(t, "earn")
	if err != nil {
		return nil, err
	}
	player, err := intArg("earn", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	city, err := intArg("earn", "city", cv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	n, err := intArg("earn", "n", nv, 0, 1_000_000)
	if err != nil {
		return nil, err
	}
	return result(h.w.ScriptEarn(int32(player), int32(city), int32(n))), nil
}

func (p *Program) giveStock(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv, cv, nv starlark.Value
	var resource string
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "city", &cv, "resource", &resource, "n", &nv); err != nil {
		return nil, err
	}
	h, err := actor(t, "give_stock")
	if err != nil {
		return nil, err
	}
	player, err := intArg("give_stock", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	city, err := intArg("give_stock", "city", cv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	n, err := intArg("give_stock", "n", nv, -maxAmount, maxAmount)
	if err != nil {
		return nil, err
	}
	r, ok := pack.ResourceByName(resource)
	if !ok {
		return nil, fmt.Errorf("give_stock: unknown resource %q", resource)
	}
	return result(h.w.ScriptGiveStock(int32(player), int32(city), r, int32(n))), nil
}

func (p *Program) spawnUnit(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv, cv, ov, xv, yv starlark.Value
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "city", &cv, "object", &ov, "x", &xv, "y", &yv); err != nil {
		return nil, err
	}
	h, err := actor(t, "spawn_unit")
	if err != nil {
		return nil, err
	}
	player, err := intArg("spawn_unit", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	city := int64(-1)
	if cv != starlark.None {
		if city, err = intArg("spawn_unit", "city", cv, 0, math.MaxInt32); err != nil {
			return nil, err
		}
	}
	layer, slot, err := p.objectArg("spawn_unit", ov)
	if err != nil {
		return nil, err
	}
	x, y, err := cellArgs(h, "spawn_unit", xv, yv)
	if err != nil {
		return nil, err
	}
	if int64(layer) != player {
		return starlark.None, nil
	}
	id, ok := h.w.ScriptSpawnUnit(int32(player), int32(city), slot, x, y)
	if !ok {
		return starlark.None, nil
	}
	return starlark.MakeInt(int(id)), nil
}

func (p *Program) hp(name string, apply func(w *sim.World, id uint16, n int32) bool) func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error) {
	return func(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var ev, nv starlark.Value
		if err := starlark.UnpackArgs(b.Name(), args, kw, "entity", &ev, "n", &nv); err != nil {
			return nil, err
		}
		h, err := actor(t, name)
		if err != nil {
			return nil, err
		}
		id, err := idArg(name, "entity", ev)
		if err != nil {
			return nil, err
		}
		n, err := intArg(name, "n", nv, 1, maxAmount)
		if err != nil {
			return nil, err
		}
		return result(apply(h.w, id, int32(n))), nil
	}
}

func (p *Program) damage(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	return p.hp("damage", (*sim.World).ScriptDamage)(t, b, args, kw)
}

func (p *Program) heal(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	return p.hp("heal", (*sim.World).ScriptHeal)(t, b, args, kw)
}

func (p *Program) message(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv starlark.Value
	var key string
	var at, sound starlark.Value = starlark.None, starlark.None
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "key", &key, "at?", &at, "sound?", &sound); err != nil {
		return nil, err
	}
	h, err := actor(t, "message")
	if err != nil {
		return nil, err
	}
	player, err := intArg("message", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	packID := t.Local(localPack).(string)
	// Text and sounds are not in the digest, so a missing key or sound
	// name is logged, never an error: peers whose files differ must run
	// the handler alike.
	text, ok := p.messages[packID][key]
	if !ok {
		h.logOnce(packID+":message:"+key, fmt.Sprintf("script %s: message: no text for %q", packID, key))
	}
	id := 0
	switch v := sound.(type) {
	case starlark.NoneType:
	case starlark.String:
		if id, ok = p.sounds[packID][string(v)]; !ok {
			h.logOnce(packID+":sound:"+string(v), fmt.Sprintf("script %s: message: no sound named %q in sound/sounds.yaml", packID, string(v)))
		}
	case starlark.Int:
		n, err := intArg("message", "sound", v, 1, pack.OriginalSounds)
		if err != nil {
			return nil, err
		}
		id = int(n)
	default:
		return nil, fmt.Errorf("message: sound= must be a sound name or an original effect id, not %s", sound.Type())
	}
	x, y := int32(-1), int32(-1)
	switch v := at.(type) {
	case starlark.NoneType:
	case *starlarkstruct.Struct:
		xa, err1 := v.Attr("x")
		ya, err2 := v.Attr("y")
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("message: at= needs x and y")
		}
		cx, cy, err := cellArgs(h, "message", xa, ya)
		if err != nil {
			return nil, err
		}
		x, y = int32(cx), int32(cy)
	case starlark.Tuple:
		if len(v) != 2 {
			return nil, fmt.Errorf("message: at= must be an entity, a city or (x, y)")
		}
		cx, cy, err := cellArgs(h, "message", v[0], v[1])
		if err != nil {
			return nil, err
		}
		x, y = int32(cx), int32(cy)
	default:
		return nil, fmt.Errorf("message: at= must be an entity, a city or (x, y)")
	}
	return result(h.w.ScriptMessage(int32(player), text, id, x, y)), nil
}

func (p *Program) endMission(t *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
	var pv starlark.Value
	var res string
	if err := starlark.UnpackArgs(b.Name(), args, kw, "player", &pv, "result", &res); err != nil {
		return nil, err
	}
	h, err := actor(t, "end_mission")
	if err != nil {
		return nil, err
	}
	player, err := intArg("end_mission", "player", pv, math.MinInt32, math.MaxInt32)
	if err != nil {
		return nil, err
	}
	var r int
	switch res {
	case "won":
		r = sim.MissionWon
	case "lost":
		r = sim.MissionLost
	default:
		return nil, fmt.Errorf("end_mission: result must be \"won\" or \"lost\"")
	}
	return result(h.w.ScriptEndMission(int32(player), r)), nil
}
