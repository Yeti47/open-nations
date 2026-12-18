package ui

import (
	"fmt"
	"image"
	"image/color"
	"sort"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/Yeti47/open-nations/internal/assets"
)

// Training panel 7 ("Training"): event 0x0A, drawn by with items the
// original.

// TrainingEntry is one packed 3-byte entry: a unit slot and its
// the original status at the building.
type TrainingEntry struct {
	Slot   int
	Status int16
}

// The original statuses as the panel reads them.
const (
	TrainStatusOK          = 1
	TrainStatusNoResearch  = 2
	TrainStatusNoResources = 3
	TrainStatusMaxCities   = 5
	TrainStatusNoGold      = 6
	TrainStatusNotOffered  = -1
)

// noOrder fills the unused +0x10 queue entries (the original's 0xFF
// byte; the port's entries are ints so custom slots fit).
const noOrder = -1

// TrainingSchool is the School's slot (0x37): its panel shows
// EINHEITENBAUEN, every other training building KAEMPFERBAUEN.
const TrainingSchool = 0x37

// Training is the type-0x0A event.
type Training struct {
	Building int    // +0x0F: the building's .odb +0xA8
	Queue    [5]int // +0x10: queued slots, head first, noOrder empty
	// Entries is +0x15: one per kind-0 object of the building's layer, in
	// object order.
	Entries   []TrainingEntry
	Percent   uint8     // +0x69: queue vtable slot 6
	Occupants uint8     // +0x6A: b +0x5C (0 without a queue)
	Stock     [11]int32 // +0x6B: the building's trading stock
	CityStock [11]int32 // +0x97: city +0x88
}

// TrainingQueue is what the original reads from building +0x30 when it is
// a type-0x12 queue.
type TrainingQueue struct {
	Slots   []int32
	Percent int
}

// NewTraining builds the training panel event for the selected building b of
// city c. status is World.CanTrain's; queue is nil without a 0x12 queue in b
// +0x30.
func NewTraining(b assets.Entity, c *assets.CityState, objects []assets.ODBObject, lookup ObjectLookup,
	status func(slot int) int, queue *TrainingQueue) Training {
	ev := Training{}
	for i := range ev.Queue {
		ev.Queue[i] = noOrder
	}
	var bobj assets.ODBObject
	if lookup != nil {
		bobj, _ = lookup.At(b.Layer, b.Slot)
	}
	ev.Building = bobj.BehavesAs() // content packs: the role picks the panel art
	for _, obj := range objects {
		if obj.Layer == bobj.Layer && obj.Kind == 0 {
			ev.Entries = append(ev.Entries, TrainingEntry{Slot: obj.Slot, Status: int16(status(obj.Slot))})
		}
	}
	if queue != nil {
		ev.Percent = uint8(queue.Percent)
		ev.Occupants = uint8(len(b.Occupants))
		for i, s := range queue.Slots {
			if i >= len(ev.Queue) {
				break // the original writes past +0x14; the queue holds five
			}
			ev.Queue[i] = int(s)
		}
	}
	if c != nil {
		ev.CityStock = c.Resources
	}
	// The building's own stock unless it trades through the city
	// (.odb +0xB8 & 1 and not under construction).
	ev.Stock = b.Stock
	if bobj.Flags&1 != 0 && b.BuildingState != assets.BuildingConstructing && c != nil {
		ev.Stock = c.Resources
	}
	return ev
}

// Items: the entries bucketed by the local faction's .odb +0x124 group
// (count = its kind-0 objects), status -1 left out.
func (ev Training) Items(lookup ObjectLookup, objects []assets.ODBObject, faction int) []TrainingEntry {
	_, index := groupEntries(objects, faction, 0)
	byGroup := map[int]TrainingEntry{}
	for _, e := range ev.Entries {
		if e.Status == TrainStatusNotOffered || lookup == nil {
			continue
		}
		if k, ok := index[e.Slot]; ok {
			byGroup[k] = e
		}
	}
	groups := make([]int, 0, len(byGroup))
	for g := range byGroup {
		groups = append(groups, g)
	}
	sort.Ints(groups)
	out := make([]TrainingEntry, len(groups))
	for i, g := range groups {
		out[i] = byGroup[g]
	}
	return out
}

// Training grid: the original.
const (
	TrainingColumns = 2
	TrainingStrideX = (DetailWidth - 20) / TrainingColumns // 86
	TrainingStrideY = 50
	TrainingOriginX = 10
	TrainingOriginY = 155
	// trainingIcon is the 45x45 panel icon box.
	trainingIcon = 45
)

