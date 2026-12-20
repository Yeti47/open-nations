package pack

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

// testBase is a small synthetic table set (no game files).
func testBase() Tables {
	var t Tables
	t.ODB = assets.NewODB([]assets.ODBObject{
		{Layer: 0, Slot: 29, Kind: kindUnit, MaxHP: 50, Radius: 6, Weapon: 3, ProducerSlot: 39,
			ResearchID: -1, StepCost: [4]int{3, 4, 5, 6}, SoundFrame: 2, Name: "Archer"},
		{Layer: 0, Slot: 39, Kind: kindBuilding, Rows: 2, Cols: 2, DoorDX: 1, DoorDY: 0, MaxHP: 200,
			Radius: 4, ResearchID: 12, ProducerSlot: -1, Name: "Barracks"},
		{Layer: 0, Slot: 40, Kind: kindBuilding, Rows: 3, Cols: 2, DoorDX: 1, MaxHP: 300, Radius: 8,
			ResearchID: -1, ProducerSlot: -1, Name: "Town hall"},
		{Layer: 1, Slot: 39, Kind: kindBuilding, Rows: 2, Cols: 2, DoorDX: 1, MaxHP: 200, Name: "Barracks"},
		{Layer: ResourceLayer, Slot: 1, Kind: kindResource, Upkeep: 2, Name: "Wood"},
		{Layer: ResourceLayer, Slot: 3, Kind: kindResource, Upkeep: 4, Name: "Iron"},
		{Layer: EffectLayer, Slot: 4, Kind: kindResource, Name: "Arrow"},
	})
	for f := range t.IDB {
		var recs []assets.InfoRecord
		for id := uint32(0); id < 30; id++ {
			recs = append(recs, assets.InfoRecord{ID: id, Cost: 10, Prerequisites: [3]int32{-1, -1, -1}, Name: researchNames[f][id]})
		}
		t.IDB[f] = assets.NewInfoTable(recs)
	}
	t.WDB = &assets.WDB{Weapons: map[int32]*assets.Weapon{
		3:  {ID: 3, Class: assets.WeaponRanged, Projectile: 4, DamageMin: 20, DamageMax: 30, Range: 6, Speed: 800, Reload: 40, HitChance: 80},
		5:  {ID: 5, Class: assets.WeaponMelee, Projectile: -1, DamageMin: 10, DamageMax: 15, Reload: 30, HitChance: 90},
		20: {ID: 20, Class: assets.WeaponHeal, Projectile: -1, DamageMin: 5, DamageMax: 10, Reload: 30, HitChance: 100},
	}}
	t.Labels = (*assets.TextTable)(nil).With(map[uint32]string{75: "Back", 142: "Amazonia", 143: "Amazonopolis"})
	t.Mentor = (*assets.TextTable)(nil).With(map[uint32]string{0: "", 12: "We need wood."})
	return t
}

// writePack creates root/id with a manifest and the given files.
func writePack(t *testing.T, root, id string, manifest string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, id)
	if manifest == "" {
		manifest = "id: " + id + "\nname: Test " + id + "\nversion: 1.0\nformat: 1\n"
	}
	files["pack.yaml"] = manifest
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func applyIDs(t *testing.T, root string, ids ...string) (*Result, error) {
	t.Helper()
	packs, err := Select(Discover(root), ids)
	if err != nil {
		return nil, err
	}
	return Apply(testBase(), packs, "en")
}

func mustApply(t *testing.T, root string, ids ...string) *Result {
	t.Helper()
	r, err := applyIDs(t, root, ids...)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return r
}

func wantErr(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %q", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q lacks %q", err, p)
		}
	}
}

func TestNoPacksUnchanged(t *testing.T) {
	base := testBase()
	r, err := Apply(base, nil, "en")
	if err != nil {
		t.Fatal(err)
	}
	if r.Digest != "" || r.ODB != base.ODB || r.WDB != base.WDB || r.IDB != base.IDB ||
		r.Labels != base.Labels || r.Mentor != base.Mentor {
		t.Fatalf("no packs changed the tables or digest %q", r.Digest)
	}
}

