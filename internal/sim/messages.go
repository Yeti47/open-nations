package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Player messages: the sim posts the advisor lines of Mentor.tdb
// through OnMessage; the presentation keeps the player's sink
// (throttle), the on-screen list and the Space jump.

// Message is one the original post, or with Mark one the original mark.
type Message struct {
	Player int32
	ID     int  // Mentor.tdb record
	Flag   bool // the original's queue flag (1 for every post)
	// Throttle is the real-time suppression in ms (0: none).
	Throttle int
	// Mark only marks the id as just shown: nothing is posted, the id
	// stays silent for Throttle ms.
	Mark bool
	// X, Y is the cell Space jumps to; -1, -1 for none.
	X, Y int32
	// Script marks a sim script's message: Text (Windows-1252, nil when
	// the pack has no text for its key) is shown instead of Mentor.tdb
	// record ID, and Sound (an effect id, 0 none) plays with it. Both are
	// presentation only. [enhancement] sim_scripts
	Script bool
	Text   []byte
	Sound  int
}

// msgThrottle is * 2: two minutes.
const msgThrottle = 2 * 60000

// Mentor.tdb ids posted by the sim.
const (
	MsgBuildingFinished = 0x01
	MsgNoMasterBuilder  = 0x09
	MsgStartedOps       = 0x0A
	MsgShutDown         = 0x0B
	MsgTrainingDone     = 0x0D
	MsgNoTransporter    = 0x0E
	MsgResearchDone     = 0x0F
	MsgNoResearchMoney  = 0x10
	MsgStorageFull      = 0x11
	MsgLowGold          = 0x12
	MsgNewCity          = 0x13
	MsgCityAttacked     = 0x14
	MsgCityDestroyed    = 0x15
	MsgTownHallAttacked = 0x16
	MsgDefeated         = 0x17 // + faction
	MsgFoodScarce       = 0x1A
	MsgFamine           = 0x1B
	MsgDiscontent       = 0x1C
	MsgContentUp        = 0x2A
	MsgContentDown      = 0x2B
	MsgEmbassy          = 0x44 // + faction
	MsgRuin             = 0x47
	MsgNoUpkeep         = 0x48
	MsgPlaced           = 0x4F
	MsgPulledDown       = 0x50
	MsgAnimalsEat       = 0x51
)

// hasSink reports whether p has a message sink +0x22C: only the local
// human player (+0x260 == 0) gets one.
func (w *World) hasSink(p *assets.PlayerState) bool {
	return p != nil && !p.AI && w.OnMessage != nil
}

// message posts advisor message id to player p.
func (w *World) message(p *assets.PlayerState, id, throttle int, x, y int) {
	if w.hasSink(p) {
		w.OnMessage(Message{Player: p.ID, ID: id, Flag: true, Throttle: throttle, X: int32(x), Y: int32(y)})
	}
}

// messageAt posts id to the owner of entity e at its cell.
func (w *World) messageAt(e *assets.Entity, id, throttle int) {
	if e == nil {
		return
	}
	if p, ok := w.save.PlayerByID(int(e.Owner)); ok {
		w.message(p, id, throttle, e.X, e.Y)
	}
}

// messageCity posts id to a city's owner at the city cell (+0x28).
func (w *World) messageCity(p *assets.PlayerState, c *assets.CityState, id, throttle int) {
	if c != nil {
		w.message(p, id, throttle, int(c.X), int(c.Y))
	}
}

// messageNoCell is a post without a position: the original(p, id, flag,
// throttle) or a direct the original with (-1, -1).
func (w *World) messageNoCell(p *assets.PlayerState, id int, flag bool, throttle int) {
	if w.hasSink(p) {
		w.OnMessage(Message{Player: p.ID, ID: id, Flag: flag, Throttle: throttle, X: -1, Y: -1})
	}
}

// markMessage records message id as shown, for the throttle.
func (w *World) markMessage(p *assets.PlayerState, id, throttle int) {
	if w.hasSink(p) {
		w.OnMessage(Message{Player: p.ID, ID: id, Mark: true, Throttle: throttle, X: -1, Y: -1})
	}
}