// TrainingGrid is the training panel's the original grid.
func (l Layout) TrainingGrid() ListGrid {
	return ListGrid{Cols: TrainingColumns, Per: TrainingColumns * l.panelRows(TrainingOriginY, TrainingStrideY)}
}

// trainingItemPos is the panel-local origin of the local-th visible item.
func trainingItemPos(local int) image.Point {
	return image.Pt(TrainingOriginX+(local%TrainingColumns)*TrainingStrideX,
		TrainingOriginY+(local/TrainingColumns)*TrainingStrideY)
}

// TrainingItemAt returns the index of the enabled item icon at a screen
// point (disabled statuses 2 and 5 carry flag 0x08 and do not react).
func TrainingItemAt(items []TrainingEntry, row, x, y int) int {
	return (Layout{}).TrainingItemAt(items, row, x, y)
}

func (l Layout) TrainingItemAt(items []TrainingEntry, row, x, y int) int {
	start, end := l.TrainingGrid().Window(row, len(items))
	for i := start; i < end; i++ {
		p := trainingItemPos(i - start)
		r := image.Rect(DetailX+p.X, DetailY+p.Y, DetailX+p.X+trainingIcon, DetailY+p.Y+trainingIcon)
		if image.Pt(x, y).In(r) {
			if s := items[i].Status; s == TrainStatusNoResearch || s == TrainStatusMaxCities {
				return -1
			}
			return i
		}
	}
	return -1
}

// trainingHead is what shows next to the head order.
type trainingHead int

const (
	headNone     trainingHead = iota // "Nobody in training..."
	headWaiting                      // "Waiting for student..."
	headMaterial                     // input icons, "Waiting for material..."
	headProgress                     // "In training:", name and percent
)

// TrainingButton is a queued order's icon button (click event 0x29).
type TrainingButton struct {
	Index   int
	Slot    int
	Pos     image.Point // panel-local
	Waiting bool        // flag 0x20: no occupant for it yet
}

// trainingLayout walks the original's queue loop: the RAHMEN frames,
// the order buttons and the head's status.
func (ev Training) trainingLayout(costs func(slot int) [9]uint32) (frames []image.Point, buttons []TrainingButton, head trainingHead) {
	x, y := 2, 45
	for i := 0; i < len(ev.Queue); i++ {
		frames = append(frames, image.Pt(x, y))
		slot := ev.Queue[i]
		if slot == noOrder {
			if i == 0 {
				y += 45
			} else {
				x += 45
			}
			continue
		}
		b := TrainingButton{Index: i, Slot: slot, Pos: image.Pt(x, y)}
		if i >= int(ev.Occupants) {
			b.Waiting = true
			buttons = append(buttons, b)
			if i == 0 {
				head = headWaiting
				y += 45
			} else {
				x += 45
			}
			continue
		}
		buttons = append(buttons, b)
		if i != 0 {
			x += 45
			continue
		}
		head = headProgress
		if ev.Percent == 0 && costs != nil {
			for _, n := range costs(int(slot)) {
				if n > 0 {
					head = headMaterial
				}
			}
		}
		y += 45
	}
	return frames, buttons, head
}

// TrainingQueueAt returns the queued order button at a screen point.
func (ev Training) TrainingQueueAt(x, y int) (TrainingButton, bool) {
	_, buttons, _ := ev.trainingLayout(nil)
	for _, b := range buttons {
		r := image.Rect(DetailX+b.Pos.X, DetailY+b.Pos.Y, DetailX+b.Pos.X+trainingIcon, DetailY+b.Pos.Y+trainingIcon)
		if image.Pt(x, y).In(r) {
			return b, true
		}
	}
	return TrainingButton{}, false
}

func fill(dst *ebiten.Image, x, y, w, h int, c color.Color) {
	vector.DrawFilledRect(dst, float32(x), float32(y), float32(w), float32(h), c, false)
}

// flaggedResourceIcon draws a layer-6 icon under its flag tint.
func (r *Renderer) flaggedResourceIcon(dst *ebiten.Image, resource, x, y int, t widgetTint) {
	r.flaggedIcon(dst, ResourceLayer, resource, x, y, t)
}

// flaggedIcon draws resource's interface.od icon of the given layer under
// its flag tint.
func (r *Renderer) flaggedIcon(dst *ebiten.Image, layer uint32, resource, x, y int, t widgetTint) {
	name, ok := r.interfaceOD.Name(layer, uint32(resource))
	if !ok {
		return
	}
	r.spriteTint(dst, name, x, y, t)
}

