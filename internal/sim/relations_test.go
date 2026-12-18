package sim

import (
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
)

func relationState(w *World, a, b int32) int32 { return w.save.Relations.Relation(a, b) }

// unitOf returns an active unit of the player.
func unitOf(t *testing.T, w *World, player int32) *assets.Entity {
	t.Helper()
	for i := range w.save.Entities {
		e := &w.save.Entities[i]
		if e.Kind == 0 && e.Active && e.Owner == player && e.HP > 0 && e.Layer == int(player) {
			if _, ok := w.units[e.ID]; ok {
				return e
			}
		}
	}
	t.Fatalf("no unit of player %d", player)
	return nil
}

// TestHitDeclaresWar: the end of the hit task raises event 0x5B(attacker,
// target, 1) only for a pair at state >= 2.
func TestHitDeclaresWar(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.037") // players 0 and 1 at war (1)
	a, v := unitOf(t, w, 0), unitOf(t, w, 1)
	dropFlyingHits(w)
	hit := func() {
		w.scheduleHit(a.ID, v.ID, Point{v.X, v.Y}, 0)
		advance(w, 2)
	}
	hit()
	if got := relationState(w, 0, 1); got != 1 {
		t.Fatalf("a hit at war changed the relation to %d", got)
	}
	for _, state := range []int32{2, 3} {
		w.setRelation(0, 1, state)
		dropFlyingHits(w)
		hit()
		if got := relationState(w, 0, 1); got != relationWar {
			t.Errorf("a hit at state %d left the relation at %d, want war", state, got)
		}
	}
	if got := relationState(w, 0, 2); got != 0 {
		t.Errorf("an uninvolved pair changed to %d", got)
	}
}

// TestEmbassyRelations: a player's last finished Embassy leaving resets
// its relations to 0; a finished Embassy completing starts war with a
// player at 0 that has one.
func TestEmbassyRelations(t *testing.T) {
	w := attackedWorld(t, "SAVEGAME.037") // both players have one Embassy, at war
	p0, _ := w.save.PlayerByID(0)
	p1, _ := w.save.PlayerByID(1)
	emb0 := w.entity(uint16(p0.Cities[0].BuildingSlots[slotEmbassy][0]))
	emb1 := w.entity(uint16(p1.Cities[0].BuildingSlots[slotEmbassy][0]))
	if got := relationState(w, 0, 1); got != relationWar {
		t.Fatalf("fixture relation %d, want war", got)
	}
	w.deactivate(emb0)
	if got := relationState(w, 0, 1); got != relationNone {
		t.Fatalf("after the Embassy left: relation %d, want 0", got)
	}
	// Player 1's Embassy still stands: completing player 0's again makes contact.
	w.embassyContact(p0)
	if got := relationState(w, 0, 1); got != relationWar {
		t.Fatalf("after contact: relation %d, want war", got)
	}
	// No contact while the other side has no finished Embassy.
	w.setRelation(0, 1, relationNone)
	emb1.BuildingState = assets.BuildingInactive
	w.embassyContact(p0)
	if got := relationState(w, 0, 1); got != relationNone {
		t.Errorf("contact with an Embassy-less player: relation %d, want 0", got)
	}
	// A second finished Embassy keeps the relations.
	emb1.BuildingState = assets.BuildingFinished
	w.setRelation(0, 1, relationWar)
	emb0.BuildingState = assets.BuildingFinished
	w.embassyLost(p0)
	if got := relationState(w, 0, 1); got != relationWar {
		t.Errorf("a finished Embassy left, yet the relation became %d", got)
	}
}
