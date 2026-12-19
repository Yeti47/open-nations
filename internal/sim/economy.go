package sim

import "github.com/Yeti47/open-nations/internal/assets"

// City building-slot lists used by the finance rules. The city keeps one
// entity list per .odb slot at +0xB8 + slot*0x0C (count at +0xBC + slot*0x0C),
// so +0x14C is the slot-12 count and +0x304/+0x308 the slot-49 head/count.
const (
	SlotCriminal = 12 // dv.odb "Criminal": residents who pay no income
	SlotBank     = 49 // dv.odb "Bank": x1.5 income once finished
)

// incomePerResident is the "* 7" (lea ecx,[eax*8]; sub ecx,eax).
const incomePerResident = 7

// bankIncomeFactor is the f64 at multiplied into the income when the first
// slot-49 building is finished (+0xB0 == 2).
const bankIncomeFactor = 1.5

// researchAccruedCost is the f32: each unit of research accrued in city +0x74
// costs 4.0 gold at the income tick.
const researchAccruedCost = 4.0

// Finance is the result of the original for one city.
type Finance struct {
	// Income, MotivationMoney and ResearchMoney are what the original leaves
	// in city +0x494/+0x498/+0x49C and the city statistics panel shows.
	Income          int32
	MotivationMoney int32
	ResearchMoney   int32
	// StandingCharges is city +0x4A0, copied (accumulated .odb +0xD4 upkeep
	// added by only reads it).
	StandingCharges int32
	// GoldDelta: the city's contribution to the owner's gold at the 299-tick
	// income tick.
	GoldDelta int32
}

// Balance is the original's "= Balance" before the not-spent rows are
// zeroed: income minus the three displayed charges.
func (f Finance) Balance() int32 {
	return f.Income - f.ResearchMoney - f.MotivationMoney - f.StandingCharges
}

// CityFinance computes the finances of a decoded city whose owner has gold
// (player +0x1C).
//
//  1. income = (residents - +0x4E8 list - criminals) * 7, truncated by __ftol
//     to x1.5 when bankFinished.
//  2. If income > 0, gold-capped payments: motivation rate*income/100 when
//     motivation +0x4B4 < 100 or +0x78 != 0 and it is below gold (gold then
//     shrinks by it); research rate*income/100 when +0x58 != -1 and it is below
//     the remaining gold.
//  3. GoldDelta = __ftol((income - paid motivation) - 4.0 * +0x74 - +0x4A0).
//     Research is paid through +0x74, not here.
//  4. If income > 0, +0x498/+0x49C are overwritten with the uncapped
//     rate*income/100; otherwise both stay 0.
//
// bankFinished reports whether the first entity in the city's slot-49 list
// has building state +0xB0 == 2 (assets.Savegame.SlotFinished; UpdateFinance
// resolves it).
func CityFinance(c *assets.CityState, gold int32, bankFinished bool) Finance {
	return cityFinance(nil, c, gold, bankFinished)
}

// cityFinance is CityFinance with the content packs' roles: Criminals and
// Banks count by role union.
func cityFinance(roles *assets.ODB, c *assets.CityState, gold int32, bankFinished bool) Finance {
	if c == nil {
		return Finance{}
	}
	criminals := int32(roles.RoleCount(c, SlotCriminal))
	income := (c.Residents - int32(len(c.ResidentList)) - criminals) * incomePerResident
	if bankFinished && roles.RoleCount(c, SlotBank) > 0 {
		income = int32(float64(income) * bankIncomeFactor) // __ftol truncates toward zero
	}
	f := Finance{Income: income, StandingCharges: c.StandingCharges}

	// MSVC's 0x51EB851F/sar 5 sequence is signed division truncating toward
	// zero, as Go's / is.
	// Only the capped motivation payment is observable (through GoldDelta);
	// the capped research payment is overwritten in step 4 unread.
	var paidMotivation int32
	if income > 0 && (c.Motivation[4] < 100 || c.MotivationSpent != 0) {
		if m := c.MotivationRate * income / 100; m < gold {
			paidMotivation = m
		}
	}
	delta := float64(income-paidMotivation) - float64(float64(c.ResearchAccrued)*researchAccruedCost) - // no FMA
		float64(c.StandingCharges)
	f.GoldDelta = int32(delta) // __ftol truncates toward zero
	if income > 0 {
		f.MotivationMoney = c.MotivationRate * income / 100
		f.ResearchMoney = c.ResearchRate * income / 100
	}
	return f
}

// incomePeriod: the income task re-runs every 299 ticks.
const incomePeriod = 299

// panelRefreshPeriod: the type-0x2F task rebuilds the open panel every
// 10 ticks.
const panelRefreshPeriod = 10

// UpdateFinance is CityFinance with its side effect: it resolves the bank
// gate from the save and stores the cached +0x494/+0x498/+0x49C, as both the
// panel builder the original and the income tick do.
func UpdateFinance(save *assets.Savegame, owner *assets.PlayerState, c *assets.CityState) Finance {
	f := PeekFinance(save, owner, c)
	if c != nil {
		c.Income, c.MotivationMoney, c.ResearchMoney = f.Income, f.MotivationMoney, f.ResearchMoney
	}
	return f
}

