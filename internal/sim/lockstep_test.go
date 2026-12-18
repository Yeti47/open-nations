package sim

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Lockstep determinism: two Worlds started alike must hash alike after
// every tick window, however their wall clocks drive them. Go randomises
// map iteration per range, so two runs in one process also catch results
// that depend on map order.

func startLockstepWorld(t *testing.T, a missionTestAssets, missionID uint32) *World {
	t.Helper()
	mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, "Infinite.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	ms, ok := mdb.ByID(missionID)
	if !ok {
		t.Fatalf("Infinite mission %d not found", missionID)
	}
	w, err := StartMission(MissionOptions{
		Campaign: 4, Mission: *ms, LocalFaction: -1, MapSize: 7,
		Seed: 4242, ClusterSeed: 77, ResourceDensity: 1, TechLevel: 2, WealthLevel: 2,
		Tiles: a.tiles, ODB: a.odb, IDB: a.idb, Weapons: a.weapons, Texts: a.texts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func lockstepHash(t *testing.T, w *World) [32]byte {
	t.Helper()
	h, err := w.StateHash()
	if err != nil {
		t.Fatalf("tick %d: StateHash: %v", w.tick, err)
	}
	return h
}

func TestLockstepDeterministicWithoutCommands(t *testing.T) {
	a := loadMissionTestAssets(t)
	ticks := int64(20000)
	if testing.Short() {
		ticks = 600
	}
	const window = 100
	ref := startLockstepWorld(t, a, 1)
	jit := startLockstepWorld(t, a, 1)
	if lockstepHash(t, ref) != lockstepHash(t, jit) {
		t.Fatal("start states differ")
	}
	r := rand.New(rand.NewSource(1))
	for target := int64(window); target <= ticks; target += window {
		for ref.tick < target {
			ref.Step()
		}
		jit.SetTickLimit(target)
		for jit.tick < target {
			jit.Update(r.Float64() * 0.25) // 0..250 ms frames
		}
		if ref.tick != target || jit.tick != target {
			t.Fatalf("ticks %d / %d, want %d", ref.tick, jit.tick, target)
		}
		if lockstepHash(t, ref) != lockstepHash(t, jit) {
			t.Fatalf("desync in window ending at tick %d", target)
		}
	}
}

// tapeCommand draws a random command for a random player from w's state.
// Many are refused (not owned, blocked cell, no stock); refusals must be
// deterministic too.
func tapeCommand(w *World, r *rand.Rand) Command {
	players := w.save.Players
	p := players[r.Intn(len(players))].ID
	var own, any []uint16
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if !e.Active {
			continue
		}
		any = append(any, e.ID)
		if e.Owner == int32(p) {
			own = append(own, e.ID)
		}
	}
	pick := func(ids []uint16) uint16 {
		if len(ids) == 0 {
			return 0xFFFF
		}
		return ids[r.Intn(len(ids))]
	}
	some := func() []uint16 {
		n := 1 + r.Intn(5)
		out := make([]uint16, 0, n)
		for range n {
			out = append(out, pick(own))
		}
		return out
	}
	n := int32(w.n())
	cell := func() int32 { return r.Int31n(n) }
	c := Command{Player: int32(p)}
	switch r.Intn(14) {
	case 0, 1, 2:
		c.Op, c.IDs, c.Args = CmdMove, some(), []int32{cell(), cell()}
	case 3, 4:
		c.Op, c.IDs, c.Args = CmdTarget, some(), []int32{int32(pick(any))}
	case 5:
		c.Op, c.Args = CmdPlace, []int32{r.Int31n(64), cell(), cell()}
	case 6:
		c.Op, c.IDs, c.Args = CmdTrain, []uint16{pick(own)}, []int32{r.Int31n(64)}
	case 7:
		c.Op, c.Args = CmdResearchStart, []int32{r.Int31n(40)}
	case 8:
		c.Op, c.IDs, c.Args = CmdIdleTurn, []uint16{pick(any)}, []int32{r.Int31n(8), r.Int31n(2)}
	case 9:
		c.Op, c.Args = CmdMotivationRate, []int32{r.Int31n(101)}
	case 10:
		c.Op, c.IDs = CmdDemolish, []uint16{pick(own)}
	case 11:
		c.Op, c.IDs = CmdPatrol, []uint16{pick(own)}
	case 12:
		c.Op, c.IDs, c.Args = CmdSendOut, []uint16{pick(own)}, []int32{r.Int31n(4)}
	default:
		c.Op, c.IDs, c.Args = CmdFoundCity, []uint16{pick(own)}, []int32{cell(), cell()}
	}
	return c
}

// runCommandTape plays the random command tape on a fixed-step World and
// on one driven by jittery frames, failing on the first window whose hashes
// differ. It returns the fixed-step World's hash after every window.
func runCommandTape(t *testing.T, ticks int64) []string {
	a := loadMissionTestAssets(t)
	const window = 100
	ref := startLockstepWorld(t, a, 1)
	jit := startLockstepWorld(t, a, 1)
	tape := map[int64][]Command{}
	gen := rand.New(rand.NewSource(7))
	applied := 0
	ref.BeforeTick = func(tick int64) {
		if tick%5 != 0 {
			return
		}
		for range gen.Intn(3) {
			c := tapeCommand(ref, gen)
			tape[tick] = append(tape[tick], c)
			if ref.Apply(c) > 0 {
				applied++
			}
		}
	}
	jit.BeforeTick = func(tick int64) {
		for _, c := range tape[tick] {
			jit.Apply(c)
		}
	}
	r := rand.New(rand.NewSource(1))
	var trace []string
	for target := int64(window); target <= ticks; target += window {
		for ref.tick < target {
			ref.Step()
		}
		jit.SetTickLimit(target)
		for jit.tick < target {
			jit.Update(r.Float64() * 0.25)
		}
		h := lockstepHash(t, ref)
		if h != lockstepHash(t, jit) {
			t.Fatalf("desync in window ending at tick %d (%d commands accepted so far)", target, applied)
		}
		trace = append(trace, fmt.Sprintf("%d %x", target, h))
	}
	t.Logf("%d ticks, %d commands accepted", ticks, applied)
	return trace
}

func TestLockstepDeterministicWithCommands(t *testing.T) {
	ticks := int64(20000)
	if testing.Short() {
		ticks = 1000
	}
	runCommandTape(t, ticks)
}

// TestLockstepCrossArch compares the command tape's hash trace between
// builds: LOCKSTEP_TRACE_WRITE=file writes it, LOCKSTEP_TRACE_CHECK=file
// compares against it. Run the writer on amd64 and the checker on arm64:
//
//	LOCKSTEP_TRACE_WRITE=/tmp/trace go test ./internal/sim -run TestLockstepCrossArch
//	GOARCH=arm64 go test -c -o /tmp/sim.arm64 ./internal/sim
//	(cd internal/sim && LOCKSTEP_TRACE_CHECK=/tmp/trace qemu-aarch64 /tmp/sim.arm64 -test.run TestLockstepCrossArch)
func TestLockstepCrossArch(t *testing.T) {
	write, check := os.Getenv("LOCKSTEP_TRACE_WRITE"), os.Getenv("LOCKSTEP_TRACE_CHECK")
	if write == "" && check == "" {
		t.Skip("set LOCKSTEP_TRACE_WRITE or LOCKSTEP_TRACE_CHECK")
	}
	trace := runCommandTape(t, 20000)
	if write != "" {
		if err := os.WriteFile(write, []byte(strings.Join(trace, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Open(check)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for i := 0; sc.Scan(); i++ {
		if i >= len(trace) {
			t.Fatalf("trace has more windows than this run (%d)", len(trace))
		}
		if sc.Text() != trace[i] {
			t.Fatalf("window %d: want %s, got %s", i, sc.Text(), trace[i])
		}
	}
}

// TestLockstepHashDetectsDivergence: one accepted command on one peer only
// must change the hash.
func TestLockstepHashDetectsDivergence(t *testing.T) {
	a := loadMissionTestAssets(t)
	x := startLockstepWorld(t, a, 1)
	y := startLockstepWorld(t, a, 1)
	for x.tick < 200 {
		x.Step()
		y.Step()
	}
	var unit uint16 = 0xFFFF
	for i := range y.save.Entities {
		if e := &y.save.Entities[i]; e.Active && e.Kind == 0 && e.Owner == 1 && y.units[e.ID] != nil {
			unit = e.ID
			break
		}
	}
	if y.Apply(Command{Op: CmdMove, Player: 1, IDs: []uint16{unit}, Args: []int32{int32(y.units[unit].X + 3), int32(y.units[unit].Y)}}) == 0 {
		t.Fatalf("move of unit %d refused", unit)
	}
	for x.tick < 300 {
		x.Step()
		y.Step()
	}
	if lockstepHash(t, x) == lockstepHash(t, y) {
		t.Fatal("a diverged world hashes alike")
	}
}

// TestDeadMoveSaveReloads: a unit still walking after a new task retired
// its own 0x06 (World.deadMoves) is written as that dead 0x06, and the
// save loads and writes again.
func TestDeadMoveSaveReloads(t *testing.T) {
	a := loadMissionTestAssets(t)
	w := startLockstepWorld(t, a, 1)
	for len(w.deadMoves) == 0 {
		if w.tick > 20000 {
			t.Skip("no retired walk within 20000 ticks")
		}
		w.Step()
	}
	b, err := w.Marshal()
	if err != nil {
		t.Fatalf("tick %d: %v", w.tick, err)
	}
	path := filepath.Join(t.TempDir(), "SAVEGAME.900")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := assets.LoadSavegameODB(path, a.odb)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	dead := 0
	for _, st := range again.Scheduler.Tasks {
		if st.Type == 0x06 && st.Dead {
			dead++
		}
	}
	if dead == 0 {
		t.Error("no dead 0x06 in the written save")
	}
	w2 := NewWorld(again, a.tiles)
	if _, err := w2.Marshal(); err != nil {
		t.Errorf("reloaded world does not write: %v", err)
	}
}
