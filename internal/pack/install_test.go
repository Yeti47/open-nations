package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func installBase(t *testing.T) Tables {
	t.Helper()
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "dv.odb")); err != nil {
		t.Skip("no English install")
	}
	b, err := LoadBase(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b.WDB == nil || b.Labels == nil || b.Mentor == nil || b.IDB[0] == nil || b.IDB[1] == nil || b.IDB[2] == nil {
		t.Fatal("install tables missing")
	}
	return b
}

// TestPackIDsMatchInstall pins the id table against the English
// install.
func TestPackIDsMatchInstall(t *testing.T) {
	b := installBase(t)
	for layer := 0; layer < 3; layer++ {
		for slot := 0; slot < 62; slot++ {
			o, ok := b.ODB.At(layer, slot)
			want := ""
			if ok && o.Kind <= kindBuilding {
				want = NormalizeName(o.Name)
			}
			if objectNames[layer][slot] != want {
				t.Errorf("layer %d slot %d: table %q, install %q", layer, slot, objectNames[layer][slot], want)
			}
		}
	}
	for slot, n := range resourceNames {
		if o, _ := b.ODB.At(ResourceLayer, slot); NormalizeName(o.Name) != n {
			t.Errorf("resource %d: table %q, install %q", slot, n, o.Name)
		}
	}
	for f := range Factions {
		if b.IDB[f].Len() != 30 {
			t.Errorf("%s: %d research records", Factions[f], b.IDB[f].Len())
		}
		for id, n := range researchNames[f] {
			if r, _ := b.IDB[f].At(uint32(id)); NormalizeName(r.Name) != n {
				t.Errorf("%s research %d: table %q, install %q", Factions[f], id, n, r.Name)
			}
		}
	}
	if len(b.WDB.Weapons) != len(weaponNames) {
		t.Errorf("%d weapons, table has %d", len(b.WDB.Weapons), len(weaponNames))
	}
}

