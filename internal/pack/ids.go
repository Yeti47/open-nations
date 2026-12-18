package pack

import (
	"fmt"
	"strconv"
	"strings"
)

// Factions are the pack names of the faction layers 0..2; the
// index is the layer and the player id.
var Factions = [3]string{"amazons", "pimmons", "sajiki"}

// ResourceLayer is the .odb layer of the resources (slots 0..8) and
// EffectLayer the layer of the effects and projectiles.
const (
	ResourceLayer = 6
	EffectLayer   = 7
)

// weaponNames are the dv.wdb ids by index. The file's names are German
// internal names (KampfBogen), so the table is hand-written.
var weaponNames = [21]string{
	"criminal_knife", "hunting_bow", "rubber_truncheon", "battle_bow", "sabotage_bomb",
	"short_sword", "sword", "alchemist_1", "alchemist_2", "catapult",
	"cannon", "crossbow", "pimmon_magician", "mighty_pimmon_magician", "drachofiterus",
	"nectarus", "explodus", "hunting_spear", "fireball", "spitpack",
	"heal",
}

// NormalizeName is the id form of an English name: lower case,
// apostrophes dropped, every other run of non-alphanumerics one '_'.
func NormalizeName(s string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r == '\'':
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			if under && b.Len() > 0 {
				b.WriteByte('_')
			}
			under = false
			b.WriteRune(r)
		default:
			under = true
		}
	}
	return b.String()
}

// faction is the layer of a faction name, or -1.
func faction(name string) int {
	for i, f := range Factions {
		if f == name {
			return i
		}
	}
	return -1
}

// objectByName resolves "<faction>.<name>" or a resource name to its
// (layer, slot).
func objectByName(id string) (layer, slot int, ok bool) {
	if f, name, dot := strings.Cut(id, "."); dot {
		l := faction(f)
		if l < 0 {
			return 0, 0, false
		}
		for s, n := range objectNames[l] {
			if n != "" && n == name {
				return l, s, true
			}
		}
		return 0, 0, false
	}
	for s, n := range resourceNames {
		if n == id {
			return ResourceLayer, s, true
		}
	}
	return 0, 0, false
}

// ObjectID is the pack id of an original object, or its numeric escape.
func ObjectID(layer, slot int) string {
	switch {
	case layer >= 0 && layer < 3 && slot >= 0 && slot < len(objectNames[layer]) && objectNames[layer][slot] != "":
		return Factions[layer] + "." + objectNames[layer][slot]
	case layer == ResourceLayer && slot >= 0 && slot < len(resourceNames):
		return resourceNames[slot]
	case layer == EffectLayer:
		return "effect." + strconv.Itoa(slot)
	}
	return fmt.Sprintf("{layer: %d, slot: %d}", layer, slot)
}

// weaponByName resolves "weapon.<name>".
func weaponByName(id string) (int32, bool) {
	name, ok := strings.CutPrefix(id, "weapon.")
	if !ok {
		return 0, false
	}
	for i, n := range weaponNames {
		if n == name {
			return int32(i), true
		}
	}
	return 0, false
}

// WeaponID is the pack id of an original weapon.
func WeaponID(id int32) string {
	if id >= 0 && int(id) < len(weaponNames) {
		return "weapon." + weaponNames[id]
	}
	return fmt.Sprintf("{weapon: %d}", id)
}

// researchByName resolves "research.<faction>.<name>".
func researchByName(id string) (fac int, rid int32, ok bool) {
	rest, ok := strings.CutPrefix(id, "research.")
	if !ok {
		return 0, 0, false
	}
	f, name, ok := strings.Cut(rest, ".")
	if !ok {
		return 0, 0, false
	}
	if fac = faction(f); fac < 0 {
		return 0, 0, false
	}
	for i, n := range researchNames[fac] {
		if n == name {
			return fac, int32(i), true
		}
	}
	return 0, 0, false
}

// ResearchID is the pack id of an original research entry.
func ResearchID(fac int, id int32) string {
	if fac >= 0 && fac < 3 && id >= 0 && int(id) < len(researchNames[fac]) {
		return "research." + Factions[fac] + "." + researchNames[fac][id]
	}
	return fmt.Sprintf("{research: %d, faction: %d}", id, fac)
}

// effectByName resolves "effect.<slot>".
func effectByName(id string) (int, bool) {
	s, ok := strings.CutPrefix(id, "effect.")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