func TestOverrideObjectsWeaponsResearch(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "tweak", "", map[string]string{
		"objects/units.yaml": `
override:
  amazons.archer:
    max_hp: 120
    costs: {wood: 2, iron: 1}
    gold: 40
    weapon: weapon.short_sword
    research: research.amazons.metallurgy
    step_cost: [2, 3, 4, 5]
  {layer: 0, slot: 39}:
    gold: 12
    door: [0, 1]
  wood: {gold: 3}
`,
		"weapons.yaml": `
override:
  weapon.battle_bow: {damage: [30, 45], range: 7, reload: 50, hit_chance: 85, projectile: none}
`,
		"research.yaml": `
override:
  research.amazons.metallurgy:
    cost: 80
    prerequisites: [research.amazons.barracks, {research: 3, faction: amazons}]
`,
	})
	r := mustApply(t, root, "tweak")
	a, _ := r.ODB.At(0, 29)
	if a.MaxHP != 120 || a.Costs[1] != 2 || a.Costs[3] != 1 || a.Upkeep != 40 || a.Weapon != 5 ||
		a.ResearchID != 15 || a.StepCost != [4]int{2, 3, 4, 5} || a.Radius != 6 {
		t.Errorf("archer = %+v", a)
	}
	b, _ := r.ODB.At(0, 39)
	if b.Upkeep != 12 || b.DoorDX != 0 || b.DoorDY != 1 {
		t.Errorf("barracks = %+v", b)
	}
	if w, _ := r.ODB.At(ResourceLayer, 1); w.Upkeep != 3 {
		t.Errorf("wood price %d", w.Upkeep)
	}
	if w := r.WDB.Weapon(3); w.DamageMin != 30 || w.DamageMax != 45 || w.Range != 7 || w.Reload != 50 ||
		w.HitChance != 85 || w.Projectile != -1 || w.Speed != 800 {
		t.Errorf("battle bow = %+v", w)
	}
	if testBase().WDB.Weapon(3).DamageMin != 20 {
		t.Error("base changed")
	}
	m, _ := r.IDB[0].At(15)
	if m.Cost != 80 || m.Prerequisites != [3]int32{12, 3, -1} {
		t.Errorf("metallurgy = %+v", m)
	}
	if r.Digest == "" || len(r.Digest) != 64 {
		t.Errorf("digest %q", r.Digest)
	}
}

func TestLaterPackWinsFieldByField(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "a", "", map[string]string{"objects/o.yaml": "override:\n  amazons.archer: {max_hp: 100, sight: 7}\n"})
	writePack(t, root, "b", "", map[string]string{"objects/o.yaml": "override:\n  amazons.archer: {max_hp: 200}\n"})
	ab := mustApply(t, root, "a", "b")
	if o, _ := ab.ODB.At(0, 29); o.MaxHP != 200 || o.Radius != 7 {
		t.Errorf("a,b archer = %+v", o)
	}
	ba := mustApply(t, root, "b", "a")
	if o, _ := ba.ODB.At(0, 29); o.MaxHP != 100 || o.Radius != 7 {
		t.Errorf("b,a archer = %+v", o)
	}
	if ab.Digest == ba.Digest {
		t.Error("reordering packs kept the digest")
	}
	if again := mustApply(t, root, "a", "b"); again.Digest != ab.Digest {
		t.Error("the same set gave another digest")
	}
	// A later pack can fix an earlier pack's out-of-range value.
	writePack(t, root, "bad", "", map[string]string{"objects/o.yaml": "override:\n  amazons.archer: {max_hp: 0}\n"})
	if _, err := applyIDs(t, root, "bad", "b"); err != nil {
		t.Errorf("fixed set refused: %v", err)
	}
	_, err := applyIDs(t, root, "b", "bad")
	wantErr(t, err, "bad/objects/o.yaml:2", "max_hp 0 is outside 1..100000")
}

func TestFilesInLexicalOrder(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "p", "", map[string]string{
		"objects/b.yaml": "override:\n  amazons.archer: {max_hp: 2}\n",
		"objects/a.yaml": "override:\n  amazons.archer: {max_hp: 1}\n",
	})
	if o, _ := mustApply(t, root, "p").ODB.At(0, 29); o.MaxHP != 2 {
		t.Errorf("max_hp %d, want b.yaml's 2", o.MaxHP)
	}
}

func TestTextOnlyPackHasEmptyDigest(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "words", "", map[string]string{
		"text/en.yaml": `
objects:
  amazons.archer: {name: Bowwoman}
research:
  research.amazons.metallurgy: {name: Smithing, description: "Hot iron – hard blades."}
labels: {75: Zurück}
mentor: {12: "Wood, please!"}
`,
		"text/de.yaml": "labels: {75: Zurück!}\n",
	})
	r := mustApply(t, root, "words")
	if r.Digest != "" {
		t.Errorf("text-only digest %q", r.Digest)
	}
	if o, _ := r.ODB.At(0, 29); o.Name != "Bowwoman" {
		t.Errorf("name %q", o.Name)
	}
	if m, _ := r.IDB[0].At(15); m.Name != "Smithing" || m.Description != "Hot iron \x96 hard blades." {
		t.Errorf("research text %q / %q", m.Name, m.Description)
	}
	if s, _ := r.Labels.Text(75); s != "Zur\xfcck" {
		t.Errorf("label %q", s)
	}
	if s, _ := r.Mentor.Text(12); s != "Wood, please!" {
		t.Errorf("mentor %q", s)
	}
	packs, _ := Select(Discover(root), []string{"words"})
	de, err := Apply(testBase(), packs, "de")
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := de.Labels.Text(75); s != "Zur\xfcck!" {
		t.Errorf("de label %q", s)
	}
	if o, _ := de.ODB.At(0, 29); o.Name != "Archer" {
		t.Errorf("de took en text: %q", o.Name)
	}
}

