package sim

import "github.com/Yeti47/open-nations/internal/assets"

// Mission checks: the local human's task 0x2D tests the mission record's
// condition slots every 50 ticks and posts event 0x3C (OnMissionEnd) when
// the mission is won or lost.

// missionPeriod is the 0x2D's re-run delay.
const missionPeriod = 50

// Event 0x3C results.
const (
	MissionLost = 0
	MissionWon  = 1
	// MissionObjectLimit is result 2 (DV.tdb 319): the object id table is
	// full, posted by the object constructor the original.
	MissionObjectLimit = 2
)

// SetMission gives the mission check its record; nil means no mission,
// which only ends a game when the player is out.
func (w *World) SetMission(m *assets.Mission) { w.mission = m }

// missionEnd is event 0x3C posted to the player's view.
func (w *World) missionEnd(p *assets.PlayerState, result int) {
	if w.OnMissionEnd != nil {
		w.OnMissionEnd(p.ID, result)
	}
}

// runMissionCheck runs the mission check for player p.
func (w *World) runMissionCheck(p *assets.PlayerState) int {
	if w.scripts != nil && !p.Out { // [enhancement] sim_scripts:
		if r, ok := w.scripts.MissionCheck(w, p.ID); ok {
			w.missionEnd(p, r)
			return 0
		}
	}
	if w.network {
		return w.runNetworkCheck(p)
	}
	if p.Out {
		w.missionEnd(p, MissionLost)
		return 0
	}
	if w.mission == nil {
		return missionPeriod
	}
	won := true
	for _, c := range w.mission.Conditions {
		if c.Type == 0 {
			continue
		}
		hold := w.missionTest(p, c)
		switch {
		case !hold && !c.Lose:
			won = false
		case hold && c.Lose:
			w.missionEnd(p, MissionLost)
		}
	}
	if !won {
		return missionPeriod
	}
	w.missionEnd(p, MissionWon)
	return 0
}

// runNetworkCheck: won once every other player is out, lost when p is
// out; the .mdb conditions are not tested.
// [deviation] The original posts the network win every run while p lives;
// the port posts it once per player.
func (w *World) runNetworkCheck(p *assets.PlayerState) int {
	others := true
	for i := range w.save.Players {
		if o := &w.save.Players[i]; o.ID != p.ID && !o.Out {
			others = false
		}
	}
	if w.netResult == nil {
		w.netResult = map[int32]int{}
	}
	if others && !p.Out {
		if _, done := w.netResult[p.ID]; !done {
			w.netResult[p.ID] = MissionWon
			w.missionEnd(p, MissionWon)
		}
	}
	if p.Out {
		w.netResult[p.ID] = MissionLost
		w.missionEnd(p, MissionLost)
		return 0
	}
	return missionPeriod
}

// nthCity is the condition tests' walk of a player's +0x234 list: the
// n-th city, 1-based; nil for n <= 0 or past the end.
func nthCity(p *assets.PlayerState, n int32) *assets.CityState {
	if p == nil || n <= 0 || int(n) > len(p.Cities) {
		return nil
	}
	return p.Cities[n-1]
}

// missionTest is the table ("Mission conditions").
func (w *World) missionTest(p *assets.PlayerState, c assets.MissionCondition) bool {
	stock := func(city *assets.CityState, r, n int32) bool {
		return city != nil && r >= 0 && int(r) < len(city.Resources) && city.Resources[r] >= n
	}
	// Content packs: conditions count by role union, so a clone counts
	// as its base.
	slotCount := func(city *assets.CityState, slot int32) (int, bool) {
		if city == nil || slot < 0 || int(slot) >= len(city.BuildingSlots) {
			return 0, false
		}
		return w.roleCount(city, int(slot)), true
	}
	switch c.Type {
	case 1:
		return stock(nthCity(p, c.C), c.A, c.B)
	case 2: // at least max(b, 1) finished buildings of slot a
		city := nthCity(p, c.C)
		if city == nil || c.A < 0 || int(c.A) >= len(city.BuildingSlots) {
			return false
		}
		k := int32(0)
		for _, id := range w.roleList(city, int(c.A)) {
			if e := w.entity(uint16(id)); e != nil && e.BuildingState == assets.BuildingFinished {
				if k++; k >= c.B {
					return true
				}
			}
		}
		return false
	case 3:
		city := nthCity(p, c.B)
		return city != nil && city.Finished >= c.A
	case 4: //  (unsigned)
		n, ok := slotCount(nthCity(p, c.C), c.A)
		return ok && uint32(n) >= uint32(c.B)
	case 5:
		city := nthCity(p, c.B)
		return city != nil && city.Population >= c.A
	case 6: // criminal % +0x4A4
		city := nthCity(p, c.B)
		return city != nil && city.Motivation[0] <= c.A
	case 7: // overall +0x4B4
		city := nthCity(p, c.B)
		return city != nil && city.Motivation[4] >= c.A
	case 8: // wishes +0x4D0 (unsigned)
		city := nthCity(p, c.B)
		return city != nil && uint32(len(city.Wishes)) <= uint32(c.A)
	case 9:
		city := nthCity(p, c.B)
		return city != nil && uint32(len(city.Wishes)) >= uint32(c.A)
	case 10:
		city := nthCity(p, c.B)
		return city != nil && city.Motivation[4] <= c.A
	case 11: // relation between p's faction and a
		return w.save.Relations.Relation(p.ID, c.A) == c.B
	case 12: // player a's city c has no slot-b building
		// [deviation] the original dereferences a missing player.
		o, ok := w.save.PlayerByID(int(c.A))
		if !ok {
			return false
		}
		n, ok := slotCount(nthCity(o, c.C), c.B)
		return ok && n == 0
	case 13:
		o, ok := w.save.PlayerByID(int(c.A))
		return !ok || o.Out
	case 14: // player 1's city c
		o, ok := w.save.PlayerByID(1)
		return ok && stock(nthCity(o, c.C), c.A, c.B)
	case 15: //  (unsigned)
		n, ok := slotCount(nthCity(p, c.C), c.A)
		return ok && uint32(n) <= uint32(c.B)
	case 16:
		return p.Gold >= c.A
	}
	return false
}

// objectLimit is the full-table branch of the object constructor (no free
// id in the 65,536-entry table while no load runs): every player's view
// gets event 0x3C with result 2 and the scheduler is suspended (+6 = 1).
// The original goes on building the object with id -1; the port's callers
// just skip the creation.
// [deviation] The half-built object is never created.
func (w *World) objectLimit() {
	w.halted = true
	if w.save == nil {
		return
	}
	for i := range w.save.Players {
		w.missionEnd(&w.save.Players[i], MissionObjectLimit)
	}
}
