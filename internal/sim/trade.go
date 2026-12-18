package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Trade: the AI's market table and Traders (phase 2 of the 0x33), the
// Trader task 0x20 and the market exchange the original.

const (
	TaskTrade  = 0x20
	slotMarket = 48 // city +0x2F8
	tradeLoad  = 5  // most a Trader carries and buys at once
	tradeNear  = 3  // The original takes the first market closer than this
	luxuryBase = 6  // a faction's own luxury is resource faction + 6
	tradeRes   = 9  // trade-table rows, resources 0..8
)

// Trade-table columns (city +0x4EC + r*0x18).
const (
	tBuyTarget = iota
	tBuyPrice
	tBuyFlag
	tSellReserve
	tSellPrice
	tSellFlag
)

// Task states (+0x34).
const (
	tradeOut  = 0 // trading between the markets
	tradeBack = 1 // going home
)

var noCity = cityKey{-1, -1}

// tradeTask is the 0x38-byte 0x20: +0x1C unit, +0x24 home, +0x28 target,
// +0x2C the city the next trip starts from, +0x30 the city it goes to,
// +0x34 state, +0x14 child (a carry 0x05 or, going home, an approach).
type tradeTask struct {
	w            *World
	task         *Task
	unit         uint16
	home, target cityKey
	from, to     cityKey
	state        int32
	sub          child
	carry        *carryTask // sub when it is the carry
}

// city resolves a city reference.
func (w *World) city(k cityKey) (*assets.PlayerState, *assets.CityState) {
	if k == noCity {
		return nil, nil
	}
	p, ok := w.save.PlayerByID(int(k.owner))
	if !ok {
		return nil, nil
	}
	c, ok := p.CityByID(k.city)
	if !ok {
		return p, nil
	}
	return p, c
}

func keyOf(owner int32, c *assets.CityState) cityKey { return cityKey{owner, c.ID} }

// resourcePrice is the layer-6 .odb +0xD4 of resource r.
func (w *World) resourcePrice(r int) int32 {
	o, _ := w.object(6, r)
	return o.Upkeep
}

// trade is the AI economy's phase 2: with the city's first market finished,
// the trade table of resources 1..8 follows the stock, and the Traders go
// to the first partner city. The partner count goes to the city's planner
// +0x1C (+0x44 + 4·28).
func (e *aiEconomy) trade() {
	w, c := e.w, e.city
	head, ok := w.roleHead(c, slotMarket)
	if !ok {
		return
	}
	if m := w.entity(head); m == nil || m.BuildingState != assets.BuildingFinished {
		return
	}
	luxury := int(e.owner.ID) + luxuryBase // player +0x58 -> +0x10
	for r := 1; r < tradeRes; r++ {
		capacity := c.StorageCap
		if capacity == 0 {
			continue
		}
		room := max(capacity-c.Resources[r], 0)
		pct := room * 100 / capacity
		have := capacity - room
		row := &c.TradeSettings[r]
		price := w.resourcePrice(r)
		switch {
		case r == luxury:
			if have >= 9 {
				row[tBuyFlag], row[tSellFlag], row[tSellReserve] = 0, 1, 5
				row[tSellPrice] = price * (pct + 50) / 100
			} else if have < 5 {
				row[tBuyFlag], row[tSellFlag] = 0, 0
			}
		case have < 20:
			row[tSellFlag], row[tBuyFlag] = 0, 1
			row[tBuyTarget] = capacity * 75 / 100
			row[tBuyPrice] = price * (pct + 12) / 100
		case pct < 25 || have > 20:
			row[tBuyFlag], row[tSellFlag] = 0, 1
			row[tSellReserve] = capacity * 25 / 100
			row[tSellPrice] = price * (pct + 88) / 100
		default:
			if pct > 40 {
				row[tSellFlag] = 0
			}
			if pct < 60 {
				row[tBuyFlag] = 0
			}
		}
	}
	partners := w.tradePartners(e.owner, c)
	if pl := w.planners[c]; pl != nil {
		pl.econ[slotTrader] = int32(len(partners))
	}
	home := keyOf(e.owner.ID, c)
	for _, id := range e.traders() {
		u := w.entity(id)
		if u == nil || !u.Active {
			continue
		}
		if len(partners) == 0 {
			u.Unit.Mode = 0
			continue
		}
		u.Unit.Mode = aiUnitMark
		if tr := w.traders[id]; tr != nil && u.Unit.Task == tr.task.ID && containsCity(partners, tr.target) {
			continue
		}
		w.retire(id)
		u.Load = 0
		tr := w.newTrade(id, home, partners[0])
		w.queueAssigned(id, tr.task) // The original
	}
}