func TestCityNameJoinsDigest(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "names", "", map[string]string{"text/en.yaml": "labels: {142: Themiscyra}\n"})
	if mustApply(t, root, "names").Digest == "" {
		t.Error("a city name override left the digest empty")
	}
}

func TestDecoderRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, file, body string
		want             []string
	}{
		{"unknown key", "objects/o.yaml", "override:\n  amazons.archer:\n    hp: 3\n", []string{"p/objects/o.yaml:3", `unknown key "hp"`}},
		{"unknown top", "weapons.yaml", "overide: {}\n", []string{"p/weapons.yaml:1", `unknown key "overide"`}},
		{"wrong type", "objects/o.yaml", "override:\n  amazons.archer: {max_hp: lots}\n", []string{"o.yaml:2", "expected an integer"}},
		{"float", "objects/o.yaml", "override:\n  amazons.archer: {max_hp: 1.5}\n", []string{"expected an integer"}},
		{"range", "objects/o.yaml", "override:\n  amazons.archer:\n    sight: 99\n", []string{"o.yaml:3", "sight 99 is outside 0..32"}},
		{"unknown object", "objects/o.yaml", "override:\n  amazons.dragon: {max_hp: 3}\n", []string{"o.yaml:2", `unknown object "amazons.dragon"`}},
		{"kind field", "objects/o.yaml", "override:\n  amazons.barracks: {step_cost: [3, 3, 3, 3]}\n", []string{"step_cost is not a field of a building"}},
		{"melee building weapon", "objects/o.yaml", "override:\n  amazons.barracks: {weapon: weapon.short_sword}\n", []string{"o.yaml:2", "a building's weapon must be ranged"}},
		{"heal building weapon", "objects/o.yaml", "override:\n  amazons.barracks: {weapon: weapon.heal}\n", []string{"a building's weapon must be ranged"}},
		{"producer faction", "objects/o.yaml", "override:\n  amazons.archer: {producer: pimmons.barracks}\n", []string{"not a building of the same faction"}},
		{"research faction", "objects/o.yaml", "override:\n  amazons.archer: {research: research.sajiki.harak}\n", []string{"not of the object's faction"}},
		{"door inside", "objects/o.yaml", "override:\n  amazons.barracks: {door: [-1, 0]}\n", []string{"inside the 2x2 footprint"}},
		{"art missing", "objects/o.yaml", "override:\n  amazons.archer: {art: a.yaml}\n", []string{"p/a.yaml", "no such file"}},
		{"art outside", "objects/o.yaml", "override:\n  amazons.archer: {art: ../a.yaml}\n", []string{"o.yaml:2", "leaves the pack"}},
		{"art resource", "objects/o.yaml", "override:\n  wood: {art: a.yaml}\n", []string{"art is not a field of a resource"}},
		{"sound id", "objects/o.yaml", "override:\n  amazons.archer: {sound: 70}\n", []string{"o.yaml:2", "sound 70 is not an original effect"}},
		{"sound missing", "objects/o.yaml", "override:\n  amazons.archer: {sound: s.wav}\n", []string{"s.wav", "no such file"}},
		{"sound replace id", "sound/sounds.yaml", "replace: {70: s.wav}\n", []string{"sounds.yaml:1", "sound 70 is not an original effect"}},
		{"footprint", "objects/o.yaml", "override:\n  amazons.barracks: {footprint: [3, 3]}\n", []string{"footprint of an original building cannot change"}},
		{"new no name", "objects/o.yaml", "new:\n  x: {extends: amazons.archer}\n", []string{"o.yaml:2", "p.x has no name"}},
		{"new no extends", "objects/o.yaml", "new:\n  x: {max_hp: 3}\n", []string{"p.x: extends is required"}},
		{"new extends resource", "objects/o.yaml", "new:\n  x: {extends: wood}\n", []string{"only units and buildings"}},
		{"new extends later", "objects/o.yaml", "new:\n  x: {extends: p.y}\n  y: {extends: amazons.archer}\n", []string{`unknown object "p.y"`}},
		{"new bad name", "objects/o.yaml", "new:\n  X-1: {extends: amazons.archer}\n", []string{"must match"}},
		{"new footprint", "objects/o.yaml", "new:\n  x: {extends: amazons.barracks, footprint: [5, 1]}\n", []string{"footprint 5 is outside 1..4"}},
		{"new extends on override", "objects/o.yaml", "override:\n  amazons.archer: {extends: amazons.archer}\n", []string{"extends is only given for new objects"}},
		{"new research cost", "research.yaml", "new:\n  r: {faction: amazons}\n", []string{"cost is required"}},
		{"new research faction", "research.yaml", "new:\n  r: {cost: 3}\n", []string{"faction is required"}},
		{"new research tech", "research.yaml", "new:\n  r: {faction: sajiki, cost: 3, tech: 40}\n", []string{"tech 40 is outside 0..30"}},
		{"new weapon range", "weapons.yaml", "new:\n  w: {extends: weapon.short_sword, range: 4}\n", []string{"melee (0) and ranged"}},
		{"duplicate key", "objects/o.yaml", "override:\n  amazons.archer: {max_hp: 3, max_hp: 4}\n", []string{`key "max_hp" given twice`}},
		{"two documents", "weapons.yaml", "override: {}\n---\noverride: {}\n", []string{"weapons.yaml:2", "one document"}},
		{"heal min", "weapons.yaml", "override:\n  weapon.heal: {damage: [10, 10]}\n", []string{"heal needs damage min below max"}},
		{"melee range", "weapons.yaml", "override:\n  weapon.short_sword: {range: 3}\n", []string{"melee (0) and ranged"}},
		{"cost 0", "research.yaml", "override:\n  research.amazons.law: {cost: 0}\n", []string{"cost 0 is outside 1..9999"}},
		{"cycle", "research.yaml", "override:\n  research.amazons.law: {prerequisites: [research.amazons.script]}\n  research.amazons.script: {prerequisites: [research.amazons.law]}\n", []string{"cycle"}},
		{"prereq faction", "research.yaml", "override:\n  research.amazons.law: {prerequisites: [research.pimmons.law]}\n", []string{"is not of amazons"}},
		{"cp1252", "text/en.yaml", "labels: {75: \"日本\"}\n", []string{"text/en.yaml:1", "Windows-1252"}},
		{"long name", "text/en.yaml", "objects:\n  amazons.archer: {name: " + strings.Repeat("x", 64) + "}\n", []string{"64 bytes, at most 63"}},
		{"unknown label", "text/en.yaml", "labels: {99999: x}\n", []string{"labels has no text 99999"}},
		{"message", "objects/o.yaml", "override:\n  amazons.archer: {message: 77}\n", []string{"not a Mentor.tdb id"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writePack(t, root, "p", "", map[string]string{tc.file: tc.body})
			_, err := applyIDs(t, root, "p")
			wantErr(t, err, tc.want...)
		})
	}
}

