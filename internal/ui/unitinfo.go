package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Unit information panel 0: event 0x0E, drawn by the original.

// UnitInfo is the type-0x0E event, with the strings the original looks up
// already resolved.
type UnitInfo struct {
	ID    uint16 // +0x0F
	HP    int32  // +0x11
	Level uint8  // +0x13: experience level 0..3 ([level])
	Flags uint8  // +0x14: bit 0 no city (or inside a building), bit 1 ten cities
	// Cargo is +0x15, -1 when the unit carries nothing; Amount is +0x16.
	Cargo  int32
	Amount int32
	// City is the name of city +0x17, "" without a city.
	City string
	// Text is +0x19, the action text.
	Text string
}

// Unit info flags (+0x14).
const (
	UnitNoCity    = 1
	UnitMaxCities = 2
)

// UnitButtonKind identifies the command buttons of panel 0.
type UnitButtonKind int

const (
	UnitMoveHome  UnitButtonKind = iota // MOVEHOME, event 0x20
	UnitPatrol                          // PATROL, event 0x4E + waypoint mode
	UnitFound                           // GRUENDEN, Town-hall placement (slot 0x28)
	UnitDropCargo                       // WEGWERFEN, event 0x53
)

// UnitButton is one command button of panel 0 in screen coordinates.
type UnitButton struct {
	Kind     UnitButtonKind
	Sprite   string
	Rect     image.Rectangle
	Disabled bool
}

const unitButtonSize = 30

// expSprites is [1..3]: experience icons for levels 1..3.
var expSprites = [...]string{"", "ERFAHRUNG3", "ERFAHRUNG2", "ERFAHRUNG1"}

// Buttons returns panel 0's command buttons for a local non-Criminal unit
// (lines 93..188), in screen coordinates.
func (ev UnitInfo) Buttons(obj assets.ODBObject, faction int) []UnitButton {
	if obj.Layer != faction || obj.BehavesAs() == slotNoCommands {
		return nil
	}
	out := []UnitButton{{
		Kind:     UnitMoveHome,
		Sprite:   "MOVEHOME",
		Rect:     panelRect(10, 135, unitButtonSize),
		Disabled: ev.Flags&UnitNoCity != 0,
	}}
	x := 40
	if obj.BehavesAs() >= 0x1D && obj.BehavesAs() < 0x25 {
		out = append(out, UnitButton{
			Kind:     UnitPatrol,
			Sprite:   "PATROL",
			Rect:     panelRect(40, 135, unitButtonSize),
			Disabled: ev.Flags&UnitNoCity != 0,
		})
	}
	if obj.BehavesAs() == slotSettler {
		out = append(out, UnitButton{
			Kind:     UnitFound,
			Sprite:   "GRUENDEN",
			Rect:     panelRect(40, 135, unitButtonSize),
			Disabled: ev.Flags&UnitMaxCities != 0,
		})
		x = 70
	}
	if ev.Cargo >= 0 {
		out = append(out, UnitButton{
			Kind:   UnitDropCargo,
			Sprite: "WEGWERFEN",
			Rect:   panelRect(x, 135, unitButtonSize),
		})
	}
	return out
}

// UnitButtonAt returns the enabled command button containing (x, y), if any.
func UnitButtonAt(buttons []UnitButton, x, y int) (UnitButton, bool) {
	pt := image.Pt(x, y)
	for _, b := range buttons {
		if !b.Disabled && pt.In(b.Rect) {
			return b, true
		}
	}
	return UnitButton{}, false
}

// unitHPColour: green above 90 %, red at or below 30 %, else yellow.
func unitHPColour(hp, max int32) uint32 {
	switch {
	case max*90/100 < hp:
		return 0x00DC00
	case hp <= max*30/100:
		return 0x0000FF
	}
	return 0x00DCDC
}

// slotSettler is the unit the original gives the GRUENDEN (found city)
// button; slotNoCommands (12) gets no command row.
const (
	slotSettler    = 10
	slotNoCommands = 12
)

// drawUnitInfo renders panel 0.
// [deviation] Tooltips are not shown.
func (r *Renderer) drawUnitInfo(dst *ebiten.Image, ev UnitInfo, v View) {
	r.panelTitle(dst, "INFO", 2, "Information")
	if len(v.Selection) == 0 || v.Objects == nil {
		return
	}
	e := v.Selection[0]
	obj, ok := v.Objects.At(e.Layer, e.Slot)
	if !ok {
		return
	}
	// the icon of the unit's own faction (.odb +0xA0 + 3).
	r.icon(dst, v, obj.Layer, obj.Slot, DetailX+73, DetailY+50, false)
	r.small.DrawBox(dst, obj.Name, DetailX, DetailY+93, DetailX+192, DetailY+120, AlignCenter, AlignMiddle, white)
	if ev.City != "" {
		r.small.DrawBox(dst, ev.City, DetailX, DetailY+108, DetailX+192, DetailY+135, AlignCenter, AlignMiddle, white)
	}
	r.small.DrawBox(dst, fmt.Sprintf("%d/%d", ev.HP, obj.MaxHP), DetailX+118, DetailY+50, DetailX+183, DetailY+95,
		AlignLeft, AlignBottom, colorRef(unitHPColour(ev.HP, obj.MaxHP)))
	if int(ev.Level) >= 1 && int(ev.Level) < len(expSprites) {
		r.sprite(dst, expSprites[ev.Level], DetailX+118, DetailY+75, false)
	}
	if obj.Layer != v.Faction || obj.BehavesAs() == slotNoCommands {
		return
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+130, false)
	for _, b := range ev.Buttons(obj, v.Faction) {
		r.sprite(dst, b.Sprite, b.Rect.Min.X, b.Rect.Min.Y, b.Disabled)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+163, false)
	if ev.Cargo >= 0 {
		r.small.DrawBox(dst, r.label(7, "Transports"), DetailX+35, DetailY+200, DetailX+120, DetailY+230,
			AlignLeft, AlignMiddle, white)
		r.resourceIcon(dst, int(ev.Cargo), DetailX+100, DetailY+200)
		r.small.DrawBox(dst, fmt.Sprintf("%d", ev.Amount), DetailX+130, DetailY+200, DetailX+160, DetailY+230,
			AlignLeft, AlignBottom, white)
	}
	if ev.Text != "" {
		r.small.DrawWrapped(dst, ev.Text, DetailX+10, DetailY+172, DetailX+185, white)
	}
}
