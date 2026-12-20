package pack

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Tables are the game data packs change: the object table, the factions'
// research tables (index = faction layer), the weapon table and the
// DV.tdb and Mentor.tdb text.
type Tables struct {
	ODB    *assets.ODB
	IDB    [3]*assets.InfoTable
	WDB    *assets.WDB
	Labels *assets.TextTable
	Mentor *assets.TextTable
	// DVOD is the original dv.od, read to check pack art against the
	// base's display sets; never merged or hashed.
	DVOD *assets.DVOD
}

// Result is the merged tables of a pack set.
type Result struct {
	Tables
	// Packs are the applied packs in order.
	Packs []Ref
	// Digest is the hex SHA-256 of the merged sim content, "" when it is
	// the original's (no pack, or packs that change only text).
	Digest string
	// IDs are the pack records' allocated ids; empty without new
	// records.
	IDs *IDs
	// Art is the pack art by (layer, slot), Sounds the pack WAVs by
	// effect id (replacements of 1..69 and new ids from 70); both are
	// presentation only.
	Art    map[[2]int]*ObjectArt
	Sounds map[int]string
	// Scripts are the packs' Starlark files in load order, Messages their
	// message texts in the install language (falling back to the pack's
	// other text files) by pack and key.
	Scripts  []ScriptFile
	Messages map[string]map[string][]byte
	// SoundNames are the packs' named sounds (sound/sounds.yaml named:)
	// by pack and name, for script messages.
	SoundNames map[string]map[string]int
}

// City names are DV.tdb 142 + faction*10 + index (founding.go): saved in
// the city, so an override joins the digest.
const (
	cityNameFirst = 142
	cityNameLast  = 142 + 3*10 - 1
)

// Text length limits of the original fields, in bytes.
const (
	maxObjectName  = 63
	maxResearch    = 31
	maxDescription = 159
)

// Apply merges packs, in order, into copies of base for the install
// language lang (text/<lang>.yaml). With no pack it returns base itself
// and an empty digest. Every problem of the set is returned together
// (Errors).
func Apply(base Tables, packs []*Pack, lang string) (*Result, error) {
	r := &Result{Tables: base, Packs: Refs(packs)}
	if len(packs) == 0 {
		return r, nil
	}
	if base.ODB == nil || base.WDB == nil || base.Labels == nil {
		return nil, fmt.Errorf("packs need dv.odb, dv.wdb and DV.tdb")
	}
	for f, t := range base.IDB {
		if t == nil {
			return nil, fmt.Errorf("packs need %s's DV.idb", Factions[f])
		}
	}
	for _, p := range packs {
		if reservedPackIDs[p.ID] {
			return nil, fmt.Errorf("pack id %q is reserved for original ids", p.ID)
		}
	}
	var errs Errors
	m := newOverlays()
	l := newLoader(&base, m, &errs)
	for _, p := range packs {
		l.loadPack(p, lang)
	}
	r.IDs = l.ids
	if len(l.art) != 0 {
		r.Art = l.art
	}
	if len(l.sounds) != 0 {
		r.Sounds = l.sounds
	}
	r.Scripts = l.scripts
	if len(l.messages) != 0 {
		r.Messages = l.messages
	}
	if len(l.soundNames) != 0 {
		r.SoundNames = l.soundNames
	}
	if err := errs.err(); err != nil {
		return nil, err
	}
	out := base
	out.ODB = applyObjects(base, m, &errs)
	out.WDB = applyWeapons(base, m, &errs)
	checkBuildingWeapons(out, m, &errs)
	out.IDB = applyResearch(base, m, &errs)
	errs = append(errs, l.late...)
	out.Labels, out.Mentor = applyText(base, m, &errs)
	if err := errs.err(); err != nil {
		return nil, err
	}
	r.Tables = out
	if merged, orig := encode(out, base, r.IDs), encode(base, base, nil); string(merged) != string(orig) || len(r.Scripts) != 0 {
		sum := sha256.Sum256(appendScripts(merged, r.Scripts))
		r.Digest = hex.EncodeToString(sum[:])
	}
	return r, nil
}

