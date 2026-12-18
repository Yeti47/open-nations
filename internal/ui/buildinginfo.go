package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Building information panels:
//   - Panel 1 (event 0x0F): finished/damaged building
//   - Panel 15 (event 0x31): constructing site

const (
	slotTownHall = 0x28
	slotEmbassy  = 0x2A
)

// BuildingButtonKind identifies the command buttons of panel 1 and panel 15.
type BuildingButtonKind int

const (
	BuildingDemolish    BuildingButtonKind = iota // ABREISSEN, event 0x21
	BuildingRepair                                // REPAIR, event 0x54
	BuildingDeactivate                            // DEAKTIVIEREN, event 0x08
	BuildingRename                                // RENAME, Town hall 0x28 modal dialog
	BuildingPauseResume                           // BAUSTOP / BAUWEITER, event 0x5F
)

// BuildingButton is one command button of panel 1 or panel 15 in screen coordinates.
type BuildingButton struct {
	Kind     BuildingButtonKind
	Sprite   string
	Rect     image.Rectangle
	Disabled bool
}

// BuildingMaterial is one needed resource slot in panel 15.
type BuildingMaterial struct {
	Resource int32
	Have     int32
	Need     int32
}

// BuildingInfo holds the panel 1 / panel 15 state for a selected building.
type BuildingInfo struct {
	ID           uint16
	Constructing bool
	HP           int32
	Group        int32 // display +0xE0 (0 = BU0/collapsing, 1 = MS0 finished)
	City         string
	Progress     int32
	Paused       bool
	HasResident  bool
	Deactivating bool
	Workers      int32
	Materials    []BuildingMaterial
}

// Buttons returns panel 1's or panel 15's command buttons for a local building
// in screen coordinates.
func (ev BuildingInfo) Buttons(obj assets.ODBObject, faction int) []BuildingButton {
	if obj.Layer != faction {
		return nil
	}
	if ev.Constructing {
		pauseSprite := "BAUSTOP"
		if ev.Paused {
			pauseSprite = "BAUWEITER"
		}
		return []BuildingButton{
			{Kind: BuildingDemolish, Sprite: "ABREISSEN", Rect: panelRect(10, 135, unitButtonSize)},
			{Kind: BuildingPauseResume, Sprite: pauseSprite, Rect: panelRect(40, 135, unitButtonSize)},
		}
	}
	out := []BuildingButton{
		{Kind: BuildingDemolish, Sprite: "ABREISSEN", Rect: panelRect(10, 135, unitButtonSize)},
		{
			Kind:     BuildingRepair,
			Sprite:   "REPAIR",
			Rect:     panelRect(40, 135, unitButtonSize),
			Disabled: ev.HP >= obj.MaxHP || ev.Group == 0,
		},
	}
	if obj.ResidentSlot != -1 {
		out = append(out, BuildingButton{
			Kind:     BuildingDeactivate,
			Sprite:   "DEAKTIVIEREN",
			Rect:     panelRect(70, 135, unitButtonSize),
			Disabled: !ev.HasResident || ev.Deactivating || obj.BehavesAs() == slotTownHall,
		})
	}
	if obj.BehavesAs() == slotTownHall {
		out = append(out, BuildingButton{
			Kind:   BuildingRename,
			Sprite: "RENAME",
			Rect:   panelRect(100, 135, unitButtonSize),
		})
	}
	return out
}

// BuildingButtonAt returns the enabled command button containing (x, y), if any.
func BuildingButtonAt(buttons []BuildingButton, x, y int) (BuildingButton, bool) {
	pt := image.Pt(x, y)
	for _, b := range buttons {
		if !b.Disabled && pt.In(b.Rect) {
			return b, true
		}
	}
	return BuildingButton{}, false
}

