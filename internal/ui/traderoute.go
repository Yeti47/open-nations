package ui

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Trade route panel 13.

// NoCity is the 0xFF city byte of events 0x35 and 0x46.
const NoCity = 0xFF

// routeCities is the per-player capacity of event +0x13 (10 bytes).
const routeCities = 10

// TradeRoute is event 0x35 (length 0x29), the data of panel 13,
// built from the first selected unit, a Trader.
type TradeRoute struct {
	// Faction is +0x0F: the target city's owner, else the unit's
	// .odb +0xA0.
	Faction uint8
	// Target / Home are +0x10 / +0x11: the city ids of the Trader's 0x20
	// (+0x28 / +0x24), NoCity without.
	Target, Home uint8
	// Running is +0x12: a 0x20 is found and is not paused.
	Running bool
	// Cities is +0x13 + 10·p: the original's city ids of player p with a
	// finished market (the unit's owner and players at peace with it),
	// NoCity-filled.
	Cities [3][routeCities]uint8
}

// NewTradeRoute builds event 0x35. faction is the unit's .odb +0xA0;
// home, target and targetOwner come from its 0x20 (-1 without), cities
// from the original per player.
func NewTradeRoute(faction int, running bool, home, target, targetOwner int32, cities [3][]int32) TradeRoute {
	ev := TradeRoute{Faction: uint8(faction), Target: NoCity, Home: NoCity, Running: running}
	for p := range ev.Cities {
		for k := range ev.Cities[p] {
			ev.Cities[p][k] = NoCity
		}
		// [deviation] The original writes past 10 cities into the next
		// player's bytes; the port keeps the first 10.
		for k, id := range cities[p] {
			if k < routeCities {
				ev.Cities[p][k] = uint8(id)
			}
		}
	}
	if target != -1 {
		ev.Target, ev.Faction = uint8(target), uint8(targetOwner)
	}
	if home != -1 {
		ev.Home = uint8(home)
	}
	return ev
}

// CityNames is the UI's city-name list of faction f (+0x48 + f·0x0C):
// one (name, id) per founded city, in the order the load and founding
// post them.
func CityNames(s *assets.Savegame, f int) []ListRow {
	p, ok := s.PlayerByID(f)
	if !ok {
		return nil
	}
	var rows []ListRow
	for i := range p.Cities {
		if c := p.Cities[i]; c.Founded {
			rows = append(rows, ListRow{ID: c.ID, Text: c.Name})
		}
	}
	return rows
}

// The home and target lists (a LISTBOX at window (1, 0x191) and
// (1, 0x1F5); items (8, 11)..(153, 58)).
var (
	RouteHomeList   = ListBox{X: PanelX + 1, Y: 0x191, ItemLeft: 8, ItemTop: 0x0B, ItemRight: 0x99, ItemBot: 0x3A}
	RouteTargetList = ListBox{X: PanelX + 1, Y: 0x1F5, ItemLeft: 8, ItemTop: 0x0B, ItemRight: 0x99, ItemBot: 0x3A}
)

// Button rectangles of HANDELSTART / HANDELSTOP (the original at panel
// (10, 35) and (40, 35)).
var (
	RouteStartRect = panelRectWH(10, 0x23, marketButton, marketButton)
	RouteStopRect  = panelRectWH(0x28, 0x23, marketButton, marketButton)
)

// TradeRouteView is panel 13's state: the globals (home), (target),
// (faction) and the panel's two lists and buttons.
type TradeRouteView struct {
	Event                 TradeRoute
	Home, Target, Faction int
	HomeList, TargetList  ListState
	StartEnabled          bool
	StopEnabled           bool
}

// valid is the draw's route test: both cities set and different.
func (v *TradeRouteView) valid() bool {
	return v.Home != NoCity && v.Target != NoCity && v.Home != v.Target
}

// Sync is the draw the original, run on every build and 0x2F refresh:
// the globals take the event's cities and faction; start/stop are both
// disabled for an invalid route, else start while not running and stop
// while running; both lists are rebuilt (scroll offset 0) and select
// their city when it is listed.
func (v *TradeRouteView) Sync(ev TradeRoute, names func(f int) []ListRow, local int) {
	v.Event = ev
	v.Home, v.Target, v.Faction = int(ev.Home), int(ev.Target), int(ev.Faction)
	v.StartEnabled, v.StopEnabled = false, false
	if v.valid() {
		v.StartEnabled, v.StopEnabled = !ev.Running, ev.Running
	}
	v.HomeList = ListState{Rows: routeRows(ev, names, local), Selected: -1}
	if v.HomeList.Contains(int32(v.Home)) {
		v.HomeList.Selected = int32(v.Home)
	}
	v.TargetList = ListState{Rows: routeRows(ev, names, v.Faction), Selected: -1}
	if v.TargetList.Contains(int32(v.Target)) {
		v.TargetList.Selected = int32(v.Target)
	}
}