// trainingIconAt draws a unit's icon (the 45x45 panel icon) under its flag
// tint.
func (r *Renderer) trainingIconAt(dst *ebiten.Image, v View, slot, x, y int, t widgetTint) {
	r.iconTint(dst, v, v.Faction, slot, x, y, t)
}

func (ev Training) visibleItems(v View) []TrainingEntry {
	var objects []assets.ODBObject
	if all, ok := v.Objects.(interface{ Objects() []assets.ODBObject }); ok {
		objects = all.Objects()
	}
	return ev.Items(v.Objects, objects, v.Faction)
}

// drawTraining renders panel 7 (and the items).
// [deviation] The pressed 0xFF9696 fill is not drawn.
func (r *Renderer) drawTraining(dst *ebiten.Image, ev Training, v View) {
	sprite := "KAEMPFERBAUEN"
	if ev.Building == TrainingSchool {
		sprite = "EINHEITENBAUEN"
	}
	r.panelTitle(dst, sprite, 0, "Training")
	object := func(slot int) (assets.ODBObject, bool) {
		if v.Objects == nil {
			return assets.ODBObject{}, false
		}
		return v.Objects.At(v.Faction, slot)
	}
	costs := func(slot int) [9]uint32 {
		o, _ := object(slot)
		return o.Costs
	}
	frames, buttons, head := ev.trainingLayout(costs)
	for _, f := range frames {
		r.sprite(dst, "RAHMEN", DetailX+f.X, DetailY+f.Y, false)
	}
	for _, b := range buttons {
		// A waiting order's button gets flags |= 0x20.
		r.trainingIconAt(dst, v, int(b.Slot), DetailX+b.Pos.X, DetailY+b.Pos.Y, tintOf(b.Waiting))
	}
	switch head {
	case headNone:
		r.local(dst, r.small, r.label(139, "Nobody in training..."), 50, 45, 0xFFFFFF)
	case headWaiting:
		r.local(dst, r.small, r.label(138, "Waiting for student..."), 50, 45, 0xFFFFFF)
	case headMaterial:
		x := 50
		for res, need := range costs(int(ev.Queue[0])) {
			for k := 0; k < int(need); k++ {
				// A missing unit is drawn disabled.
				r.flaggedIcon(dst, BubbleLayer, res, DetailX+x, DetailY+60, tintOf(ev.Stock[res] <= int32(k)))
				x += 12
			}
		}
		r.local(dst, r.small, r.label(252, "Waiting for material..."), 50, 45, 0xFFFFFF)
	case headProgress:
		o, _ := object(int(ev.Queue[0]))
		r.local(dst, r.small, r.label(137, "In training:"), 50, 45, 0xFFFFFF)
		r.local(dst, r.small, o.Name, 50, 65, 0xFFFFFF)
		r.large.DrawBox(dst, fmt.Sprintf("%d%%", ev.Percent), DetailX+130, DetailY+45, DetailX+192, DetailY+90,
			AlignCenter, AlignTop, white)
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+145, false)

	items := ev.visibleItems(v)
	grid := v.Layout.TrainingGrid()
	start, end := grid.Window(v.ListRow, len(items))
	for i := start; i < end; i++ {
		p := trainingItemPos(i - start)
		x, y := DetailX+p.X, DetailY+p.Y
		e := items[i]
		// statuses 2/5 disable the item (flags 0x28), 3/6 flag it 0x10.
		t := tintNone
		switch e.Status {
		case TrainStatusNoResearch, TrainStatusMaxCities:
			t = tintDisabled
		case TrainStatusNoResources, TrainStatusNoGold:
			t = tintShort
		}
		r.trainingIconAt(dst, v, int(e.Slot), x, y, t)
		if e.Status != TrainStatusOK && e.Status != TrainStatusNoResources && e.Status != TrainStatusNoGold {
			continue
		}
		o, _ := object(int(e.Slot))
		r.sprite(dst, "GOLD", x+40, y, false)
		r.small.Draw(dst, fmt.Sprintf("%d", o.Upkeep), x+60, y, white)
		cy := y
		for res, need := range o.Costs {
			if need == 0 {
				continue
			}
			cy += 15
			t := tintNone
			if ev.CityStock[res] < int32(need) {
				t = tintShort // The original on the cost icon
			}
			r.flaggedIcon(dst, BubbleLayer, res, x+40, cy, t)
			r.small.Draw(dst, fmt.Sprintf("%d", need), x+60, cy, white)
		}
	}
	r.drawPager(dst, v.Layout, grid, v.ListRow, len(items))
}
