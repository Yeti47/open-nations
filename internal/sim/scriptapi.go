package sim

import (
	"sort"

	"github.com/Yeti47/open-nations/internal/assets"
)

// The action and query API of sim scripts, called by internal/script from
// a handler during the drain. Every action validates its arguments and
// reports false for a refusal; events it causes are queued behind the
// current ones. Each wraps the routine the original uses for the same
// effect, so an action draws from the CRT rand() exactly where that routine
// does.
// [enhancement] sim_scripts

// liveEntity is entity id unless its object was released.
func (w *World) liveEntity(id uint16) *assets.Entity {
	i, ok := w.entityIndex(id)
	if !ok || w.gone[i] {
		return nil
	}
	return &w.save.Entities[i]
}

// ScriptCommand runs a player command with World.Apply's checks, inside
// the running drain.
func (w *World) ScriptCommand(c Command) int32 { return w.apply(c) }

// ScriptEntityOf snapshots entity id; ok is false for a missing or
// released one.
func (w *World) ScriptEntityOf(id uint16) (ScriptEntity, bool) {
	e := w.liveEntity(id)
	if e == nil {
		return ScriptEntity{}, false
	}
	return w.scriptEntity(e), true
}

// ScriptEntities lists the active units (kind 0) or buildings (kind 1) of
// player (-1 any) by ascending id; slot < 0 matches every object, else
// only (layer, slot).
func (w *World) ScriptEntities(kind uint8, player int32, layer, slot int) []ScriptEntity {
	var ids []uint16
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind != kind || !e.Active || w.gone[i] {
			continue
		}
		if player >= 0 && e.Owner != player {
			continue
		}
		if slot >= 0 && (e.Layer != layer || e.Slot != slot) {
			continue
		}
		ids = append(ids, e.ID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]ScriptEntity, len(ids))
	for i, id := range ids {
		out[i] = w.scriptEntity(w.entity(id))
	}
	return out
}

// ScriptPlayer is a read-only view of a player.
type ScriptPlayer struct {
	ID     int32
	Gold   int32
	AI     bool
	Out    bool
	Cities []int32 // founded cities' ids, list order
}

// ScriptPlayerOf looks a player up by id.
func (w *World) ScriptPlayerOf(id int32) (ScriptPlayer, bool) {
	p, ok := w.save.PlayerByID(int(id))
	if !ok {
		return ScriptPlayer{}, false
	}
	sp := ScriptPlayer{ID: p.ID, Gold: p.Gold, AI: p.AI, Out: p.Out}
	for _, c := range p.Cities {
		if c != nil && c.Founded {
			sp.Cities = append(sp.Cities, c.ID)
		}
	}
	return sp, true
}

// ScriptCity is a read-only view of a city.
type ScriptCity struct {
	Owner, ID  int32
	Name       string // Windows-1252
	X, Y       int32
	Residents  int32
	Population int32
	Stock      []int32
}

// scriptCity finds a founded city of owner.
func (w *World) scriptCity(owner, id int32) (*assets.PlayerState, *assets.CityState, bool) {
	p, ok := w.save.PlayerByID(int(owner))
	if !ok {
		return nil, nil, false
	}
	c, ok := p.CityByID(id)
	if !ok || c == nil || !c.Founded {
		return nil, nil, false
	}
	return p, c, true
}

// ScriptCityOf looks a founded city up by owner and city id.
func (w *World) ScriptCityOf(owner, id int32) (ScriptCity, bool) {
	_, c, ok := w.scriptCity(owner, id)
	if !ok {
		return ScriptCity{}, false
	}
	return ScriptCity{Owner: owner, ID: c.ID, Name: c.Name, X: c.X, Y: c.Y, Residents: c.Residents,
		Population: c.Population, Stock: append([]int32(nil), c.Resources[:]...)}, true
}

// ScriptResearched reports whether player has research id (pack ids
// included).
func (w *World) ScriptResearched(player, id int32) bool {
	p, ok := w.save.PlayerByID(int(player))
	return ok && p.ResearchDone(id, w.table(p))
}

// ScriptGiveGold adds n (negative takes).
func (w *World) ScriptGiveGold(player, n int32) bool {
	p, ok := w.save.PlayerByID(int(player))
	if !ok || p.Out {
		return false
	}
	w.addGold(p, n)
	return true
}