// TestOriginalValuesAccepted overrides every settable field of every
// original record with its own value: the rules accept the original data
// and the result keeps the empty digest.
func TestOriginalValuesAccepted(t *testing.T) {
	b := installBase(t)
	var objs, weps, res strings.Builder
	objs.WriteString("override:\n")
	for _, o := range b.ODB.Objects() {
		if o.Layer > 2 && !(o.Layer == ResourceLayer && o.Slot <= 8) || o.Kind > kindResource {
			continue
		}
		fmt.Fprintf(&objs, "  {layer: %d, slot: %d}:\n", o.Layer, o.Slot)
		field := func(name string, v any) {
			if objectFieldKinds[name]&(1<<o.Kind) != 0 {
				fmt.Fprintf(&objs, "    %s: %v\n", name, v)
			}
		}
		ref := func(v int64, s func() string) string {
			if v < 0 {
				return "none"
			}
			return s()
		}
		field("max_hp", o.MaxHP)
		field("sight", o.Radius)
		field("max_workers", o.MaxWorkers)
		field("max_occupants", o.MaxOccupants)
		field("gold", o.Upkeep)
		field("storage", o.Production)
		field("wish_residents", o.WishResidents)
		field("min_residents", o.MinResidents)
		field("message", o.Message)
		field("group", o.Group)
		field("sound", o.Variant)
		field("sound_set", o.SoundSet)
		field("sound_frame", o.SoundFrame)
		field("producer", ref(int64(o.ProducerSlot), func() string { return ObjectID(o.Layer, o.ProducerSlot) }))
		field("research", ref(int64(o.ResearchID), func() string { return ResearchID(o.Layer, o.ResearchID) }))
		field("weapon", ref(int64(o.Weapon), func() string { return WeaponID(o.Weapon) }))
		field("impact", ref(int64(o.ImpactSlot), func() string { return fmt.Sprintf("effect.%d", o.ImpactSlot) }))
		field("step_cost", fmt.Sprintf("[%d, %d, %d, %d]", o.StepCost[0], o.StepCost[1], o.StepCost[2], o.StepCost[3]))
		if o.Kind == kindBuilding {
			field("unique", o.Flags&assets.FlagUnique != 0)
			field("door", fmt.Sprintf("[%d, %d]", o.DoorDX, o.DoorDY))
		}
		if o.Kind != kindResource {
			objs.WriteString("    costs: {")
			for i, c := range o.Costs {
				if i > 0 {
					objs.WriteString(", ")
				}
				fmt.Fprintf(&objs, "%s: %d", resourceNames[i], c)
			}
			objs.WriteString("}\n")
		}
	}
	weps.WriteString("override:\n")
	for id := range b.WDB.Weapons {
		w := b.WDB.Weapons[id]
		proj := "none"
		if w.Projectile >= 0 {
			proj = fmt.Sprintf("effect.%d", w.Projectile)
		}
		fmt.Fprintf(&weps, "  %s: {damage: [%d, %d], range: %d, speed: %d, reload: %d, hit_chance: %d, projectile: %s}\n",
			WeaponID(id), w.DamageMin, w.DamageMax, w.Range, w.Speed, w.Reload, w.HitChance, proj)
	}
	res.WriteString("override:\n")
	for f := range Factions {
		for _, r := range b.IDB[f].Records() {
			var pre []string
			for _, p := range r.Prerequisites {
				if p >= 0 {
					pre = append(pre, ResearchID(f, p))
				}
			}
			fmt.Fprintf(&res, "  %s: {cost: %d, prerequisites: [%s]}\n", ResearchID(f, int32(r.ID)), r.Cost, strings.Join(pre, ", "))
		}
	}
	root := t.TempDir()
	writePack(t, root, "same", "", map[string]string{"objects/all.yaml": objs.String(),
		"weapons.yaml": weps.String(), "research.yaml": res.String()})
	packs, err := Select(Discover(root), []string{"same"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Apply(b, packs, "en")
	if err != nil {
		t.Fatalf("original values refused:\n%v", err)
	}
	if r.Digest != "" {
		t.Errorf("original values changed the digest: %s", r.Digest)
	}
	for _, o := range b.ODB.Objects() {
		if m, _ := r.ODB.At(o.Layer, o.Slot); m != o {
			t.Errorf("layer %d slot %d changed:\n%+v\n%+v", o.Layer, o.Slot, o, m)
		}
	}
	_ = assets.WeaponHeal
}

// TestExamplePackLoads applies content-packs to both
// installs.
func TestExamplePackLoads(t *testing.T) {
	root := filepath.Join(testdata.Root(), "content-packs")
	found := Discover(root)
	if len(found) == 0 {
		t.Fatal("no example pack")
	}
	var ids []string
	for _, p := range found {
		if p.Err != nil {
			t.Fatalf("%s: %v", p.ID, p.Err)
		}
		ids = append(ids, p.ID)
	}
	packs, err := Select(found, ids)
	if err != nil {
		t.Fatal(err)
	}
	digests := map[string]string{}
	for _, lang := range []string{"en", "de"} {
		dir := testdata.Original(lang, "Data")
		if _, err := os.Stat(filepath.Join(dir, "dv.odb")); err != nil {
			t.Logf("no %s install", lang)
			continue
		}
		base, err := LoadBase(dir)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Apply(base, packs, lang)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if r.Digest == "" {
			t.Errorf("%s: the example changes stats but has no digest", lang)
		}
		digests[lang] = r.Digest
		a, _ := r.ODB.At(0, 29)
		p, _ := r.ODB.At(1, 29)
		if a.MaxHP != 120 || p.MaxHP != 120 || a.Costs[1] != 2 || a.Costs[3] != 1 {
			t.Errorf("%s: archers %+v / %+v", lang, a, p)
		}
		want := map[string]string{"en": "Bowwoman", "de": "Bogensch\xfctzin"}[lang]
		if a.Name != want {
			t.Errorf("%s: archer name %q, want %q", lang, a.Name, want)
		}
		if w := r.WDB.Weapon(3); w.DamageMin != 30 || w.Range != 7 {
			t.Errorf("%s: battle bow %+v", lang, w)
		}
		// armed_towers: every Look-out tower carries the tower bow.
		for layer := 0; layer <= 2; layer++ {
			o, _ := r.ODB.At(layer, 60)
			w := r.WDB.Weapon(o.Weapon)
			if w == nil || !w.Custom || w.Role != 3 || w.DamageMin != 10 || w.Reload != 35 || o.MaxHP != 800 {
				t.Errorf("%s: Look-out tower %d: weapon %+v, hp %d", lang, layer, w, o.MaxHP)
			}
		}
	}
	// Text is not in the digest: both languages agree.
	if en, de := digests["en"], digests["de"]; en != "" && de != "" && en != de {
		t.Errorf("digest differs by language: %s / %s", en, de)
	}
}

// TestPackArtBaseSets: a unit's art has exactly the sets of its base's
// dv.od record (the simulation reads which exist). The Archer has walk
// (MG) and work_alt (ST); a clone of a clone checks against the root.
func TestPackArtBaseSets(t *testing.T) {
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "dv.odb")); err != nil {
		t.Skip("no install")
	}
	base, err := LoadBase(dir)
	if err != nil {
		t.Fatal(err)
	}
	if base.DVOD == nil {
		t.Fatal("LoadBase read no dv.od")
	}
	walk := "  walk: {sheet: w.png, frame: [16, 16], frames: 2}\n"
	for _, tc := range []struct {
		name, sets, want string
	}{
		{"exact", walk + "  work_alt: inherit\n", ""},
		{"missing", walk, "set work_alt is missing"},
		{"extra", walk + "  work_alt: inherit\n  idle: inherit\n", "the base has no idle set"},
	} {
		for _, target := range []string{"amazons.archer", "p.y"} {
			// An original takes its art in override, a new record in new.
			objects := "new:\n  x: {extends: amazons.archer}\n  y: {extends: p.x, art: a.yaml}\n"
			if target == "amazons.archer" {
				objects = "new:\n  x: {extends: amazons.archer}\n  y: {extends: p.x}\n" +
					"override:\n  amazons.archer: {art: a.yaml}\n"
			}
			root := t.TempDir()
			writePack(t, root, "p", "", map[string]string{
				"objects/o.yaml": objects,
				"text/en.yaml":   "objects:\n  p.x: {name: X}\n  p.y: {name: Y}\n",
				"a.yaml":         "hotspot: [8, 15]\nsets:\n" + tc.sets,
				"w.png":          pngBytes(t, 32, 128),
			})
			packs, err := Select(Discover(root), []string{"p"})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Apply(base, packs, "en")
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("%s %s: %v", tc.name, target, err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("%s %s: error %v, want %q", tc.name, target, err, tc.want)
			}
		}
	}
}