// traders lists the city's Traders (slot 28) outside
// a building and claimed by the AI, then the idle unclaimed ones, in
// slot-list order.
func (e *aiEconomy) traders() []uint16 {
	w, c := e.w, e.city
	var claimed, idle []uint16
	for _, id := range w.roleList(c, slotTrader) {
		if id > 0xFFFF {
			continue
		}
		u := w.entity(uint16(id))
		if u == nil || !u.BodyDecoded || u.Kind != 0 {
			continue
		}
		if u.Unit.Target == -1 && u.Unit.Mode == aiUnitMark {
			claimed = append(claimed, u.ID)
		}
		if transporterIdle(u.Unit, 0, w.taskOverride) {
			idle = append(idle, u.ID)
		}
	}
	return append(claimed, idle...)
}

func containsCity(l []cityKey, k cityKey) bool {
	for _, v := range l {
		if v == k {
			return true
		}
	}
	return false
}

// tradePartners: the cities of the owner and of every player at peace
// with it, other than c, whose first finished market exists and where c
// buys what they sell or the reverse.
func (w *World) tradePartners(owner *assets.PlayerState, c *assets.CityState) []cityKey {
	var out []cityKey
	for pid := int32(0); pid <= 2; pid++ {
		if pid != owner.ID && w.save.Relations.Relation(owner.ID, pid) != relationAlliance {
			continue
		}
		p, ok := w.save.PlayerByID(int(pid))
		if !ok {
			continue
		}
		for i := range p.Cities {
			o := p.Cities[i]
			if o == c || !w.hasFinishedMarket(o) {
				continue
			}
			for r := 0; r < tradeRes; r++ {
				a, b := c.TradeSettings[r], o.TradeSettings[r]
				if a[tBuyFlag] != 0 && b[tSellFlag] != 0 || a[tSellFlag] != 0 && b[tBuyFlag] != 0 {
					out = append(out, keyOf(pid, o))
					break
				}
			}
		}
	}
	return out
}

func (w *World) hasFinishedMarket(c *assets.CityState) bool {
	for _, id := range w.roleList(c, slotMarket) {
		if b := w.entity(uint16(id)); b != nil && b.BuildingState == assets.BuildingFinished {
			return true
		}
	}
	return false
}

// nearestMarket: the city's market nearest to at (any state), the first
// one closer than 3 at once; -1 for none.
func (w *World) nearestMarket(k cityKey, at Point) int32 {
	_, c := w.city(k)
	if c == nil {
		return -1
	}
	best, bestD := int32(-1), 0x7FFFFFF
	for _, id := range w.roleList(c, slotMarket) {
		b := w.entity(uint16(id))
		if b == nil {
			continue
		}
		if d := mapDistance(w.n(), at.X, at.Y, b.X, b.Y); d < bestD {
			best, bestD = int32(id), d
			if d < tradeNear {
				break
			}
		}
	}
	return best
}

// newTrade creates a Trader's trade task (0x20) between home and target.
func (w *World) newTrade(unit uint16, home, target cityKey) *tradeTask {
	tr := &tradeTask{w: w, unit: unit, home: home, target: target, from: home, to: target}
	tr.bind(&Task{ID: w.nextTaskID(), Type: TaskTrade})
	w.traders[unit] = tr
	return tr
}

func (tr *tradeTask) bind(t *Task) {
	tr.task = t
	tr.w.tradeTasks[t] = tr
	t.Run = tr.run
	t.Free = tr.free
	t.Save = tr.save
}

