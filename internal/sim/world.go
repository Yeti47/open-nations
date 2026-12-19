// Package sim owns the mutable game rules that are not rendering: unit orders,
// pathfinding, tick-scheduled tile hops, facing and the walk phase. It is deliberately
// independent of Ebiten so the rules can be tested headlessly.
package sim

import (
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Point is a wrapped cell coordinate.
type Point struct{ X, Y int }

// TickSeconds is the scheduler slot length: the original advances one slot of
// its 600-slot ring when more than scheduler+0x18 ms have passed, and the
// original build it with 100*95/100 = 95 ms.
const TickSeconds = 0.095

// Game speeds of the F5/F6/F7 keys: the original.
const (
	Speed100 = 100
	Speed50  = 50
	Speed25  = 25
)

// SetSpeed sets the game speed for a single-player game: the scheduler period
// (+0x18) becomes percent*95/100 ms (integer division: 95, 47, 23) and is
// mirrored into the display speed, which scales every display duration. The port reads the
// period wherever the original reads either copy. The period is not saved; a
// loaded or newly started game runs at 100 %.
func (w *World) SetSpeed(percent int) {
	if percent <= 0 {
		return
	}
	w.speedMS = percent * 95 / 100
	w.setPeriod()
}

// ClockStepMS is the granularity of the Windows GetTickCount() the original's
// scheduler step reads: 15.625 ms on Windows 10/11, which is what the
// original ran on when measured.
const ClockStepMS = 15.625

// SetClockStep makes the scheduler pace itself like the original on a host
// clock that advances in stepMS steps (0 = an ideal clock, the default, which
// tests and tick-based replays use). The original runs a slot when
// GetTickCount - last > period, so the real period is the smallest multiple
// of the step strictly above the nominal one: 109.375 / 62.5 / 31.25 ms at F5
// / F6 / F7. SpeedMS stays the nominal period, which is the factor of every
// display duration.
func (w *World) SetClockStep(stepMS float64) {
	w.clockStep = stepMS
	w.setPeriod()
}

// RealPeriodMS is the wall-clock length of one tick in milliseconds.
func (w *World) RealPeriodMS() float64 { return w.tickSeconds() * 1000 }

// setPeriod derives the tick length from the nominal period and the clock step.
func (w *World) setPeriod() {
	nominal := float64(w.SpeedMS())
	if w.clockStep > 0 {
		w.period = (math.Floor(nominal/w.clockStep) + 1) * w.clockStep / 1000
		return
	}
	w.period = nominal / 1000
}

// SpeedMS is the scheduler period in milliseconds.
func (w *World) SpeedMS() int {
	if w.speedMS == 0 {
		return 95
	}
	return w.speedMS
}

// tickSeconds is the current scheduler period in seconds.
func (w *World) tickSeconds() float64 {
	if w.period == 0 {
		return TickSeconds
	}
	return w.period
}

// Entity.Sub, the second (display) object's class written in the slot
// table: every save of the original has 2 for units, 3 for animals (.odb
// class 7) and 1 for buildings and every other resource object. A created
// object needs it: the save writer stores it and StateHash keys the view
// fields of animals on it.
const (
	subStatic = 1
	subUnit   = 2
	subAnimal = 3
)

// defaultStepCost is the .odb +0xC4..+0xD0 cost row every shipped kind-0
// record carries.
var defaultStepCost = [4]int{5, 6, 7, 8}

// diagonalDelay is the extra delay applied to diagonal steps.
var diagonalDelay = [...]int{0, 1, 3, 4, 6, 7, 9, 10, 12, 13, 15}

// Unit is one movable kind-0 entity. X/Y/Z are always a whole tile: the
// original hops instantly and then waits a number of ticks.
type Unit struct {
	ID         uint16
	X, Y, Z    int
	Dir        uint8
	Frame      int
	FrameCount int
	// StepCost is .odb +0xC4 + 4*band, indexed by min(|dh>>4|, 3).
	StepCost    [4]int
	Moving      bool
	Path        []Point
	Goal        Point
	RepathCount int // move +0x3C: path requests so far
	// PathState is move +0x30: 0 while Path is the pathfinder's route,
	// pathNone before the first request, else the failed search's result.
	PathState int
	// Driven marks a move run inline by its parent task (moveChild), as
	// the original is; the unit loop only runs undriven (player) moves.
	Driven bool
	// MoveOK is the move's success byte +0x19 once it has ended.
	MoveOK bool
	// side is the move's step-aside child (+0x14, type 0x0F) while it
	// pushes an idle unit out of the way (sidestep.go).
	side      *sidestep
	HopTick   int64 // tick of the last hop or turn
	ReadyTick int64 // next tick at which the unit acts
	// FromX/FromY/FromZ is the previous tile relative to the current one, used
	// by the display interpolation.
	FromX, FromY, FromZ int
	walkX, walkY        int   // last accepted position relative to destination, in 1/64 cells
	walkCheckMS         int64 // last the original movement check
	// Mask is the mover's path mask +0x28; 0 is the units' pathMask,
	// animals use animalMask (wildlife.go).
	Mask uint32
	// MoveMask is the move's own +0x40 and GoalZ its target z (+0x45
	// group), kept for the save slot (savesync.go moveRecord): a restored
	// move keeps the saved values, a new one takes the mover's mask and
	// z 0 unless its creator sets it (setMoveZ).
	MoveMask uint32
	GoalZ    int32
	// MoveID is the task id of the move child a task drives (startMove
	// allocates it: numbers every task, children included).
	MoveID int32
	// costSet marks StepCost as read from the mover's .odb (animals).
	costSet bool
}

// pathMask returns the mover's path mask +0x28.
func (u *Unit) pathMask() uint32 {
	if u.Mask != 0 {
		return u.Mask
	}
	return pathMask
}

// World holds the mutable unit state and the cell-occupancy overlay. The save's
// grid is updated as units move, so selection and fog stay consistent.
type World struct {
	// mission is the mission record the 0x2D tests
	// (SetMission); nil without one.
	mission *assets.Mission
	save    *assets.Savegame
	tiles   *assets.GlobalTiles
	fog     [3][]uint16 // non-local visibility planes; the local one lives in save.Cells
	units   map[uint16]*Unit
	order   []uint16
	entIdx  map[uint16]int
	// gone holds the indices of save.Entities whose object was released
	// (releaseID); World.Marshal leaves them out.
	gone      map[int]bool
	occ       map[int]uint16 // cell index -> unit id
	reserve   map[int]uint16 // ordered/walking unit by goal cell
	tick      int64          // scheduler ticks elapsed
	acc       float64        // seconds into the current tick
	speedMS   int            // nominal period in ms (0 = 95), the display-duration factor
	clockStep float64        // host clock granularity in ms (0 = ideal), see SetClockStep
	period    float64        // scheduler slot length in seconds; 0 = TickSeconds (see SetSpeed)
	periodAdj float64        // sum over past ticks of (period - TickSeconds): keeps Clock monotone across speed changes

	// sched runs the economy tasks restored from the save (economy.go).
	sched *Scheduler
	// OnPanelRefresh is called when a type-0x2F task rebuilds the panel for
	// a player (every 10 ticks, local human player only): the UI rebuilds
	// the open right-hand panel from the current state.
	OnPanelRefresh func(player int32)
	// OnMissionEnd is event 0x3C: the mission check 0x2D reports
	// MissionWon or MissionLost for the player (missions.go).
	OnMissionEnd func(player int32, result int)
	// halted is the suspended scheduler after the object limit
	// (objectLimit); World.Update stops stepping.
	halted bool
	// tickLimit caps Update (SetTickLimit); < 0 is no cap.
	tickLimit int64

	// Sim scripts (scripts.go): the host, the event queue drained at the
	// end of Step, the drain guard, the attacker of the hit in progress
	// (unit_killed's by, -1 none) and a snapshot's script state.
	scripts     ScriptHost
	scriptQueue []ScriptEvent
	inStep      bool
	draining    bool
	// armCheck asks the next Step to give armed buildings their tower
	// fire (content packs, building weapons).
	armCheck      bool
	scriptKiller  int32
	scriptPending []byte
	// network is != 0 for the mission check (StartMission's Network);
	// netResult the network result already posted per player.
	network   bool
	netResult map[int32]int
	// BeforeTick runs at the start of every Step with the new tick, before
	// the ring step: the lockstep driver applies that tick's commands.
	BeforeTick func(tick int64)
	// OnMessage receives the player messages (messages.go) of players
	// with a sink (the local human).
	OnMessage func(Message)
	// OnCityList receives the city listbox events 0x1C/0x41/0x4C/0x5E for
	// the non-AI players (citylist.go).
	OnCityList func(CityListEvent)
	// OnResearchDone is called when a human player's research completes.
	OnResearchDone func(player, city, id int32)
	// OnEntityPlaced is called when a created unit leaves its building and
	// becomes a drawn, movable unit (staffing.go).
	OnEntityPlaced func(id uint16)
	// OnEntityHidden is called when a unit enters a building (carry.go).
	OnEntityHidden func(id uint16)
	OnSound        func(id uint16, sound int) // display events 99 (animal death) and 0x49 (collapse)
	// OnBuildingShot is an armed building's shot (content packs, building
	// weapons): the view plays the weapon's shot sound at the building.
	OnBuildingShot func(building uint16, weapon int32)
	OnAnimStop     func(assets.Entity, float64) // before resetting a playing one-shot
	// OnDeathEffect is event 0x1E's death effect: the dying unit id
	// (still on the map) and the layer-7 effect slot.
	OnDeathEffect func(id uint16, slot int)
	carries       map[uint16]*carryTask
	// leaving maps units to their pending leave task (0x0D).
	leaving map[uint16]*leaveTask
	// pendingTransport holds saved carry/leave tasks until the units exist.
	projectiles      []Projectile
	projectileID     uint64
	pendingTransport []assets.SchedTask
	rng              msvcRand
	dispatchers      map[cityKey]*dispatcher
	// sites maps a building under construction to its 0x11 queue (building
	// +0x30); builds maps a unit to its 0x0C build task (construction.go).
	sites  map[uint16]*constructionQueue
	builds map[uint16]*buildTask
	// gathers maps a unit to its 0x16 gather task (gather.go).
	gathers map[uint16]*gatherTask
	// gotos maps a unit to its 0x3C go-to task (goto.go).
	gotos map[uint16]*gotoTask
	// approaches maps a unit to a top-level approach from a 0x15 order
	// (orders.go).
	approaches map[uint16]*approachOrder
	// trainings maps a building to its 0x12 training queue (building
	// +0x30, training.go).
	trainings map[uint16]*trainingQueue
	// productions maps a building to its 0x13 production queue (building
	// +0x30, production.go).
	productions map[uint16]*productionQueue
	// sidesteps maps a pushed unit to its top-level 0x0F task (unit +0x30,
	// sidestep.go).
	sidesteps map[uint16]*sidestep
	// spawners maps a building to its 0x22 spawner (building +0x30),
	// plantings a grower to its 0x21 task (unit +0x30) and staffings a
	// building to its 0x0A staffing task (building +0x30); spawner.go.
	// freeIDs is the id table's free list (allocID), built on first use.
	freeIDs []uint16
	// regionAreas tracks region +0x28 (claimed half-cells), which is not
	// saved (0 after load).
	regionAreas map[uint32]int32
	// doors is each building's door layer state (doors.go).
	doors map[uint16]doorState
	// work is each building's work-layer clock (worklayers.go);
	// workRestored marks the loader rule applied (needs the object table).
	work         map[uint16]workClock
	workRestored bool
	// onScreen is the view's display +0xC8 (SetOnScreen); stagePlay the
	// start Clock of each Town hall playing event 0x30's stages.
	onScreen  func(id uint16) bool
	stagePlay map[uint16]float64
	spawners  map[uint16]*spawnerTask
	plantings map[uint16]*plantingTask
	staffings map[uint16]*staffingTask
	// news maps a newsman to its 0x1A round and jails a Criminal to its
	// 0x19 sentence (unit +0x30, news.go).
	news  map[uint16]*newsTask
	jails map[uint16]*jailTask
	// attacks maps a unit to its top-level 0x08 attack task (unit +0x30,
	// combat.go); combat is the per-unit shot clock and level, weapons dv.wdb.
	attacks   map[uint16]*attackTask
	criminals map[uint16]*criminalTask
	hunts     map[uint16]*huntTask
	diplomats map[uint16]*diplomatTask
	traders   map[uint16]*tradeTask
	// tradeTasks finds every live 0x20 by its task, parked ones included.
	tradeTasks map[*Task]*tradeTask
	founds     map[uint16]*foundTask
	heals      map[uint16]*healTask
	hunters    map[uint16]*huntingTask
	// avail is city +0x4D4, the stored available-transporter
	// list; not saved, empty after a load.
	avail map[cityKey][]uint16
	// aiEconomies are the AI cities' 0x33 tasks (aieconomy.go).
	aiEconomies []*aiEconomy
	// flees maps a unit to its 0x26 flee (flee.go); parks is each unit's
	// chain of tasks parked under an interrupting task (+0x20, park.go);
	// restored indexes the restored unit tasks by id while loading.
	flees map[uint16]*fleeTask
	// collapses maps a building to its 0x25 collapse task (destroy.go).
	collapses map[uint16]*collapseTask
	// topMoves maps a unit to its own move task 0x06 (restore_moves.go).
	topMoves map[uint16]*topMove
	// deadMoves holds a unit's own move 0x06 that a new task retired (set
	// its +0x18) while the unit still walks its route: the port keeps the
	// walk going (the VM replays need it), and the save writes the walk as
	// that dead 0x06, as it stands on the original's ring. It ends with
	// the walk or the next move.
	deadMoves map[uint16]*topMove
	parks     map[uint16][]*parkEntry
	// playerTasks are each player's income 0x2C (+0x220) and panel
	// refresh 0x2F (+0x21C), which the original kills (citydestroy.go).
	playerTasks map[int32][]*Task
	restored    map[int32]restoredTask
	combat      map[uint16]*combatState
	weapons     *assets.WDB
	// animStart is display +0xE8 of a playing one-shot (anim.go).
	animStart map[uint16]float64
	// HasAnimSet reports whether an object's dv.od record has an animation
	// set (gather stage 5 picks WO or set 1); nil assumes it has.
	HasAnimSet func(layer, slot, set int) bool
	// WalkFrames is the frame count of the mover's current display set and facing.
	WalkFrames func(layer, slot, set, facing int) int

	// Research state (research.go): DV.idb per player id, the object table,
	// the running 0x2E task per city (+0x14) and the original's cursors.
	idb         map[int32]*assets.InfoTable
	objects     ObjectLookup
	roles       *assets.ODB // objects as a table, for content-pack roles (roles.go)
	lockedSlots map[[2]int]int32
	research    map[cityKey]*researchTask
	cursors     map[int32]*int

	// City tasks (citytasks.go), restored from the save.
	// texts is dv.tdb (SetTexts): new city names.
	texts *assets.TextTable
	// cityAI holds the AI tasks of cities founded in this session until
	// their Town hall finishes (founding.go).
	cityAI map[int32]*cityAITasks
	// planners and militaries are the AI cities' 0x32 and 0x34 (city
	// +0x1C / +0x20; aiplanner.go, aimilitary.go).
	planners   map[*assets.CityState]*aiPlanner
	militaries map[*assets.CityState]*aiMilitary
	// slotLists caches the faction object lists by (layer, kind).
	slotLists map[[2]int][]int
	// expeditions are the AI founding tasks 0x36 by task id (expedition.go).
	expeditions map[int32]*expeditionTask
	// controllers are the AI players' 0x30 by player id (player +0x228),
	// waves the attack waves 0x35 by task id (aicontroller.go, aiwave.go).
	controllers map[int32]*aiController
	waves       map[int32]*aiWave
	// scouts are the Scouts' errands 0x28 by unit (scout.go).
	scouts map[uint16]*scoutTask
	// turns are units' top-level turn-and-play tasks 0x1F (restore_moves.go).
	turns map[uint16]*topTurn
	// towers are the out-posts' tower fire 0x1C by building, towerShots
	// the shooters' 0x1B by unit (tower.go).
	patrols    map[uint16]*patrolTask // the soldiers' 0x27 (patrol.go)
	towers     map[uint16]*towerFire
	towerShots map[uint16]*towerShot
	// offsets caches each player's +0x04 circle.
	offsets map[int32][]Point

	// animals maps an animal to its 0x24 (wildlife.go); respawn is the
	// global 0x37. SetFrames gives a dv.od display set's frame count
	// (tree growth); nil leaves saplings growing.
	animals   map[uint16]*animalTask
	respawn   *respawnTask
	SetFrames func(layer, slot, set int) int
	// autosave is the 0x39 stub (autosave.go), nil once it has run.
	autosave *Task

	foodTasks       []*foodTask
	motivationTasks []*motivationTask
	// unrestored are the saved task ids NewWorld did not rebuild
	// (savesync.go).
	unrestored map[int32]bool
	// saveErr is a child without a save slot met while writing a task.
	saveErr error
}

// NewWorld builds the movable-unit set from the save's live kind-0 entities.
func NewWorld(save *assets.Savegame, tiles *assets.GlobalTiles) *World {
	w := &World{
		save: save, tiles: tiles, scriptKiller: -1,
		units: map[uint16]*Unit{}, entIdx: map[uint16]int{},
		occ: map[int]uint16{}, reserve: map[int]uint16{},
		sched: NewScheduler(0, 0), research: map[cityKey]*researchTask{},
		rng: msvcRand{state: 1}, tickLimit: -1, dispatchers: map[cityKey]*dispatcher{},
		carries: map[uint16]*carryTask{}, leaving: map[uint16]*leaveTask{},
		sites: map[uint16]*constructionQueue{}, builds: map[uint16]*buildTask{},
		gathers: map[uint16]*gatherTask{}, gotos: map[uint16]*gotoTask{},
		approaches: map[uint16]*approachOrder{}, trainings: map[uint16]*trainingQueue{},
		productions: map[uint16]*productionQueue{}, sidesteps: map[uint16]*sidestep{},
		animStart: map[uint16]float64{}, spawners: map[uint16]*spawnerTask{},
		plantings: map[uint16]*plantingTask{}, staffings: map[uint16]*staffingTask{},
		doors: map[uint16]doorState{}, work: map[uint16]workClock{}, news: map[uint16]*newsTask{},
		jails: map[uint16]*jailTask{}, attacks: map[uint16]*attackTask{}, criminals: map[uint16]*criminalTask{}, hunts: map[uint16]*huntTask{}, diplomats: map[uint16]*diplomatTask{}, traders: map[uint16]*tradeTask{}, tradeTasks: map[*Task]*tradeTask{}, founds: map[uint16]*foundTask{}, heals: map[uint16]*healTask{}, hunters: map[uint16]*huntingTask{},
		flees: map[uint16]*fleeTask{}, scouts: map[uint16]*scoutTask{}, turns: map[uint16]*topTurn{}, patrols: map[uint16]*patrolTask{}, towers: map[uint16]*towerFire{}, towerShots: map[uint16]*towerShot{}, collapses: map[uint16]*collapseTask{}, topMoves: map[uint16]*topMove{}, deadMoves: map[uint16]*topMove{}, parks: map[uint16][]*parkEntry{}, restored: map[int32]restoredTask{},
		combat: map[uint16]*combatState{}, avail: map[cityKey][]uint16{},
	}
	if save == nil || save.N <= 0 || len(save.Cells) < save.N*save.N {
		return w
	}
	w.restoreTasks()
	for i := range save.Entities {
		w.entIdx[save.Entities[i].ID] = i
	}
	for y := 0; y < save.N; y++ {
		for x := 0; x < save.N; x++ {
			id := save.Cells[y*save.N+x].Entity
			if id == assets.EmptyEntity {
				continue
			}
			w.occ[y*save.N+x] = id
		}
	}
	for i := range save.Entities {
		e := &save.Entities[i]
		if e.Kind != 0 || !e.HasArt {
			continue
		}
		u := &Unit{ID: e.ID, X: e.X, Y: e.Y, Z: e.Z, Dir: e.Direction,
			Frame: int(e.Frame), FrameCount: 1, StepCost: defaultStepCost}
		w.units[e.ID] = u
		w.order = append(w.order, e.ID)
	}
	for _, st := range w.pendingTransport {
		var t *Task
		switch st.Type {
		case 0x05:
			t = w.restoreCarry(st)
		case TaskBuild:
			t = w.restoreBuild(st)
		case TaskGather:
			t = w.restoreGather(st)
		case TaskGoto:
			t = w.restoreGoto(st)
		case TaskPlanting:
			t = w.restorePlanting(st)
		case TaskNews:
			t = w.restoreNews(st)
		case TaskJail:
			t = w.restoreJail(st)
		case TaskAttack:
			var a *attackTask
			t, a = w.restoreAttack(st)
			if a != nil {
				unit := a.unit
				w.restored[st.ID] = restoredTask{task: t, st: st, parked: i32(st.Record, 1), unit: unit,
					install: func() { w.attacks[unit] = a }}
			}
		case 0x06:
			if st.Dead {
				// A retired walk (World.deadMoves): the ring deletes it
				// on its next pop, so after a load the unit stands.
				t = &Task{ID: st.ID, Type: 0x06, Override: st.Override, Dead: true, Save: frozen}
				break
			}
			w.restoreTopMove(st) // runs on the unit loop, not the ring
		case TaskSidestep:
			t = w.restoreSidestep(st)
		case 0x1F:
			t = w.restoreTopTurn(st)
		case TaskTowerShot:
			t = w.restoreTowerShot(st)
		case TaskPatrol:
			t = w.restorePatrol(st)
		case 0x07:
			t = w.restoreApproachOrder(st)
		case TaskFlee:
			var f *fleeTask
			var parked int32
			t, f, parked = w.restoreFlee(st)
			if f != nil {
				unit := f.unit
				w.restored[st.ID] = restoredTask{task: t, st: st, parked: parked, unit: unit,
					install: func() { w.flees[unit] = f }}
			}
		case TaskCriminal:
			t = w.restoreCriminal(st)
		case TaskHunt:
			t = w.restoreHunt(st)
		case TaskDiplomat:
			t = w.restoreDiplomat(st)
		case TaskTrade:
			t = w.restoreTrade(st)
		case TaskFound:
			t = w.restoreFound(st)
		case TaskHunting:
			t = w.restoreHunting(st)
		case TaskAnimal:
			t = w.restoreAnimal(st)
		case TaskScout:
			t = w.restoreScout(st)
		default:
			t = w.restoreLeave(st)
		}
		if t != nil {
			if st.Record != nil {
				t.Order = st.Record.Order // +0x08
			}
			w.sched.place(t, st.Bucket)
			if _, ok := w.restored[st.ID]; !ok && st.Record != nil {
				w.restored[st.ID] = restoredTask{task: t, st: st, parked: -1, unit: uint16(i32(st.Record, 0))}
			}
		}
	}
	w.pendingTransport = nil
	w.linkControllers()
	w.linkParks()
	w.restored = nil
	w.finishRestore()
	w.seedAvail()
	for _, lt := range w.leaving {
		if lt.parked == nil && lt.parkedID != -1 {
			if t := w.currentTask(lt.unit); t != nil && t.ID == lt.parkedID {
				lt.parked = t
			}
		}
	}
	return w
}

// Units returns the stable movement order (slice of unit ids).
func (w *World) Units() []uint16 { return w.order }

// Savegame returns the backing savegame state of the world.
func (w *World) Savegame() *assets.Savegame { return w.save }

// Unit returns a unit by id.
func (w *World) Unit(id uint16) *Unit { return w.units[id] }

// hopProgress is how far through the current hop/delay the world clock is.
func (w *World) hopProgress(u *Unit) float64 {
	span := float64(u.ReadyTick - u.HopTick)
	if span <= 0 {
		return 1
	}
	p := (float64(w.tick-u.HopTick) + w.acc/w.tickSeconds()) / span
	if p > 1 {
		return 1
	}
	if p < 0 {
		return 0
	}
	return p
}

// StepOffset is the drawn offset, in tile units, from the unit's tile back
// toward the tile it just left.
func (w *World) StepOffset(id uint16) (float64, float64) {
	u := w.units[id]
	if u == nil || (u.FromX == 0 && u.FromY == 0) {
		return 0, 0
	}
	x, y := w.walkOffset(u)
	return float64(x) / 64, float64(y) / 64
}

func (w *World) walkOffset(u *Unit) (int, int) {
	f := w.hopProgress(u)
	x, y := u.FromX*64, u.FromY*64
	return x - int(float64(x)*f), y - int(float64(y)*f)
}

// StepZ is the matching height offset in height units.
func (w *World) StepZ(id uint16) float64 {
	u := w.units[id]
	if u == nil || u.FromZ == 0 {
		return 0
	}
	return float64(u.FromZ) * (1 - w.hopProgress(u))
}

// Tick returns the number of scheduler ticks elapsed.
func (w *World) Tick() int64 { return w.tick }

// SetFrameCount sets the walk-cycle length when no per-facing lookup is set.
func (w *World) SetFrameCount(id uint16, frames int) {
	if u := w.units[id]; u != nil && frames > 0 {
		u.FrameCount = frames
	}
}

// SetStepCost sets the .odb +0xC4..+0xD0 height-band step costs.
func (w *World) SetStepCost(id uint16, cost [4]int) {
	if u := w.units[id]; u != nil {
		u.StepCost = cost
	}
}

func (w *World) n() int {
	if w.save == nil {
		return 0
	}
	return w.save.N
}

func wrap(v, n int) int {
	v %= n
	if v < 0 {
		v += n
	}
	return v
}

func wrapDelta(d, n int) int {
	d %= n
	if d > n/2 {
		d -= n
	} else if d < -n/2 {
		d += n
	}
	return d
}

// DirForStep: the facing for wrapped deltas (target-cur). Near-vertical vectors
// (|dy| >= 2|dx|) give 3/7, near-horizontal ones (2|dy| <= |dx|) drop the
// vertical component.
func DirForStep(dx, dy int) (uint8, bool) {
	if dx == 0 && dy == 0 {
		return 0, false
	}
	adx, ady := abs(dx), abs(dy)
	s := 1
	if dy < 0 {
		s = -1
	}
	if ady < adx*2 {
		if ady*2 <= adx {
			s = 0
		}
		if dx < 0 {
			return uint8(s + 1), true
		}
		return uint8(5 - s), true
	}
	return uint8(5 - 2*s), true
}

// turnToward: rotate one 45 degree step toward want along the shorter way. It
// reports the delay in ticks; 0 means the facing is now within one step and
// the unit may move this tick.
func turnToward(dir *uint8, want uint8, cost int) int {
	d := int(want) - int(*dir)
	d2 := d - 8
	if d < 0 {
		d2 = d + 8
	}
	if abs(d2) <= abs(d) {
		d = d2
	}
	if d == 0 {
		return 0
	}
	step := 1
	if d < 0 {
		step = -1
	}
	*dir = uint8(((int(*dir)+step)%8 + 8) % 8)
	if abs(d) < 2 {
		return 0
	}
	if cost&^3 < 5 {
		return 1
	}
	return cost >> 2
}

func isWater(t int) bool { return t >= 11 && t <= 14 }

// blocked reports whether a unit may not enter (x,y). The moving unit's own
// cell and its own reserved goal are allowed.
func (w *World) blocked(x, y int, self uint16) bool {
	n := w.n()
	if n <= 0 {
		return true
	}
	x, y = wrap(x, n), wrap(y, n)
	idx := y*n + x
	if id, ok := w.reserve[idx]; ok && id != self {
		return true
	}
	c := w.save.Cells[idx]
	if c.Entity != assets.EmptyEntity && c.Entity != self {
		return true
	}
	if w.tiles != nil {
		if isWater(w.tiles.TerrainType(c.TileIndex())) {
			return true
		}
	}
	return false
}

// nearestFree finds the closest cell to target that unit self may enter.
func (w *World) nearestFree(target Point, self uint16) (Point, bool) {
	n := w.n()
	if n <= 0 {
		return Point{}, false
	}
	target.X, target.Y = wrap(target.X, n), wrap(target.Y, n)
	if !w.blocked(target.X, target.Y, self) {
		return target, true
	}
	const radius = 8
	for r := 1; r <= radius; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if abs(dx) != r && abs(dy) != r {
					continue
				}
				p := Point{wrap(target.X+dx, n), wrap(target.Y+dy, n)}
				if !w.blocked(p.X, p.Y, self) {
					return p, true
				}
			}
		}
	}
	return Point{}, false
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// OrderMove gives a unit a new move order. Blocked destinations are moved to
// the nearest free cell; the goal is reserved so selected groups do not stack.
// The path starts at the tile the unit occupies and any pending delay is kept,
// so a re-order never moves a walking unit.
func (w *World) OrderMove(id uint16, target Point) bool {
	u := w.units[id]
	if u == nil || w.n() <= 0 {
		return false
	}
	goal, ok := w.nearestFree(target, id)
	if !ok {
		return false
	}
	return w.startTopMove(id, goal)
}

