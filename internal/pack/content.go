package pack

import (
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Yeti47/open-nations/internal/assets"
)

// setting is one field value a pack sets, with where it was set. Every
// sim value is integers: a scalar is one, damage/door two, step_cost
// four, prerequisites up to three; a reference is the id it resolves to
// (-1 = none). Text fields use s.
type setting struct {
	at pos
	v  []int64
	s  string
}

// overlay is the merged settings of one record: a later pack's value
// replaces an earlier one field by field.
type overlay struct {
	at     pos
	fields map[string]setting
}

func (o *overlay) set(name string, s setting) { o.fields[name] = s }

// overlays is the merged set of every enabled pack.
type overlays struct {
	objects  map[[2]int]*overlay // (layer, slot)
	weapons  map[int32]*overlay
	research map[[2]int]*overlay // (faction, id)
	labels   map[uint32]setting  // DV.tdb
	mentor   map[uint32]setting  // Mentor.tdb
}

func newOverlays() *overlays {
	return &overlays{objects: map[[2]int]*overlay{}, weapons: map[int32]*overlay{},
		research: map[[2]int]*overlay{}, labels: map[uint32]setting{}, mentor: map[uint32]setting{}}
}

func record(m map[[2]int]*overlay, k [2]int, at pos) *overlay {
	o := m[k]
	if o == nil {
		o = &overlay{at: at, fields: map[string]setting{}}
		m[k] = o
	}
	return o
}

// loader decodes one pack's files against the base tables.
type loader struct {
	base *Tables
	m    *overlays
	errs *Errors

	// pack is the pack being decoded; ids, customs, customWeapons and
	// customResearch are the records allocated so far (all packs), and
	// next* the next free ids.
	pack           string
	ids            *IDs
	customs        map[[2]int]customObject
	customWeapons  map[int32]int32 // id → extended weapon
	customResearch map[[2]int]bool
	nextSlot       int // one counter for all layers: a custom slot names one object
	nextWeapon     int32
	nextResearch   [3]int32
	// late are problems reported after the merge (missing names).
	late Errors
	// dir is the pack's directory; art and sounds are its presentation
	// files, later packs winning.
	dir        string
	scripts    []ScriptFile
	messages   map[string]map[string][]byte // pack -> key -> text
	soundNames map[string]map[string]int    // pack -> sounds.yaml named: -> id
	fallback   bool                         // decoding another language's text: keep what is there
	art        map[[2]int]*ObjectArt
	sounds     map[int]string
	soundIDs   map[string]int
	nextSound  int
}

func newLoader(base *Tables, m *overlays, errs *Errors) *loader {
	l := &loader{base: base, m: m, errs: errs, ids: newIDs(), customs: map[[2]int]customObject{},
		customWeapons: map[int32]int32{}, customResearch: map[[2]int]bool{}, nextWeapon: CustomWeaponBase,
		art: map[[2]int]*ObjectArt{}, messages: map[string]map[string][]byte{}, soundNames: map[string]map[string]int{}, sounds: map[int]string{}, soundIDs: map[string]int{}, nextSound: CustomSoundBase}
	l.nextSlot = CustomSlotBase
	for f := range l.nextResearch {
		l.nextResearch[f] = CustomResearchBase
	}
	return l
}

// Kinds of .odb records (+0xA4).
const (
	kindUnit     = 0
	kindBuilding = 1
	kindResource = 2
)

// objectFieldKinds are the record kinds each object field applies
// to; 1<<kind.
var objectFieldKinds = map[string]uint8{
	"max_hp": 3, "sight": 3, "max_workers": 2, "max_occupants": 2, "costs": 3,
	"gold": 7, "producer": 3, "research": 3, "weapon": 3, "step_cost": 1,
	"sound_frame": 3, "door": 2, "storage": 2, "wish_residents": 6,
	"min_residents": 2, "message": 7, "group": 3, "sound": 3, "sound_set": 3,
	"impact": 3, "extends": 3, "footprint": 2, "art": 3,
	"resident": 2, "counts_as_base": 3, "unique": 2,
}