// loadPack decodes one pack: pass 1 allocates the ids of its new records
// (files in lexical order, records in file order), pass 2 decodes every
// field, so records may name each other across files. Weapons and
// research are decoded before objects only for the references' sake;
// each record type has its own counter, so the ids do not depend on it.
func (l *loader) loadPack(p *Pack, lang string) {
	l.pack, l.dir = p.ID, p.Dir
	read := func(sub, base string) []doc {
		paths, rels, err := p.contentFiles(sub, base)
		if err != nil {
			*l.errs = append(*l.errs, err)
			return nil
		}
		var docs []doc
		for i, path := range paths {
			d, err := parseFile(path, rels[i])
			if err != nil {
				*l.errs = append(*l.errs, err)
				continue
			}
			docs = append(docs, d)
		}
		return docs
	}
	objects, weapons, research := read("objects", ""), read("", "weapons"), read("", "research")
	for _, d := range objects {
		l.allocate(d, "objects")
	}
	for _, d := range weapons {
		l.allocate(d, "weapons")
	}
	for _, d := range research {
		l.allocate(d, "research")
	}
	for _, d := range weapons {
		l.weapons(d)
	}
	for _, d := range research {
		l.research(d)
	}
	for _, d := range objects {
		l.objects(d)
	}
	for _, d := range read("", "text/"+strings.ToLower(lang)) {
		l.text(d)
	}
	for _, d := range read("", "sound/sounds") {
		l.soundsFile(d)
	}
	l.otherMessages(p, lang)
	l.scriptFiles(p)
	l.fallbackNames(p, lang)
}

