package script

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/testdata"
)

// tinyWAV is a valid 8-bit mono PCM WAV with four samples.
const tinyWAV = "RIFF\x28\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x11\x2b\x00\x00\x11\x2b\x00\x00\x01\x00\x08\x00data\x04\x00\x00\x00\x80\x90\x80\x70"

// fixture is a pack set with scripts over the English install.
type fixture struct {
	res   *pack.Result
	prog  *Program
	tiles *assets.GlobalTiles
	ms    *assets.Mission
	data  string
}

var (
	baseOnce sync.Once
	baseTab  pack.Tables
	baseErr  error
)

func installTables(t *testing.T) (pack.Tables, string) {
	t.Helper()
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "dv.odb")); err != nil {
		t.Skip("no English install")
	}
	baseOnce.Do(func() { baseTab, baseErr = pack.LoadBase(dir) })
	if baseErr != nil {
		t.Fatal(baseErr)
	}
	return baseTab, dir
}

// writePack writes pack id under root with files (pack.yaml added).
func writePack(t *testing.T, root, id string, files map[string]string) {
	t.Helper()
	files["pack.yaml"] = "id: " + id + "\nname: Test " + id + "\nversion: 1.0\nformat: 1\n"
	for name, body := range files {
		p := filepath.Join(root, id, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func applyPacks(t *testing.T, root string, ids ...string) (*pack.Result, error) {
	t.Helper()
	base, _ := installTables(t)
	sel, err := pack.Select(pack.Discover(root), ids)
	if err != nil {
		return nil, err
	}
	return pack.Apply(base, sel, "en")
}

// newFixture loads one pack "t" with the given scripts.
func newFixture(t *testing.T, scripts map[string]string) *fixture {
	t.Helper()
	_, dir := installTables(t)
	root := t.TempDir()
	files := map[string]string{
		"text/en.yaml":      "messages:\n  hello: Hello from a script\n",
		"sound/sounds.yaml": "named:\n  ding: sound/ding.wav\n",
		"sound/ding.wav":    tinyWAV,
	}
	for n, s := range scripts {
		files["scripts/"+n] = s
	}
	writePack(t, root, "t", files)
	res, err := applyPacks(t, root, "t")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := Load(res)
	if err != nil {
		t.Fatal(err)
	}
	tiles, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	mdb, err := assets.LoadMDB(filepath.Join(dir, "Infinite.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	ms, ok := mdb.ByID(1)
	if !ok {
		t.Fatal("Infinite mission 1 not found")
	}
	return &fixture{res: res, prog: prog, tiles: tiles, ms: ms, data: dir}
}

func (f *fixture) idb() map[int32]*assets.InfoTable {
	m := map[int32]*assets.InfoTable{}
	for i, it := range f.res.IDB {
		m[int32(i)] = it
	}
	return m
}

// world starts the two-human network mission with the scripts bound.
func (f *fixture) world(t *testing.T) *sim.World {
	t.Helper()
	w, err := sim.StartMission(sim.MissionOptions{
		Campaign: 4, Mission: *f.ms, LocalFaction: 1, Humans: []int32{0, 1}, Network: true, MapSize: 7,
		Seed: 4242, ClusterSeed: 77, ResourceDensity: 1, TechLevel: 2, WealthLevel: 2,
		Tiles: f.tiles, ODB: f.res.ODB, IDB: f.idb(), Weapons: f.res.WDB, Texts: f.res.Labels,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.OnMessage = func(sim.Message) {}
	f.bind(t, w, nil)
	return w
}

func (f *fixture) bind(t *testing.T, w *sim.World, state []byte) *Host {
	t.Helper()
	h, err := f.prog.NewHost(w, state)
	if err != nil {
		t.Fatal(err)
	}
	w.SetScripts(h)
	return h
}

func (f *fixture) env() sim.SnapshotEnv {
	return sim.SnapshotEnv{Tiles: f.tiles, ODB: f.res.ODB, IDB: f.idb(), Weapons: f.res.WDB, Texts: f.res.Labels, Mission: f.ms}
}

// foundCities orders each human's City founder (slot 10) to found near
// its cell.
func foundCities(t *testing.T, w *sim.World) {
	t.Helper()
	for _, p := range []int32{0, 1} {
		ok := false
		for _, e := range w.ScriptEntities(0, p, int(p), 10) {
			for d := 0; d < 12 && !ok; d++ {
				for dx := -d; dx <= d && !ok; dx++ {
					for dy := -d; dy <= d && !ok; dy++ {
						ok = w.Apply(sim.Command{Op: sim.CmdFoundCity, Player: p, IDs: []uint16{e.ID}, Args: []int32{int32(e.X + dx), int32(e.Y + dy)}}) > 0
					}
				}
			}
			break
		}
		if !ok {
			t.Fatalf("player %d founded no city", p)
		}
	}
}

func storeOf(t *testing.T, h *Host) map[string]any {
	t.Helper()
	var st map[string]struct {
		Store map[string]any `json:"store"`
	}
	if err := json.Unmarshal(h.State(), &st); err != nil {
		t.Fatalf("state %s: %v", h.State(), err)
	}
	return st["t"].Store
}

func captureLog(t *testing.T) *[]string {
	var lines []string
	old := logf
	var mu sync.Mutex
	logf = func(format string, a ...any) {
		mu.Lock()
		lines = append(lines, fmt.Sprintf(format, a...))
		mu.Unlock()
	}
	t.Cleanup(func() { logf = old })
	return &lines
}

const hooksScript = `
def count(key):
    s = store()
    s[key] = s.get(key, 0) + 1

def founded(ev):
    count("founded")
    c = city(ev.player, ev.city)
    obj = units(ev.player)[0].object
    for d in range(1, 8):
        id = spawn_unit(ev.player, ev.city, obj, c.x + d, c.y + d)
        if id != None:
            store()["spawned_%d" % ev.player] = id
            break
    give_gold(ev.player, 100)
    store()["stock_%d" % ev.player] = give_stock(ev.player, ev.city, "wood", 7)
    message(ev.player, "hello", at = c, sound = "ding")
    # Text and sounds are not in the digest: a missing one is no error.
    store()["missing_%d" % ev.player] = message(ev.player, "nope", sound = "nope")

def created(ev):
    count("created")

def killed(ev):
    count("killed")
    store()["killed_by"] = ev.by

def ticked(ev):
    count("ticks")
    if ev.tick == 20:
        damage(store()["spawned_0"], 9999)
    if ev.tick == 40:
        store()["win"] = True
        store()["pi"] = 3.25

def check(player):
    if player == 0 and store().get("win"):
        return "won"
    return None

on("city_founded", founded)
on("unit_created", created)
on("unit_killed", killed)
every(10, ticked)
mission_check(check)
`

// TestScriptHooksFire: events reach their handlers in order, actions
// change the world, the mission check ends the mission.
func TestScriptHooksFire(t *testing.T) {
	f := newFixture(t, map[string]string{"main.star": hooksScript})
	w := f.world(t)
	h := w.Scripts().(*Host)
	var msgs []sim.Message
	w.OnMessage = func(m sim.Message) { msgs = append(msgs, m) }
	gold := map[int32]int32{}
	for _, p := range []int32{0, 1} {
		sp, _ := w.ScriptPlayerOf(p)
		gold[p] = sp.Gold
	}
	foundCities(t, w)
	st := storeOf(t, h)
	if st["founded"] != 2.0 || st["created"] != 2.0 {
		t.Fatalf("after founding: store %v", st)
	}
	for _, p := range []int32{0, 1} {
		sp, _ := w.ScriptPlayerOf(p)
		if sp.Gold != gold[p]+100 {
			t.Errorf("player %d gold %d, want %d", p, sp.Gold, gold[p]+100)
		}
		// The deposit is capped by the storage (0 before the Town hall).
		if st[fmt.Sprintf("stock_%d", p)] != true {
			t.Errorf("player %d: give_stock refused", p)
		}
	}
	text, missing := 0, 0
	for _, m := range msgs {
		switch {
		case !m.Script:
		case string(m.Text) == "Hello from a script" && m.Sound == pack.CustomSoundBase:
			text++
		case m.Text == nil && m.Sound == 0:
			missing++
		default:
			t.Errorf("script message %+v", m)
		}
	}
	if text != 2 || missing != 2 { // both humans have a sink
		t.Errorf("%d script messages, %d without text, among %d", text, missing, len(msgs))
	}
	if st["missing_0"] != true || st["missing_1"] != true {
		t.Errorf("a message without text or sound refused: %v", st)
	}
	var ended []int
	w.OnMissionEnd = func(p int32, r int) {
		if p == 0 {
			ended = append(ended, r)
		}
	}
	for w.Tick() < 120 {
		w.Step()
	}
	st = storeOf(t, h)
	if st["ticks"] != 12.0 || st["killed"] != 1.0 || st["killed_by"] != nil || st["pi"] != 3.25 {
		t.Fatalf("after 120 ticks: store %v", st)
	}
	if _, ok := w.ScriptEntityOf(uint16(st["spawned_0"].(float64))); ok {
		if e, _ := w.ScriptEntityOf(uint16(st["spawned_0"].(float64))); e.Active {
			t.Error("the damaged unit lives")
		}
	}
	if len(ended) != 1 || ended[0] != sim.MissionWon {
		t.Fatalf("mission ends %v, want one win", ended)
	}
}

const randScript = `
def ticked(ev):
    s = store()
    s["r"] = s.get("r", 0) * 31 + rand(1000)
    s["r"] = s["r"] % 1000000007
    s["f"] = s.get("f", 0.5) * 1.0001 + rand(7) / 3.0
    ids = [u.id for u in units(0)]
    if ids and ev.tick % 50 == 0:
        u = entity(ids[rand(len(ids))])
        move([u], u.x + rand(5) - 2, u.y + rand(5) - 2)

every(5, ticked)
`

// TestScriptDeterminism: two Worlds with the same scripts stay equal, and
// a snapshot reload keeps the script state.
func TestScriptDeterminism(t *testing.T) {
	f := newFixture(t, map[string]string{"main.star": randScript})
	a, b := f.world(t), f.world(t)
	foundCities(t, a)
	foundCities(t, b)
	for a.Tick() < 400 {
		a.Step()
		b.Step()
	}
	ha, _ := a.StateHash()
	hb, _ := b.StateHash()
	if ha != hb {
		t.Fatal("equal worlds with scripts hash differently")
	}
	snap, err := a.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	// A snapshot is a save, not a lossless World, so every peer reloads
	// it: two reloads must go on alike.
	var peers [2]*sim.World
	for i := range peers {
		c, err := sim.LoadSnapshot(snap, f.env())
		if err != nil {
			t.Fatal(err)
		}
		c.OnMessage = func(sim.Message) {}
		if c.PendingScriptState() == nil {
			t.Fatal("snapshot carries no script state")
		}
		f.bind(t, c, c.PendingScriptState())
		if string(c.Scripts().State()) != string(a.Scripts().State()) {
			t.Fatalf("reloaded state\n%s\nwant\n%s", c.Scripts().State(), a.Scripts().State())
		}
		peers[i] = c
	}
	c, d := peers[0], peers[1]
	for c.Tick() < 800 {
		c.Step()
		d.Step()
	}
	hc, _ := c.StateHash()
	hd, _ := d.StateHash()
	if hc != hd {
		t.Fatal("reloaded worlds diverged")
	}
	// The script state is part of the hash.
	a.Scripts().(*Host).rngs["t"].next()
	if h2, _ := a.StateHash(); h2 == ha {
		t.Fatal("generator state is not hashed")
	}
}

// TestScriptStateCanonical: the state survives JSON reloads with its
// types, bad store values are dropped.
func TestScriptStateCanonical(t *testing.T) {
	lines := captureLog(t)
	f := newFixture(t, map[string]string{"main.star": `
def ticked(ev):
    s = store()
    s["i"] = 3
    s["f"] = 3.0
    s["big"] = 1e300
    s["l"] = [1, 2.5, "x", None, True, {"b": 1, "a": [0.1]}]
    s["bad"] = entity
    s["inf"] = float("inf")
every(1, ticked)
`})
	w := f.world(t)
	w.Step()
	st := w.Scripts().State()
	want := `"store":{"big":1e+300,"f":3.0,"i":3,"l":[1,2.5,"x",null,true,{"a":[0.1],"b":1}]}`
	if !strings.Contains(string(st), want) {
		t.Fatalf("state %s, want it to hold %s", st, want)
	}
	h, err := f.prog.NewHost(w, st)
	if err != nil {
		t.Fatal(err)
	}
	if string(h.State()) != string(st) {
		t.Fatalf("reload changes the state:\n%s\n%s", h.State(), st)
	}
	dropped := 0
	for _, l := range *lines {
		if strings.Contains(l, "dropped") {
			dropped++
		}
	}
	if dropped != 2 {
		t.Fatalf("log %q, want two drops", *lines)
	}
}

// TestScriptLimits: a runaway handler stops at its budget, logs once and
// the game goes on; load-time rules refuse the pack set.
func TestScriptLimits(t *testing.T) {
	lines := captureLog(t)
	f := newFixture(t, map[string]string{"main.star": `
def spin(ev):
    store()["before"] = True
    while True:
        pass
every(1, spin)
`})
	w := f.world(t)
	for w.Tick() < 3 {
		w.Step()
	}
	n := 0
	for _, l := range *lines {
		if strings.Contains(l, "too many steps") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("log %q, want one step-budget error", *lines)
	}
	if storeOf(t, w.Scripts().(*Host))["before"] != true {
		t.Fatal("effects before the error are lost")
	}

	for name, tc := range map[string]struct{ src, want string }{
		"action at load":   {"give_gold(0, 1)\n", "not at load time"},
		"store at load":    {"store()\n", "not at load time"},
		"unknown event":    {"on(\"unit_dances\", print)\n", "unknown event"},
		"unknown object":   {"def f(ev): pass\non(\"unit_created\", f, object = \"amazons.dragon\")\n", "unknown object"},
		"object on tick":   {"def f(ev): pass\non(\"research_done\", f, object = \"amazons.archer\")\n", "no entity"},
		"recursion":        {"def f(n): return f(n)\nf(1)\n", "called recursively"},
		"load other pack":  {"load(\"other.star\", \"x\")\n", "no such file"},
		"frozen globals":   {"x = []\ndef f(ev): x.append(1)\non(\"unit_created\", f)\nx.append(2)\n", ""},
		"syntax":           {"def f(:\n", "main.star:1"},
		"top-level budget": {"while True:\n    pass\n", "too many steps"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writePack(t, root, "t", map[string]string{"scripts/main.star": tc.src})
			res, err := applyPacks(t, root, "t")
			if err != nil {
				t.Fatal(err)
			}
			_, err = Load(res)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load: %v, want %q", err, tc.want)
			}
		})
	}
}

// TestScriptRefusals: actions refuse quietly what the sim refuses, and
// wrong types are errors; mission checks cannot act.
func TestScriptRefusals(t *testing.T) {
	lines := captureLog(t)
	f := newFixture(t, map[string]string{"main.star": `
def ticked(ev):
    s = store()
    s["gold9"] = give_gold(9, 1)
    s["spawn_foreign"] = spawn_unit(0, None, "pimmons.transporter", 3, 3)
    s["dmg_missing"] = damage(65000, 5)
    s["stock_nocity"] = give_stock(0, 99, "wood", 1)
    s["move_none"] = move([65000], 1, 1)
    damage(1, 2.5)

def check(player):
    give_gold(player, 1)

every(1, ticked)
mission_check(check)
`})
	w := f.world(t)
	for w.Tick() < 60 {
		w.Step()
	}
	st := storeOf(t, w.Scripts().(*Host))
	for _, k := range []string{"gold9", "spawn_foreign", "dmg_missing", "stock_nocity", "move_none"} {
		if v, ok := st[k]; !ok || v != nil {
			t.Errorf("%s = %v, want None", k, v)
		}
	}
	joined := strings.Join(*lines, "\n")
	for _, want := range []string{"n must be an int, not float", "not in a mission check"} {
		if !strings.Contains(joined, want) {
			t.Errorf("log lacks %q:\n%s", want, joined)
		}
	}
}

// TestScriptsPerWorld: one Program serves several Worlds, each with its
// own store (the network tests run all peers in one process).
func TestScriptsPerWorld(t *testing.T) {
	f := newFixture(t, map[string]string{"main.star": `
def ticked(ev):
    store()["n"] = store().get("n", 0) + 1
every(1, ticked)
`})
	a, b := f.world(t), f.world(t)
	for a.Tick() < 10 {
		a.Step()
	}
	b.Step()
	if storeOf(t, a.Scripts().(*Host))["n"] != 10.0 || storeOf(t, b.Scripts().(*Host))["n"] != 1.0 {
		t.Fatalf("stores %s / %s", a.Scripts().State(), b.Scripts().State())
	}
}

// crossArchScript exercises what differs between architectures if
// anything does: float arithmetic, int/float conversion, dict and set
// order, hash(), string formatting and the generator.
const crossArchScript = `
def ticked(ev):
    s = store()
    x = s.get("x", 1.0)
    for i in range(200):
        x = (x * 1.000173 + i / 7.0) % 1000.0
        x = x - int(x / 3.0) * 0.5
    d = {}
    for i in range(50):
        d["k%d" % ((i * 37) % 50)] = rand(1 << 30)
    s["x"] = x
    s["order"] = list(d.keys())[:5]
    s["set"] = list(set([rand(100) for _ in range(30)]))[:5]
    s["hash"] = hash("open nations %d" % ev.tick)
    s["fmt"] = "%r %s" % (x, x / 3.0)

every(7, ticked)
`

// TestScriptCrossArch writes or checks the hash trace of a scripted run:
// SCRIPT_TRACE_WRITE=file on amd64, SCRIPT_TRACE_CHECK=file under
// qemu-aarch64 (as TestLockstepCrossArch):
//
//	SCRIPT_TRACE_WRITE=/tmp/strace go test ./internal/script -run TestScriptCrossArch
//	GOARCH=arm64 go test -c -o /tmp/script.arm64 ./internal/script
//	(cd internal/script && SCRIPT_TRACE_CHECK=/tmp/strace qemu-aarch64 /tmp/script.arm64 -test.run TestScriptCrossArch)
func TestScriptCrossArch(t *testing.T) {
	write, check := os.Getenv("SCRIPT_TRACE_WRITE"), os.Getenv("SCRIPT_TRACE_CHECK")
	if write == "" && check == "" {
		t.Skip("set SCRIPT_TRACE_WRITE or SCRIPT_TRACE_CHECK")
	}
	f := newFixture(t, map[string]string{"main.star": crossArchScript, "rand.star": randScript})
	w := f.world(t)
	foundCities(t, w)
	var trace []string
	for w.Tick() < 2000 {
		w.Step()
		if w.Tick()%100 == 0 {
			h, err := w.StateHash()
			if err != nil {
				t.Fatal(err)
			}
			trace = append(trace, hex.EncodeToString(h[:]))
		}
	}
	if write != "" {
		if err := os.WriteFile(write, []byte(strings.Join(trace, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	fh, err := os.Open(check)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	for i := 0; sc.Scan(); i++ {
		if i >= len(trace) || sc.Text() != trace[i] {
			t.Fatalf("window %d differs (state %s)", i, w.Scripts().State())
		}
	}
}

// TestExampleScripts runs the example pack's script: a Heavy archer
// spawned hurt heals on the recover tick.
func TestExampleScripts(t *testing.T) {
	_, dir := installTables(t)
	root := filepath.Join(testdata.Root(), "docs", "examples", "packs")
	res, err := applyPacks(t, root, "heavy_archers")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := Load(res)
	if err != nil || prog == nil {
		t.Fatalf("Load: %v", err)
	}
	if string(res.Messages["heavy_archers"]["heavy_archer_ready"]) == "" {
		t.Fatal("no message text")
	}
	f := newFixture(t, nil)
	f.res, f.prog, f.data = res, prog, dir
	w := f.world(t)
	foundCities(t, w)
	layer, slot, _ := res.Names().ObjectByID("heavy_archers.heavy_archer")
	var id uint16
	for d := 1; d < 10 && id == 0; d++ {
		sp, _ := w.ScriptPlayerOf(0)
		c, _ := w.ScriptCityOf(0, sp.Cities[0])
		id, _ = w.ScriptSpawnUnit(0, c.ID, slot, int(c.X)+d, int(c.Y)+d)
	}
	if id == 0 || layer != 0 {
		t.Fatal("no Heavy archer spawned")
	}
	w.ScriptDamage(id, 20)
	before, _ := w.ScriptEntityOf(id)
	for w.Tick() < 551 {
		w.Step()
	}
	after, _ := w.ScriptEntityOf(id)
	if after.HP != before.HP+5 {
		t.Fatalf("HP %d -> %d, want +5", before.HP, after.HP)
	}
}

// TestRegenerationScript runs the regeneration example: a hurt unit
// regains 1 HP per pass (137 ticks) once it has lost no HP for 274 ticks,
// and a new hit stops it for that long again.
func TestRegenerationScript(t *testing.T) {
	_, dir := installTables(t)
	root := filepath.Join(testdata.Root(), "docs", "examples", "packs")
	res, err := applyPacks(t, root, "regeneration")
	if err != nil {
		t.Fatal(err)
	}
	prog, err := Load(res)
	if err != nil || prog == nil {
		t.Fatalf("Load: %v", err)
	}
	f := newFixture(t, nil)
	f.res, f.prog, f.data = res, prog, dir
	w := f.world(t)
	foundCities(t, w)
	var id uint16
	for d := 1; d < 10 && id == 0; d++ {
		sp, _ := w.ScriptPlayerOf(0)
		c, _ := w.ScriptCityOf(0, sp.Cities[0])
		id, _ = w.ScriptSpawnUnit(0, c.ID, 29, int(c.X)+d, int(c.Y)+d) // an Archer
	}
	if id == 0 {
		t.Fatal("no unit spawned")
	}
	hp := func() int32 { e, _ := w.ScriptEntityOf(id); return e.HP }
	run := func(to int64) {
		for w.Tick() < to {
			w.Step()
		}
	}
	w.ScriptDamage(id, 30)
	hurt := hp()
	// Passes at 137, 274, 411, ...: the hit before 137 is seen at 137,
	// so the first heal comes at 411 (137 + 274).
	run(410)
	if hp() != hurt {
		t.Fatalf("healed while in battle: %d -> %d", hurt, hp())
	}
	run(411)
	if hp() != hurt+1 {
		t.Fatalf("HP %d at the first calm pass, want %d", hp(), hurt+1)
	}
	run(548)
	if hp() != hurt+2 {
		t.Fatalf("HP %d at the next pass, want %d", hp(), hurt+2)
	}
	w.ScriptDamage(id, 10) // hit again: 274 ticks of calm from the pass that sees it
	hit := hp()
	run(685 + 273)
	if hp() != hit {
		t.Fatalf("healed %d -> %d right after a hit", hit, hp())
	}
	run(685 + 274)
	if hp() != hit+1 {
		t.Fatalf("HP %d after the calm, want %d", hp(), hit+1)
	}
}

// TestScriptBuildingFields: API level 2's building fields (state, workers,
// occupants, resident) and their unit values.
func TestScriptBuildingFields(t *testing.T) {
	f := newFixture(t, map[string]string{"main.star": `
def founded(ev):
    for b in buildings(ev.player):
        store()["b_%d" % ev.player] = [b.kind, b.state, b.workers, list(b.occupants), b.resident]
    u = units(ev.player)[0]
    store()["u_%d" % ev.player] = [u.kind, u.state, u.workers, list(u.occupants), u.resident]

on("city_founded", founded)
`})
	w := f.world(t)
	h := w.Scripts().(*Host)
	foundCities(t, w)
	st := storeOf(t, h)
	for _, p := range []int{0, 1} {
		// The founding's Town hall is a site with nobody inside.
		if got := fmt.Sprint(st[fmt.Sprintf("b_%d", p)]); got != "[building site 0 [] <nil>]" {
			t.Errorf("player %d building %s", p, got)
		}
		if got := fmt.Sprint(st[fmt.Sprintf("u_%d", p)]); got != "[unit <nil> 0 [] <nil>]" {
			t.Errorf("player %d unit %s", p, got)
		}
	}
}