// startTopMove starts a non-driven move to an already-chosen goal cell,
// updating the reservation table without running nearestFree.
func (w *World) startTopMove(id uint16, goal Point) bool {
	u := w.units[id]
	if u == nil || w.n() <= 0 {
		return false
	}
	n := w.n()
	goal = Point{wrap(goal.X, n), wrap(goal.Y, n)}
	oldGoal := -1
	if u.Moving {
		oldGoal = wrap(u.Goal.Y, n)*n + wrap(u.Goal.X, n)
	}
	if goal.X == u.X && goal.Y == u.Y {
		if oldGoal >= 0 {
			delete(w.reserve, oldGoal)
		}
		u.Path = nil
		u.Moving = false
		return true
	}
	if oldGoal >= 0 {
		delete(w.reserve, oldGoal)
	}
	w.beginMove(u, goal)
	u.Driven = false
	w.reserve[goal.Y*n+goal.X] = id
	return true
}

// startMove gives a unit a task's move child (the 0x06 a carry, approach,
// gather or build task creates): the target is used as given and the
// parent task drives the move through moveChild.
func (w *World) startMove(id uint16, target Point) {
	u := w.units[id]
	if u == nil || w.n() <= 0 {
		return
	}
	n := w.n()
	if u.Moving && !u.Driven {
		delete(w.reserve, wrap(u.Goal.Y, n)*n+wrap(u.Goal.X, n))
	}
	w.beginMove(u, Point{wrap(target.X, n), wrap(target.Y, n)})
	u.Driven = true
	u.MoveID = w.nextTaskID()
}

