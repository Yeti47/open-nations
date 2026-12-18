package assets

import "fmt"

// SchedulerSlots is the ring size of the 95 ms task scheduler: the original
// walks 0x1C20/0x0C = 600 buckets and the original wraps at 599.
const SchedulerSlots = 600

// Scheduler task types whose save payload is the owning player id (of task
// +0x1C, written by after the task header).
const (
	TaskIncome   = 0x2C
	TaskPlayer2D = 0x2D
	TaskPlayer2F = 0x2F
	// TaskResearch is the research task the original creates. Its
	// payload is the city reference (of task +0x1C) and the research
	// id (task +0x20).
	TaskResearch = 0x2E
	// TaskFood and TaskMotivation are the city tasks the original creates;
	// like TaskResearch they save the city reference and u32 +0x20.
	TaskFood       = 1
	TaskMotivation = 2
	// TaskIdleDispatch is the human city's idle-Transporter task (save:
	// the city reference).
	TaskIdleDispatch = 3
	// TaskDispatcher is a city's job dispatcher (city +0x04).
	TaskDispatcher = 0x00
	// TaskStaffing fills a building's workers; its payload is the
	// building reference (id, kind).
	TaskStaffing = 0x0A
	// TaskAIEconomy is an AI city's economy task.
	TaskAIEconomy = 0x33
	// TaskAutosave is the tick-1 stub queued by the original when != 0.
	TaskAutosave = 0x39
)

// AIEconomyState is a saved 0x33: the city (+0x20, city id and owner, -1
// if none), flags +0x24 wood, +0x28 stone, +0x2C, +0x30 food, phase +0x34
// and the unit lists Miners (+0x3C), Woodcutters (+0x48), Transporters
// (+0x54) and Hunters (+0x60).
type AIEconomyState struct {
	City, Player               int32
	Wood, Stone, Field2C, Food int32
	Phase                      int32
	Lists                      [4][]uint32
}

// AI economy unit lists, in saved order.
const (
	AIMiners = iota
	AIWoodcutters
	AITransporters
	AIHunters
)

// SchedulerState is the saved task scheduler.
type SchedulerState struct {
	// Slot is scheduler +0x2C: the ring bucket the next tick runs.
	Slot int32
	// NextTaskID is the id the next task gets.
	NextTaskID uint32
	// Tasks are the bucketed (top-level) tasks in file order: bucket 0..599,
	// and inside a bucket in list order (head to tail).
	Tasks []SchedTask
	// Overrides maps every saved task id, nested child tasks included, to
	// its +0x04 delay override. Entity task references are saved as these
	// ids.
	Overrides map[int32]int32
}

// SchedTask is one bucketed task record (id/type plus the task header
// written by and its typed payload).
type SchedTask struct {
	ID     int32 // task +0x0C
	Type   int32 // task +0x10
	Bucket int   // ring bucket the task sits in
	// Override is task +0x04. The run loop only calls Run when it is 0; it
	// re-buckets the task at max(Run's return, +0x04) ticks.
	Override int32
	Dead     bool // task +0x18: deleted when popped with +0x04 == 0
	// Player is the owning player id for TaskIncome/TaskPlayer2D/TaskPlayer2F
	// and the city owner for TaskResearch, else -1.
	Player int32
	// City (city +0x24 id, -1 if none) and Value (task +0x20) are the
	// payload of TaskFood, TaskMotivation and TaskResearch: the food carry
	// (f32 bits), the decay counter and the research id respectively.
	City  int32
	Value uint32
	// Research is int32(Value) for TaskResearch, else -1.
	Research int32
	// Record is the task's full saved record (payload and child chain).
	Record *TaskRecord
	// Dispatcher is the TaskDispatcher payload.
	Dispatcher DispatcherState
	// AIEconomy is the TaskAIEconomy payload.
	AIEconomy AIEconomyState
	// AIController, AIPlanner, AIMilitary and AIWave are the payloads of
	// TaskAIController, TaskAIPlanner, TaskAIMilitary and TaskAIWave.
	AIController AIControllerState
	AIPlanner    AIPlannerState
	AIMilitary   AIMilitaryState
	AIWave       AIWaveState
	// Entity is the owner entity id (id, kind) of a TaskStaffing
	// task, else -1.
	Entity int32
}

// Delay is the number of scheduler ticks until the task runs: the next tick
// runs bucket Slot (delay 1), the one after Slot+1, and so on.
func (s *SchedulerState) Delay(t SchedTask) int {
	return (t.Bucket-int(s.Slot)+SchedulerSlots)%SchedulerSlots + 1
}

