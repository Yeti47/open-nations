package main

import (
	"log"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// The side panel's city listbox: the view events 0x1C/0x41/0x4C/0x5E arrive
// through sim.OnCityList; the rows take a left and a right release (event
// 0x1D), the bubbles a click.

// initCityList is the game start's posting: every founded city of every
// player, in list order, as event 0x1C, then 0x41 for the player's active
// city. Only a non-AI player owns an event queue, so a save whose local
// player is AI-flagged shows an empty list.
func (g *game) initCityList() {
	g.cityList = ui.NewCityList()
	g.cityHover = -1
	if g.save == nil {
		return
	}
	me, ok := g.save.PlayerByID(g.player)
	if !ok || me.AI {
		return
	}
	for i := range g.save.Players {
		p := &g.save.Players[i]
		if int(p.ID) != g.player {
			continue
		}
		for _, c := range p.Cities {
			if c.Founded {
				g.cityList.Announce(c.ID, c.Name)
			}
		}
	}
	if c, ok := me.ActiveCity(); ok && c.Founded {
		g.cityList.Select(c.ID)
	}
}

// onCityList applies a sim event to the list. Only the local faction's
// list is shown.
func (g *game) onCityList(ev sim.CityListEvent) {
	if int(ev.Player) != g.player || int(ev.Faction) != g.player || g.cityList == nil {
		return
	}
	switch ev.Kind {
	case sim.CityListAnnounce:
		g.cityList.Announce(ev.City, ev.Name)
	case sim.CityListSelect:
		g.cityList.Select(ev.City)
	case sim.CityListRemove:
		g.cityList.Remove(ev.City)
	case sim.CityListStatus:
		g.cityList.SetStatus(ev.City, ev.Status)
	}
}

// cityHitAt is the list widget under the panel point (x, y).
func (g *game) cityHitAt(x, y int) ui.CityHit {
	if g.cityList == nil || g.uiRenderer == nil {
		return ui.CityHit{}
	}
	return g.uiRenderer.CityListAt(g.cityList, x, y)
}

// cityScrollAt is -1/+1 over a shown arrow of the list, else
// 0.
func (g *game) cityScrollAt(x, y int) int {
	if g.cityList == nil || g.uiRenderer == nil {
		return 0
	}
	return g.uiRenderer.ScrollAt(ui.CityListBox, len(g.cityList.Rows), g.cityList.Offset, x, y)
}

// clickCityRow is the row's left release the original: event 0x0D makes the
// city the active one, then slot 7 selects the row.
func (g *game) clickCityRow(row int) {
	if g.cityList == nil || row < 0 || row >= len(g.cityList.Rows) || g.sim == nil {
		return
	}
	id := g.cityList.Rows[row].ID
	g.issue(sim.Command{Op: sim.CmdActiveCity, Args: []int32{id}})
	g.cityList.Select(id)
	log.Printf("ui: city list click -> event 0x0D city %d", id)
}

// jumpToCity is the row's right release the original and its event 0x1D: the
// camera goes to the cell (x - cols/2, y - rows/2) of the city centre with
// the footprint of the faction's Town hall (event 0x1F), the list selects the
// city (0x41) and it becomes the active one.
func (g *game) jumpToCity(row int) {
	if g.cityList == nil || row < 0 || row >= len(g.cityList.Rows) || g.sim == nil || g.save == nil {
		return
	}
	id := g.cityList.Rows[row].ID
	p, ok := g.save.PlayerByID(g.player)
	if !ok {
		return
	}
	c, ok := p.CityByID(id)
	if !ok {
		return
	}
	x, y := cityViewCell(g.save, g.odb, g.player, c)
	g.jumpToCell(x, y)
	g.cityList.Select(id)
	g.issue(sim.Command{Op: sim.CmdActiveCity, Args: []int32{id}})
	log.Printf("ui: city list right click -> event 0x1D city %d at (%d,%d)", id, x, y)
}

// clickCityBubble is a bubble's click (argument city << 16 | object id): the
// selection is cleared; with id 0xFFFF the city becomes active (0x0D) and the
// needs panel opens (0x1A, command 7); otherwise the Laboratory is selected
// alone (0x28, which switches the active city) and the research panel opens
// (0x1A, command 2).
func (g *game) clickCityBubble(arg uint32) {
	if g.sim == nil || g.save == nil {
		return
	}
	city, id := int32(arg>>16), uint16(arg)
	if id == 0xFFFF {
		g.setSelection(nil)
		g.issue(sim.Command{Op: sim.CmdActiveCity, Args: []int32{city}})
		g.routeCommand(ui.CommandMotivation)
		return
	}
	e, ok := g.save.EntityByID(id)
	if !ok || !e.HasArt {
		// [deviation] The original has already deselected the objects here
		// (no event 0x28 follows); the port leaves the selection alone.
		return
	}
	g.setSelection([]assets.Entity{e})
	g.routeCommand(ui.CommandResearch)
}

// switchActiveCity is event 0x28's active-city switch: with exactly one own
// kind-1 building selected whose city differs from the active one, that city
// becomes active and 0x41 selects it in the list.
func (g *game) switchActiveCity() {
	if g.sim == nil || g.save == nil || len(g.selection) != 1 {
		return
	}
	e := g.selection[0]
	if e.Kind != 1 || e.Layer != g.player {
		return
	}
	p, ok := g.save.PlayerByID(g.player)
	if !ok || e.CityID == p.ActiveCityID {
		return
	}
	g.issue(sim.Command{Op: sim.CmdActiveCity, Args: []int32{e.CityID}})
	if g.cityList != nil {
		g.cityList.Select(e.CityID)
	}
}

// releaseCityList is the left release over the list: a row (0x202 on the
// pressed row) runs the row's action and the click sound, a bubble its
// callback, an arrow scrolls one row.
func (g *game) releaseCityList(x, y int) {
	hit := g.cityHitAt(x, y)
	if g.pressedCity != 0 && hit.Kind == ui.CityHitRow && hit.Row == g.pressedCity-1 {
		g.clickCityRow(hit.Row)
		g.audio.effect(buttonSound)
	}
	if g.pressedBubble != nil && hit.Kind == ui.CityHitBubble && hit.Arg == *g.pressedBubble {
		g.audio.effect(buttonSound)
		g.clickCityBubble(hit.Arg)
	}
	if g.pressedCityScroll != 0 && g.pressedCityScroll == g.cityScrollAt(x, y) && g.cityList != nil {
		g.cityList.Offset = ui.CityListBox.ClampOffset(len(g.cityList.Rows), g.cityList.Offset+g.pressedCityScroll)
	}
	g.pressedCity, g.pressedBubble, g.pressedCityScroll = 0, nil, 0
}

// cityViewCell is event 0x1D's camera cell for a city: its centre less
// half the faction's Town-hall footprint, wrapped by the map size mask
// (+0x0D).
func cityViewCell(sg *assets.Savegame, odb *assets.ODB, faction int, c *assets.CityState) (x, y int) {
	rows, cols := 0, 0
	if odb != nil {
		if obj, ok := odb.At(faction, assets.SlotTownHall); ok {
			rows, cols = obj.Rows, obj.Cols
		}
	}
	x, y = int(c.X)-(cols>>1), int(c.Y)-(rows>>1)
	if mask := sg.N - 1; mask > 0 {
		x, y = x&mask, y&mask
	}
	return x, y
}

// ownStartCell is a network player's start view: the camera cell of its
// first founded city (cityViewCell), else its first unit's cell (a new
// map's City founder). The save's camera and seen area are the reference
// faction's.
func ownStartCell(sg *assets.Savegame, odb *assets.ODB, faction int) (x, y int, ok bool) {
	if p, found := sg.PlayerByID(faction); found {
		for _, c := range p.Cities {
			if c != nil && c.Founded {
				x, y = cityViewCell(sg, odb, faction, c)
				return x, y, true
			}
		}
	}
	for _, e := range sg.Entities {
		if e.Kind == 0 && int(e.Owner) == faction && e.HasArt {
			return e.X, e.Y, true
		}
	}
	return 0, 0, false
}
