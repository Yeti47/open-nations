package sim

import (
	"encoding/binary"
	"errors"
)

// Player commands. Every state change a player can make goes through
// World.Apply as a Command, so a lockstep peer can replay another player's
// input at the same tick. The op is the original event id
// (class "command"; 0x2A is the view event a client's display sends for an
// idle unit, 0x65 the host's game speed).
// Commands carry their player explicitly: in a network game the relay server
// stamps it, and Apply checks the player owns what the command names, so
// every peer rejects a foreign order alike.
//
// Single player applies a command at once, from the input handler, exactly
// where the port called the World method before; a lockstep client applies
// the released batch in World.BeforeTick.

// CommandOp is a command's original event id.
type CommandOp uint8

const (
	CmdDeactivate     CommandOp = 0x08 // DEAKTIVIEREN: IDs[0] building
	CmdResearchStart  CommandOp = 0x09 // Args[0] research id (active city)
	CmdResearchStop   CommandOp = 0x0B // Args[0] list row whose flag clears (-1 none)
	CmdActiveCity     CommandOp = 0x0D // Args[0] city id
	CmdFoundCity      CommandOp = 0x13 // IDs[0] founder, Args x, y
	CmdMove           CommandOp = 0x14 // IDs selection, Args x, y
	CmdTarget         CommandOp = 0x15 // IDs selection, Args[0] target entity
	CmdTrain          CommandOp = 0x16 // IDs[0] building, Args[0] unit slot
	CmdPlace          CommandOp = 0x17 // Args slot, x, y
	CmdMoveHome       CommandOp = 0x20 // IDs[0] unit
	CmdDemolish       CommandOp = 0x21 // IDs[0] building
	CmdCancelTraining CommandOp = 0x29 // IDs[0] building, Args slot, index
	CmdIdleTurn       CommandOp = 0x2A // IDs[0] unit, Args facing, play (0/1)
	CmdSendOut        CommandOp = 0x3A // IDs[0] building, Args[0] occupant slot
	CmdTradeRow       CommandOp = 0x45 // IDs[0] market, Args row, then the six row values
	CmdRouteTrader    CommandOp = 0x46 // IDs[0] Trader, Args faction, home, target
	CmdStopTrader     CommandOp = 0x47 // IDs[0] Trader
	CmdMotivationRate CommandOp = 0x48 // Args[0] rate
	CmdRename         CommandOp = 0x4B // IDs[0] Town hall, Text name
	CmdPatrol         CommandOp = 0x4E // IDs[0] unit
	CmdPatrolPoint    CommandOp = 0x4F // IDs[0] unit, Args x, y
	CmdResearchRate   CommandOp = 0x52 // Args[0] rate
	CmdDropCargo      CommandOp = 0x53 // IDs[0] unit
	CmdRepair         CommandOp = 0x54 // IDs[0] building
	CmdTransform      CommandOp = 0x57 // IDs[0] selection (0: none), Args[0] rate, 0xFF = UMWANDELN
	CmdTradeBuyFlag   CommandOp = 0x58 // IDs[0] market, Args row, on
	CmdTradeSellFlag  CommandOp = 0x59 // IDs[0] market, Args row, on
	CmdDiplomacy      CommandOp = 0x5A // Args faction, kind, mode (0 consent, 1 treaty); IDs[0] Embassy for a treaty
	CmdBuildPause     CommandOp = 0x5F // IDs[0] building
	CmdRecall         CommandOp = 0x60 // IDs[0] Embassy
	CmdSpeed          CommandOp = 0x65 // Args[0] percent (single player only)

	// CmdAITakeover is the port's own: the relay server hands a dropped
	// player's faction (Player) to the AI after the rejoin grace. Only
	// the server issues it.
	CmdAITakeover CommandOp = 0xF0
)

// Command is one player input.
type Command struct {
	Op     CommandOp
	Player int32
	IDs    []uint16
	Args   []int32
	Text   []byte // Windows-1252 (rename)
}

func (c Command) arg(i int) int32 {
	if i < len(c.Args) {
		return c.Args[i]
	}
	return 0
}