// PeekFinance is UpdateFinance without the store: the same figures, the
// city's cached +0x494/+0x498/+0x49C left as they are. Presentation code
// that must not touch the simulation (a peer's panel in a network game)
// reads the finance this way.
func PeekFinance(save *assets.Savegame, owner *assets.PlayerState, c *assets.CityState) Finance {
	if c == nil {
		return Finance{}
	}
	var gold int32
	if owner != nil {
		gold = owner.Gold
	}
	return cityFinance(save.RoleTable, c, gold, save.SlotFinished(c, SlotBank))
}

// AddGold: gold = max(0, gold + amount). Sim code goes through
// World.addGold, which adds message 0x12.
func AddGold(p *assets.PlayerState, amount int32) {
	if p == nil {
		return
	}
	g := p.Gold + amount
	if g < 1 {
		g = 0
	}
	p.Gold = g
}

// addGold adds (amount > 0) or takes (amount < 0) gold: the
// clamped change, then message 0x12 (flag 1, 2m, no cell) to a player with
// a sink whose gold is below 6. [deviation] The HUD event 0x3F is not
// posted; the panel reads the gold on its next refresh.
func (w *World) addGold(p *assets.PlayerState, amount int32) {
	if p == nil {
		return
	}
	AddGold(p, amount)
	if p.Gold < 6 {
		w.messageNoCell(p, MsgLowGold, true, msgThrottle)
	}
}

// IncomeTick is the type-0x2C task's Run: sum every city's the original
// delta (resetting its research accrual +0x74), apply it with the original
// and re-run in 299 ticks. The cities are the owner's +0x234 list, in the
// saved order.
func (w *World) IncomeTick(p *assets.PlayerState) int {
	save := w.save
	var sum int32
	for i := range p.Cities {
		c := p.Cities[i]
		sum += UpdateFinance(save, p, c).GoldDelta
		c.ResearchAccrued = 0
	}
	w.addGold(p, sum)
	return incomePeriod
}

