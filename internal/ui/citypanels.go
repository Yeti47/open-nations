package ui

import (
	"fmt"
	"image"
	"sort"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// ResourceLayer is the dv.odb / interface.OD layer of the nine resources
// (raw material, wood, stone, iron, food, weapons, three luxury goods).
// The original files layer L at object-table +4 + L*0x10, so the resource
// code's +0x64 and +0x64 are layer 6.
const ResourceLayer = 6

// ResourceCount is the number of resources the depot panel lists.
const ResourceCount = 9

// noWish marks an empty the original wish byte.
const noWish = 0xFF

// Depot is the type-0x22 event the original builds inline (menu command 5)
// for panel 10, "Depot". Field comments give the event offsets.
type Depot struct {
	CityID        uint16    // +0x0F: city +0x24 (caches the slider)
	StorageCap    int32     // +0x11: city +0x54
	TransformRate int32     // +0x15: city +0x5C
	Stock         [11]int32 // +0x19: city +0x88..+0xB0
}

// NewDepot builds the 0x22 event from a city.
func NewDepot(c *assets.CityState) Depot {
	if c == nil {
		return Depot{}
	}
	return Depot{CityID: uint16(c.ID), StorageCap: c.StorageCap,
		TransformRate: c.TransformRate, Stock: c.Resources}
}

// DepotWidgetKind tells panel 10's interactive widgets apart.
type DepotWidgetKind int

const (
	DepotKnob    DepotWidgetKind = iota // transform-rate RING knob
	DepotConvert                        // UMWANDELN button (event 0x57, +0x0B = 0xFF)
)

// DepotWidget is one clickable/draggable widget of panel 10 in screen coords.
type DepotWidget struct {
	Kind DepotWidgetKind
	Rect image.Rectangle
}

const (
	depotSliderX  = 5
	depotSliderY  = 225
	depotConvertX = 145
	depotConvertY = 215
	depotConvertW = 30
)

// Widgets returns the panel-10 RING knob and UMWANDELN button rectangles.
func (ev Depot) Widgets() []DepotWidget {
	return []DepotWidget{
		{Kind: DepotKnob, Rect: sliderKnobRect(depotSliderX, depotSliderY, int(ev.TransformRate))},
		{Kind: DepotConvert, Rect: panelRectWH(depotConvertX, depotConvertY, depotConvertW, depotConvertW)},
	}
}

// DepotAt returns the panel-10 widget under (x, y), if any.
func DepotAt(ws []DepotWidget, x, y int) (DepotWidget, bool) {
	pt := image.Pt(x, y)
	for _, w := range ws {
		if pt.In(w.Rect) {
			return w, true
		}
	}
	return DepotWidget{}, false
}

// SetTransformRate updates the panel's TransformRate if it changed.
func (ev *Depot) SetTransformRate(rate uint8) bool {
	if rate > 100 {
		rate = 100
	}
	if int32(rate) == ev.TransformRate {
		return false
	}
	ev.TransformRate = int32(rate)
	return true
}

// PickCityResident resolves slot in player's active city
// (+0x258) BuildingSlots[slot]. When advance is true (right-click), increments
// cycle[slot] first; wraps to 0 on overflow and returns the entity.
//
// cycle is keyed by slot, so a content pack's custom slot has its own.
func PickCityResident(s *assets.Savegame, player int, cycle map[int]int, slot int, advance bool) (assets.Entity, bool) {
	if s == nil || cycle == nil {
		return assets.Entity{}, false
	}
	p, ok := s.PlayerByID(player)
	if !ok {
		return assets.Entity{}, false
	}
	c, ok := p.ActiveCity()
	if !ok {
		return assets.Entity{}, false
	}
	ids := c.Slot(slot)
	if len(ids) == 0 {
		return assets.Entity{}, false
	}
	if advance {
		cycle[slot]++
	}
	if cycle[slot] < 0 || cycle[slot] >= len(ids) {
		cycle[slot] = 0
	}
	id := ids[cycle[slot]]
	if id > 0xFFFF {
		return assets.Entity{}, false
	}
	return s.EntityByID(uint16(id))
}

// depotCell is the original's position of a resource by its .odb +0x124
// group: three rows 30 px apart, columns 60 px apart.
func depotCell(group int) (int, int) {
	return 5 + 60*(group/3), 65 + 30*(group%3)
}

// ResidentEntry is one packed 3-byte the original entry: a unit slot and the
// city's list count for it. Slot is an int so a content pack's custom slot
// (>= 256) fits; the event is never saved.
type ResidentEntry struct {
	Slot  int
	Count uint16
}

// groupEntries lays out a the original-style group array: one entry per
// original object of layer and kind at its .odb +0x124 group, then the
// content packs' objects in slot order after them (a clone inherits its
// base's group). index maps a slot to its entry.
func groupEntries(objects []assets.ODBObject, layer, kind int) (entries []ResidentEntry, index map[int]int) {
	n := 0
	for _, obj := range objects {
		if obj.Layer == layer && obj.Kind == kind && !obj.Custom {
			n++
		}
	}
	entries = make([]ResidentEntry, n)
	index = map[int]int{}
	for _, obj := range objects {
		if obj.Layer != layer || obj.Kind != kind || obj.Custom || obj.Group < 0 || obj.Group >= n {
			continue
		}
		entries[obj.Group].Slot = obj.Slot
		index[obj.Slot] = obj.Group
	}
	var custom []int
	for _, obj := range objects {
		if obj.Layer == layer && obj.Kind == kind && obj.Custom {
			custom = append(custom, obj.Slot)
		}
	}
	sort.Ints(custom)
	for _, s := range custom {
		index[s] = len(entries)
		entries = append(entries, ResidentEntry{Slot: s})
	}
	return entries, index
}

// Residents is the type-0x23 event the original builds for panel 9: the city
// townspeople view when Building == 0, or the selected building's occupants
// ("In the building") when Building != 0.
type Residents struct {
	Residents int32  // +0x0F: city +0x44 (0 in the building view)
	Building  int32  // +0x13: 0 for the city view, else selected building's .odb +0xD8
	Idle      uint16 // +0x17: city +0x4DC, "Avail. transp." (0 in the building view)
	// Entries is the +0x19 array, indexed by .odb +0x124 group, one per
	// kind-0 object of the faction's layer.
	Entries []ResidentEntry
}

// NewResidents builds the city variant: for every kind-0 object of the
// player's layer, in .odb order, entry[group] = (slot, count of the city's
// slot list). idle is city +0x4DC (sim.IdleTransporters).
func NewResidents(c *assets.CityState, objects []assets.ODBObject, layer int, idle int) Residents {
	ev := Residents{}
	if c == nil {
		return ev
	}
	ev.Residents, ev.Idle = c.Residents, uint16(idle)
	entries, index := groupEntries(objects, layer, 0)
	for _, i := range index {
		entries[i].Count = uint16(len(c.Slot(entries[i].Slot)))
	}
	ev.Entries = entries
	return ev
}

// NewBuildingResidents builds the selected-building variant (+0x244 != 0):
// +0x13 is the building's .odb +0xD8 (-1 when it has no dedicated worker,
// so +0x13 != 0), +0x17 = 0, and each entity in the building's +0x58
// occupant list increments its .odb +0x124 group entry.
func NewBuildingResidents(s *assets.Savegame, bldg assets.Entity, objects []assets.ODBObject, lookup ObjectLookup, layer int) Residents {
	ev := Residents{Building: -1}
	if lookup != nil {
		if bobj, ok := lookup.At(bldg.Layer, bldg.Slot); ok {
			ev.Building = bobj.ResidentSlot
		}
	}
	if ev.Building == 0 {
		// .odb +0xD8 is -1 or a unit slot >= 10 across all shipped buildings;
		// guard against 0 so the original stays in the building branch.
		ev.Building = -1
	}
	entries, index := groupEntries(objects, layer, 0)
	ev.Entries = entries
	if s != nil && lookup != nil {
		for _, id := range bldg.Occupants {
			if id > 0xFFFF {
				continue
			}
			u, ok := s.EntityByID(uint16(id))
			if !ok {
				continue
			}
			if k, ok := index[u.Slot]; ok {
				ev.Entries[k].Count++
			}
		}
	}
	return ev
}

// Visible returns the entries the original lays out: the filter keeps
// non-zero counts, in group order.
func (r Residents) Visible() []ResidentEntry {
	var out []ResidentEntry
	for _, e := range r.Entries {
		if e.Count != 0 {
			out = append(out, e)
		}
	}
	return out
}

// ResidentsItemAt is the visible entry under (x, y) for the list row offset
// row, or -1: the item's icon button at its grid cell. The button is the
// 45x45 panel icon (dv.od layer faction + 3).
func ResidentsItemAt(r Residents, row, x, y int) int {
	return (Layout{}).ResidentsItemAt(r, row, x, y)
}

func (l Layout) ResidentsItemAt(r Residents, row, x, y int) int {
	items := r.Visible()
	start, end := l.ResidentsGrid(r).Window(row, len(items))
	for i := start; i < end; i++ {
		local := i - start
		ix := DetailX + ResidentsOriginX + (local%ResidentsColumns)*ResidentsStrideX
		iy := DetailY + r.originY() + (local/ResidentsColumns)*ResidentsStrideY
		if image.Pt(x, y).In(image.Rect(ix, iy, ix+residentsIcon, iy+residentsIcon)) {
			return i
		}
	}
	return -1
}

const residentsIcon = 45

// Residents grid.
const (
	ResidentsColumns         = 3
	ResidentsStrideX         = (DetailWidth - 20) / ResidentsColumns // 57
	ResidentsStrideY         = 50
	ResidentsOriginX         = 10
	ResidentsOriginY         = 55
	ResidentsBuildingOriginY = 40
)

func (r Residents) originY() int {
	if r.Building != 0 {
		return ResidentsBuildingOriginY
	}
	return ResidentsOriginY
}

// ResidentsGrid is the townspeople panel's the original grid.
func (l Layout) ResidentsGrid(r Residents) ListGrid {
	return ListGrid{Cols: ResidentsColumns, Per: ResidentsColumns * l.panelRows(r.originY(), ResidentsStrideY)}
}

// Motivation is the type-0x32 event the original builds for panel 8.
type Motivation struct {
	// Metrics is +0x0F..+0x1F: city +0x4A4 crime %, +0x4A8 food supply %,
	// +0x4AC crowding %, +0x4B0 house condition %, +0x4B4 overall.
	Metrics [5]int32
	// Wishes is +0x23..+0x2A: four fulfillable wishes, then four that need
	// more residents; 0xFF is empty.
	Wishes [8]uint8
	// FoodConsumption is +0x2B: residents * 0.2 (f32).
	FoodConsumption float32
	// FoodProduction is +0x2F: city +0x70.
	FoodProduction float32
}

// foodPerResident is the f32.
const foodPerResident = float32(0.2)

// NewMotivation builds the needs panel event. A wish (city +0x4C4 slot) is
// fulfillable unless layer 0 files a building (kind 1) there whose
// owner-layer twin needs more residents (.odb +0x12C) than the city has.
// The writes are reproduced literally: fulfillable wishes index from +0x23
// without a bound (a fifth one lands in the second group), and each group's
// unused bytes are set to 0xFF only if it has fewer than four entries.
func NewMotivation(c *assets.CityState, objects ObjectLookup, ownerLayer int) Motivation {
	var ev Motivation
	if c == nil {
		return ev
	}
	ev.Metrics = c.Motivation
	var raw [8 + 64]uint8 // room for the unbounded writes past +0x2A
	fulfil, need := 0, 0
	for _, w := range c.Wishes {
		slot := uint8(w)
		isBuilding := false
		var required int32
		if objects != nil {
			if o, ok := objects.At(0, int(w)); ok && o.Kind == 1 {
				isBuilding = true
				if own, ok := objects.At(ownerLayer, int(w)); ok {
					required = own.MinResidents
				}
			}
		}
		if !isBuilding || required <= c.Residents {
			if fulfil < len(raw) {
				raw[fulfil] = slot
			}
			fulfil++
		} else {
			if 4+need < len(raw) {
				raw[4+need] = slot
			}
			need++
		}
	}
	if fulfil <= 3 {
		for i := fulfil; i < 4; i++ {
			raw[i] = noWish
		}
	}
	if need < 4 {
		for i := need; i < 4; i++ {
			raw[4+i] = noWish
		}
	}
	copy(ev.Wishes[:], raw[:8])
	// fild +0x44; fmul f32 0.2; fstp f32.
	ev.FoodConsumption = float32(float64(c.Residents) * float64(foodPerResident))
	ev.FoodProduction = c.FoodProduction
	return ev
}

// motivationColor: (-(overall != 100) & 0xFFFF01FF) + 0xFF00, i.e.
// 0x0000FF below 100.
func motivationColor(overall int32) uint32 {
	mask := uint32(0)
	if overall != 100 {
		mask = 0xFFFF01FF
	}
	return mask + 0xFF00 // wraps to 0x000000FF below 100
}

// motivationLabels returns the DV.tdb ids the original picks: the overall
// line 34 - overall/20, the growth text, the house text and the food text.
// The food test is "< 100 -> 216", then "< 70 -> 217" only on the >= 100
// path, so 217 ("starving") is unreachable as in the original.
func motivationLabels(ev Motivation) (overall, growth, houses, food int) {
	o := ev.Metrics[4]
	overall = 34 - int(o/20)
	growth = 209
	if o < 50 {
		growth = 210
	} else if o < 80 {
		growth = 211
	}
	houses = 212
	if o < 30 {
		houses = 213
	} else if o < 50 {
		houses = 214
	}
	food = 215
	if ev.Metrics[1] < 100 {
		food = 216
	} else if ev.Metrics[1] < 70 {
		food = 217
	}
	return
}

// faction text tables indexed by (Amazons, Pimons, Sajiki).
const (
	labelFactionRaw       = 220 // "Cocoa", "Mushrooms", "Maggots"
	labelFactionTransform = 223 // "How much cocoa needs to be transformed into food?"
)

func (r *Renderer) resourceIcon(dst *ebiten.Image, resource, x, y int) {
	if name, ok := r.interfaceOD.Name(ResourceLayer, uint32(resource)); ok {
		r.sprite(dst, name, x, y, false)
	}
}

func (r *Renderer) slider(dst *ebiten.Image, x, y int, value int32) {
	knobW := 0
	if ring := r.sprites.Image("RING", 0); ring != nil {
		knobW = ring.Bounds().Dx()
	}
	r.sprite(dst, "SLIDERHANDEL", DetailX+x, DetailY+y, false)
	kx, ky := sliderKnob(int(value), knobW)
	r.sprite(dst, "RING", DetailX+x+kx, DetailY+y+ky, false)
}

func (r *Renderer) local(dst *ebiten.Image, font *FontRenderer, text string, x, y int, c uint32) {
	font.Draw(dst, text, DetailX+x, DetailY+y, colorRef(c))
}

func (r *Renderer) localBox(dst *ebiten.Image, text string, x0, y0, x1, y1 int, h Horizontal, v Vertical) {
	r.small.DrawBox(dst, text, DetailX+x0, DetailY+y0, DetailX+x1, DetailY+y1, h, v, white)
}

// drawDepot renders panel 10 from a type-0x22 event.
func (r *Renderer) drawDepot(dst *ebiten.Image, ev Depot, objects ObjectLookup, faction int) {
	r.panelTitle(dst, "ROHSTOFFE", 37, "Depot")
	r.local(dst, r.small, fmt.Sprintf(r.label(130, "%d"), ev.StorageCap), 5, 45, 0xFFFFFF)
	for i := 0; i < ResourceCount; i++ {
		group := 0
		if objects != nil {
			if o, ok := objects.At(ResourceLayer, i); ok {
				group = o.Group
			}
		}
		x, y := depotCell(group)
		r.resourceIcon(dst, i, DetailX+x, DetailY+y)
		r.localBox(dst, fmt.Sprintf("%d", ev.Stock[i]), x+35, y, x+50, y+30, AlignLeft, AlignBottom)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+160, false)
	r.small.DrawWrapped(dst, r.label(uint32(labelFactionTransform+faction), ""),
		DetailX+5, DetailY+170, DetailX+185, white)
	r.localBox(dst, "1x", 5, 200, 35, 230, AlignCenter, AlignMiddle)
	r.resourceIcon(dst, 0, DetailX+35, DetailY+200)
	r.localBox(dst, "=2x", 65, 200, 95, 230, AlignCenter, AlignMiddle)
	r.resourceIcon(dst, 4, DetailX+95, DetailY+200)
	r.slider(dst, 5, 225, ev.TransformRate)
	r.localBox(dst, fmt.Sprintf("%3d%%", ev.TransformRate), 110, 227, 140, 242, AlignRight, AlignTop)
	r.sprite(dst, "UMWANDELN", DetailX+145, DetailY+215, false)
}

// drawResidents renders panel 9 for both the city variant (+0x13 == 0,
// "Townspeople") and the selected-building variant (+0x13 != 0, "In the
// building") and its the original grid of items.
func (r *Renderer) drawResidents(dst *ebiten.Image, ev Residents, v View) {
	titleLabel, fallback := uint32(39), "Townspeople"
	if ev.Building == -2 {
		titleLabel, fallback = 329, "In the building"
	} else if ev.Building != 0 {
		titleLabel, fallback = 38, "In the building"
	}
	r.panelTitle(dst, "BEWOHNER", titleLabel, fallback)
	if ev.Building == 0 {
		r.local(dst, r.small, r.label(40, "Residents:"), 8, 40, 0xFFFFFF)
		r.local(dst, r.small, fmt.Sprintf("%5d", ev.Residents), 65, 40, 0xFFFFFF)
		r.local(dst, r.small, r.label(307, ""), 95, 40, 0xFFFFFF)
		r.local(dst, r.small, fmt.Sprintf("%5d", ev.Idle), 155, 40, 0xFFFFFF)
	}
	items := ev.Visible()
	grid := v.Layout.ResidentsGrid(ev)
	originY := ev.originY()
	start, end := grid.Window(v.ListRow, len(items))
	for i := start; i < end; i++ {
		local := i - start
		x := ResidentsOriginX + (local%ResidentsColumns)*ResidentsStrideX
		y := originY + (local/ResidentsColumns)*ResidentsStrideY
		r.icon(dst, v, v.Faction, int(items[i].Slot), DetailX+x, DetailY+y, false)
		r.local(dst, r.small, fmt.Sprintf("%d", items[i].Count), x+40, y+35, 0xFFFFFF)
	}
	r.drawPager(dst, v.Layout, grid, v.ListRow, len(items))
}

// drawMotivation renders panel 8 from a type-0x32 event.
func (r *Renderer) drawMotivation(dst *ebiten.Image, ev Motivation, v View) {
	const info = 0x96FFFF
	r.panelTitle(dst, "MOTIVATION", 27, "Needs")
	overall, growth, houses, food := motivationLabels(ev)
	r.small.DrawBox(dst, r.label(uint32(overall), ""), DetailX+5, DetailY+40, DetailX+190, DetailY+80,
		AlignLeft, AlignTop, colorRef(motivationColor(ev.Metrics[4])))

	r.sprite(dst, "BEWOHNER", DetailX+5, DetailY+55, false)
	r.local(dst, r.small, r.label(206, "Crime"), 40, 55, info)
	r.local(dst, r.small, fmt.Sprintf(": %d%%", ev.Metrics[0]), 140, 55, info)
	r.small.DrawWrapped(dst, r.label(uint32(growth), ""), DetailX+40, DetailY+70, DetailX+190, white)

	r.sprite(dst, "GEBAEUDEINFO", DetailX+5, DetailY+97, false)
	r.local(dst, r.small, r.label(207, ""), 40, 97, info)
	r.local(dst, r.small, fmt.Sprintf(": %d%%", ev.Metrics[3]), 140, 97, info)
	r.small.DrawWrapped(dst, r.label(uint32(houses), ""), DetailX+40, DetailY+112, DetailX+190, white)

	r.resourceIcon(dst, 4, DetailX+5, DetailY+139)
	r.local(dst, r.small, r.label(28, ""), 40, 139, info)
	r.local(dst, r.small, fmt.Sprintf(": %5.1f", ev.FoodConsumption), 140, 139, info)
	r.local(dst, r.small, r.label(193, ""), 40, 154, info)
	r.local(dst, r.small, fmt.Sprintf(": %5.1f", ev.FoodProduction), 140, 154, info)
	r.small.DrawWrapped(dst, r.label(uint32(food), ""), DetailX+40, DetailY+169, DetailX+190, white)

	r.local(dst, r.small, r.label(35, "Other needs:"), 5, 196, 0xFFFFFF)
	x := 5
	for i := 0; i < 8; i++ {
		// The four that need more residents are drawn first.
		slot := ev.Wishes[(i+4)%8]
		if slot == noWish {
			continue
		}
		building := false
		if v.Objects != nil {
			if o, ok := v.Objects.At(0, int(slot)); ok && o.Kind == 1 {
				building = true
			}
		}
		if building {
			r.icon(dst, v, v.Faction, int(slot), DetailX+x, DetailY+206, false) // The original
		} else {
			r.resourceIcon(dst, int(slot), DetailX+x+7, DetailY+213)
		}
		x += 45
	}
	if x == 5 {
		r.sprite(dst, "FESTABHALTEN", DetailX+5, DetailY+206, false)
		r.localBox(dst, r.label(136, ""), 45, 206, 190, 236, AlignLeft, AlignMiddle)
	}
}
