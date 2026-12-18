package sim

import "github.com/Yeti47/open-nations/internal/assets"

// City listbox events: the sim posts the view events the side panel's list
// consumes through OnCityList to the non-AI players, whose views own an event
// queue (player +0x25C).

// CityListKind is the view event kind.
type CityListKind uint8

const (
	CityListAnnounce CityListKind = iota // 0x1C: city name entry
	CityListSelect                       // 0x41: select a city
	CityListRemove                       // 0x4C: city destroyed
	CityListStatus                       // 0x5E: status bubbles
)

// CityStatus is event 0x5E's payload (+0x0C..+0x10).
type CityStatus struct {
	// Research is +0x0C: a finished Laboratory is listed and no research
	// runs or the research slider is 0.
	Research bool
	// Lab is +0x10: the first Laboratory's id, 0xFFFF without one.
	Lab uint16
	// Food is +0x0D: city +0x4A8 (food supply %) below 100.
	Food bool
	// Crime is +0x0E: the byte of city +0x4A4 (criminal %).
	Crime uint8
	// Wish is +0x0F: city +0x4AC below 100.
	Wish bool
}

// CityListEvent is one posted event for the player Player.
type CityListEvent struct {
	Kind    CityListKind
	Player  int32 // the receiving (non-AI) player
	City    int32 // city +0x24
	Faction int32 // the owner's faction (+0x10 of the owner); 0x1C and 0x4C
	Name    string
	Status  CityStatus
}

// postCityList delivers ev to every non-AI player (all=true: the queue
// list) or to owner only.
func (w *World) postCityList(ev CityListEvent, owner *assets.PlayerState, all bool) {
	if w.OnCityList == nil {
		return
	}
	for i := range w.save.Players {
		p := &w.save.Players[i]
		if p.AI || (!all && p != owner) {
			continue
		}
		ev.Player = p.ID
		w.OnCityList(ev)
	}
}

// AnnounceCity is event 0x1C for c: founding, the rename and the game start
// post it.
func (w *World) AnnounceCity(p *assets.PlayerState, c *assets.CityState) {
	w.postCityList(CityListEvent{Kind: CityListAnnounce, City: c.ID, Faction: p.ID, Name: c.Name}, p, true)
}

// selectCity is event 0x41 for player p (the receiving queue).
func (w *World) selectCity(p *assets.PlayerState, id int32) {
	w.postCityList(CityListEvent{Kind: CityListSelect, City: id, Faction: p.ID}, p, false)
}

// removeCity is event 0x4C: every queue drops the city.
func (w *World) removeCity(p *assets.PlayerState, c *assets.CityState) {
	w.postCityList(CityListEvent{Kind: CityListRemove, City: c.ID, Faction: p.ID}, p, true)
}

// cityStatus is the original's flags from the city's current fields.
func (w *World) cityStatus(c *assets.CityState) CityStatus {
	st := CityStatus{Lab: 0xFFFF}
	if head, ok := w.roleHead(c, assets.SlotLaboratory); ok {
		if lab := w.entity(head); lab != nil && lab.BuildingState == assets.BuildingFinished {
			st.Research = c.ActiveResearch == -1 || c.ResearchRate == 0
			st.Lab = lab.ID
		}
	}
	st.Food = c.Motivation[1] < 100
	st.Crime = uint8(c.Motivation[0])
	st.Wish = c.Motivation[2] < 100
	return st
}

// postCityStatus is event 0x5E: the original posts it to its owner after it
// recomputed the city's metrics (not in its reset branch).
func (w *World) postCityStatus(p *assets.PlayerState, c *assets.CityState) {
	if w.OnCityList == nil {
		return
	}
	w.postCityList(CityListEvent{Kind: CityListStatus, City: c.ID, Faction: p.ID, Status: w.cityStatus(c)}, p, false)
}