// save is the 0x20's save slot: unit, parent, the city references
// +0x24 home, +0x28 target, +0x30 next, +0x2C from (-1, or city
// id and owner), u32 +0x34; the child.
func (tr *tradeTask) save(rec *assets.TaskRecord) {
	var r recWriter
	r.i32(int32(tr.unit))
	r.i32(noParent)
	for _, k := range []cityKey{tr.home, tr.target, tr.to, tr.from} {
		if k == noCity {
			r.i32(-1)
			continue
		}
		r.i32(k.city)
		r.i32(k.owner)
	}
	r.i32(tr.state)
	rec.Payload = r
	rec.Child = tr.w.childRecords(tr.sub, tr.unit)
}

// OrderTrade is event with both cities set: the Trader's task is killed
// and replaced by a 0x20 stored in +0x30 and queued at 1 (without). It
// reports whether the order was given.
func (w *World) OrderTrade(unit uint16, home, target cityKey) bool {
	u := w.entity(unit)
	if u == nil || u.Kind != 0 || w.roleOf(u) != slotTrader {
		return false
	}
	w.retire(unit)
	tr := w.newTrade(unit, home, target)
	u.Unit.Task = tr.task.ID
	w.sched.Schedule(tr.task, 1)
	return true
}

// tradePaused is the +0x04 a stopped or not yet started 0x20 holds: the
// run loop re-buckets it every 599 ticks without running it.
const tradePaused = 599

// NoRouteCity is the 0xFF city byte of events 0x35 / 0x46.
const NoRouteCity = -1

// RouteTrader is event 0x46 (execute) on the first selected unit, a
// Trader: home is a city id of the local player, target one of player,
// NoRouteCity for the 0xFF byte. With both set it is OrderTrade. With
// one of them, a 0x20 in +0x30 takes it in place (home: +0x24 and +0x2C;
// target: +0x28 and +0x30); any other task is killed and replaced by a
// new 0x20 without cities, paused (+0x04 = 599) and queued at 599, which
// then takes it. An id the player does not have sets a null city. It
// reports whether the unit is a Trader.
func (w *World) RouteTrader(unit uint16, local, player, home, target int32) bool {
	u := w.entity(unit)
	if u == nil || u.Kind != 0 || w.roleOf(u) != slotTrader {
		return false
	}
	key := func(owner, id int32) cityKey {
		if p, ok := w.save.PlayerByID(int(owner)); ok {
			if _, ok := p.CityByID(id); ok {
				return cityKey{owner, id}
			}
		}
		return noCity
	}
	if home != NoRouteCity && target != NoRouteCity {
		return w.OrderTrade(unit, key(local, home), key(player, target))
	}
	tr := w.traders[unit]
	if tr == nil || tr.task.ID != u.Unit.Task {
		w.retire(unit)
		tr = w.newTrade(unit, noCity, noCity)
		tr.task.Override = tradePaused
		u.Unit.Task = tr.task.ID
		w.sched.Schedule(tr.task, tradePaused)
	}
	if home != NoRouteCity {
		tr.home = key(local, home)
		tr.from = tr.home
	}
	if target != NoRouteCity {
		tr.target = key(player, target)
		tr.to = tr.target
	}
	return true
}

// StopTrader is event 0x47 (execute): the first selected unit's 0x20
// in +0x30 gets +0x04 = 599, so the run loop stops running it (and its
// child: the unit stands where it is).
func (w *World) StopTrader(unit uint16) {
	u := w.entity(unit)
	if tr := w.traders[unit]; u != nil && tr != nil && tr.task.ID == u.Unit.Task {
		tr.task.Override = tradePaused
	}
}

// TraderRoute is what the original reads from a Trader's 0x20: the one
// in +0x30 or parked under it (+0x30 -> +0x20).
type TraderRoute struct {
	// Running is event +0x12: a 0x20 is found and, when it is +0x30
	// itself, its +0x04 is not positive.
	Running bool
	// Home / Target are the city ids of +0x24 / +0x28 (NoRouteCity
	// without), TargetOwner the target's owner (-1 without).
	Home, Target, TargetOwner int32
}

