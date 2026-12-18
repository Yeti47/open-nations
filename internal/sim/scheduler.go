package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Task is one scheduler task (base built by). Run is the vtable slot-1
// method; its return value is the delay in ticks until the next run, and 0
// ends the task.
type Task struct {
	ID   int32 // task +0x0C
	Type int32 // task +0x10
	// Override is task +0x04. While it is non-zero the run loop does not call
	// Run and re-buckets the task every max(0, Override) ticks (uses it to
	// park a building's production task clears it).
	Override int32
	// Dead is task +0x18: a popped dead task with Override == 0 is deleted.
	Dead bool
	// Order is +0x08: set on tasks created by a player order (0x15); the
	// order handler skips a unit already doing the same.
	Order bool
	Run   func() int
	// Free is the destructor (vtable slot 0), called when the run loop
	// deletes the task (finished, or popped dead with +0x04 == 0).
	Free func()
	// Save is the vtable save slot ("World sync"): it sets rec.Payload (after the
	// generic header) and rec.Child. rec arrives with the live header and, for a
	// loaded task, the loaded payload and child, from which encoders may copy
	// unmodelled bytes (nil for a task created in play). nil means the port
	// cannot save this type yet.
	Save func(rec *assets.TaskRecord)
	// parked is the task's record while it is parked under an
	// interrupting task (park.go): the original does not run a parked
	// task, so its payload and child stay as they were.
	frozenRec *assets.TaskRecord
	// seq orders the tasks of a bucket for the save writer: a loaded
	// task's saved list position (negative), else the Schedule call
	// that queued it (savesync.go). Ring order equals seq order.
	seq int64
}

func (t *Task) free() {
	if t.Free != nil {
		t.Free()
	}
}

// Scheduler is the 600-bucket task ring. The port runs the economy tasks on
// it; unit movement keeps its own per-unit ready ticks, which is equivalent
// for the move task's fixed delays.
type Scheduler struct {
	// Slot is scheduler +0x2C, the bucket the next Step runs.
	Slot int
	// Ticks is the scheduler tick counter, incremented once per Step.
	Ticks   uint32
	buckets [assets.SchedulerSlots][]*Task
	seq     int64 // last queueing sequence number (Task.seq)
}

// nextSeq numbers one queueing: a Schedule call or a unit's own move
// taking its next delay (savesync.go orders a bucket by it).
func (s *Scheduler) nextSeq() int64 {
	s.seq++
	return s.seq
}

// NewScheduler starts an empty ring at the given slot and tick count.
func NewScheduler(slot int, ticks uint32) *Scheduler {
	return &Scheduler{Slot: wrap(slot, assets.SchedulerSlots), Ticks: ticks}
}

// Schedule: append t to bucket Slot+delay (one wrap at 600). A delay of 0
// lands in the bucket being run, as in the original.
func (s *Scheduler) Schedule(t *Task, delay int) {
	b := s.Slot + delay
	if b > assets.SchedulerSlots-1 {
		b -= assets.SchedulerSlots
	}
	b = wrap(b, assets.SchedulerSlots) // only reachable for delay >= 600
	t.seq = s.nextSeq()
	s.buckets[b] = append(s.buckets[b], t)
}

// place puts a saved task back into its saved bucket (list order preserved
// by calling it in file order).
func (s *Scheduler) place(t *Task, bucket int) {
	b := wrap(bucket, assets.SchedulerSlots)
	s.buckets[b] = append(s.buckets[b], t)
}

// maxRunsPerBucket guards the one case where the original spins: a task that
// re-buckets itself with delay 0 is popped again in the same tick forever.
const maxRunsPerBucket = 4096

// Step is one pass of the run loop: drain the current bucket tail-first
// (LIFO), then advance and the slot.
func (s *Scheduler) Step() {
	cur := s.Slot
	for runs := 0; len(s.buckets[cur]) > 0 && runs < maxRunsPerBucket; runs++ {
		n := len(s.buckets[cur]) - 1
		t := s.buckets[cur][n]
		s.buckets[cur][n] = nil
		s.buckets[cur] = s.buckets[cur][:n]
		if t.Dead && t.Override == 0 {
			t.free() // deleted (vtable slot 0)
			continue
		}
		delay := 0
		if t.Override == 0 {
			if t.Run != nil {
				delay = t.Run()
			}
			if delay == 0 {
				if t.Override > 0 {
					t.Dead = true
				}
				if t.Override == 0 {
					t.free() // finished: deleted
					continue
				}
			}
		}
		if delay < int(t.Override) {
			delay = int(t.Override)
		}
		s.Schedule(t, delay)
	}
	s.Ticks++
	if s.Slot++; s.Slot == assets.SchedulerSlots {
		s.Slot = 0
	}
}

// delayTo is the ticks until a task in bucket b runs (1 = the next Step).
func (s *Scheduler) delayTo(b int) int {
	return (wrap(b, assets.SchedulerSlots)-s.Slot+assets.SchedulerSlots)%assets.SchedulerSlots + 1
}

// Due returns the ticks until t runs (1 = the next Step), or false if t is
// not queued.
func (s *Scheduler) Due(t *Task) (int, bool) {
	for b := range s.buckets {
		for _, q := range s.buckets[b] {
			if q == t {
				return (b-s.Slot+assets.SchedulerSlots)%assets.SchedulerSlots + 1, true
			}
		}
	}
	return 0, false
}

// byID returns the queued task with the given id (task +0x0C), or nil.
// Only rare events (a city's destruction) look tasks up this way.
func (s *Scheduler) byID(id int32) *Task {
	if id < 0 {
		return nil
	}
	for b := range s.buckets {
		for _, t := range s.buckets[b] {
			if t.ID == id {
				return t
			}
		}
	}
	return nil
}