// drawBuildingInfo renders panel 1 (finished/damaged) or panel 15 (constructing).
func (r *Renderer) drawBuildingInfo(dst *ebiten.Image, ev BuildingInfo, v View) {
	r.panelTitle(dst, "INFO", 2, "Information")
	if len(v.Selection) == 0 || v.Objects == nil {
		return
	}
	e := v.Selection[0]
	obj, ok := v.Objects.At(e.Layer, e.Slot)
	if !ok {
		return
	}
	if ev.Constructing {
		r.drawSiteInfo(dst, ev, v, obj)
		return
	}

	// Panel 1: icon at (68, 50), HP/MaxHP at (118,50)..(183,95).
	r.icon(dst, v, obj.Layer, obj.Slot, DetailX+68, DetailY+50, false)
	hpCol := colorRef(unitHPColour(ev.HP, obj.MaxHP))
	r.small.DrawBox(dst, fmt.Sprintf("%d/%d", ev.HP, obj.MaxHP), DetailX+118, DetailY+50, DetailX+183, DetailY+95,
		AlignLeft, AlignBottom, hpCol)
	r.small.DrawBox(dst, obj.Name, DetailX, DetailY+93, DetailX+192, DetailY+120, AlignCenter, AlignMiddle, white)
	if ev.City != "" {
		r.small.DrawBox(dst, ev.City, DetailX, DetailY+108, DetailX+192, DetailY+135, AlignCenter, AlignMiddle, white)
	}
	if obj.Layer != v.Faction {
		return
	}
	if obj.Upkeep != 0 {
		r.small.DrawBox(dst, r.label(133, "Standing charges"), DetailX+5, DetailY+172, DetailX+150, DetailY+185,
			AlignLeft, AlignTop, white)
		r.sprite(dst, "KOSTEN", DetailX, DetailY+197, false)
		r.small.DrawBox(dst, fmt.Sprintf("%d", obj.Upkeep), DetailX+45, DetailY+190, DetailX+150, DetailY+235,
			AlignLeft, AlignMiddle, white)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+130, false)
	for _, b := range ev.Buttons(obj, v.Faction) {
		r.sprite(dst, b.Sprite, b.Rect.Min.X, b.Rect.Min.Y, b.Disabled)
	}
	if obj.ResidentSlot != -1 {
		lbl := r.label(9, "Needs")
		if ev.HasResident {
			lbl = r.label(174, "Present")
		}
		r.small.DrawBox(dst, lbl, DetailX+130, DetailY+172, DetailX+180, DetailY+185, AlignCenter, AlignTop, white)
		r.icon(dst, v, obj.Layer, int(obj.ResidentSlot), DetailX+130, DetailY+190, !ev.HasResident)
	}
	switch obj.BehavesAs() {
	case 0x25, 0x26, 0x34, 0x35:
		maxCount := obj.MaxOccupants
		occSlot := 0x1D
		if obj.MaxWorkers != 0 {
			maxCount = obj.MaxWorkers
			occSlot = 9
		}
		r.small.DrawBox(dst, r.label(129, "Occupied"), DetailX+130, DetailY+172, DetailX+180, DetailY+185,
			AlignCenter, AlignTop, white)
		r.small.DrawBox(dst, fmt.Sprintf("%d/%d", ev.Workers, maxCount), DetailX+115, DetailY+190, DetailX+130, DetailY+235,
			AlignLeft, AlignMiddle, white)
		r.icon(dst, v, obj.Layer, occSlot, DetailX+130, DetailY+190, false)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+163, false)
}

func (r *Renderer) drawSiteInfo(dst *ebiten.Image, ev BuildingInfo, v View, obj assets.ODBObject) {
	// Panel 15: icon at (48, 50), %d%% in dv18pt at (100,50)..(150,95).
	r.icon(dst, v, obj.Layer, obj.Slot, DetailX+48, DetailY+50, false)
	pctFont := r.large
	if pctFont == nil {
		pctFont = r.title
	}
	pctFont.DrawBox(dst, fmt.Sprintf("%d%%", ev.Progress), DetailX+100, DetailY+50, DetailX+150, DetailY+95,
		AlignCenter, AlignMiddle, white)
	status := fmt.Sprintf(r.label(56, "%s under constr."), obj.Name)
	if ev.Paused {
		status = r.label(248, "Construction is discontinued")
	}
	r.small.DrawBox(dst, status, DetailX, DetailY+93, DetailX+192, DetailY+120, AlignCenter, AlignMiddle, white)
	hpCol := colorRef(unitHPColour(ev.HP, obj.MaxHP))
	r.title.DrawBox(dst, fmt.Sprintf("%d/%d", ev.HP, obj.MaxHP), DetailX, DetailY+108, DetailX+192, DetailY+135,
		AlignCenter, AlignMiddle, hpCol)
	if obj.Layer != v.Faction {
		return
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+130, false)
	for _, b := range ev.Buttons(obj, v.Faction) {
		r.sprite(dst, b.Sprite, b.Rect.Min.X, b.Rect.Min.Y, b.Disabled)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+164, false)
	r.small.DrawBox(dst, r.label(57, "Building material"), DetailX, DetailY+175, DetailX+192, DetailY+190,
		AlignCenter, AlignMiddle, white)
	for i, m := range ev.Materials {
		if i >= 3 {
			break
		}
		x := 32 + i*60
		r.resourceIcon(dst, int(m.Resource), DetailX+x-30, DetailY+195)
		r.small.DrawBox(dst, fmt.Sprintf("%d/%d", m.Have, m.Need), DetailX+x, DetailY+195, DetailX+x+30, DetailY+225,
			AlignLeft, AlignBottom, white)
	}
}