// notYet are keys the spec defines for later phases.
var notYet = map[string]string{}

func knownKeys(m map[string]uint8, extra ...string) map[string]bool {
	k := map[string]bool{}
	for f := range m {
		k[f] = true
	}
	for _, f := range extra {
		k[f] = true
	}
	for f := range notYet {
		k[f] = true
	}
	return k
}

// sections walks a content file's top level: override and new.
func (l *loader) sections(d doc, fn func(isNew bool, n *yaml.Node)) {
	if d.root == nil {
		return
	}
	d.fields(d.root, l.errs, map[string]bool{"override": true, "new": true}, func(key string, k, v *yaml.Node) {
		fn(key == "new", v)
	})
}

// record is the object a field applies to: an original's record or, for
// a pack object, its kind and layer.
func (l *loader) objectInfo(layer, slot int) assets.ODBObject {
	if c, ok := l.customs[[2]int{layer, slot}]; ok {
		return assets.ODBObject{Layer: layer, Slot: slot, Kind: c.kind, ProducerSlot: -1, Custom: true}
	}
	o, _ := l.base.ODB.At(layer, slot)
	return o
}

// objects decodes objects/*.yaml.
func (l *loader) objects(d doc) {
	known := knownKeys(objectFieldKinds)
	l.sections(d, func(isNew bool, n *yaml.Node) {
		for _, p := range d.pairs(n, l.errs) {
			var layer, slot int
			if isNew {
				id, ok := l.newKey(d, p.key)
				ls, allocated := l.ids.Objects[id]
				if !ok || !allocated {
					continue // reported by allocate
				}
				layer, slot = ls[0], ls[1]
			} else {
				var ok bool
				if layer, slot, ok = l.objectKey(d, p.key); !ok {
					continue
				}
			}
			obj := l.objectInfo(layer, slot)
			if obj.Kind > kindResource || layer == ResourceLayer && slot > 8 || layer > 2 && layer != ResourceLayer {
				l.errs.add(d.at(p.key), "%s cannot be overridden", ObjectID(layer, slot))
				continue
			}
			o := record(l.m.objects, [2]int{layer, slot}, d.at(p.key))
			d.fields(p.val, l.errs, known, func(key string, k, v *yaml.Node) {
				if what, later := notYet[key]; later {
					l.errs.add(d.at(k), "%s are not supported by this version (format %d)", what, Format)
					return
				}
				switch {
				case key == "extends" && !isNew:
					l.errs.add(d.at(k), "extends is only given for new objects")
					return
				case key == "extends":
					return // allocate resolved it
				case key == "counts_as_base" && !isNew:
					// An original record is its own role: it has no base.
					l.errs.add(d.at(k), "counts_as_base is only given for new objects")
					return
				case key == "footprint" && !obj.Custom:
					// Saved grid cells carry entity ids across the old
					// footprint (destroy.go)
					l.errs.add(d.at(k), "the footprint of an original building cannot change")
					return
				}
				if objectFieldKinds[key]&(1<<obj.Kind) == 0 {
					l.errs.add(d.at(k), "%s is not a field of %s", key, kindName(obj.Kind))
					return
				}
				if key == "art" {
					name := ObjectID(layer, slot)
					if c, ok := l.customs[[2]int{layer, slot}]; ok {
						name = c.id
					}
					l.objectArt(d, artTarget{layer: layer, slot: slot, kind: obj.Kind, name: name}, v)
					return
				}
				l.objectField(d, o, obj, key, v)
			})
		}
	})
}

func kindName(k int) string {
	switch k {
	case kindUnit:
		return "a unit"
	case kindBuilding:
		return "a building"
	}
	return "a resource"
}