// restoreTasks rebuilds the ported scheduler tasks from the saved ring:
// each keeps its saved bucket, list order, +0x04 and +0x18, so the first
// income tick falls on the same tick as in the original.
// [deviation] Task types the port does not implement yet are not restored.
func (w *World) restoreTasks() {
	ss := &w.save.Scheduler
	w.sched = NewScheduler(int(ss.Slot), w.save.Ticks)
	var aiStubs []assets.SchedTask
	for _, st := range ss.Tasks {
		switch st.Type {
		case assets.TaskResearch:
			if t := w.restoreResearch(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case assets.TaskFood, assets.TaskMotivation, TaskIdleDispatch:
			if t := w.restoreCityTask(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskExpedition:
			if t := w.restoreExpedition(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskAIEconomy:
			if t := w.restoreAIEconomy(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskAIPlanner:
			if t := w.restoreAIPlanner(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskAIMilitary:
			if t := w.restoreAIMilitary(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskAIController:
			if t := w.restoreAIController(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case assets.TaskAIHelperStub:
			aiStubs = append(aiStubs, st)
			continue
		case TaskAIWave:
			if t := w.restoreAIWave(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskTowerFire:
			if t := w.restoreTowerFire(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskSpawner:
			if t := w.restoreSpawner(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskRipening:
			if t := w.restoreRipening(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskHit:
			if t := w.restoreHit(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskCollapse:
			if t := w.restoreCollapse(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case 0x05, 0x0D, TaskBuild, TaskGather, TaskGoto, TaskPlanting, TaskNews, TaskJail, TaskAttack, TaskCriminal, TaskHunt, TaskDiplomat, TaskTrade, TaskFound, TaskFlee, TaskHunting, 0x06, 0x07, TaskSidestep, TaskAnimal, TaskScout, 0x1F, TaskTowerShot, TaskPatrol:
			// Saved carries, leaves, build and gather tasks (carry.go,
			// construction.go, gather.go); the move children are
			// re-issued on the port's movement after the units are built.
			w.pendingTransport = append(w.pendingTransport, st)
			continue
		case TaskRegrowth:
			if t := w.restoreRegrowth(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskRespawn:
			if t := w.restoreRespawn(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskProduction:
			if t := w.restoreProduction(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskTraining:
			if t := w.restoreTraining(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case TaskConstruction:
			if t := w.restoreConstruction(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case assets.TaskDispatcher:
			if t := w.restoreDispatcher(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		case assets.TaskStaffing:
			if t := w.restoreStaffing(st); t != nil {
				w.sched.place(t, st.Bucket)
			}
			continue
		}
		p, ok := w.save.PlayerByID(int(st.Player))
		if !ok {
			continue
		}
		var run func() int
		switch st.Type {
		case assets.TaskIncome:
			run = func() int { return w.IncomeTick(p) }
		case assets.TaskPlayer2D:
			// The mission check is not one of the tasks the original
			// kills: it reports the player's own defeat.
			t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead,
				Run: func() int { return w.runMissionCheck(p) }, Save: savePlayerTask(p)}
			w.sched.place(t, st.Bucket)
			continue
		case assets.TaskPlayer2F:
			id := p.ID
			run = func() int {
				if w.OnPanelRefresh != nil {
					w.OnPanelRefresh(id)
				}
				return panelRefreshPeriod
			}
		default:
			continue
		}
		t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead, Run: run, Save: savePlayerTask(p)}
		if w.playerTasks == nil {
			w.playerTasks = map[int32][]*Task{}
		}
		w.playerTasks[p.ID] = append(w.playerTasks[p.ID], t)
		w.sched.place(t, st.Bucket)
	}
	// Resolve stub links after all controllers are loaded. finishRestore
	// puts the stubs back into saved list order within their buckets.
	for _, st := range aiStubs {
		w.sched.place(w.restoreAIHelperStub(st), st.Bucket)
	}
}

// GameTicks: the scheduler ticks since the mission started, including the
// ticks saved with the game.
func (w *World) GameTicks() uint32 { return w.sched.Ticks }

// TaskDue returns the ticks until the player's first restored task of the
// given type runs.
func (w *World) TaskDue(typ, player int32) (int, bool) {
	for b := range w.sched.buckets {
		for _, t := range w.sched.buckets[b] {
			if t.Type != typ {
				continue
			}
			for _, st := range w.save.Scheduler.Tasks {
				if st.ID == t.ID && st.Player == player {
					return w.sched.Due(t)
				}
			}
		}
	}
	return 0, false
}

// SetCityMotivationRate is event 0x48 (execute): sets the local player's
// active city motivation rate (+0x3C) in percent (0..100).
func (w *World) SetCityMotivationRate(player int32, rate uint8) {
	if p, ok := w.save.PlayerByID(int(player)); ok {
		if c, ok := p.ActiveCity(); ok {
			if rate > 100 {
				rate = 100
			}
			c.MotivationRate = int32(rate)
		}
	}
}

// SetCityResearchRate is event 0x52 (execute): sets the local player's
// active city research rate (+0x40) in percent (0..100).
func (w *World) SetCityResearchRate(player int32, rate uint8) {
	if p, ok := w.save.PlayerByID(int(player)); ok {
		if c, ok := p.ActiveCity(); ok {
			if rate > 100 {
				rate = 100
			}
			c.ResearchRate = int32(rate)
		}
	}
}

// depotCity resolves the original's target city: selection[0]+0x50 when
// a selection exists, else player +0x258 (active city).
func (w *World) depotCity(player int32, selectedID uint16, hasSelection bool) *assets.CityState {
	if hasSelection {
		e := w.entity(selectedID)
		if e == nil {
			return nil
		}
		p, ok := w.save.PlayerByID(int(e.Owner))
		if !ok {
			return nil
		}
		c, ok := p.CityByID(e.CityID)
		if !ok {
			return nil
		}
		return c
	}
	p, ok := w.save.PlayerByID(int(player))
	if !ok {
		return nil
	}
	c, ok := p.ActiveCity()
	if !ok {
		return nil
	}
	return c
}

// SetTransformRate is event 0x57 (execute, rate != 0xFF): updates city +0x5C
// and recomputes +0x6C (TransformPer = 100 / rate) and +0x68 (TransformAcc =
// 0.5 * TransformPer), clearing both when rate == 0.
func (w *World) SetTransformRate(player int32, selectedID uint16, hasSelection bool, rate uint8) {
	c := w.depotCity(player, selectedID, hasSelection)
	if c == nil {
		return
	}
	if rate > 100 {
		rate = 100
	}
	c.TransformRate = int32(rate)
	if rate == 0 {
		c.TransformPer = 0
		c.TransformAcc = 0
		return
	}
	per := 100.0 / float64(rate)
	c.TransformPer = float32(per)
	c.TransformAcc = float32(per * 0.5)
}

// TransformRawToFood is event 0x57's UMWANDELN button branch (+0x0B ==
// 0xFF): converts min(TransformRate * raw / 100, (StorageCap - food) / 2)
// units of raw material into twice as much food and books +0x60.
func (w *World) TransformRawToFood(player int32, selectedID uint16, hasSelection bool) int32 {
	c := w.depotCity(player, selectedID, hasSelection)
	if c == nil {
		return 0
	}
	raw := c.Resources[0]
	want := (c.TransformRate * raw) / 100
	room := (c.StorageCap - c.Resources[4]) / 2
	conv := want
	if room < conv {
		conv = room
	}
	if conv <= 0 {
		return 0
	}
	if rem := raw - conv; rem > 0 {
		c.Resources[0] = rem
	} else {
		c.Resources[0] = 0
	}
	add := 2 * conv
	c.FoodProduced += add
	food := c.Resources[4] + add
	if food > c.StorageCap {
		food = c.StorageCap
	}
	c.Resources[4] = food
	return conv
}