// ScriptEarn pays n (0..) to a founded city's owner like ScriptGiveGold
// and books it on the city (CityState.Earnings), so that the finances
// panel shows it as other earnings. Entries older than an income period
// are dropped, but the newest is kept: a city once paid through keeps its
// row.
func (w *World) ScriptEarn(owner, city, n int32) bool {
	p, c, ok := w.scriptCity(owner, city)
	if !ok || p.Out || n < 0 {
		return false
	}
	w.addGold(p, n)
	now := w.sched.Ticks
	if k := len(c.Earnings); k > 0 && c.Earnings[k-1].Tick == now {
		c.Earnings[k-1].Gold += n
	} else {
		c.Earnings = append(c.Earnings, assets.Earning{Tick: now, Gold: n})
	}
	drop := 0
	for drop < len(c.Earnings)-1 && now-c.Earnings[drop].Tick >= incomePeriod {
		drop++
	}
	c.Earnings = c.Earnings[drop:]
	return true
}

// CityEarnings is the gold scripts paid through c in the last income
// period (299 ticks, the tax cadence); shown is false while no script has
// earned there, so the panel leaves the row out. It only reads.
func (w *World) CityEarnings(c *assets.CityState) (gold int32, shown bool) {
	if c == nil || len(c.Earnings) == 0 {
		return 0, false
	}
	now := w.sched.Ticks
	for _, e := range c.Earnings {
		if now-e.Tick < incomePeriod {
			gold += e.Gold
		}
	}
	return gold, true
}

// ScriptGiveStock adds n of resource r to a city's stock (CityDeposit,
// capped by the storage as a delivery is) or takes it (CityWithdraw,
// clamped at 0).
func (w *World) ScriptGiveStock(owner, city int32, r int, n int32) bool {
	_, c, ok := w.scriptCity(owner, city)
	if !ok || r < 0 || r >= len(c.Resources) {
		return false
	}
	if n >= 0 {
		CityDeposit(c, r, n)
	} else {
		CityWithdraw(c, r, -n)
	}
	return true
}

// ScriptSpawnUnit creates a unit of (owner's layer, slot) on a free
// passable cell through the open-map creation the original
// (spawnDVMOutdoorUnit); city < 0 makes a unit without a city.
func (w *World) ScriptSpawnUnit(owner, city int32, slot, x, y int) (uint16, bool) {
	p, ok := w.save.PlayerByID(int(owner))
	if !ok || p.Out {
		return 0, false
	}
	o, ok := w.object(int(p.ID), slot)
	if !ok || o.Kind != 0 {
		return 0, false
	}
	var c *assets.CityState
	if city >= 0 {
		if _, c, ok = w.scriptCity(owner, city); !ok {
			return 0, false
		}
	}
	if w.blocked(x, y, 0xFFFF) {
		return 0, false
	}
	return w.spawnDVMOutdoorUnit(p, c, x, y, slot)
}

// ScriptDamage takes n HP from a unit or building; at 0 the target's
// zero-HP handler runs as after a hit (a unit dies, a building collapses).
func (w *World) ScriptDamage(id uint16, n int32) bool {
	t := w.liveEntity(id)
	if t == nil || !t.Active || t.Kind > 1 || n <= 0 {
		return false
	}
	t.HP -= n
	if t.HP < 1 {
		t.HP = 0
		w.atZeroHP(t)
	}
	return true
}

// ScriptHeal gives n HP to a unit or building, up to its maximum.
func (w *World) ScriptHeal(id uint16, n int32) bool {
	t := w.liveEntity(id)
	if t == nil || !t.Active || t.Kind > 1 || n <= 0 {
		return false
	}
	maxHP := int32(0)
	if o, ok := w.object(t.Layer, t.Slot); ok {
		maxHP = o.MaxHP
	}
	t.HP = min(t.HP+n, maxHP)
	return true
}

// ScriptMessage posts a pack message (text in the install's language, an
// effect id or 0) to player when it has a sink, at cell (x, y) or none
// (-1). Its result depends on the player only: text and sound are not in
// the digest, so they may differ between peers.
func (w *World) ScriptMessage(player int32, text []byte, sound int, x, y int32) bool {
	p, ok := w.save.PlayerByID(int(player))
	if !ok {
		return false
	}
	if w.hasSink(p) {
		w.OnMessage(Message{Player: p.ID, ID: -1, X: x, Y: y, Script: true, Text: text, Sound: sound})
	}
	return true
}

// ScriptEndMission ends player's mission as event 0x3C does (MissionWon
// or MissionLost).
func (w *World) ScriptEndMission(player int32, result int) bool {
	p, ok := w.save.PlayerByID(int(player))
	if !ok || (result != MissionWon && result != MissionLost) {
		return false
	}
	w.missionEnd(p, result)
	return true
}

// ScriptMapSize is the world's edge length in cells.
func (w *World) ScriptMapSize() int { return w.n() }
