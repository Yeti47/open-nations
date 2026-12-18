package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Diplomacy is event 0x25, the data of panel 14.
type Diplomacy struct {
	Relation  [3]uint8 // +0x0F: state with faction i, 0xFF without a node
	Peace     [3]uint8 // +0x12: player +0x261 + i (accept kind 3)
	Armistice [3]uint8 // +0x15: player +0x264 + i (accept kind 2)
	// MissionPlayer / MissionKind are +0x18 / +0x19: the running mission
	// of the selected Embassy's resident, 0xFF without one.
	MissionPlayer, MissionKind uint8
}

// NoMission is the +0x18 / +0x19 value without a running mission.
const NoMission = 0xFF

// NewDiplomacy builds event 0x25 for player p; mission reports the first
// selected building's resident's 0x38 (target player, kind).
func NewDiplomacy(rel *assets.Relations, p *assets.PlayerState,
	mission func() (player, kind int32, ok bool)) Diplomacy {
	ev := Diplomacy{MissionPlayer: NoMission, MissionKind: NoMission}
	for i := 0; i < 3; i++ {
		ev.Relation[i] = NoMission
		if s := rel.Relation(p.ID, int32(i)); s != -1 {
			ev.Relation[i] = uint8(s)
		}
		ev.Peace[i], ev.Armistice[i] = p.Diplomacy[i][0], p.Diplomacy[i][1]
	}
	if mission != nil {
		if pl, k, ok := mission(); ok {
			ev.MissionPlayer, ev.MissionKind = uint8(pl), uint8(k)
		}
	}
	return ev
}

// Tabs are the factions the original gives a tab: not the local faction
// and not relation 0.
func (ev Diplomacy) Tabs(local int) []int {
	var out []int
	for i := 0; i < 3; i++ {
		if i != local && ev.Relation[i] != 0 {
			out = append(out, i)
		}
	}
	return out
}

// SelectedTab is after a draw: sel, or the first tab while it is -1.
func (ev Diplomacy) SelectedTab(sel, local int) int {
	if tabs := ev.Tabs(local); sel == -1 && len(tabs) != 0 {
		return tabs[0]
	}
	return sel
}

// DiplomacyWidgetKind tells the panel's clickable widgets apart.
type DiplomacyWidgetKind int

const (
	DiplomacyTab    DiplomacyWidgetKind = iota // ID: faction
	DiplomacyCheck                             // ID 0 armistice, 1 peace (event 0x5A, send 0)
	DiplomacySend                              // ID: kind 1..3 (event 0x5A, send 1)
	DiplomacyRecall                            // event 0x60
)

// DiplomacyWidget is one clickable widget at screen coordinates.
type DiplomacyWidget struct {
	Kind    DiplomacyWidgetKind
	ID      int
	Rect    image.Rectangle
	Sprite  string
	Checked bool
}

var (
	diplomacyTabSprites   = [3]string{"AMAZONEN", "PIMONS", "SAJIKI"}
	diplomacyStateSprites = [4]string{"ERFAHRUNG1", "KRIEG", "WAFFENSTILLSTAND", "FRIEDE"}
)

const (
	diplomacyButton = 30
	diplomacyCheck  = 22
	diplomacyIcon   = 45
)

func panelRect(x, y, size int) image.Rectangle {
	return image.Rect(DetailX+x, DetailY+y, DetailX+x+size, DetailY+y+size)
}

// Widgets are the tabs and the tab's contents for the
// selected tab, in screen coordinates.
func (ev Diplomacy) Widgets(local, tab int) []DiplomacyWidget {
	var out []DiplomacyWidget
	x := 5
	for _, i := range ev.Tabs(local) {
		out = append(out, DiplomacyWidget{Kind: DiplomacyTab, ID: i, Rect: panelRect(x, 0x28, diplomacyButton),
			Sprite: diplomacyTabSprites[i], Checked: i == tab})
		x += 0x1E
	}
	if len(out) == 0 || tab < 0 || tab > 2 {
		return out
	}
	r := ev.Relation[tab]
	if r == 0 || r == NoMission {
		return out
	}
	out = append(out,
		DiplomacyWidget{Kind: DiplomacyCheck, ID: 0, Rect: panelRect(5, 0x91, diplomacyCheck), Checked: ev.Armistice[tab] != 0},
		DiplomacyWidget{Kind: DiplomacyCheck, ID: 1, Rect: panelRect(5, 0xA5, diplomacyCheck), Checked: ev.Peace[tab] != 0})
	if ev.MissionPlayer != NoMission {
		return append(out, DiplomacyWidget{Kind: DiplomacyRecall, Rect: panelRect(0x87, 0xC3, diplomacyIcon)})
	}
	y := 0xC3
	for k := 0; k < 3; k++ {
		if int(r)-1 == k {
			continue
		}
		out = append(out, DiplomacyWidget{Kind: DiplomacySend, ID: k + 1, Rect: panelRect(0x96, y, diplomacyButton),
			Sprite: diplomacyStateSprites[k+1]})
		y += 0x19
	}
	return out
}