// beginMove is the move task's construction (the approach's inline copy):
// no route yet (+0x30 = 0xFF), no requests (+0x3C = 0). Its first run
// requests the route; a pending delay is kept, so a re-order never moves
// a walking unit.
func (w *World) beginMove(u *Unit, goal Point) {
	delete(w.deadMoves, u.ID)
	u.Path = u.Path[:0]
	u.PathState = pathNone
	u.Goal = goal
	u.GoalZ = 0
	u.MoveMask = u.pathMask()
	u.RepathCount = 0
	u.Moving = true
	u.MoveOK = false
	u.side = nil
	if u.ReadyTick <= w.tick {
		u.ReadyTick = w.tick + 1
	}
}

// Update advances the scheduler clock by dt seconds of wall time: every
// period it runs one Step. With a tick limit (SetTickLimit) it stops at the
// limit and holds the clock there, so a lockstep client never runs past the
// last released turn. The walk-frame cadence after the ticks is
// presentation (it reads the sub-tick clock) and never feeds the
// simulation.
func (w *World) Update(dt float64) {
	if w.save == nil || w.n() <= 0 || dt <= 0 {
		return
	}
	w.acc += dt
	for !w.halted && w.acc >= w.tickSeconds() {
		if w.tickLimit >= 0 && w.tick >= w.tickLimit {
			w.acc = w.tickSeconds() // waiting for the next turn
			break
		}
		w.acc -= w.tickSeconds()
		w.periodAdj += w.tickSeconds() - TickSeconds
		w.Step()
	}
	w.animateWalk()
}