func (l *loader) objectField(d doc, o *overlay, obj assets.ODBObject, key string, v *yaml.Node) {
	at := d.at(v)
	one := func() {
		if x, ok := d.integer(v, l.errs); ok {
			o.set(key, setting{at: at, v: []int64{x}})
		}
	}
	list := func(n int) {
		if xs, ok := d.ints(v, n, l.errs); ok {
			o.set(key, setting{at: at, v: xs})
		}
	}
	switch key {
	case "costs":
		for _, p := range d.pairs(v, l.errs) {
			name, ok := d.str(p.key, l.errs)
			if !ok {
				continue
			}
			layer, slot, ok := objectByName(name)
			if !ok || layer != ResourceLayer {
				l.errs.add(d.at(p.key), "unknown resource %q", name)
				continue
			}
			if x, ok := d.integer(p.val, l.errs); ok {
				o.set("costs."+resourceNames[slot], setting{at: d.at(p.val), v: []int64{int64(slot), x}})
			}
		}
	case "step_cost":
		list(4)
	case "door", "footprint":
		list(2)
	case "producer":
		if l.none(v) {
			o.set(key, setting{at: at, v: []int64{-1}})
			return
		}
		layer, slot, ok := l.objectRef(d, v)
		if !ok {
			return
		}
		// The original marks "never offered" with a unit slot below 0x25
		// (Criminal, Town hall: 36); its own value stays acceptable.
		if bk, _ := l.objectKind(layer, slot); (layer != obj.Layer || bk != kindBuilding) &&
			!(layer == obj.Layer && slot == obj.ProducerSlot) {
			l.errs.add(at, "producer %s is not a building of the same faction", ObjectID(layer, slot))
			return
		}
		o.set(key, setting{at: at, v: []int64{int64(slot)}})
	case "resident":
		// The unit that moves in (.odb +0xD8): a unit of the building's
		// faction, original or pack.
		if l.none(v) {
			o.set(key, setting{at: at, v: []int64{-1}})
			return
		}
		layer, slot, ok := l.objectRef(d, v)
		if !ok {
			return
		}
		if uk, _ := l.objectKind(layer, slot); layer != obj.Layer || uk != kindUnit {
			l.errs.add(at, "resident %s is not a unit of the same faction", ObjectID(layer, slot))
			return
		}
		o.set(key, setting{at: at, v: []int64{int64(slot)}})
	case "counts_as_base", "unique":
		n := deref(v)
		var b bool
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!bool" || n.Decode(&b) != nil {
			l.errs.add(at, "%s: expected true or false, got %q", key, nodeText(n))
			return
		}
		o.set(key, setting{at: at, v: []int64{b2i(b)}})
	case "research":
		if l.none(v) {
			o.set(key, setting{at: at, v: []int64{-1}})
			return
		}
		fac, id, ok := l.researchRef(d, v)
		if !ok {
			return
		}
		if fac != obj.Layer {
			l.errs.add(at, "research %s is not of the object's faction", ResearchID(fac, id))
			return
		}
		o.set(key, setting{at: at, v: []int64{int64(id)}})
	case "weapon":
		if l.none(v) {
			o.set(key, setting{at: at, v: []int64{-1}})
			return
		}
		if id, ok := l.weaponRef(d, v); ok {
			o.set(key, setting{at: at, v: []int64{int64(id)}})
		}
	case "sound":
		// An original effect id, or a pack WAV that gets an id from 70.
		if n := deref(v); n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" {
			if id, ok := l.soundFile(d, v, n.Value); ok {
				o.set(key, setting{at: at, v: []int64{int64(id)}})
			}
			return
		}
		if x, ok := d.integer(v, l.errs); ok {
			if x < 0 || x > OriginalSounds {
				l.errs.add(at, "sound %d is not an original effect (0..%d) or a pack file", x, OriginalSounds)
				return
			}
			o.set(key, setting{at: at, v: []int64{x}})
		}
	case "impact":
		if l.none(v) {
			o.set(key, setting{at: at, v: []int64{-1}})
			return
		}
		if s, ok := l.effectRef(d, v); ok {
			o.set(key, setting{at: at, v: []int64{int64(s)}})
		}
	default:
		one()
	}
}