// routeRows is the draw's list fill for faction f: for each event city
// id up to the first NoCity, every name-list entry with that id.
func routeRows(ev TradeRoute, names func(f int) []ListRow, f int) []ListRow {
	if f < 0 || f >= len(ev.Cities) || names == nil {
		return nil
	}
	all := names(f)
	var rows []ListRow
	for _, id := range ev.Cities[f] {
		if id == NoCity {
			break
		}
		for _, n := range all {
			if n.ID == int32(id) {
				rows = append(rows, n)
			}
		}
	}
	return rows
}

// SelectHome is the home list's callback: a new city becomes the home
// global and the caller posts event 0x46 (faction, home, NoCity); a
// valid route enables start. It reports whether the event is posted.
func (v *TradeRouteView) SelectHome(id int32) bool {
	v.HomeList.Selected = id
	if v.Home == int(id) {
		return false
	}
	v.Home = int(id)
	if v.valid() {
		v.StartEnabled = true
	}
	return true
}

// SelectTarget is the target list's callback, posting 0x46
// (faction, NoCity, target).
func (v *TradeRouteView) SelectTarget(id int32) bool {
	v.TargetList.Selected = id
	if v.Target == int(id) {
		return false
	}
	v.Target = int(id)
	if v.valid() {
		v.StartEnabled = true
	}
	return true
}

// SelectFaction is the tab callback: another faction becomes the
// faction global and the target list is refilled with its cities (no
// event; the selection id and the target global stay).
func (v *TradeRouteView) SelectFaction(f int, names func(f int) []ListRow) {
	if f == v.Faction {
		return
	}
	v.Faction = f
	v.TargetList.Rows = routeRows(v.Event, names, f)
	v.TargetList.Offset = 0
}

// Start: with both cities set, start is disabled, stop enabled and the
// caller posts 0x46 (faction, home, target).
func (v *TradeRouteView) Start() bool {
	if v.Home == NoCity || v.Target == NoCity {
		return false
	}
	v.StartEnabled, v.StopEnabled = false, true
	return true
}

// Stop: start enabled, stop disabled, event 0x47.
func (v *TradeRouteView) Stop() {
	v.StartEnabled, v.StopEnabled = true, false
}

// TradeRouteWidgetKind tells the panel's buttons apart.
type TradeRouteWidgetKind int

const (
	RouteStart TradeRouteWidgetKind = iota
	RouteStop
	RouteTab // ID: faction
)

// TradeRouteWidget is one button at screen coordinates.
type TradeRouteWidget struct {
	Kind     TradeRouteWidgetKind
	ID       int
	Rect     image.Rectangle
	Disabled bool
	Checked  bool
}

// Widgets are start, stop and the faction tabs (the original, sprite
// [p], at (10 + 30·k, 140) for the k-th player with a listed city,
// checked for the faction global).
func (v *TradeRouteView) Widgets() []TradeRouteWidget {
	out := []TradeRouteWidget{
		{Kind: RouteStart, Rect: RouteStartRect, Disabled: !v.StartEnabled},
		{Kind: RouteStop, Rect: RouteStopRect, Disabled: !v.StopEnabled},
	}
	x := 10
	for p := range v.Event.Cities {
		if v.Event.Cities[p][0] == NoCity {
			continue
		}
		out = append(out, TradeRouteWidget{Kind: RouteTab, ID: p,
			Rect: panelRectWH(x, 0x8C, diplomacyButton, diplomacyButton), Checked: p == v.Faction})
		x += 0x1E
	}
	return out
}

// TradeRouteAt is the enabled widget under (x, y).
func TradeRouteAt(ws []TradeRouteWidget, x, y int) (TradeRouteWidget, bool) {
	for _, w := range ws {
		if !w.Disabled && image.Pt(x, y).In(w.Rect) {
			return w, true
		}
	}
	return TradeRouteWidget{}, false
}

// drawTradeRoute renders panel 13. hoverList is the hovered list
// (0 home, 1 target) and hover its row.
func (r *Renderer) drawTradeRoute(dst *ebiten.Image, v *TradeRouteView, hoverList, hover int) {
	r.panelTitle(dst, "HANDEL", 50, "Trade route")
	r.local(dst, r.small, r.label(255, "From city"), 0x6E, 0x37, 0xFFFFFF)
	r.local(dst, r.small, r.label(256, "To city"), 0x6E, 0x9B, 0xFFFFFF)
	hovers := [2]int{-1, -1}
	if hoverList == 0 || hoverList == 1 {
		hovers[hoverList] = hover
	}
	r.drawList(dst, RouteHomeList, v.HomeList, hovers[0])
	r.drawList(dst, RouteTargetList, v.TargetList, hovers[1])
	for _, w := range v.Widgets() {
		switch w.Kind {
		case RouteStart, RouteStop:
			name := "HANDELSTART"
			if w.Kind == RouteStop {
				name = "HANDELSTOP"
			}
			r.sprite(dst, name, w.Rect.Min.X, w.Rect.Min.Y, w.Disabled)
		case RouteTab:
			if w.Checked { // checked without a checked sprite
				fill(dst, w.Rect.Min.X, w.Rect.Min.Y, w.Rect.Dx(), w.Rect.Dy(), colorRef(0xFF9696))
			}
			r.sprite(dst, diplomacyTabSprites[w.ID], w.Rect.Min.X, w.Rect.Min.Y, false)
		}
	}
}