func TestJSONAndAnchorsAccepted(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "p", "", map[string]string{
		"weapons.json": `{"override": {"weapon.battle_bow": {"reload": 60}}}`,
		"objects/o.yaml": `
base: &tough {max_hp: 500, sight: 9}
override:
  amazons.archer: {<<: *tough, sight: 10}
`,
	})
	_, err := applyIDs(t, root, "p")
	wantErr(t, err, `unknown key "base"`)
	writePack(t, root, "q", "", map[string]string{
		"weapons.json": `{"override": {"weapon.battle_bow": {"reload": 60}}}`,
		"objects/o.yaml": `
override:
  amazons.archer: &a {max_hp: 500, sight: 9}
  amazons.town_hall: {<<: *a, sight: 10}
`,
	})
	r := mustApply(t, root, "q")
	if w := r.WDB.Weapon(3); w.Reload != 60 {
		t.Errorf("json reload %d", w.Reload)
	}
	if o, _ := r.ODB.At(0, 40); o.MaxHP != 500 || o.Radius != 10 {
		t.Errorf("merged town hall %+v", o)
	}
}

func TestManifestAndSelect(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "base_pack", "", map[string]string{})
	writePack(t, root, "addon", "id: addon\nname: Add-on\nformat: 1\ndepends: [base_pack]\nconflicts: [rival]\n", map[string]string{})
	writePack(t, root, "rival", "", map[string]string{})
	writePack(t, root, "future", "id: future\nname: F\nformat: 2\n", map[string]string{})
	writePack(t, root, "wrongdir", "id: other\nname: W\nformat: 1\n", map[string]string{})
	writePack(t, root, "typo", "id: typo\nname: T\nformat: 1\nauthor: me\n", map[string]string{})
	if err := os.MkdirAll(filepath.Join(root, "not_a_pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	found := Discover(root)
	var ids []string
	for _, p := range found {
		ids = append(ids, p.ID)
	}
	if got := strings.Join(ids, ","); got != "addon,base_pack,future,rival,typo,wrongdir" {
		t.Errorf("found %s", got)
	}
	if _, err := Select(found, []string{"base_pack", "addon"}); err != nil {
		t.Errorf("valid set: %v", err)
	}
	_, err := Select(found, []string{"addon", "base_pack"})
	wantErr(t, err, `"addon" needs "base_pack" enabled before it`)
	_, err = Select(found, []string{"addon"})
	wantErr(t, err, `"addon" needs "base_pack"`)
	_, err = Select(found, []string{"base_pack", "addon", "rival"})
	wantErr(t, err, `"addon" conflicts with "rival"`)
	_, err = Select(found, []string{"future"})
	wantErr(t, err, "format 2 is newer")
	_, err = Select(found, []string{"wrongdir"})
	wantErr(t, err, "differs from the directory name")
	_, err = Select(found, []string{"typo"})
	wantErr(t, err, "typo/pack.yaml:4", `unknown key "author"`)
	_, err = Select(found, []string{"missing", "rival", "rival"})
	wantErr(t, err, `"missing" is not installed`, `"rival" is enabled twice`)
}

func TestSidecar(t *testing.T) {
	dir := t.TempDir()
	save := filepath.Join(dir, "SAVEGAME.003")
	if _, err := CheckSave(save, ""); err != nil {
		t.Errorf("vanilla save, no packs: %v", err)
	}
	r := &Result{Packs: []Ref{{"heavy_archers", "1.2.0"}}, Digest: strings.Repeat("ab", 32)}
	if err := WriteSidecar(save, r, nil); err != nil {
		t.Fatal(err)
	}
	if ext, err := CheckSave(save, r.Digest); err != nil || ext != nil {
		t.Errorf("same digest refused: %v %+v", err, ext)
	}
	_, err := CheckSave(save, "")
	var mm *MismatchError
	if !errors.As(err, &mm) {
		t.Fatalf("no packs: %v", err)
	}
	wantErr(t, err, "heavy_archers@1.2.0")
	// A vanilla save over the slot removes the stale sidecar.
	if err := WriteSidecar(save, &Result{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(SidecarPath(save)); !os.IsNotExist(err) {
		t.Errorf("stale sidecar kept: %v", err)
	}
	_, err = CheckSave(save, r.Digest)
	wantErr(t, err, "without content packs")
}

// TestSidecarExtension: custom slots, training, research and script
// earnings round-trip through the sidecar; data naming a missing city is refused.
func TestSidecarExtension(t *testing.T) {
	city := &assets.CityState{ID: 7}
	city.AddToSlot(9, 100) // an original slot stays in the save
	city.AddToSlot(257, 1201)
	city.AddToSlot(257, 1388)
	city.AddTraining(257, 2)
	city.Earnings = []assets.Earning{{Tick: 4000, Gold: 8}, {Tick: 4299, Gold: 12}}
	s := &assets.Savegame{Players: []assets.PlayerState{{ID: 1, Cities: []*assets.CityState{city}}}}
	*s.Players[0].ResearchRef(256) = assets.ResearchEntry{Flag: 1, Progress: 40.5}
	ext := CaptureExtension(s)
	save := filepath.Join(t.TempDir(), "SAVEGAME.004")
	r := &Result{Packs: []Ref{{"heavy", "1.0.0"}}, Digest: strings.Repeat("cd", 32),
		IDs: &IDs{Objects: map[string][2]int{"heavy.heavy_archer": {1, 257}}}}
	if err := WriteSidecar(save, r, ext); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SidecarPath(save))
	for _, want := range []string{`"1/7"`, `"257": [`, `"research"`, `"heavy.heavy_archer"`, `"earnings"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("sidecar lacks %s:\n%s", want, b)
		}
	}
	got, err := CheckSave(save, r.Digest)
	if err != nil {
		t.Fatal(err)
	}
	fresh := &assets.CityState{ID: 7}
	s2 := &assets.Savegame{Players: []assets.PlayerState{{ID: 1, Cities: []*assets.CityState{fresh}}}}
	if err := got.Apply(s2); err != nil {
		t.Fatal(err)
	}
	if l := fresh.Slot(257); len(l) != 2 || l[0] != 1201 || l[1] != 1388 || fresh.TrainingAt(257) != 2 || len(fresh.Slot(9)) != 0 {
		t.Errorf("city %+v", fresh)
	}
	if e := fresh.Earnings; len(e) != 2 || e[0] != (assets.Earning{Tick: 4000, Gold: 8}) || e[1] != (assets.Earning{Tick: 4299, Gold: 12}) {
		t.Errorf("earnings %+v", e)
	}
	if e, _ := s2.Players[0].ResearchOf(256); e.Flag != 1 || e.Progress != 40.5 {
		t.Errorf("research %+v", e)
	}
	wrong := &assets.Savegame{Players: []assets.PlayerState{{ID: 1}}}
	if err := got.Apply(wrong); err == nil || !strings.Contains(err.Error(), "no city 7") {
		t.Errorf("missing city: %v", err)
	}
}

func TestToCP1252(t *testing.T) {
	got, err := ToCP1252("€ “Ä” ß…")
	if err != nil || got != "\x80 \x93\xc4\x94 \xdf\x85" {
		t.Errorf("ToCP1252 = %q, %v", got, err)
	}
	if _, err := ToCP1252("Ω"); err == nil {
		t.Error("Ω accepted")
	}
	if DisplayText("a→b") != "a?b" {
		t.Error("DisplayText")
	}
}

func TestNormalizeName(t *testing.T) {
	for in, want := range map[string]string{"Look-out tower": "look_out_tower", "Hammers' Man": "hammers_man",
		"Alchemist's burrow": "alchemists_burrow", "Warriors' Table": "warriors_table"} {
		if got := NormalizeName(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

// TestNewRecords: a new unit with its own weapon, research and name, a
// new building with a footprint, and a clone of a clone.
func TestNewRecords(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "heavy", "", map[string]string{
		"objects/units.yaml": `
new:
  heavy_archer:
    extends: amazons.archer
    max_hp: 200
    weapon: heavy.heavy_bow
    producer: heavy.big_barracks
    research: heavy.heavy_bows
  elite_archer:
    extends: heavy.heavy_archer
    sight: 9
`,
		"objects/buildings.yaml": `
new:
  big_barracks: {extends: amazons.barracks, footprint: [3, 3], door: [1, -1]}
override:
  heavy.heavy_archer: {gold: 70}
`,
		"weapons.yaml":  "new:\n  heavy_bow: {extends: weapon.battle_bow, damage: [45, 60], speed: 900}\n",
		"research.yaml": "new:\n  heavy_bows: {faction: amazons, cost: 120, prerequisites: [research.amazons.metallurgy], tech: 25}\n",
		"text/en.yaml": `
objects:
  heavy.heavy_archer: {name: Heavy archer}
  heavy.big_barracks: {name: Big barracks}
research:
  heavy.heavy_bows: {name: Heavy bows, description: Bows for strong arms.}
`,
		"text/de.yaml": "objects:\n  heavy.elite_archer: {name: Elitebogenschützin}\n",
	})
	r := mustApply(t, root, "heavy")
	want := IDs{
		// objects/buildings.yaml sorts before objects/units.yaml.
		Objects:  map[string][2]int{"heavy.big_barracks": {0, 256}, "heavy.heavy_archer": {0, 257}, "heavy.elite_archer": {0, 258}},
		Research: map[string][2]int{"heavy.heavy_bows": {0, 256}},
		Weapons:  map[string]int32{"heavy.heavy_bow": 128},
	}
	if fmt.Sprint(*r.IDs) != fmt.Sprint(want) {
		t.Errorf("ids %+v", *r.IDs)
	}
	h, ok := r.ODB.At(0, 257)
	if !ok || !h.Custom || h.Role != 29 || h.BehavesAs() != 29 || h.MaxHP != 200 || h.Weapon != 128 ||
		h.ProducerSlot != 256 || h.ResearchID != 256 || h.Upkeep != 70 || h.Name != "Heavy archer" || h.Radius != 6 {
		t.Errorf("heavy archer %+v", h)
	}
	e, _ := r.ODB.At(0, 258)
	if e.Role != 29 || e.MaxHP != 200 || e.Radius != 9 || e.Name != "Elitebogensch\xfctzin" {
		t.Errorf("elite archer (clone of a clone, name from de) %+v", e)
	}
	b, _ := r.ODB.At(0, 256)
	if b.Role != 39 || b.Rows != 3 || b.Cols != 3 || b.DoorDX != 1 || b.DoorDY != -1 || b.Kind != kindBuilding {
		t.Errorf("big barracks %+v", b)
	}
	if a, _ := r.ODB.At(0, 29); a.Custom || a.MaxHP != 50 {
		t.Errorf("the original changed: %+v", a)
	}
	w := r.WDB.Weapon(128)
	if w == nil || !w.Custom || w.Role != 3 || w.Class != assets.WeaponRanged || w.DamageMin != 45 || w.Speed != 900 ||
		w.Range != 6 || w.Name != "heavy.heavy_bow" {
		t.Errorf("heavy bow %+v", w)
	}
	rr, ok := r.IDB[0].At(256)
	if !ok || !rr.Custom || rr.Cost != 120 || rr.Tech != 25 || rr.Prerequisites != [3]int32{15, -1, -1} || rr.Name != "Heavy bows" {
		t.Errorf("heavy bows %+v", rr)
	}
	if r.Digest == "" {
		t.Error("no digest")
	}
}

// TestAllocationOrder: the same set gives the same ids; another order
// gives others and another digest.
func TestAllocationOrder(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"a", "b"} {
		writePack(t, root, id, "", map[string]string{
			"objects/o.yaml": "new:\n  u: {extends: amazons.archer}\n",
			"text/en.yaml":   "objects:\n  " + id + ".u: {name: U}\n",
		})
	}
	ab, ab2, ba := mustApply(t, root, "a", "b"), mustApply(t, root, "a", "b"), mustApply(t, root, "b", "a")
	if ab.IDs.Objects["a.u"] != [2]int{0, 256} || ab.IDs.Objects["b.u"] != [2]int{0, 257} ||
		ba.IDs.Objects["b.u"] != [2]int{0, 256} {
		t.Errorf("ids %v / %v", ab.IDs.Objects, ba.IDs.Objects)
	}
	if ab.Digest != ab2.Digest || ab.Digest == ba.Digest {
		t.Errorf("digests %s %s %s", ab.Digest, ab2.Digest, ba.Digest)
	}
}

func TestReservedPackID(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "weapon", "", map[string]string{})
	_, err := applyIDs(t, root, "weapon")
	wantErr(t, err, "reserved")
}

// TestScriptDigest: script files join the digest (with ScriptAPI), their
// messages do not.
func TestScriptDigest(t *testing.T) {
	digest := func(files map[string]string) *Result {
		root := t.TempDir()
		writePack(t, root, "s", "", files)
		return mustApply(t, root, "s")
	}
	a := digest(map[string]string{"scripts/a.star": "x = 1\n", "text/en.yaml": "messages:\n  hi: Hello\n"})
	if a.Digest == "" || len(a.Scripts) != 1 || string(a.Messages["s"]["hi"]) != "Hello" {
		t.Fatalf("digest %q, scripts %d, messages %v", a.Digest, len(a.Scripts), a.Messages)
	}
	b := digest(map[string]string{"scripts/a.star": "x = 2\n", "text/en.yaml": "messages:\n  hi: Hello\n"})
	c := digest(map[string]string{"scripts/a.star": "x = 1\n", "text/en.yaml": "messages:\n  hi: Hi there\n"})
	if a.Digest == b.Digest || a.Digest != c.Digest {
		t.Fatalf("digests %s %s %s", a.Digest, b.Digest, c.Digest)
	}
	d := digest(map[string]string{"scripts/b.star": "", "scripts/a.star": "", "scripts/notes.txt": "",
		"text/de.yaml": "messages:\n  hi: Hallo\n  only_de: Nur\n", "text/en.yaml": "messages:\n  hi: Hello\n"})
	if len(d.Scripts) != 2 || d.Scripts[0].Name != "a.star" || string(d.Messages["s"]["only_de"]) != "Nur" || string(d.Messages["s"]["hi"]) != "Hello" {
		t.Fatalf("scripts %v, messages %v", d.Scripts, d.Messages)
	}
	root := t.TempDir()
	writePack(t, root, "s", "", map[string]string{"text/en.yaml": "messages:\n  Bad-Key: x\n"})
	_, err := applyIDs(t, root, "s")
	wantErr(t, err, "message key")
}

// TestNamedSounds: sounds.yaml named: gives a script sound an id (one per
// file, after the records' sounds) and stays out of the digest.
func TestNamedSounds(t *testing.T) {
	root := t.TempDir()
	wav := wavBytes(1, 16)
	writePack(t, root, "n", "", map[string]string{
		"objects/units.yaml": "override:\n  amazons.archer: {sound: sound/a.wav}\n",
		"sound/sounds.yaml":  "named:\n  same: sound/a.wav\n  horn: sound/b.wav\n",
		"sound/a.wav":        wav, "sound/b.wav": wav,
	})
	r := mustApply(t, root, "n")
	if got := r.SoundNames["n"]; got["same"] != 70 || got["horn"] != 71 || r.Sounds[71] == "" {
		t.Fatalf("named %v, sounds %v", got, r.Sounds)
	}
	plain := t.TempDir()
	writePack(t, plain, "n", "", map[string]string{"objects/units.yaml": "override:\n  amazons.archer: {sound: sound/a.wav}\n", "sound/a.wav": wav})
	if mustApply(t, plain, "n").Digest != r.Digest {
		t.Fatal("named sounds change the digest")
	}
	bad := t.TempDir()
	writePack(t, bad, "n", "", map[string]string{"sound/sounds.yaml": "named:\n  Horn: sound/b.wav\n  x: sound/missing.wav\n", "sound/b.wav": wav})
	_, err := applyIDs(t, bad, "n")
	wantErr(t, err, "sound name", "missing.wav")
}

// TestBuildingWeapon: a building takes a ranged weapon, and the digest
// changes with it.
func TestBuildingWeapon(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "towers", "", map[string]string{
		"objects/o.yaml": "override:\n  amazons.barracks: {weapon: weapon.battle_bow}\n",
	})
	r := mustApply(t, root, "towers")
	o, ok := r.Tables.ODB.At(0, 39)
	if !ok {
		t.Fatal("no Barracks")
	}
	if o.Weapon != 3 || r.Digest == "" {
		t.Fatalf("Barracks weapon %d, digest %q", o.Weapon, r.Digest)
	}
}

// TestResidentAndStandalone: resident names a unit of the building's faction
// (original or pack, or none); counts_as_base: false marks a new object
// standalone and joins the digest only when used.
func TestResidentAndStandalone(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "off", "", map[string]string{
		"objects/o.yaml": `
new:
  clerk: {extends: amazons.archer, counts_as_base: false}
  office: {extends: amazons.barracks, resident: off.clerk, counts_as_base: false}
  depot: {extends: amazons.barracks}
override:
  amazons.town_hall: {resident: amazons.archer}
  amazons.barracks: {resident: none}
`,
		"text/en.yaml": "objects:\n  off.clerk: {name: Clerk}\n  off.office: {name: Office}\n  off.depot: {name: Depot}\n",
	})
	r := mustApply(t, root, "off")
	ids := r.IDs.Objects
	clerk, office, depot := ids["off.clerk"], ids["off.office"], ids["off.depot"]
	o, _ := r.ODB.At(office[0], office[1])
	if o.ResidentSlot != int32(clerk[1]) || !o.Standalone || o.Role != 39 {
		t.Errorf("office resident %d standalone %v role %d", o.ResidentSlot, o.Standalone, o.Role)
	}
	if c, _ := r.ODB.At(clerk[0], clerk[1]); !c.Standalone || c.Role != 29 {
		t.Errorf("clerk standalone %v role %d", c.Standalone, c.Role)
	}
	if d, _ := r.ODB.At(depot[0], depot[1]); d.Standalone {
		t.Error("depot standalone without counts_as_base")
	}
	if th, _ := r.ODB.At(0, 40); th.ResidentSlot != 29 {
		t.Errorf("town hall resident %d", th.ResidentSlot)
	}
	if b, _ := r.ODB.At(0, 39); b.ResidentSlot != -1 {
		t.Errorf("barracks resident %d", b.ResidentSlot)
	}
	if r.ODB.Descends(office[1], 39) || !r.ODB.Descends(depot[1], 39) || !r.ODB.Descends(office[1], office[1]) {
		t.Error("a standalone object must leave its base's role union only")
	}

	// counts_as_base: true is the default: same digest as leaving it out.
	same := t.TempDir()
	writePack(t, same, "off", "", map[string]string{
		"objects/o.yaml": "new:\n  depot: {extends: amazons.barracks, counts_as_base: true}\n",
		"text/en.yaml":   "objects:\n  off.depot: {name: Depot}\n",
	})
	plain := t.TempDir()
	writePack(t, plain, "off", "", map[string]string{
		"objects/o.yaml": "new:\n  depot: {extends: amazons.barracks}\n",
		"text/en.yaml":   "objects:\n  off.depot: {name: Depot}\n",
	})
	if a, b := mustApply(t, same, "off").Digest, mustApply(t, plain, "off").Digest; a != b || a == "" {
		t.Errorf("counts_as_base: true changed the digest: %q vs %q", a, b)
	}
	alone := t.TempDir()
	writePack(t, alone, "off", "", map[string]string{
		"objects/o.yaml": "new:\n  depot: {extends: amazons.barracks, counts_as_base: false}\n",
		"text/en.yaml":   "objects:\n  off.depot: {name: Depot}\n",
	})
	if mustApply(t, alone, "off").Digest == mustApply(t, plain, "off").Digest {
		t.Error("counts_as_base: false did not join the digest")
	}

	for _, c := range []struct{ name, body, want string }{
		{"resident building", "override:\n  amazons.town_hall: {resident: amazons.barracks}\n", "not a unit of the same faction"},
		{"resident other faction", "override:\n  amazons.town_hall: {resident: {layer: 1, slot: 39}}\n", "not a unit of the same faction"},
		{"resident on unit", "override:\n  amazons.archer: {resident: amazons.archer}\n", "resident is not a field of a unit"},
		{"counts_as_base override", "override:\n  amazons.archer: {counts_as_base: false}\n", "only given for new objects"},
		{"counts_as_base type", "new:\n  x: {extends: amazons.archer, counts_as_base: 0}\n", "expected true or false"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			writePack(t, root, "p", "", map[string]string{
				"objects/o.yaml": c.body,
				"text/en.yaml":   "objects:\n  p.x: {name: X}\n",
			})
			_, err := applyIDs(t, root, "p")
			wantErr(t, err, c.want)
		})
	}
}