// SetTickLimit makes Update stop at tick limit (< 0: no limit, the default).
func (w *World) SetTickLimit(limit int64) { w.tickLimit = limit }

// Step runs exactly one scheduler tick: the BeforeTick hook (the lockstep
// driver applies the commands due at the new tick), the ring step and every
// moving unit whose delay has elapsed. It is the simulation's only clock
// and reads no wall time.
func (w *World) Step() {
	if w.save == nil || w.n() <= 0 || w.halted {
		return
	}
	if w.armCheck { // [enhancement] content_packs
		w.armCheck = false
		w.armBuildings()
	}
	w.tick++
	w.inStep = true
	defer func() { w.inStep = false }()
	if w.BeforeTick != nil {
		w.BeforeTick(w.tick)
	}
	w.sched.Step()
	for _, id := range w.order {
		if u := w.units[id]; u != nil && u.Moving && !u.Driven && w.tick >= u.ReadyTick {
			if d := w.moveStep(u); d > 0 {
				u.ReadyTick = w.tick + int64(d)
			}
			if m := w.topMoves[id]; m != nil {
				m.seq = w.sched.nextSeq() // the 0x06 re-queues itself
			} else if m := w.deadMoves[id]; m != nil {
				m.seq = w.sched.nextSeq()
			}
			if !u.Moving {
				w.endTopMove(id)
				delete(w.deadMoves, id)
			}
		}
	}
	w.scriptStepEnd()
}