// DiplomacyAt is the widget under (x, y).
func DiplomacyAt(ws []DiplomacyWidget, x, y int) (DiplomacyWidget, bool) {
	for _, w := range ws {
		if image.Pt(x, y).In(w.Rect) {
			return w, true
		}
	}
	return DiplomacyWidget{}, false
}

// drawDiplomacy renders panel 14.
func (r *Renderer) drawDiplomacy(dst *ebiten.Image, ev Diplomacy, v View) {
	r.panelTitle(dst, "DIPLOMATIE", 208, "Diplomacy")
	tab := v.DiplomacyTab
	ws := ev.Widgets(v.Faction, tab)
	if len(ev.Tabs(v.Faction)) == 0 {
		r.small.DrawWrapped(dst, r.label(309, ""), DetailX+5, DetailY+0x28, DetailX+0xB9, white)
		return
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+0x48, false)
	r.localBox(dst, r.label(239, "Current:"), 5, 0x50, 0x32, 0x6E, AlignLeft, AlignMiddle)
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+0x6E, false)
	r.small.DrawWrapped(dst, r.label(173, ""), DetailX+5, DetailY+0x73, DetailX+0xB9, white)
	r.localBox(dst, r.label(241, "Armistice"), 0x28, 0x91, 0xC0, 0xA5, AlignLeft, AlignMiddle)
	r.localBox(dst, r.label(242, "Peace"), 0x28, 0xA5, 0xC0, 0xC3, AlignLeft, AlignMiddle)
	if ev.MissionPlayer == NoMission {
		if tab >= 0 && tab < 3 && ev.Relation[tab] != 0 {
			r.small.DrawWrapped(dst, r.label(175, ""), DetailX+5, DetailY+0xC8, DetailX+0x96, white)
		}
	} else {
		text := fmt.Sprintf(r.label(229+uint32(ev.MissionKind), "%s"), r.label(116+uint32(ev.MissionPlayer), ""))
		r.small.DrawWrapped(dst, text, DetailX+5, DetailY+0xC8, DetailX+0x96, white)
	}
	// The original
	if tab >= 0 && tab < 3 {
		r.small.DrawWrapped(dst, r.label(236+uint32(tab), ""), DetailX+0x50, DetailY+0x28, DetailX+0xB9, white)
		if s := ev.Relation[tab]; s != 0 && s != NoMission && int(s) < len(diplomacyStateSprites) {
			r.localBox(dst, r.label(239+uint32(s), ""), 0x32, 0x50, 0xC0, 0x6E, AlignLeft, AlignMiddle)
			r.sprite(dst, diplomacyStateSprites[s], DetailX+0x96, DetailY+0x50, false)
			r.sprite(dst, "LEISTE", DetailX-3, DetailY+0xBE, false)
		}
	}
	for _, w := range ws {
		switch w.Kind {
		case DiplomacyTab:
			if w.Checked { // checked without a checked sprite
				fill(dst, w.Rect.Min.X, w.Rect.Min.Y, w.Rect.Dx(), w.Rect.Dy(), colorRef(0xFF9696))
			}
			r.sprite(dst, w.Sprite, w.Rect.Min.X, w.Rect.Min.Y, false)
		case DiplomacyCheck:
			name := "UNCHECKED"
			if w.Checked {
				name = "CHECKED"
			}
			r.sprite(dst, name, w.Rect.Min.X, w.Rect.Min.Y, false)
		case DiplomacySend:
			r.sprite(dst, w.Sprite, w.Rect.Min.X, w.Rect.Min.Y, false)
		case DiplomacyRecall:
			r.icon(dst, v, v.Faction, slotDiplomat, w.Rect.Min.X, w.Rect.Min.Y, false)
		}
	}
}

// slotDiplomat is the Diplomat's object slot (entry +0x34).
const slotDiplomat = 13