// fallbackNames gives the pack's new records without a name in the
// install language the name of the pack's first text file that has
// one; a record with no name at all is an error.
func (l *loader) fallbackNames(p *Pack, lang string) {
	missing := func(o *overlay) bool { _, ok := o.fields["name"]; return !ok }
	var objs, res [][2]int
	for k, c := range l.customs {
		if c.pack == p.ID && missing(l.m.objects[k]) {
			objs = append(objs, k)
		}
	}
	for id, fr := range l.ids.Research {
		if strings.HasPrefix(id, p.ID+".") && missing(l.m.research[fr]) {
			res = append(res, fr)
		}
	}
	if len(objs)+len(res) == 0 {
		return
	}
	ents, _ := os.ReadDir(filepath.Join(p.Dir, "text"))
	var names []string
	for _, e := range ents {
		ext := filepath.Ext(e.Name())
		if code := strings.TrimSuffix(e.Name(), ext); !e.IsDir() && code != strings.ToLower(lang) &&
			(ext == ".yaml" || ext == ".yml" || ext == ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, n := range names {
		d, err := parseFile(filepath.Join(p.Dir, "text", n), p.ID+"/text/"+n)
		if err != nil {
			*l.errs = append(*l.errs, err)
			continue
		}
		// Decode into scratch overlays and copy only the missing names.
		scratch := &loader{base: l.base, m: newOverlays(), errs: l.errs, pack: l.pack, ids: l.ids,
			customs: l.customs, customWeapons: l.customWeapons, customResearch: l.customResearch}
		scratch.text(d)
		for _, k := range objs {
			if s, ok := scratch.m.objects[k].nameField(); ok && missing(l.m.objects[k]) {
				l.m.objects[k].set("name", s)
			}
		}
		for _, k := range res {
			src := scratch.m.research[k]
			for _, f := range []string{"name", "description"} {
				if s, ok := src.field(f); ok {
					if _, has := l.m.research[k].fields[f]; !has {
						l.m.research[k].set(f, s)
					}
				}
			}
		}
	}
	// Reported after the merge, with the other problems of the set.
	for _, k := range objs {
		if o := l.m.objects[k]; missing(o) {
			l.late.add(o.at, "%s has no name in any text file", l.customs[k].id)
		}
	}
	for _, k := range res {
		if o := l.m.research[k]; missing(o) {
			id := ResearchID(k[0], int32(k[1]))
			for name, fr := range l.ids.Research {
				if fr == k {
					id = name
				}
			}
			l.late.add(o.at, "%s has no name in any text file", id)
		}
	}
}

func (o *overlay) field(name string) (setting, bool) {
	if o == nil {
		return setting{}, false
	}
	s, ok := o.fields[name]
	return s, ok
}

func (o *overlay) nameField() (setting, bool) { return o.field("name") }

// rule is a closed integer range.
func checkRange(errs *Errors, s setting, name string, lo, hi int64) bool {
	for _, x := range s.v {
		if x < lo || x > hi {
			errs.add(s.at, "%s %d is outside %d..%d", name, x, lo, hi)
			return false
		}
	}
	return true
}

func sortedKeys2(m map[[2]int]*overlay) [][2]int {
	keys := make([][2]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	return keys
}

// objectRanges are the ranges of the plain integer fields.
var objectRanges = map[string][2]int64{
	"max_hp": {1, 100000}, "sight": {0, 32}, "max_workers": {0, 16}, "max_occupants": {0, 16},
	"gold": {0, 99999}, "step_cost": {1, 99}, "sound_frame": {-1, 63}, "storage": {0, 9999},
	"wish_residents": {0, 999}, "min_residents": {0, 999}, "group": {0, 63},
	"sound": {0, MaxSoundID}, "sound_set": {-1, 7},
}

// applyObjects validates the merged object settings and writes them into
// a copy of the table.
func applyObjects(base Tables, m *overlays, errs *Errors) *assets.ODB {
	if len(m.objects) == 0 {
		return base.ODB
	}
	records := base.ODB.Objects()
	index := map[[2]int]int{}
	for i, o := range records {
		index[[2]int{o.Layer, o.Slot}] = i
	}
	for _, k := range sortedKeys2(m.objects) {
		ov := m.objects[k]
		if _, orig := index[k]; !orig {
			// A new object: a copy of the record it extends, which sorts
			// earlier (an original, or a lower custom slot), as merged.
			ext := ov.fields["extends"].v
			b := records[index[[2]int{int(ext[0]), int(ext[1])}]]
			obj := b
			obj.Slot, obj.Custom, obj.Role, obj.Extends, obj.Name = k[1], true, b.BehavesAs(), b.Slot, ""
			obj.Standalone = false // counts_as_base is the object's own
			index[k] = len(records)
			records = append(records, obj)
		}
		obj := &records[index[k]]
		names := make([]string, 0, len(ov.fields))
		for f := range ov.fields {
			names = append(names, f)
		}
		// The footprint goes first: the door is checked against it.
		sort.Slice(names, func(i, j int) bool {
			if (names[i] == "footprint") != (names[j] == "footprint") {
				return names[i] == "footprint"
			}
			return names[i] < names[j]
		})
		for _, f := range names {
			s := ov.fields[f]
			if r, ok := objectRanges[f]; ok && !checkRange(errs, s, f, r[0], r[1]) {
				continue
			}
			v := s.v
			switch {
			case f == "max_hp":
				obj.MaxHP = int32(v[0])
			case f == "sight":
				obj.Radius = int32(v[0])
			case f == "max_workers":
				obj.MaxWorkers = int32(v[0])
			case f == "max_occupants":
				obj.MaxOccupants = int32(v[0])
			case f == "gold":
				obj.Upkeep = int32(v[0])
			case f == "producer":
				obj.ProducerSlot = int(v[0])
			case f == "resident":
				obj.ResidentSlot = int32(v[0])
			case f == "counts_as_base":
				obj.Standalone = v[0] == 0
			case f == "unique":
				// One per city (.odb +0xB8 & 2): the build status's
				// "already built" and the wish re-add read it.
				obj.Flags &^= assets.FlagUnique
				if v[0] != 0 {
					obj.Flags |= assets.FlagUnique
				}
			case f == "research":
				obj.ResearchID = int32(v[0])
			case f == "weapon":
				obj.Weapon = int32(v[0])
			case f == "step_cost":
				for i := range obj.StepCost {
					obj.StepCost[i] = int(v[i])
				}
			case f == "sound_frame":
				obj.SoundFrame = int(v[0])
			case f == "footprint":
				if checkRange(errs, s, f, 1, 4) {
					obj.Rows, obj.Cols = int(v[0]), int(v[1])
				}
			case f == "door":
				rows, cols := max(obj.Rows, 1), max(obj.Cols, 1)
				dx, dy := v[0], v[1]
				if !checkRange(errs, s, f, -8, 8) {
					continue
				}
				// The footprint is x-cols+1..x by y-rows+1..y.
				if dx > -int64(cols) && dx <= 0 && dy > -int64(rows) && dy <= 0 {
					errs.add(s.at, "door [%d, %d] lies inside the %dx%d footprint", dx, dy, rows, cols)
					continue
				}
				obj.DoorDX, obj.DoorDY = int32(dx), int32(dy)
			case f == "storage":
				obj.Production = int32(v[0])
			case f == "wish_residents":
				obj.WishResidents = int32(v[0])
			case f == "min_residents":
				obj.MinResidents = int32(v[0])
			case f == "message":
				if _, ok := base.Mentor.Text(uint32(v[0])); !ok || v[0] < 0 {
					errs.add(s.at, "message %d is not a Mentor.tdb id", v[0])
					continue
				}
				obj.Message = int32(v[0])
			case f == "group":
				obj.Group = int(v[0])
			case f == "sound":
				obj.Variant = int(v[0])
			case f == "sound_set":
				obj.SoundSet = int32(v[0])
			case f == "impact":
				obj.ImpactSlot = int32(v[0])
			case strings.HasPrefix(f, "costs."):
				if checkRange(errs, setting{at: s.at, v: v[1:]}, f, 0, 9999) {
					obj.Costs[v[0]] = uint32(v[1])
				}
			case f == "name":
				if len(s.s) > maxObjectName {
					errs.add(s.at, "name is %d bytes, at most %d", len(s.s), maxObjectName)
					continue
				}
				obj.Name = s.s
			}
		}
	}
	return assets.NewODB(records)
}

// checkBuildingWeapons: a building's weapon must be ranged (a range and a
// projectile, class ranged), checked on the merged tables.
func checkBuildingWeapons(t Tables, m *overlays, errs *Errors) {
	for _, k := range sortedKeys2(m.objects) {
		s, ok := m.objects[k].fields["weapon"]
		if !ok || len(s.v) == 0 || s.v[0] == -1 {
			continue
		}
		o, ok := t.ODB.At(k[0], k[1])
		if !ok || o.Kind != kindBuilding {
			continue
		}
		w := t.WDB.Weapon(int32(s.v[0]))
		if w == nil || w.Class != assets.WeaponRanged || w.Range <= 0 || w.Projectile == -1 {
			errs.add(s.at, "a building's weapon must be ranged (a range and a projectile): %s", WeaponID(int32(s.v[0])))
		}
	}
}

// applyWeapons validates and writes the merged weapon settings.
func applyWeapons(base Tables, m *overlays, errs *Errors) *assets.WDB {
	if len(m.weapons) == 0 {
		return base.WDB
	}
	out := base.WDB.Clone()
	ids := make([]int32, 0, len(m.weapons))
	for id := range m.weapons {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	ranges := map[string][2]int64{"range": {0, 16}, "speed": {0, 5000}, "reload": {1, 1000},
		"hit_chance": {1, 100}, "damage": {0, 9999}}
	for _, id := range ids {
		ov := m.weapons[id]
		if ext, isNew := ov.fields["extends"]; isNew {
			// A new weapon: a copy of the (merged) weapon it extends.
			b := out.Weapons[int32(ext.v[0])]
			w := *b
			w.ID, w.Custom, w.Role, w.Name = id, true, b.BehavesAs(), ov.fields["id"].s
			out.Weapons[id] = &w
		}
		w := out.Weapons[id]
		orig := base.WDB.Weapons[id]
		if w.Custom {
			orig = out.Weapons[w.Role]
		}
		ok := true
		for f, s := range ov.fields {
			if r, has := ranges[f]; has && !checkRange(errs, s, f, r[0], r[1]) {
				ok = false
			}
		}
		if !ok {
			continue
		}
		if s, has := ov.fields["damage"]; has {
			w.DamageMin, w.DamageMax = int32(s.v[0]), int32(s.v[1])
		}
		if s, has := ov.fields["range"]; has {
			w.Range = int32(s.v[0])
		}
		if s, has := ov.fields["speed"]; has {
			w.Speed = int32(s.v[0])
		}
		if s, has := ov.fields["reload"]; has {
			w.Reload = int32(s.v[0])
		}
		if s, has := ov.fields["hit_chance"]; has {
			w.HitChance = int32(s.v[0])
		}
		if s, has := ov.fields["projectile"]; has {
			w.Projectile = int32(s.v[0])
		}
		at := ov.at
		if w.DamageMin > w.DamageMax {
			errs.add(at, "%s: damage min %d above max %d", WeaponID(id), w.DamageMin, w.DamageMax)
		}
		// The heal roll is rand() % (max - min) (combat.go).
		if w.Class == assets.WeaponHeal && w.DamageMin >= w.DamageMax {
			errs.add(at, "%s: a heal needs damage min below max", WeaponID(id))
		}
		// Range 0 is melee; the line-of-fire path switches on it (sight.go).
		if (w.Range == 0) != (orig.Range == 0) {
			errs.add(at, "%s: range cannot change between melee (0) and ranged", WeaponID(id))
		}
		if w.Speed == 0 && w.Range != 0 && orig.Speed != 0 {
			errs.add(at, "%s: speed 0 is only for melee", WeaponID(id))
		}
	}
	return out
}

// applyResearch validates and writes the merged research settings and
// research text.
func applyResearch(base Tables, m *overlays, errs *Errors) [3]*assets.InfoTable {
	if len(m.research) == 0 {
		return base.IDB
	}
	recs := [3][]assets.InfoRecord{}
	index := [3]map[uint32]int{}
	for f := range base.IDB {
		recs[f] = base.IDB[f].Records()
		index[f] = map[uint32]int{}
		for i, r := range recs[f] {
			index[f][r.ID] = i
		}
	}
	touched := [3]bool{}
	for _, k := range sortedKeys2(m.research) {
		f, id := k[0], uint32(k[1])
		ov := m.research[k]
		if _, isNew := ov.fields["new"]; isNew {
			// New research: no prerequisites, never pre-researched unless
			// tech says so; the cost is required.
			if _, ok := ov.fields["cost"]; !ok {
				errs.add(ov.at, "%s: cost is required", ResearchID(f, int32(id)))
			}
			index[f][id] = len(recs[f])
			recs[f] = append(recs[f], assets.InfoRecord{ID: id, Prerequisites: [3]int32{-1, -1, -1},
				Custom: true, Tech: -1, Cost: 1})
		}
		r := &recs[f][index[f][id]]
		touched[f] = true
		if s, ok := ov.fields["tech"]; ok && checkRange(errs, s, "tech", 0, 30) {
			r.Tech = int32(s.v[0])
		}
		if s, ok := ov.fields["cost"]; ok && checkRange(errs, s, "cost", 1, 9999) {
			r.Cost = uint32(s.v[0])
		}
		if s, ok := ov.fields["prerequisites"]; ok {
			r.Prerequisites = [3]int32{-1, -1, -1}
			for i, x := range s.v {
				if uint32(x) == id {
					errs.add(s.at, "%s cannot require itself", ResearchID(f, int32(id)))
				}
				r.Prerequisites[i] = int32(x)
			}
		}
		if s, ok := ov.fields["name"]; ok {
			if len(s.s) > maxResearch {
				errs.add(s.at, "name is %d bytes, at most %d", len(s.s), maxResearch)
			} else {
				r.Name = s.s
			}
		}
		if s, ok := ov.fields["description"]; ok {
			if len(s.s) > maxDescription {
				errs.add(s.at, "description is %d bytes, at most %d", len(s.s), maxDescription)
			} else {
				r.Description = strings.TrimRight(s.s, " ")
				d := s.s
				if len(d) > 0x80 {
					d = d[:0x80] // The original reads 0x80 bytes
				}
				r.Description128 = strings.TrimRight(d, " ")
			}
		}
	}
	out := base.IDB
	for f := range out {
		if !touched[f] {
			continue
		}
		if cyc := researchCycle(recs[f]); cyc >= 0 {
			errs.add(m.research[[2]int{f, int(cyc)}].at, "%s: prerequisites form a cycle", ResearchID(f, cyc))
		}
		out[f] = assets.NewInfoTable(recs[f])
	}
	return out
}

// researchCycle is an id on a prerequisite cycle among overridden
// records, or -1.
func researchCycle(recs []assets.InfoRecord) int32 {
	pre := map[int32][3]int32{}
	for _, r := range recs {
		pre[int32(r.ID)] = r.Prerequisites
	}
	const (
		white = iota
		grey
		black
	)
	state := map[int32]int{}
	var visit func(id int32) int32
	visit = func(id int32) int32 {
		switch state[id] {
		case grey:
			return id
		case black:
			return -1
		}
		state[id] = grey
		for _, p := range pre[id] {
			if _, ok := pre[p]; ok && p >= 0 {
				if c := visit(p); c >= 0 {
					return c
				}
			}
		}
		state[id] = black
		return -1
	}
	for _, r := range recs {
		if c := visit(int32(r.ID)); c >= 0 {
			return c
		}
	}
	return -1
}

func applyText(base Tables, m *overlays, _ *Errors) (labels, mentor *assets.TextTable) {
	labels, mentor = base.Labels, base.Mentor
	if len(m.labels) > 0 {
		over := map[uint32]string{}
		for id, s := range m.labels {
			over[id] = s.s
		}
		labels = base.Labels.With(over)
	}
	if len(m.mentor) > 0 {
		over := map[uint32]string{}
		for id, s := range m.mentor {
			over[id] = s.s
		}
		mentor = base.Mentor.With(over)
	}
	return labels, mentor
}

// encode is the canonical little-endian encoding of what packs can change
// that the simulation reads: the .odb sim fields in (layer, slot) order,
// the .wdb without names in id order, the .idb costs and prerequisites in
// (faction, id) order and the city names that differ from base.
func encode(t, base Tables, ids *IDs) []byte {
	var b []byte
	put := func(vs ...int64) {
		for _, v := range vs {
			b = binary.LittleEndian.AppendUint32(b, uint32(int32(v)))
		}
	}
	tag := func(s string) { b = append(b, s...) }

	tag("odb")
	objs := t.ODB.Objects()
	sort.Slice(objs, func(i, j int) bool {
		if objs[i].Layer != objs[j].Layer {
			return objs[i].Layer < objs[j].Layer
		}
		return objs[i].Slot < objs[j].Slot
	})
	for _, o := range objs {
		put(int64(o.Layer), int64(o.Slot), int64(o.Kind), int64(o.Rows), int64(o.Cols),
			int64(o.SoundFrame), int64(o.Flags), int64(o.Class), int64(o.ResearchID),
			int64(o.ProducerSlot), int64(o.ProductionID), int64(o.Production),
			int64(o.MinResidents), int64(o.Message), int64(o.Upkeep), int64(o.WishResidents),
			int64(o.DoorDX), int64(o.DoorDY), int64(o.MaxWorkers), int64(o.MaxHP),
			int64(o.Radius), int64(o.ResidentSlot), int64(o.MaxOccupants), int64(o.Weapon),
			b2i(o.Custom), int64(o.Role), int64(o.Extends))
		for _, c := range o.Costs {
			put(int64(c))
		}
		for _, s := range o.StepCost {
			put(int64(s))
		}
	}

	// Standalone objects (counts_as_base: false) as their own section, only
	// when there are any, so digests of packs that use none stay as they
	// were (format 1 sidecars).
	first := true
	for _, o := range objs {
		if o.Standalone {
			if first {
				tag("standalone")
				first = false
			}
			put(int64(o.Layer), int64(o.Slot))
		}
	}

	tag("wdb")
	wids := make([]int32, 0, len(t.WDB.Weapons))
	for id := range t.WDB.Weapons {
		wids = append(wids, id)
	}
	sort.Slice(wids, func(i, j int) bool { return wids[i] < wids[j] })
	for _, id := range wids {
		w := t.WDB.Weapons[id]
		put(int64(w.ID), int64(w.Class), int64(w.Projectile), int64(w.DamageMin), int64(w.DamageMax),
			int64(w.Range), int64(w.Speed), int64(w.Reload), int64(w.HitChance), b2i(w.Custom), int64(w.Role))
	}

	tag("idb")
	for f, it := range t.IDB {
		for _, r := range it.Records() {
			put(int64(f), int64(r.ID), int64(r.Cost), b2i(r.Custom), int64(r.Tech))
			for _, p := range r.Prerequisites {
				put(int64(p))
			}
		}
	}

	tag("ids")
	if !ids.Empty() {
		for _, kv := range sortedIDs(ids) {
			put(int64(len(kv.name)))
			tag(kv.name)
			put(kv.v...)
		}
	}

	tag("cities")
	for id := uint32(cityNameFirst); id <= cityNameLast; id++ {
		s, _ := t.Labels.Text(id)
		if o, _ := base.Labels.Text(id); s != o {
			put(int64(id), int64(len(s)))
			tag(s)
		}
	}
	return b
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

type idEntry struct {
	name string
	v    []int64
}

// sortedIDs is the custom id map in a fixed order: objects, research,
// weapons, each by id.
func sortedIDs(ids *IDs) []idEntry {
	var out []idEntry
	add := func(prefix string, keys []string, val func(string) []int64) {
		sort.Strings(keys)
		for _, k := range keys {
			out = append(out, idEntry{prefix + k, val(k)})
		}
	}
	var ko, kr, kw []string
	for k := range ids.Objects {
		ko = append(ko, k)
	}
	for k := range ids.Research {
		kr = append(kr, k)
	}
	for k := range ids.Weapons {
		kw = append(kw, k)
	}
	add("o:", ko, func(k string) []int64 { v := ids.Objects[k]; return []int64{int64(v[0]), int64(v[1])} })
	add("r:", kr, func(k string) []int64 { v := ids.Research[k]; return []int64{int64(v[0]), int64(v[1])} })
	add("w:", kw, func(k string) []int64 { return []int64{int64(ids.Weapons[k])} })
	return out
}