// animateWalk is the original's walk-frame check, run once per Update on
// the display clock.
func (w *World) animateWalk() {
	nowMS := w.wallMS()
	for _, id := range w.order {
		u := w.units[id]
		if u == nil || (u.walkX == 0 && u.walkY == 0) || nowMS-u.walkCheckMS <= 10 {
			continue
		}
		// The original advances at most one frame per display check when
		// the octile distance from its last accepted position exceeds 3.
		u.walkCheckMS = nowMS
		x, y := w.walkOffset(u)
		if octile2(abs(x-u.walkX), abs(y-u.walkY))/2 > 3 {
			u.walkX, u.walkY = x, y
			e := w.entity(id)
			frames := u.FrameCount
			if w.WalkFrames != nil && e != nil {
				if n := w.WalkFrames(e.Layer, e.Slot, int(e.Anim.Group), int(u.Dir)); n > 0 {
					frames = n
				}
			}
			u.Frame = (u.Frame + 1) % max(frames, 1)
			if e != nil {
				e.Frame = uint8(u.Frame)
			}
		}
		if x == 0 && y == 0 {
			u.walkX, u.walkY = 0, 0
		}
	}
}

func (w *World) stop(u *Unit) {
	delete(w.deadMoves, u.ID)
	n := w.n()
	delete(w.reserve, wrap(u.Goal.Y, n)*n+wrap(u.Goal.X, n))
	u.Path = nil
	u.RepathCount = 0
	u.Moving = false
}

