package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Relation producers: event 0x5B is built for (a, b, kind) and executed by
// World.setRelation. Five routines build it: the diplomacy
// panel and the Diplomat mission, ported in diplomat.go, and the three
// here.

// relationWar is kind 1; relationNone is 0, the state before any contact.
const (
	relationNone = 0
	relationWar  = 1
)

// hitRelation is the end of the hit task: when the two factions' node
// (the .odb +0xA0 of the attacker and of the target) has state >= 2
// (armistice or peace), the hit declares war.
func (w *World) hitRelation(attacker, target int32) {
	if w.save.Relations.Relation(attacker, target) >= 2 {
		w.setRelation(attacker, target, relationWar)
	}
}

// finishedEmbassy is the test both Embassy producers use on a city: its
// slot-0x2A list (city +0x2B0, count +0x2B4) is not empty and the first
// listed Embassy is finished (+0xB0 == 2).
func (w *World) finishedEmbassy(c *assets.CityState) bool {
	head, ok := w.roleHead(c, slotEmbassy)
	if !ok {
		return false
	}
	e := w.entity(head)
	return e != nil && e.BuildingState == assets.BuildingFinished
}

// embassyContact is the tail of the original for a finished Embassy of
// player p: with every other player q whose relation is still 0 (no contact)
// and who has a city with a finished Embassy, the pair goes to war.
func (w *World) embassyContact(p *assets.PlayerState) {
	for q := int32(0); q < 3; q++ {
		other, ok := w.save.PlayerByID(int(q))
		if !ok || q == p.ID || w.save.Relations.Relation(p.ID, q) != relationNone {
			continue
		}
		for _, c := range other.Cities {
			if w.finishedEmbassy(c) {
				w.setRelation(p.ID, q, relationWar)
				break
			}
		}
	}
}

// embassyLost is the Embassy branch: unless one of the player's cities
// still has a finished Embassy, every relation that is not 0 (or has no
// node) is reset to 0.
func (w *World) embassyLost(p *assets.PlayerState) {
	for _, c := range p.Cities {
		if w.finishedEmbassy(c) {
			return
		}
	}
	for q := int32(0); q < 3; q++ {
		if _, ok := w.save.PlayerByID(int(q)); !ok || q == p.ID {
			continue
		}
		if w.save.Relations.Relation(p.ID, q) != relationNone {
			w.setRelation(p.ID, q, relationNone)
		}
	}
}
