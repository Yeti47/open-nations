package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// NoProduction is the percentage byte (+0x13) of a building without a
// production queue.
const NoProduction = 0xFF

// Production is the type-0x39 event the original builds for panel 16
// ("Production"). The draw looks the building's product and its inputs
// up again; they never change, so the event carries them resolved.
type Production struct {
	Building uint32    // +0x0F object id
	Percent  uint8     // +0x13: NoProduction without a 0x13 queue
	Stock    [11]int32 // +0x14
	Product  int       // .odb +0x11C of the building
	Inputs   [5]uint32 // the product's .odb +0xF0.. costs (first five)
}

// NewProduction builds the production panel event for building b of city c. queue is the
// building's 0x13 queue (nil when b +0x30 holds no such task).
func NewProduction(b assets.Entity, c *assets.CityState, lookup ObjectLookup,
	queue func() (percent int, ok bool)) (Production, bool) {
	ev := Production{Building: uint32(b.ID), Percent: NoProduction}
	var bobj assets.ODBObject
	if lookup != nil {
		bobj, _ = lookup.At(b.Layer, b.Slot)
	}
	if bobj.ProductionID < 0 {
		return ev, false
	}
	ev.Product = int(bobj.ProductionID)
	if queue != nil {
		if p, ok := queue(); ok {
			ev.Percent = uint8(p)
		}
	}
	ev.Stock = b.Stock
	if bobj.Flags&1 != 0 && b.BuildingState != assets.BuildingConstructing && c != nil {
		ev.Stock = c.Resources
	}
	if lookup != nil {
		if res, ok := lookup.At(ResourceLayer, ev.Product); ok {
			copy(ev.Inputs[:], res.Costs[:])
		}
	}
	return ev, true
}

// productionLayout is panel 16's draw below the title: the icons
// (resource, panel-local position) and the text boxes.
type productionIcon struct {
	Resource int
	Pos      image.Point
}

type productionText struct {
	Text string
	Box  image.Rectangle
	H    Horizontal
	V    Vertical
}

func (ev Production) layout() (icons []productionIcon, texts []productionText) {
	k := 0
	for i, need := range ev.Inputs {
		if need == 0 {
			continue
		}
		format := "+%dx"
		if k == 0 {
			format = "%dx"
		}
		x := 60 * k
		icons = append(icons, productionIcon{i, image.Pt(35+x, 50)}, productionIcon{i, image.Pt(5+x, 210)})
		texts = append(texts,
			productionText{fmt.Sprintf(format, need), image.Rect(5+x, 50, 35+x, 80), AlignCenter, AlignMiddle},
			productionText{fmt.Sprintf("%d", ev.Stock[i]), image.Rect(35+x, 210, 65+x, 240), AlignLeft, AlignBottom})
		k++
	}
	x := 60 * k
	icons = append(icons, productionIcon{ev.Product, image.Pt(35+x, 50)}, productionIcon{ev.Product, image.Pt(5+x, 210)})
	texts = append(texts,
		productionText{"=1x", image.Rect(5+x, 50, 35+x, 80), AlignCenter, AlignMiddle},
		productionText{fmt.Sprintf("%d", ev.Stock[ev.Product]), image.Rect(35+x, 210, 65+x, 240), AlignLeft, AlignBottom})
	return icons, texts
}

// productProgressIcon is the product icon beside the percentage.
var productProgressIcon = image.Pt(17, 117)

func (r *Renderer) drawProduction(dst *ebiten.Image, ev Production, v View) {
	r.sprite(dst, "PRODUKTION", DetailX+2, DetailY, false)
	r.title.Draw(dst, r.label(58, "Production"), DetailX+32, DetailY+10, white)
	for _, y := range []int{30, 85, 170} {
		r.sprite(dst, "LEISTE", DetailX-3, DetailY+y, false)
	}
	r.sprite(dst, "RAHMEN", DetailX+10, DetailY+110, false)
	if ev.Percent != NoProduction {
		r.resourceIcon(dst, ev.Product, DetailX+productProgressIcon.X, DetailY+productProgressIcon.Y)
		r.large.DrawBox(dst, fmt.Sprintf("%d%%", ev.Percent), DetailX+100, DetailY+110, DetailX+170, DetailY+155,
			AlignCenter, AlignMiddle, white)
	}
	r.small.DrawBox(dst, r.label(59, "Stock"), DetailX, DetailY+180, DetailX+192, DetailY+195,
		AlignCenter, AlignMiddle, white)
	icons, texts := ev.layout()
	for _, ic := range icons {
		r.resourceIcon(dst, ic.Resource, DetailX+ic.Pos.X, DetailY+ic.Pos.Y)
	}
	for _, t := range texts {
		r.small.DrawBox(dst, t.Text, DetailX+t.Box.Min.X, DetailY+t.Box.Min.Y, DetailX+t.Box.Max.X, DetailY+t.Box.Max.Y,
			t.H, t.V, white)
	}
}

// productionTooltip is the original's name tooltip of the panel's icons.
func (r *Renderer) productionTooltip(v View, pt image.Point) string {
	ev := v.Production
	if ev == nil {
		return ""
	}
	icons, _ := ev.layout()
	if ev.Percent != NoProduction {
		icons = append(icons, productionIcon{ev.Product, productProgressIcon})
	}
	for _, ic := range icons {
		if pt.In(r.resourceRect(ic.Resource, DetailX+ic.Pos.X, DetailY+ic.Pos.Y)) {
			return objectName(v.Objects, ResourceLayer, ic.Resource)
		}
	}
	return ""
}