// moveStep is one the original call on u's move order. It returns the
// delay until the next call, or 0 when the order has ended (u.MoveOK is
// its success).
func (w *World) moveStep(u *Unit) int {
	n := w.n()
	if s := u.side; s != nil {
		if d := s.run(); d != 0 {
			return d
		}
		u.side = nil
		if !s.success {
			// A failed step aside plans again with units blocking.
			return w.requestPath(u, false)
		}
	}
	if u.X == wrap(u.Goal.X, n) && u.Y == wrap(u.Goal.Y, n) {
		return w.endMove(u, true)
	}
	if u.PathState != 0 {
		return w.requestPath(u, true)
	}
	for len(u.Path) > 0 && wrap(u.Path[0].X, n) == u.X && wrap(u.Path[0].Y, n) == u.Y {
		u.Path = u.Path[1:]
	}
	if len(u.Path) == 0 {
		return w.endMove(u, true)
	}
	next := u.Path[0]
	dx, dy := wrapDelta(next.X-u.X, n), wrapDelta(next.Y-u.Y, n)
	if abs(dx) > 1 || abs(dy) > 1 {
		// The route is dropped and requested again on the next call.
		// [deviation] The original returns an uninitialised local here.
		u.Path, u.PathState = u.Path[:0], pathNone
		return w.wait(u, 1)
	}
	oldIdx := wrap(u.Y, n)*n + wrap(u.X, n)
	newIdx := wrap(next.Y, n)*n + wrap(next.X, n)
	flags := w.cellFlags(next.X, next.Y)
	band := abs((int(w.save.Cells[oldIdx].Height) - int(w.save.Cells[newIdx].Height)) >> 4)
	if band > 3 {
		band = 3
	}
	// Road cells (cell +2 bit 0) or top task 0x08 (line 170) give base-1
	// instead of base+1.
	delay := u.StepCost[band]
	if flags&cellRoad != 0 || w.topType(u.ID) == TaskAttack {
		delay--
	} else {
		delay++
	}
	want, _ := DirForStep(dx, dy)
	if d := turnToward(&u.Dir, want, u.StepCost[0]); d > 0 {
		w.syncEntity(u)
		return w.wait(u, d)
	}
	if flags&hopMask != 0 || delay <= 0 {
		return w.blockedStep(u, next, flags)
	}
	if dx != 0 && dy != 0 && delay < len(diagonalDelay) {
		delay = diagonalDelay[delay]
	}
	w.hop(u, next, dx, dy)
	u.Path = u.Path[1:]
	return delay
}

