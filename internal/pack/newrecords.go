package pack

import (
	"go.yaml.in/yaml/v3"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Reserved custom id ranges.
const (
	CustomSlotBase     = assets.CustomSlotBase     // object slots, one counter for all layers
	CustomResearchBase = assets.CustomResearchBase // research ids per faction
	CustomWeaponBase   = 128                       // weapon ids, up to MaxWeaponID
	MaxWeaponID        = 255                       // LoadWDB's cap
)

// IDs are the custom id map: every pack record's id and what it was
// allocated, as recorded in the sidecar.
type IDs struct {
	Objects  map[string][2]int `json:"objects,omitempty"`  // id → (layer, slot)
	Research map[string][2]int `json:"research,omitempty"` // id → (faction, research id)
	Weapons  map[string]int32  `json:"weapons,omitempty"`  // id → weapon id
}

func newIDs() *IDs {
	return &IDs{Objects: map[string][2]int{}, Research: map[string][2]int{}, Weapons: map[string]int32{}}
}

// Empty reports no custom record.
func (ids *IDs) Empty() bool {
	return ids == nil || len(ids.Objects)+len(ids.Research)+len(ids.Weapons) == 0
}

// customObject is an allocated pack object: its kind and the record it
// extends (an original or an earlier pack object of the same layer).
type customObject struct {
	kind    int
	extends [2]int
	pack    string
	id      string
}

// reservedPackIDs may not be pack ids: they prefix the original ids.
var reservedPackIDs = map[string]bool{"amazons": true, "pimmons": true, "sajiki": true,
	"research": true, "weapon": true, "effect": true}

// allocate is pass 1 over a pack's content: every new record gets its id
// in pack order, file order (lexical) and record order, before any field
// is decoded, so records may name each other in any file.
func (l *loader) allocate(d doc, kind string) {
	if d.root == nil {
		return
	}
	for _, sec := range d.pairs(d.root, l.errs) {
		if sec.key.Value != "new" {
			continue
		}
		for _, p := range d.pairs(sec.val, l.errs) {
			name, ok := d.str(p.key, l.errs)
			if !ok {
				continue
			}
			if !idPattern.MatchString(name) {
				l.errs.add(d.at(p.key), "new record name %q must match [a-z0-9_]+", name)
				continue
			}
			id := l.pack + "." + name
			val := deref(p.val)
			switch kind {
			case "objects":
				if _, dup := l.ids.Objects[id]; dup {
					l.errs.add(d.at(p.key), "object %s is defined twice", id)
					continue
				}
				ext := l.child(d, val, "extends")
				if ext == nil {
					l.errs.add(d.at(p.key), "%s: extends is required", id)
					continue
				}
				bl, bs, ok := l.objectRef(d, ext)
				if !ok {
					continue
				}
				kind, _ := l.objectKind(bl, bs)
				if bl > 2 || kind > kindBuilding {
					l.errs.add(d.at(ext), "%s: only units and buildings of a faction can be extended", id)
					continue
				}
				slot := l.nextSlot
				l.nextSlot++
				l.ids.Objects[id] = [2]int{bl, slot}
				l.customs[[2]int{bl, slot}] = customObject{kind: kind, extends: [2]int{bl, bs}, pack: l.pack, id: id}
				o := record(l.m.objects, [2]int{bl, slot}, d.at(p.key))
				o.set("extends", setting{at: d.at(ext), v: []int64{int64(bl), int64(bs)}})
			case "weapons":
				if _, dup := l.ids.Weapons[id]; dup {
					l.errs.add(d.at(p.key), "weapon %s is defined twice", id)
					continue
				}
				ext := l.child(d, val, "extends")
				if ext == nil {
					l.errs.add(d.at(p.key), "%s: extends is required", id)
					continue
				}
				base, ok := l.weaponRef(d, ext)
				if !ok {
					continue
				}
				if l.nextWeapon > MaxWeaponID {
					l.errs.add(d.at(p.key), "%s: more than %d new weapons", id, MaxWeaponID-CustomWeaponBase+1)
					continue
				}
				wid := l.nextWeapon
				l.nextWeapon++
				l.ids.Weapons[id] = wid
				l.customWeapons[wid] = base
				o := l.weapon(wid, d.at(p.key))
				o.set("extends", setting{at: d.at(ext), v: []int64{int64(base)}})
				o.set("id", setting{at: d.at(p.key), s: id})
			case "research":
				if _, dup := l.ids.Research[id]; dup {
					l.errs.add(d.at(p.key), "research %s is defined twice", id)
					continue
				}
				fn := l.child(d, val, "faction")
				if fn == nil {
					l.errs.add(d.at(p.key), "%s: faction is required", id)
					continue
				}
				f, ok := d.str(fn, l.errs)
				if !ok {
					continue
				}
				fac := faction(f)
				if fac < 0 {
					l.errs.add(d.at(fn), "unknown faction %q", f)
					continue
				}
				rid := l.nextResearch[fac]
				l.nextResearch[fac]++
				l.ids.Research[id] = [2]int{fac, int(rid)}
				l.customResearch[[2]int{fac, int(rid)}] = true
				o := record(l.m.research, [2]int{fac, int(rid)}, d.at(p.key))
				o.set("new", setting{at: d.at(p.key)})
			}
		}
	}
}

// child is a mapping's value for key, or nil.
func (l *loader) child(d doc, n *yaml.Node, key string) *yaml.Node {
	var errs Errors // reported by the field pass
	for _, p := range d.pairs(n, &errs) {
		if p.key.Kind == yaml.ScalarNode && p.key.Value == key {
			return deref(p.val)
		}
	}
	return nil
}

func (l *loader) weapon(id int32, at pos) *overlay {
	o := l.m.weapons[id]
	if o == nil {
		o = &overlay{at: at, fields: map[string]setting{}}
		l.m.weapons[id] = o
	}
	return o
}

// objectKind is the kind of an original or allocated object.
func (l *loader) objectKind(layer, slot int) (int, bool) {
	if c, ok := l.customs[[2]int{layer, slot}]; ok {
		return c.kind, true
	}
	o, ok := l.base.ODB.At(layer, slot)
	return o.Kind, ok
}

// newKey resolves a "new" section key (a bare name) to its allocation.
func (l *loader) newKey(d doc, k *yaml.Node) (string, bool) {
	name, ok := d.str(k, l.errs)
	if !ok {
		return "", false
	}
	return l.pack + "." + name, true
}