// TaskFor returns the first bucketed task of the given type owned by player.
func (s *SchedulerState) TaskFor(typ, player int32) (SchedTask, bool) {
	for _, t := range s.Tasks {
		if t.Type == typ && t.Player == player {
			return t, true
		}
	}
	return SchedTask{}, false
}

// parseScheduler reads the original: u32 +0x2C, u32, u32 bucket count, per
// bucket u32 n + n x (id, type), then every bucketed task's record in the
// same order.
func parseScheduler(c *byteCursor) (SchedulerState, map[int32][]byte, error) {
	var s SchedulerState
	var err error
	if s.Slot, err = c.i32(); err != nil {
		return s, nil, err
	}
	if s.NextTaskID, err = c.u32(); err != nil {
		return s, nil, err
	}
	scnt, err := c.u32()
	if err != nil {
		return s, nil, err
	}
	if scnt != SchedulerSlots {
		return s, nil, fmt.Errorf("scheduler has %d buckets, want %d", scnt, SchedulerSlots)
	}
	for i := uint32(0); i < scnt; i++ {
		ni, err := c.u32()
		if err != nil {
			return s, nil, err
		}
		for j := uint32(0); j < ni; j++ {
			id, err := c.i32()
			if err != nil {
				return s, nil, err
			}
			t, err := c.i32()
			if err != nil {
				return s, nil, err
			}
			s.Tasks = append(s.Tasks, SchedTask{ID: id, Type: t, Bucket: int(i), Player: -1, City: -1, Research: -1, Entity: -1})
		}
	}
	s.Overrides = map[int32]int32{}
	taskRaw := make(map[int32][]byte, len(s.Tasks))
	c.overrides = s.Overrides
	defer func() { c.overrides = nil }()
	for i := range s.Tasks {
		t := &s.Tasks[i]
		start := c.off
		if start+4 <= len(c.b) {
			s.Overrides[t.ID] = int32(u32At(c.b, start))
		}
		if err := c.skipSchedTask(t.Type); err != nil {
			return s, nil, err
		}
		taskRaw[t.ID] = c.b[start:c.off]
		t.Record = c.last
		t.Record.ID = t.ID
		// Header: u32 +0x04, u8 +0x18, u8 +0x19, u8 +0x08, child ref.
		t.Override = int32(u32At(c.b, start))
		t.Dead = c.b[start+4] != 0
		switch t.Type {
		case TaskIncome, TaskPlayer2D, TaskPlayer2F:
			t.Player = int32(u32At(c.b, c.off-4))
		case TaskStaffing:
			t.Entity = int32(u32At(c.b, c.off-8))
		case TaskAIEconomy:
			t.AIEconomy = c.ai
			t.City, t.Player = c.ai.City, c.ai.Player
		case TaskAIController:
			t.AIController = c.aiCtl
			t.Player = c.aiCtl.Player
		case TaskAIPlanner:
			t.AIPlanner = c.aiPlan
			t.City, t.Player = c.aiPlan.City, c.aiPlan.Player
		case TaskAIMilitary:
			t.AIMilitary = c.aiMil
			t.City, t.Player = c.aiMil.City, c.aiMil.Player
		case TaskAIWave:
			t.AIWave = c.aiWave
		case TaskDispatcher:
			t.Dispatcher = c.dispatch
			t.City = c.dispatch.City
		case TaskIdleDispatch:
			// ... The original only.
			if owner := int32(u32At(c.b, c.off-4)); owner != -1 {
				t.Player, t.City = owner, int32(u32At(c.b, c.off-8))
			}
		case TaskFood, TaskMotivation, TaskResearch:
			// ... The original (-1, or city id + owner id), u32 +0x20
			// (shared writer, reader).
			t.Value = u32At(c.b, c.off-4)
			if t.Type == TaskResearch {
				t.Research = int32(t.Value)
			}
			if owner := int32(u32At(c.b, c.off-8)); owner != -1 {
				t.Player, t.City = owner, int32(u32At(c.b, c.off-12))
			}
		}
	}
	return s, taskRaw, nil
}

// DispatcherState is a saved city job dispatcher: the city id, the worker
// requests (task +0x24, two u32 each) and the four job lists of entity ids
// (task +0x2C + kind*0x0C).
type DispatcherState struct {
	City     int32
	Requests [][2]int32
	Jobs     [4][]uint32
}