// none reports a reference given as "none".
func (l *loader) none(v *yaml.Node) bool {
	v = deref(v)
	return v.Kind == yaml.ScalarNode && v.ShortTag() == "!!str" && v.Value == "none"
}

// escape decodes a numeric escape mapping with exactly the given keys.
func (l *loader) escape(d doc, n *yaml.Node, keys ...string) (map[string]*yaml.Node, bool) {
	known := map[string]bool{}
	for _, k := range keys {
		known[k] = true
	}
	got := map[string]*yaml.Node{}
	d.fields(n, l.errs, known, func(key string, _, v *yaml.Node) { got[key] = v })
	for _, k := range keys {
		if got[k] == nil {
			l.errs.add(d.at(n), "%s is missing", k)
			return nil, false
		}
	}
	return got, true
}

// objectKey resolves an object id key: "<faction>.<name>", a resource
// name or {layer, slot}. The record must exist in the base table.
func (l *loader) objectKey(d doc, k *yaml.Node) (layer, slot int, ok bool) {
	return l.objectRef(d, k)
}

func (l *loader) objectRef(d doc, n *yaml.Node) (layer, slot int, ok bool) {
	n = deref(n)
	if n.Kind == yaml.MappingNode {
		m, ok := l.escape(d, n, "layer", "slot")
		if !ok {
			return 0, 0, false
		}
		ly, ok1 := d.integer(m["layer"], l.errs)
		sl, ok2 := d.integer(m["slot"], l.errs)
		if !ok1 || !ok2 {
			return 0, 0, false
		}
		layer, slot = int(ly), int(sl)
	} else {
		name, ok := d.str(n, l.errs)
		if !ok {
			return 0, 0, false
		}
		if ls, custom := l.ids.Objects[name]; custom {
			return ls[0], ls[1], true
		}
		if layer, slot, ok = objectByName(name); !ok {
			l.errs.add(d.at(n), "unknown object %q", name)
			return 0, 0, false
		}
	}
	if _, custom := l.customs[[2]int{layer, slot}]; custom {
		return layer, slot, true
	}
	if _, ok := l.base.ODB.At(layer, slot); !ok {
		l.errs.add(d.at(n), "no object at layer %d slot %d", layer, slot)
		return 0, 0, false
	}
	return layer, slot, true
}

func (l *loader) researchRef(d doc, n *yaml.Node) (fac int, id int32, ok bool) {
	n = deref(n)
	if n.Kind == yaml.MappingNode {
		m, ok := l.escape(d, n, "research", "faction")
		if !ok {
			return 0, 0, false
		}
		f, ok1 := d.str(m["faction"], l.errs)
		x, ok2 := d.integer(m["research"], l.errs)
		if !ok1 || !ok2 {
			return 0, 0, false
		}
		if fac = faction(f); fac < 0 {
			l.errs.add(d.at(m["faction"]), "unknown faction %q (%s)", f, strings.Join(Factions[:], ", "))
			return 0, 0, false
		}
		id = int32(x)
	} else {
		name, ok := d.str(n, l.errs)
		if !ok {
			return 0, 0, false
		}
		if fr, custom := l.ids.Research[name]; custom {
			return fr[0], int32(fr[1]), true
		}
		if fac, id, ok = researchByName(name); !ok {
			l.errs.add(d.at(n), "unknown research %q", name)
			return 0, 0, false
		}
	}
	if l.customResearch[[2]int{fac, int(id)}] {
		return fac, id, true
	}
	if _, ok := l.base.IDB[fac].At(uint32(id)); !ok || id < 0 {
		l.errs.add(d.at(n), "no research %d for %s", id, Factions[fac])
		return 0, 0, false
	}
	return fac, id, true
}