// hop: u moves onto the adjacent cell next at once. Its display event 0x13
// (execute) also ends a playing one-shot (+0x1F1 = 0, +0xE0 = base +0x84),
// so a unit never walks in its work set.
func (w *World) hop(u *Unit, next Point, dx, dy int) {
	if e := w.entity(u.ID); e != nil && e.Anim.Playing {
		u.Frame, e.Frame = 0, 0
	}
	w.stopAnim(u.ID)
	n := w.n()
	oldIdx := wrap(u.Y, n)*n + wrap(u.X, n)
	newIdx := wrap(next.Y, n)*n + wrap(next.X, n)
	delete(w.occ, oldIdx)
	w.occ[newIdx] = u.ID
	if w.save.Cells[oldIdx].Entity == u.ID {
		w.save.Cells[oldIdx].Entity = assets.EmptyEntity
	}
	w.save.Cells[oldIdx].Fog &^= fogAnchor
	w.save.Cells[newIdx].Entity = u.ID
	w.save.Cells[newIdx].Fog |= fogAnchor
	e := w.entity(u.ID)
	w.unitHide(e)
	u.FromX, u.FromY = -dx, -dy
	u.walkX, u.walkY = -dx*64, -dy*64
	u.walkCheckMS = w.wallMS() - int64(float64(w.acc*1000)+1e-9)
	u.FromZ = int(w.save.Cells[oldIdx].Height) - int(w.save.Cells[newIdx].Height)
	u.X, u.Y = wrap(next.X, n), wrap(next.Y, n)
	u.Z = int(w.save.Cells[newIdx].Height)
	u.HopTick = w.tick
	w.syncEntity(u)
	e = w.entity(u.ID)
	w.unitReveal(e)
	w.applyRoadWear(e, u.X, u.Y)
	w.intrude(e) // The original
}