func (c Command) id(i int) uint16 {
	if i < len(c.IDs) {
		return c.IDs[i]
	}
	return 0xFFFF
}

// owns reports whether entity id belongs to player.
func (w *World) owns(player int32, id uint16) bool {
	e := w.entity(id)
	return e != nil && e.Owner == player
}

// Apply executes c for c.Player and returns the order's result (units
// ordered, site id, converted amount, …; 0 when refused, -1 for a refused
// placement, whose result is an entity id). It never
// reads wall time or the view, so equal command streams give equal worlds.
func (w *World) Apply(c Command) int32 {
	r := w.apply(c)
	if !w.inStep {
		// A command between ticks (single player): its events are delivered
		// now, so no save ever holds a queue.
		w.drainScripts()
	}
	return r
}

func (w *World) apply(c Command) int32 {
	if w.save == nil {
		return 0
	}
	p := c.Player
	b := c.id(0)
	switch c.Op {
	case CmdDeactivate:
		return boolResult(w.DeactivateBuilding(b, p))
	case CmdResearchStart, CmdResearchStop:
		ps, city, ok := w.ResearchCity(int(p))
		if c.Op == CmdResearchStop {
			if row := c.arg(0); ps != nil {
				if e := ps.ResearchRef(row); e != nil {
					e.Flag = 0 // the STOP callback
				}
			}
			if ok {
				w.StopResearch(ps, city)
			}
			return 1
		}
		if !ok {
			return 0
		}
		w.StartResearch(ps, city, c.arg(0))
		return 1
	case CmdActiveCity:
		w.SetActiveCity(int(p), c.arg(0))
		return 1
	case CmdFoundCity:
		if !w.owns(p, b) {
			return 0
		}
		return boolResult(w.FoundCity(b, int(c.arg(0)), int(c.arg(1))))
	case CmdMove:
		to := Point{int(c.arg(0)), int(c.arg(1))}
		return int32(w.PlayerMove(c.IDs, p, func(uint16) Point { return to }))
	case CmdTarget:
		t := w.entity(uint16(c.arg(0)))
		if t == nil {
			return 0
		}
		return int32(w.OrderTarget(c.IDs, p, t.ID, int32(t.Layer) == p))
	case CmdTrain:
		if !w.owns(p, b) {
			return 0
		}
		return int32(w.OrderTraining(b, int(c.arg(0))))
	case CmdPlace:
		id, ok := w.PlaceBuilding(int(p), int(c.arg(0)), int(c.arg(1)), int(c.arg(2)))
		if !ok {
			return -1
		}
		return int32(id)
	case CmdMoveHome:
		return boolResult(w.OrderMoveHome(b, p))
	case CmdDemolish:
		return boolResult(w.DemolishBuilding(b, p))
	case CmdCancelTraining:
		if !w.owns(p, b) {
			return 0
		}
		w.CancelTraining(b, int(c.arg(0)), int(c.arg(1)))
		return 1
	case CmdIdleTurn:
		// A view event: any peer's display may turn any idle unit.
		return boolResult(w.QueueIdleTurn(b, int(c.arg(0)), c.arg(1) != 0))
	case CmdSendOut:
		if !w.owns(p, b) {
			return 0
		}
		return int32(w.SendOut(b, int(c.arg(0))))
	case CmdTradeRow:
		if !w.owns(p, b) || len(c.Args) < 7 {
			return 0
		}
		var row [6]int32
		copy(row[:], c.Args[1:7])
		w.SetTradeRow(b, int(c.arg(0)), row)
		return 1
	case CmdRouteTrader:
		if !w.owns(p, b) {
			return 0
		}
		return boolResult(w.RouteTrader(b, p, c.arg(0), c.arg(1), c.arg(2)))
	case CmdStopTrader:
		if !w.owns(p, b) {
			return 0
		}
		w.StopTrader(b)
		return 1
	case CmdMotivationRate:
		w.SetCityMotivationRate(p, uint8(c.arg(0)))
		return 1
	case CmdResearchRate:
		w.SetCityResearchRate(p, uint8(c.arg(0)))
		return 1
	case CmdRename:
		return boolResult(w.RenameCity(b, p, string(c.Text)))
	case CmdPatrol:
		return boolResult(w.OrderPatrol(b, p))
	case CmdPatrolPoint:
		return boolResult(w.AddPatrolWaypoint(b, p, int(c.arg(0)), int(c.arg(1))))
	case CmdDropCargo:
		return boolResult(w.DropCargo(b, p))
	case CmdRepair:
		return boolResult(w.RepairBuilding(b, p))
	case CmdTransform:
		has := len(c.IDs) != 0
		if c.arg(0) == 0xFF {
			return w.TransformRawToFood(p, b, has)
		}
		w.SetTransformRate(p, b, has, uint8(c.arg(0)))
		return 1
	case CmdTradeBuyFlag, CmdTradeSellFlag:
		if !w.owns(p, b) {
			return 0
		}
		w.SetTradeFlag(b, int(c.arg(0)), c.Op == CmdTradeBuyFlag, c.arg(1) != 0)
		return 1
	case CmdDiplomacy:
		if c.arg(2) == 0 {
			w.ToggleConsent(p, c.arg(0), c.arg(1) == 1)
			return 1
		}
		if !w.owns(p, b) {
			return 0
		}
		return boolResult(w.SendDiplomat(b, c.arg(0), c.arg(1)))
	case CmdBuildPause:
		return boolResult(w.ToggleConstructionPause(b, p))
	case CmdRecall:
		if !w.owns(p, b) {
			return 0
		}
		return boolResult(w.RecallDiplomat(b))
	case CmdSpeed:
		if w.network {
			// [deviation] A network game keeps the normal speed: the
			// original's host broadcasts 0x65, which lets one player
			// fast-forward the others.
			return 0
		}
		w.SetSpeed(int(c.arg(0)))
		return 1
	case CmdAITakeover:
		return boolResult(w.TakeOver(p))
	}
	return 0
}