func (l *loader) weaponRef(d doc, n *yaml.Node) (int32, bool) {
	n = deref(n)
	var id int32
	if n.Kind == yaml.MappingNode {
		m, ok := l.escape(d, n, "weapon")
		if !ok {
			return 0, false
		}
		x, ok := d.integer(m["weapon"], l.errs)
		if !ok {
			return 0, false
		}
		id = int32(x)
	} else {
		name, ok := d.str(n, l.errs)
		if !ok {
			return 0, false
		}
		if w, custom := l.ids.Weapons[name]; custom {
			return w, true
		}
		if id, ok = weaponByName(name); !ok {
			l.errs.add(d.at(n), "unknown weapon %q", name)
			return 0, false
		}
	}
	if _, custom := l.customWeapons[id]; custom {
		return id, true
	}
	if l.base.WDB.Weapon(id) == nil {
		l.errs.add(d.at(n), "no weapon %d", id)
		return 0, false
	}
	return id, true
}

func (l *loader) effectRef(d doc, n *yaml.Node) (int, bool) {
	name, ok := d.str(n, l.errs)
	if !ok {
		return 0, false
	}
	slot, ok := effectByName(name)
	if !ok {
		l.errs.add(d.at(n), "unknown effect %q (effect.<slot>)", name)
		return 0, false
	}
	if _, ok := l.base.ODB.At(EffectLayer, slot); !ok {
		l.errs.add(d.at(n), "no effect %d", slot)
		return 0, false
	}
	return slot, true
}

var weaponFields = map[string]bool{"damage": true, "range": true, "speed": true,
	"reload": true, "hit_chance": true, "projectile": true, "extends": true}

// weapons decodes weapons.yaml.
func (l *loader) weapons(d doc) {
	l.sections(d, func(isNew bool, n *yaml.Node) {
		for _, p := range d.pairs(n, l.errs) {
			var id int32
			if isNew {
				name, ok := l.newKey(d, p.key)
				wid, allocated := l.ids.Weapons[name]
				if !ok || !allocated {
					continue
				}
				id = wid
			} else {
				var ok bool
				if id, ok = l.weaponRef(d, p.key); !ok {
					continue
				}
			}
			o := l.weapon(id, d.at(p.key))
			d.fields(p.val, l.errs, weaponFields, func(key string, kn, v *yaml.Node) {
				at := d.at(v)
				switch key {
				case "extends":
					if !isNew {
						l.errs.add(d.at(kn), "extends is only given for new weapons")
					}
				case "damage":
					if xs, ok := d.ints(v, 2, l.errs); ok {
						o.set(key, setting{at: at, v: xs})
					}
				case "projectile":
					if l.none(v) {
						o.set(key, setting{at: at, v: []int64{-1}})
					} else if s, ok := l.effectRef(d, v); ok {
						o.set(key, setting{at: at, v: []int64{int64(s)}})
					}
				default:
					if x, ok := d.integer(v, l.errs); ok {
						o.set(key, setting{at: at, v: []int64{x}})
					}
				}
			})
		}
	})
}

var researchFields = map[string]bool{"cost": true, "prerequisites": true,
	"faction": true, "tech": true}

// research decodes research.yaml.
func (l *loader) research(d doc) {
	l.sections(d, func(isNew bool, n *yaml.Node) {
		for _, p := range d.pairs(n, l.errs) {
			var fac int
			var id int32
			if isNew {
				name, ok := l.newKey(d, p.key)
				fr, allocated := l.ids.Research[name]
				if !ok || !allocated {
					continue
				}
				fac, id = fr[0], int32(fr[1])
			} else {
				var ok bool
				if fac, id, ok = l.researchRef(d, p.key); !ok {
					continue
				}
			}
			o := record(l.m.research, [2]int{fac, int(id)}, d.at(p.key))
			d.fields(p.val, l.errs, researchFields, func(key string, kn, v *yaml.Node) {
				at := d.at(v)
				switch key {
				case "faction":
					if !isNew {
						l.errs.add(d.at(kn), "faction is only given for new research")
					}
				case "tech":
					if !isNew {
						l.errs.add(d.at(kn), "tech is only given for new research")
						return
					}
					if x, ok := d.integer(v, l.errs); ok {
						o.set(key, setting{at: at, v: []int64{x}})
					}
				case "cost":
					if x, ok := d.integer(v, l.errs); ok {
						o.set(key, setting{at: at, v: []int64{x}})
					}
				case "prerequisites":
					seq := deref(v)
					if seq.Kind != yaml.SequenceNode || len(seq.Content) > 3 {
						l.errs.add(at, "prerequisites are a list of up to 3 research ids")
						return
					}
					var ids []int64
					for _, c := range seq.Content {
						f, rid, ok := l.researchRef(d, c)
						if !ok {
							return
						}
						if f != fac {
							l.errs.add(d.at(c), "prerequisite %s is not of %s", ResearchID(f, rid), Factions[fac])
							return
						}
						ids = append(ids, int64(rid))
					}
					o.set(key, setting{at: at, v: ids})
				}
			})
		}
	})
}

