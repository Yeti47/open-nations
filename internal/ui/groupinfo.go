package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Group information panel 2: event 0x10 (command 0 with a selection
// count other than one), drawn by the original.

// GroupMember is one slot of the event: the entity id (+0x0F + 2i), its HP
// (+0x27 + 2i, a u16 copy of entity +0x44) and its experience level
// (+0x3F + i, entity +0x80).
type GroupMember struct {
	ID    uint16
	HP    uint16
	Level uint8
}

// GroupInfo is the type-0x10 event: at most twelve members, in selection
// order; the unused slots hold 0xFFFF and end the draw loop.
type GroupInfo struct {
	Members []GroupMember
}

const (
	groupMax      = 12
	groupColumns  = 3
	groupPitchX   = 0x3C // x steps by 60, wrapping at 0xB4
	groupPitchY   = 0x2D // and y by 45 from 0x32
	groupOriginY  = 0x32
	groupIconSize = 45
)

// NewGroupInfo builds the group info over the selection list: the first twelve
// entities.
func NewGroupInfo(selection []assets.Entity) GroupInfo {
	var ev GroupInfo
	for i, e := range selection {
		if i == groupMax {
			break
		}
		ev.Members = append(ev.Members, GroupMember{ID: e.ID, HP: uint16(e.HP), Level: uint8(e.Unit.Level)})
	}
	return ev
}

// GroupIconRect is member i's icon button (the original at (60·(i mod 3),
// 0x32 + 45·(i div 3)) in panel coordinates).
func GroupIconRect(i int) image.Rectangle {
	return panelRect(groupPitchX*(i%groupColumns), groupOriginY+groupPitchY*(i/groupColumns), groupIconSize)
}

// IconAt returns the index of the member whose icon button contains (x, y),
// or -1.
func (ev GroupInfo) IconAt(x, y int) int {
	pt := image.Pt(x, y)
	for i := range ev.Members {
		if pt.In(GroupIconRect(i)) {
			return i
		}
	}
	return -1
}

func (r *Renderer) drawGroupInfo(dst *ebiten.Image, ev GroupInfo, v View) {
	r.panelTitle(dst, "INFO", 2, "Information")
	if v.Objects == nil {
		return
	}
	for i, m := range ev.Members {
		e, ok := entityByID(v.Selection, m.ID)
		if !ok {
			continue
		}
		obj, ok := v.Objects.At(e.Layer, e.Slot)
		if !ok {
			continue
		}
		rc := GroupIconRect(i)
		r.icon(dst, v, obj.Layer, obj.Slot, rc.Min.X, rc.Min.Y, false)
		// HP: centred, bottom aligned in (x+0x23, y)..(x+0x41, y+0x2D),
		// coloured as panel 0 does.
		r.small.DrawBox(dst, fmt.Sprintf("%d", m.HP), rc.Min.X+0x23, rc.Min.Y, rc.Min.X+0x41, rc.Min.Y+0x2D,
			AlignCenter, AlignBottom, colorRef(unitHPColour(int32(m.HP), obj.MaxHP)))
		if int(m.Level) >= 1 && int(m.Level) < len(expSprites) {
			r.sprite(dst, expSprites[m.Level], rc.Min.X+0x2B, rc.Min.Y+0x19, false)
		}
	}
}

func entityByID(list []assets.Entity, id uint16) (assets.Entity, bool) {
	for _, e := range list {
		if e.ID == id {
			return e, true
		}
	}
	return assets.Entity{}, false
}

// groupInfoTooltip is the tooltip on each icon: the object's name
// (.odb +0x14C).
func (r *Renderer) groupInfoTooltip(v View, pt image.Point) string {
	if v.GroupInfo == nil || v.Objects == nil {
		return ""
	}
	if i := v.GroupInfo.IconAt(pt.X, pt.Y); i >= 0 {
		if e, ok := entityByID(v.Selection, v.GroupInfo.Members[i].ID); ok {
			return objectName(v.Objects, e.Layer, e.Slot)
		}
	}
	return ""
}