func boolResult(ok bool) int32 {
	if ok {
		return 1
	}
	return 0
}

// Wire format of a command (little endian): op u8, player i8, id count u8,
// arg count u8, text length u8, ids u16..., args i32..., text bytes.

// ErrCommandFormat reports an undecodable command.
var ErrCommandFormat = errors.New("sim: malformed command")

// AppendBinary appends the encoded command to b.
func (c Command) AppendBinary(b []byte) ([]byte, error) {
	if len(c.IDs) > 255 || len(c.Args) > 255 || len(c.Text) > 255 || c.Player < -128 || c.Player > 127 {
		return b, ErrCommandFormat
	}
	b = append(b, byte(c.Op), byte(int8(c.Player)), byte(len(c.IDs)), byte(len(c.Args)), byte(len(c.Text)))
	for _, id := range c.IDs {
		b = binary.LittleEndian.AppendUint16(b, id)
	}
	for _, a := range c.Args {
		b = binary.LittleEndian.AppendUint32(b, uint32(a))
	}
	return append(b, c.Text...), nil
}

// DecodeCommand reads one command from b and returns the rest.
func DecodeCommand(b []byte) (Command, []byte, error) {
	if len(b) < 5 {
		return Command{}, b, ErrCommandFormat
	}
	c := Command{Op: CommandOp(b[0]), Player: int32(int8(b[1]))}
	ni, na, nt := int(b[2]), int(b[3]), int(b[4])
	b = b[5:]
	if len(b) < ni*2+na*4+nt {
		return Command{}, b, ErrCommandFormat
	}
	if ni > 0 {
		c.IDs = make([]uint16, ni)
		for i := range c.IDs {
			c.IDs[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
		b = b[2*ni:]
	}
	if na > 0 {
		c.Args = make([]int32, na)
		for i := range c.Args {
			c.Args[i] = int32(binary.LittleEndian.Uint32(b[4*i:]))
		}
		b = b[4*na:]
	}
	if nt > 0 {
		c.Text = append([]byte(nil), b[:nt]...)
		b = b[nt:]
	}
	return c, b, nil
}