var textSections = map[string]bool{"objects": true, "research": true, "labels": true, "mentor": true, "messages": true}

// maxMessage is a script message's length in bytes (a Mentor.tdb record's
// is about as long).
const maxMessage = 255

// text decodes text/<lang>.yaml. Text is converted to Windows-1252 here;
// length limits are checked after the merge.
func (l *loader) text(d doc) {
	if d.root == nil {
		return
	}
	conv := func(n *yaml.Node) (string, bool) {
		s, ok := d.str(n, l.errs)
		if !ok {
			return "", false
		}
		c, err := ToCP1252(s)
		if err != nil {
			l.errs.add(d.at(n), "%v", err)
			return "", false
		}
		return c, true
	}
	d.fields(d.root, l.errs, textSections, func(section string, _, v *yaml.Node) {
		for _, p := range d.pairs(v, l.errs) {
			switch section {
			case "objects":
				layer, slot, ok := l.objectKey(d, p.key)
				if !ok {
					continue
				}
				o := record(l.m.objects, [2]int{layer, slot}, d.at(p.key))
				d.fields(p.val, l.errs, map[string]bool{"name": true}, func(key string, _, v *yaml.Node) {
					if s, ok := conv(v); ok {
						o.set(key, setting{at: d.at(v), s: s})
					}
				})
			case "research":
				fac, id, ok := l.researchRef(d, p.key)
				if !ok {
					continue
				}
				o := record(l.m.research, [2]int{fac, int(id)}, d.at(p.key))
				d.fields(p.val, l.errs, map[string]bool{"name": true, "description": true}, func(key string, _, v *yaml.Node) {
					if s, ok := conv(v); ok {
						o.set(key, setting{at: d.at(v), s: s})
					}
				})
			case "messages":
				// Script messages, by key, per pack.
				key, ok := d.str(p.key, l.errs)
				if !ok {
					continue
				}
				if !idPattern.MatchString(key) {
					l.errs.add(d.at(p.key), "message key %q must match [a-z0-9_]+", key)
					continue
				}
				s, ok := conv(p.val)
				if !ok {
					continue
				}
				if len(s) > maxMessage {
					l.errs.add(d.at(p.val), "message is %d bytes, at most %d", len(s), maxMessage)
					continue
				}
				if l.messages != nil {
					if l.messages[l.pack] == nil {
						l.messages[l.pack] = map[string][]byte{}
					}
					if _, have := l.messages[l.pack][key]; !have || !l.fallback {
						l.messages[l.pack][key] = []byte(s)
					}
				}
			case "labels", "mentor":
				id, ok := d.integer(p.key, l.errs)
				if !ok {
					continue
				}
				table, into := l.base.Labels, l.m.labels
				if section == "mentor" {
					table, into = l.base.Mentor, l.m.mentor
				}
				if _, exists := table.Text(uint32(id)); !exists || id < 0 {
					l.errs.add(d.at(p.key), "%s has no text %d", section, id)
					continue
				}
				if s, ok := conv(p.val); ok {
					into[uint32(id)] = setting{at: d.at(p.val), s: s}
				}
			}
		}
	})
}
