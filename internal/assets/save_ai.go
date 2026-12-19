package assets

import "fmt"

// Saved records of the AI players' tasks: controller 0x30, planner
// 0x32, military 0x34, attack wave 0x35.

// AI task types.
const (
	TaskAIController = 0x30
	TaskAIHelperStub = 0x31
	TaskAIPlanner    = 0x32
	TaskAIMilitary   = 0x34
	TaskAIWave       = 0x35
)

// AISlots is the slot count of the planner's wanted arrays.
const AISlots = 62

// AIControllerState is a saved 0x30: state +0x1C, cooldown +0x30, the
// diplomacy ticks +0x20..+0x28, the last wave run +0x2C, the player id
// (+0x58) and the helper task ids (+0x50, -1 for a null entry). +0x38 (the
// running wave) is not saved: the loader takes the first helper of type
// 0x35.
type AIControllerState struct {
	State, Cooldown int32
	DiploTicks      [3]int32
	LastWave        int32
	Player          int32
	Helpers         []int32
}

// AIBuildEntry is a planner build-queue entry: slot +0, placement mode +4
// (0 = fixed cell, 1 = near a tower or the city), cell +5, priority +0x14.
// Saved as slot, mode, priority, cell.
type AIBuildEntry struct {
	Slot    int32
	Mode    uint8
	Prio    int32
	X, Y, Z int32
}

// AITrainEntry is a planner training-queue entry.
type AITrainEntry struct {
	Slot, Prio int32
}

// AIPlannerState is a saved 0x32. The arrays are stored where the
// original loader puts them: the writer saves +0x234, +0x234, +0x13C and
// the loader reads them into +0x234, +0x13C, +0x44, so Block13C holds
// the controller quotas and Economy the old military block after a load
// (an original quirk).
type AIPlannerState struct {
	Controller   int32 // controller task id
	City, Player int32 // city reference (-1 if none)
	Build        []AIBuildEntry
	Train        []AITrainEntry
	// Wanted is +0x234 (controller and planner quotas by slot).
	Wanted [AISlots]int32
	// Block13C is the 62-word block at +0x13C; the military's wants
	// +0x118 + 4*s alias it for s >= 9 (see MilitaryWant).
	Block13C [AISlots]int32
	// Economy is +0x44 (the 0x33's wanted counts by slot).
	Economy [AISlots]int32
	// Phase is +0x3C; Period +0x40 is the second word the original
	// writes (2 in every save).
	Phase, Period int32
	// Pool is the builder pool +0x32C (entity ids).
	Pool []uint32
}

// MilitaryWant is planner +0x118 + 4*s as the loaded memory holds it.
func (p *AIPlannerState) MilitaryWant(s int) int32 {
	if s >= 9 && s-9 < AISlots {
		return p.Block13C[s-9]
	}
	if s >= 0 && s < 9 {
		return p.Economy[53+s]
	}
	return 0
}

// AIMilitaryState is a saved 0x34: phase +0x24, period +0x28 and the
// intruder list +0x2C. The reserve +0x38 and the busy byte +0x3C are not
// saved.
type AIMilitaryState struct {
	Controller    int32
	City, Player  int32
	Phase, Period int32
	Intruders     []uint32
}

// AIWaveState is a saved 0x35: target cell +0x2C, radius +0x38, mode
// +0x40, target city +0x3C and the unit list +0x24.
type AIWaveState struct {
	Controller   int32
	X, Y, Z      int32
	Radius, Mode int32
	City, Player int32 // target city reference (-1 if none)
	Units        []uint32
}

// cityRef reads a city reference as the original saves it: -1, or the city id and the
// owner's player id.
func (c *byteCursor) cityRef() (city, player int32, err error) {
	if city, err = c.i32(); err != nil || city == -1 {
		return -1, -1, err
	}
	player, err = c.i32()
	return city, player, err
}

func (c *byteCursor) i32s(dst ...*int32) error {
	for _, d := range dst {
		v, err := c.i32()
		if err != nil {
			return err
		}
		*d = v
	}
	return nil
}

func (c *byteCursor) words(dst []int32) error {
	for i := range dst {
		v, err := c.i32()
		if err != nil {
			return err
		}
		dst[i] = v
	}
	return nil
}

func (c *byteCursor) readAIController() error {
	if err := c.skipSchedHdr(); err != nil {
		return err
	}
	var a AIControllerState
	if err := c.i32s(&a.State, &a.Cooldown, &a.DiploTicks[0], &a.DiploTicks[1],
		&a.DiploTicks[2], &a.LastWave, &a.Player); err != nil {
		return err
	}
	ids, err := c.u32List()
	if err != nil {
		return err
	}
	for _, id := range ids {
		a.Helpers = append(a.Helpers, int32(id))
	}
	c.aiCtl = a
	return nil
}

func (c *byteCursor) readAIPlanner() error {
	if err := c.skipSchedHdr(); err != nil {
		return err
	}
	var p AIPlannerState
	var err error
	if p.Controller, err = c.i32(); err != nil {
		return err
	}
	if p.City, p.Player, err = c.cityRef(); err != nil {
		return err
	}
	n, err := c.u32()
	if err != nil {
		return err
	}
	if n > 1000 {
		return errCount("0x32 build queue", n, c.off)
	}
	for i := uint32(0); i < n; i++ {
		var e AIBuildEntry
		if e.Slot, err = c.i32(); err != nil {
			return err
		}
		if e.Mode, err = c.u8(); err != nil {
			return err
		}
		if err := c.i32s(&e.Prio, &e.X, &e.Y, &e.Z); err != nil {
			return err
		}
		p.Build = append(p.Build, e)
	}
	if n, err = c.u32(); err != nil {
		return err
	}
	if n > 1000 {
		return errCount("0x32 training queue", n, c.off)
	}
	for i := uint32(0); i < n; i++ {
		var e AITrainEntry
		if err := c.i32s(&e.Slot, &e.Prio); err != nil {
			return err
		}
		p.Train = append(p.Train, e)
	}
	for _, a := range [][]int32{p.Wanted[:], p.Block13C[:], p.Economy[:]} {
		if err := c.words(a); err != nil {
			return err
		}
	}
	if err := c.i32s(&p.Phase, &p.Period); err != nil {
		return err
	}
	if p.Pool, err = c.u32List(); err != nil {
		return err
	}
	c.aiPlan = p
	return nil
}

func (c *byteCursor) readAIMilitary() error {
	if err := c.skipSchedHdr(); err != nil {
		return err
	}
	var m AIMilitaryState
	var err error
	if m.Controller, err = c.i32(); err != nil {
		return err
	}
	if m.City, m.Player, err = c.cityRef(); err != nil {
		return err
	}
	if err := c.i32s(&m.Phase, &m.Period); err != nil {
		return err
	}
	if m.Intruders, err = c.u32List(); err != nil {
		return err
	}
	c.aiMil = m
	return nil
}

func (c *byteCursor) readAIWave() error {
	if err := c.skipSchedHdr(); err != nil {
		return err
	}
	var w AIWaveState
	if err := c.i32s(&w.Controller, &w.X, &w.Y, &w.Z, &w.Radius, &w.Mode); err != nil {
		return err
	}
	var err error
	if w.City, w.Player, err = c.cityRef(); err != nil {
		return err
	}
	if w.Units, err = c.u32List(); err != nil {
		return err
	}
	c.aiWave = w
	return nil
}

func errCount(what string, n uint32, off int) error {
	return fmt.Errorf("%s count %d at 0x%x out of range", what, n, off)
}