// wait is a call that does not hop: the sprite rests on its cell.
func (w *World) wait(u *Unit, d int) int {
	u.FromX, u.FromY, u.FromZ = 0, 0, 0
	u.walkX, u.walkY = 0, 0
	u.HopTick = w.tick
	return d
}

// endMove ends u's move order with success byte ok.
func (w *World) endMove(u *Unit, ok bool) int {
	w.stop(u)
	u.MoveOK = ok
	return 0
}

// requestPath starts a route search behind a move's request: below 15
// requests, and fewer requests than the distance to the goal, a search
// starts and the move waits requests+3 ticks; with as many requests as
// the distance the move ends successfully, at 15 it fails.
func (w *World) requestPath(u *Unit, ignoreNear bool) int {
	if u.RepathCount >= 15 {
		return w.endMove(u, false)
	}
	n := w.n()
	dist := octile2(abs(wrapDelta(u.X-u.Goal.X, n)), abs(wrapDelta(u.Y-u.Goal.Y, n))) / 2
	if u.RepathCount >= dist {
		return w.endMove(u, true)
	}
	path, res := w.searchPath(u, u.Goal, ignoreNear)
	u.Path, u.PathState = append(u.Path[:0], path...), res
	u.RepathCount++
	return w.wait(u, u.RepathCount+2)
}

// blockedStep is the blocked test for a hop onto next that its flags or a zero
// slope cost forbid. An idle unit in the way is pushed aside (child 0x0F,
// sidestep.go), a walking one waited for; anything else plans again with
// units near the start blocking.
func (w *World) blockedStep(u *Unit, next Point, flags uint32) int {
	if flags&u.pathMask() == 0 {
		n := w.n()
		id := w.save.Cells[wrap(next.Y, n)*n+wrap(next.X, n)].Entity
		if b := w.units[id]; b != nil {
			if w.idleUnit(id) {
				u.side = w.moverSidestep(u, next)
				return w.wait(u, 1)
			}
			if b.Moving {
				if d := w.nextHopDelay(b); d != 0 {
					return w.wait(u, d+1)
				}
			}
		}
	}
	if u.RepathCount >= 15 {
		return w.endMove(u, false)
	}
	return w.requestPath(u, false)
}

// nextHopDelay: the delay of b's next hop, 2 while its route is
// pending, 0 when it has none or cannot hop.
func (w *World) nextHopDelay(b *Unit) int {
	if b.PathState != 0 || len(b.Path) == 0 {
		return 0
	}
	n := w.n()
	next := b.Path[0]
	from := w.save.Cells[wrap(b.Y, n)*n+wrap(b.X, n)]
	to := w.save.Cells[wrap(next.Y, n)*n+wrap(next.X, n)]
	band := abs((int(from.Height) - int(to.Height)) >> 4)
	if band > 2 {
		band = 3
	}
	d := b.StepCost[band]
	if w.cellFlags(next.X, next.Y)&hopMask != 0 || d == 0 {
		return 0
	}
	if wrap(next.X, n) != b.X && wrap(next.Y, n) != b.Y && d < len(diagonalDelay) {
		return diagonalDelay[d]
	}
	return d
}

func (w *World) syncEntity(u *Unit) {
	if i, ok := w.entIdx[u.ID]; ok {
		e := &w.save.Entities[i]
		e.X, e.Y, e.Z = u.X, u.Y, u.Z
		e.Direction = u.Dir
	}
}

// setMoveZ sets the target z of the unit's move (z argument),
// which only the save slot reads.
func (w *World) setMoveZ(id uint16, z int32) {
	if u := w.units[id]; u != nil {
		u.GoalZ = z
	}
}

// setMoveMask sets the move task's saved +0x40 mask (for attack
// chases and for flee-away moves use unit +0x24 = hopMask 0x3E
// instead of +0x28 = pathMask 0x3C).
func (w *World) setMoveMask(id uint16, mask uint32) {
	if u := w.units[id]; u != nil {
		u.MoveMask = mask
	}
}