// TraderRoute ports the original's task read for unit.
func (w *World) TraderRoute(unit uint16) TraderRoute {
	r := TraderRoute{Home: NoRouteCity, Target: NoRouteCity, TargetOwner: -1}
	u := w.entity(unit)
	if u == nil || u.Unit.Task == -1 {
		return r
	}
	var tr *tradeTask
	if t := w.traders[unit]; t != nil && t.task.ID == u.Unit.Task {
		tr = t
		r.Running = t.task.Override <= 0
	} else if pe := w.parkedUnder(unit, u.Unit.Task); pe != nil && pe.task != nil && pe.task.Type == TaskTrade {
		tr = w.tradeTasks[pe.task]
		r.Running = true
	}
	if tr == nil {
		return r
	}
	if _, c := w.city(tr.target); c != nil {
		r.Target, r.TargetOwner = c.ID, tr.target.owner
	}
	if _, c := w.city(tr.home); c != nil {
		r.Home = c.ID
	}
	return r
}

// parkedUnder is the park entry of the task parked under top (top +0x20).
func (w *World) parkedUnder(unit uint16, top int32) *parkEntry {
	for _, pe := range w.parks[unit] {
		if pe.by != nil && pe.by.ID == top {
			return pe
		}
	}
	return nil
}

// MarketCities lists, for p = 0..2 as the trade route panel fills
// event +0x13: for the owner itself and every player at peace with it,
// the ids of its cities (in list order) that have a finished market.
func (w *World) MarketCities(owner int32) [3][]int32 {
	var out [3][]int32
	for pid := int32(0); pid <= 2; pid++ {
		if pid != owner && w.save.Relations.Relation(owner, pid) != relationAlliance {
			continue
		}
		p, ok := w.save.PlayerByID(int(pid))
		if !ok {
			continue
		}
		for i := range p.Cities {
			if w.hasFinishedMarket(p.Cities[i]) {
				out[pid] = append(out[pid], p.Cities[i].ID)
			}
		}
	}
	return out
}

// founded is a city reference that resolves to a founded city (+0x34).
func (w *World) founded(k cityKey) bool {
	_, c := w.city(k)
	return c != nil && c.Founded
}

// run steps the Trader's trade task (0x20).
func (tr *tradeTask) run() int {
	w := tr.w
	u := w.entity(tr.unit)
	if u == nil || !w.founded(tr.target) || !w.founded(tr.home) {
		return tr.end()
	}
	if tr.state != tradeBack {
		tp, _ := w.city(tr.target)
		uo, _ := w.object(u.Layer, u.Slot)
		layer := int32(uo.Layer) // .odb +0xA0
		if tp.ID != layer && w.save.Relations.Relation(tp.ID, layer) != relationAlliance {
			tr.dropChild()
			tr.state = tradeBack
		}
	}
	if tr.sub == nil {
		at := w.cellOf(u)
		if tr.state == tradeOut {
			m := w.nearestMarket(tr.to, at)
			if m == -1 {
				return tr.walkHome()
			}
			src := int32(-1)
			if tr.from != noCity {
				src = w.nearestMarket(tr.from, at)
			}
			tr.startCarry(src, m)
		} else {
			m := w.nearestMarket(tr.home, at)
			if m == -1 {
				return tr.walkHome()
			}
			tr.sub = w.newApproach(tr.unit, uint16(m))
		}
	}
	if d := tr.sub.run(); d != 0 {
		return d
	}
	if tr.state == tradeBack {
		tr.dropChild()
		return tr.end()
	}
	if tr.from != noCity {
		tr.from = noCity
		if tr.carry != nil {
			if s := w.entity(uint16(tr.carry.job.source)); s != nil {
				tr.to = cityKey{s.Owner, s.CityID} // carry +0x28 -> +0x50
			}
		}
	} else if tr.to == tr.target {
		tr.to = tr.home
	} else {
		tr.to = tr.target
	}
	tr.dropChild()
	return 1
}

