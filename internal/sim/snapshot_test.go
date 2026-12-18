package sim

import (
	"bytes"
	"math/rand"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// startNetWorld is a two-human network game: factions 0 and 1 human, 2 AI,
// reference faction 1.
func startNetWorld(t *testing.T, a missionTestAssets) (*World, SnapshotEnv) {
	t.Helper()
	mdb, err := assets.LoadMDB(filepath.Join(a.dataDir, "Infinite.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	ms, ok := mdb.ByID(1)
	if !ok {
		t.Fatal("Infinite mission 1 not found")
	}
	w, err := StartMission(MissionOptions{
		Campaign: 4, Mission: *ms, LocalFaction: 1, Humans: []int32{0, 1}, Network: true, MapSize: 7,
		Seed: 4242, ClusterSeed: 77, ResourceDensity: 1, TechLevel: 2, WealthLevel: 2,
		Tiles: a.tiles, ODB: a.odb, IDB: a.idb, Weapons: a.weapons, Texts: a.texts,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.OnMessage = func(Message) {}
	return w, SnapshotEnv{Tiles: a.tiles, ODB: a.odb, IDB: a.idb, Weapons: a.weapons, Texts: a.texts, Mission: ms}
}

// foundHumanCities orders each human's City founder to found on its cell.
func foundHumanCities(t *testing.T, w *World) {
	t.Helper()
	for _, p := range []int32{0, 1} {
		ok := false
		for i := range w.save.Entities {
			e := &w.save.Entities[i]
			if e.Active && e.Kind == 0 && e.Owner == p && e.Slot == slotFounder {
				for d := 0; d < 12 && !ok; d++ {
					for dx := -d; dx <= d && !ok; dx++ {
						for dy := -d; dy <= d && !ok; dy++ {
							ok = w.Apply(Command{Op: CmdFoundCity, Player: p, IDs: []uint16{e.ID}, Args: []int32{int32(e.X + dx), int32(e.Y + dy)}}) > 0
						}
					}
				}
				break
			}
		}
		if !ok {
			t.Fatalf("player %d founded no city", p)
		}
	}
}

// TestSnapshotReloadsAlike is the rejoin's premise (B.7): two Worlds loaded
// from one snapshot go on in lockstep under the same commands, and the
// snapshot keeps the unsaved state (tick, rand(), fog planes, speed).
func TestSnapshotReloadsAlike(t *testing.T) {
	a := loadMissionTestAssets(t)
	ref, env := startNetWorld(t, a)
	foundHumanCities(t, ref)
	gen := rand.New(rand.NewSource(3))
	ref.BeforeTick = func(tick int64) {
		if tick%5 == 0 {
			ref.Apply(tapeCommand(ref, gen))
		}
	}
	ref.SetSpeed(Speed50)
	for ref.tick < 1500 {
		ref.Step()
	}
	ref.BeforeTick = nil
	snap, err := ref.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	peers := make([]*World, 2)
	for i := range peers {
		if peers[i], err = LoadSnapshot(snap, env); err != nil {
			t.Fatal(err)
		}
		peers[i].OnMessage = func(Message) {}
	}
	p := peers[0]
	if p.tick != ref.tick || p.rng.state != ref.rng.state || p.SpeedMS() != ref.SpeedMS() || !p.network {
		t.Fatalf("unsaved state: tick %d/%d rng %d/%d speed %d/%d network %v",
			p.tick, ref.tick, p.rng.state, ref.rng.state, p.SpeedMS(), ref.SpeedMS(), p.network)
	}
	for i := range ref.fog {
		if !equalU16(p.fog[i], ref.fog[i]) {
			t.Fatalf("fog plane %d differs", i)
		}
	}
	again, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, snap) {
		t.Logf("a loaded World writes a different snapshot (load artefacts; every peer reloads, so this is allowed)")
	}

	// The two peers under one command tape, one of them on jittery frames.
	tape := map[int64][]Command{}
	gen = rand.New(rand.NewSource(11))
	peers[0].BeforeTick = func(tick int64) {
		if tick%5 != 0 {
			return
		}
		c := tapeCommand(peers[0], gen)
		tape[tick] = append(tape[tick], c)
		peers[0].Apply(c)
	}
	peers[1].BeforeTick = func(tick int64) {
		for _, c := range tape[tick] {
			peers[1].Apply(c)
		}
	}
	r := rand.New(rand.NewSource(1))
	end := ref.tick + 3000
	for target := ref.tick + 100; target <= end; target += 100 {
		for peers[0].tick < target {
			peers[0].Step()
		}
		peers[1].SetTickLimit(target)
		for peers[1].tick < target {
			peers[1].Update(r.Float64() * 0.25)
		}
		if lockstepHash(t, peers[0]) != lockstepHash(t, peers[1]) {
			t.Fatalf("reloaded peers differ in the window ending at tick %d", target)
		}
	}
}

func equalU16(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestTakeOverMakesAIPlayer: CmdAITakeover turns a human into an AI
// player with a controller and city AI that then plays (B.7), alike on
// every peer; a second takeover and a client-stamped one for an AI are
// refused.
func TestTakeOverMakesAIPlayer(t *testing.T) {
	a := loadMissionTestAssets(t)
	ws := make([]*World, 2)
	for i := range ws {
		ws[i], _ = startNetWorld(t, a)
		foundHumanCities(t, ws[i])
		for ws[i].tick < 600 {
			ws[i].Step()
		}
	}
	w := ws[0]
	p, _ := w.save.PlayerByID(0)
	count := func() int {
		n := 0
		for i := range w.save.Entities {
			if e := &w.save.Entities[i]; e.Active && e.Kind == 1 && e.Owner == 0 {
				n++
			}
		}
		return n
	}
	before := count()
	for _, x := range ws {
		if x.Apply(Command{Op: CmdAITakeover, Player: 0}) != 1 {
			t.Fatal("takeover refused")
		}
		if x.Apply(Command{Op: CmdAITakeover, Player: 0}) != 0 || x.Apply(Command{Op: CmdAITakeover, Player: 2}) != 0 {
			t.Fatal("a second takeover or one of an AI player was accepted")
		}
	}
	if !p.AI || w.controllers[0] == nil {
		t.Fatalf("player 0: AI %v controller %v", p.AI, w.controllers[0] != nil)
	}
	for _, c := range p.Cities {
		if c.Founded && w.planners[c] == nil && w.cityAI[c.ID] == nil {
			t.Fatalf("city %d has no AI tasks", c.ID)
		}
	}
	for target := int64(700); target <= 6600; target += 100 {
		for _, x := range ws {
			for x.tick < target {
				x.Step()
			}
		}
		if lockstepHash(t, ws[0]) != lockstepHash(t, ws[1]) {
			t.Fatalf("peers differ after the takeover at tick %d", target)
		}
	}
	after := count()
	t.Logf("player 0: %d buildings at the takeover, %d after 6000 ticks of AI, %d cities", before, after, len(p.Cities))
	if after <= before {
		t.Fatalf("the AI built nothing: %d → %d buildings", before, after)
	}
}

// TestCreatedEntitiesHaveSub: every object the simulation creates gets
// the original's second-object class (the saves: units 2, animals 3,
// buildings and other resource objects 1). StateHash keys the animals'
// view fields on it, and the save writer stores it.
func TestCreatedEntitiesHaveSub(t *testing.T) {
	a := loadMissionTestAssets(t)
	w, _ := startNetWorld(t, a)
	foundHumanCities(t, w)
	w.SetTickLimit(4000)
	for w.Tick() < 4000 {
		w.Update(0.5)
	}
	animals := 0
	for _, e := range w.save.Entities {
		want := uint8(subStatic)
		switch {
		case e.Kind == 0:
			want = subUnit
		case e.Kind == 2:
			if o, ok := w.object(e.Layer, e.Slot); ok && o.Class == classAnimal {
				want = subAnimal
				animals++
			}
		case e.Kind != 1:
			continue
		}
		if e.Sub != want {
			t.Fatalf("entity %d kind %d layer %d slot %d: sub %d, want %d", e.ID, e.Kind, e.Layer, e.Slot, e.Sub, want)
		}
	}
	if animals == 0 {
		t.Fatal("no animal on the map")
	}
}

// TestNetworkRefusesSpeed: a network World keeps the normal speed (B.8),
// whoever sends 0x65.
func TestNetworkRefusesSpeed(t *testing.T) {
	a := loadMissionTestAssets(t)
	w, _ := startNetWorld(t, a)
	if r := w.Apply(Command{Op: CmdSpeed, Player: 1, Args: []int32{Speed25}}); r != 0 || w.SpeedMS() != 95 {
		t.Fatalf("result %d, speed %d ms", r, w.SpeedMS())
	}
}