// startCarry starts the carry (no cargo) as the task's child: from the source
// market (stage 0) or, without one, straight to the destination
// (stage 1). Its cargo stays -1.
func (tr *tradeTask) startCarry(source, dest int32) {
	w := tr.w
	j := &carryJob{unit: tr.unit, dest: dest, source: source, ref: -1, cargo: noResource, collect: noResource}
	c := &carryTask{w: w, id: w.nextTaskID(), task: tr.task, job: j, child: true, stage: 1}
	target := dest
	if source != -1 {
		c.stage, target = 0, source
	}
	c.sub = w.newApproach(tr.unit, uint16(target))
	tr.setCarry(c)
}

func (tr *tradeTask) setCarry(c *carryTask) {
	tr.sub, tr.carry = c, c
	tr.w.carries[tr.unit] = c
}

// dropChild deletes the child (its vtable destructor): the carry leaves
// the unit and a move it drove stops.
func (tr *tradeTask) dropChild() {
	w := tr.w
	if tr.sub == nil {
		return
	}
	if tr.carry != nil && w.carries[tr.unit] == tr.carry {
		delete(w.carries, tr.unit)
	}
	if u := w.units[tr.unit]; u != nil && u.Driven {
		w.stop(u)
		u.Driven = false
	}
	tr.sub, tr.carry = nil, nil
}

// walkHome is the walk home without a market: the task fails, and a Trader
// gets a move 0x06 in +0x30 to the first cell from its own city's centre
// (+0x28..+0x30, square spiral) that its mask +0x24 allows, queued at 1.
// [inferred] The original's spiral order is a jump table; the
// port takes sim.spiral's order. The move runs on the port's unit loop
// (setTopMove), as the player's moves do.
func (tr *tradeTask) walkHome() int {
	w := tr.w
	tr.end()
	u := w.entity(tr.unit)
	if u == nil || w.roleOf(u) != slotTrader {
		return 0
	}
	_, c, ok := w.ownerCity(u)
	if !ok {
		return 0
	}
	n := w.n()
	goal, found := Point{}, false
	spiral(Point{int(c.X), int(c.Y)}, n/2, func(p Point, _ int) bool {
		if w.cellFlags(wrap(p.X, n), wrap(p.Y, n))&hopMask == 0 {
			goal, found = Point{wrap(p.X, n), wrap(p.Y, n)}, true
		}
		return found
	})
	if found && w.OrderMove(tr.unit, goal) {
		if m := w.units[tr.unit]; m != nil && m.Moving {
			w.setTopMove(tr.unit, &Task{ID: w.nextTaskID(), Type: 0x06})
		}
	}
	return 0
}

// end leaves the unit's +0x30 when it is still this task (the base
// destructor gives it back its parent, none).
func (tr *tradeTask) end() int {
	w := tr.w
	if w.traders[tr.unit] == tr {
		delete(w.traders, tr.unit)
		if u := w.entity(tr.unit); u != nil && u.Unit.Task == tr.task.ID {
			u.Unit.Task = -1
		}
	}
	return 0
}

// free releases the city references and the base
// destructor.
func (tr *tradeTask) free() {
	delete(tr.w.tradeTasks, tr.task)
	if tr.w.traders[tr.unit] == tr {
		tr.dropChild()
	}
	tr.end()
}

// exchange is called instead of the cargo transfer when a Trader whose +0x30 is a 0x20 is inside a market: it
// sells its load to the market's city C as far as C buys, then buys at
// most 5 of the resource C sells and the other city O wants most (by
// profit when C is home and the owners differ).
func (w *World) exchange(tr *tradeTask, b *assets.Entity) {
	u := w.entity(tr.unit)
	cp, c, ok := w.ownerCity(b)
	if u == nil || !ok {
		return
	}
	if u.Load != 0 {
		if r := int(u.Cargo); r >= 0 && r < tradeRes && c.TradeSettings[r][tBuyFlag] != 0 {
			k := min(u.Load, c.TradeSettings[r][tBuyTarget]-c.Resources[r])
			if k > 0 {
				obj, _ := w.object(b.Layer, b.Slot)
				w.deposit(b, obj, r, k)
				u.Load = floor0(u.Load - k)
			}
		}
	}
	cKey := cityKey{b.Owner, b.CityID}
	cIsHome := cKey == tr.home
	oKey := tr.home
	if cIsHome {
		oKey = tr.target
	}
	op, o := w.city(oKey)
	if o == nil {
		return
	}
	profit := cIsHome && cp.ID != op.ID
	best, amount := -1, int32(0)
	var bestScore, bestWant int32
	for r := 0; r < tradeRes; r++ {
		sc, so := c.TradeSettings[r], o.TradeSettings[r]
		if sc[tSellFlag] == 0 || so[tBuyFlag] == 0 || c.Resources[r] == 0 {
			continue
		}
		avail := max(c.Resources[r]-sc[tSellReserve], 0)
		want := so[tBuyTarget] - o.Resources[r]
		a := min(avail, max(want, 0))
		if a >= tradeLoad {
			a = tradeLoad
		} else if a == 0 {
			continue
		}
		if profit {
			s := (so[tBuyPrice] - sc[tSellPrice]) * a
			if s < bestScore {
				continue
			}
			bestScore = s
		} else {
			if want < bestWant {
				continue
			}
			bestWant = want
		}
		best, amount = r, a
	}
	if best == -1 {
		return
	}
	if u.Load != 0 && int(u.Cargo) != best {
		u.Load = 0
	}
	amount = min(amount, tradeLoad-u.Load)
	if cp.ID != op.ID {
		price := c.TradeSettings[best][tSellPrice]
		if !op.AI && price != 0 {
			amount = min(amount, op.Gold/price)
		}
		w.addGold(cp, price*amount) // The original
		if !op.AI {
			w.addGold(op, -price*amount) // The original
		}
	}
	c.Resources[best] = max(c.Resources[best]-amount, 0)
	u.Cargo, u.Load = int32(best), u.Load+amount
}

// restoreTrade rebuilds a saved 0x20 (unit, parent, city references
// +0x24, +0x28, +0x30, +0x2C, u32 +0x34; the child chain).
func (w *World) restoreTrade(st assets.SchedTask) *Task {
	r := st.Record
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Save: frozen}
	if st.Dead || r == nil {
		return t
	}
	p := &payload{b: r.Payload}
	unit := uint16(p.i32())
	p.i32()
	ref := func() cityKey {
		id := p.i32()
		if id == -1 {
			return noCity
		}
		return cityKey{p.i32(), id} // city id, player
	}
	tr := &tradeTask{w: w, unit: unit}
	tr.home, tr.target, tr.to, tr.from = ref(), ref(), ref(), ref()
	tr.state = p.i32()
	if !p.ok() || w.entity(unit) == nil {
		return t
	}
	tr.bind(t)
	if c := r.Child; c != nil && c.Type == 0x05 {
		cc := w.carryFromRecord(c, unit)
		cc.task, cc.child = t, true
		tr.setCarry(cc)
	} else {
		tr.sub = w.restoreChild(c, unit)
	}
	w.traders[unit] = tr
	return t
}

// tradeCity is the city of the first selected building, as the trade
// events' executes read it.
func (w *World) tradeCity(building uint16) *assets.CityState {
	b := w.entity(building)
	if b == nil {
		return nil
	}
	_, c, ok := w.ownerCity(b)
	if !ok {
		return nil
	}
	return c
}

// SetTradeRow is event 0x45 (execute): row r of the first selected
// building's city takes the panel's six dwords.
func (w *World) SetTradeRow(building uint16, r int, row [6]int32) {
	if c := w.tradeCity(building); c != nil && r >= 0 && r < tradeRes {
		c.TradeSettings[r] = row
	}
}

// SetTradeFlag is event 0x58 (the sell flag +0x500) or, with buy,
// 0x59 (the buy flag +0x4F4) for row r of the first selected
// building's city.
func (w *World) SetTradeFlag(building uint16, r int, buy, on bool) {
	c := w.tradeCity(building)
	if c == nil || r < 0 || r >= tradeRes {
		return
	}
	col := tSellFlag
	if buy {
		col = tBuyFlag
	}
	c.TradeSettings[r][col] = 0
	if on {
		c.TradeSettings[r][col] = 1
	}
}
