package sim

import (
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
)

// City tasks created by the original.

const (
	foodPeriod       = 299 //  returns 0x12B
	motivationPeriod = 50  //  returns 0x32
	decayEvery       = 12  // The original runs on every 12th motivation run
)

// Food-task constants: f32 (0.5), (0.2), (0.0625), (1.5)
// (1.0).
var (
	foodProdFactor   = float64(float32(0.5))
	foodPerHead      = float64(float32(0.2))
	luxuryRate       = float64(float32(0.0625))
	foreignLuxuryMul = float64(float32(1.5))
	foreignLuxuryInc = float64(float32(1.0))
)

// Resource slots the city tasks touch (city +0x88 + 4*slot).
const (
	resourceFood   = 4
	resourceLuxury = 6 // luxury goods 6, 7, 8
)

// foodTask is the type-1 task (0x30 bytes): +0x20 food carry and the three
// luxury carries +0x24..+0x2C.
type foodTask struct {
	city   *assets.CityState
	owner  *assets.PlayerState
	carry  float32
	luxury [3]float32
}

// motivationTask is the type-2 task: +0x20 counts runs up to 12.
type motivationTask struct {
	city    *assets.CityState
	owner   *assets.PlayerState
	counter int32
}

// ftol is __ftol: truncation toward zero.
func ftol(v float64) int32 { return int32(math.Trunc(v)) }

// subClamped is the "if (stock) stock = max(stock - min(n, stock), 0)"
// pattern.
func subClamped(stock *int32, n int32) {
	if *stock == 0 {
		return
	}
	if *stock <= n {
		n = *stock
	}
	if v := *stock - n; v > 0 {
		*stock = v
	} else {
		*stock = 0
	}
}

// runFood runs a city's food task (type 1).
//
// [deviation] float64 stands in for the x87 80-bit intermediates.
func (w *World) runFood(t *foodTask) int {
	c := t.city
	sum := c.FoodProducedPrev + c.FoodProduced
	c.FoodProducedPrev = c.FoodProduced
	c.FoodProduced = 0
	c.FoodProduction = float32(float64(sum) * foodProdFactor)
	if c.Residents == 0 {
		return foodPeriod
	}
	// float64(...) around a product keeps arm64 from fusing it (lockstep).
	v := float64(float64(c.Residents)*foodPerHead) + float64(t.carry)
	t.carry = float32(v)
	eat := ftol(v)
	k := foreignLuxuryMul
	for g := 0; g < 3; g++ {
		lp, ok := w.save.PlayerByID(g) // [g]
		if !ok {
			continue
		}
		var need int32
		if w.objects != nil {
			if o, ok := w.object(6, resourceLuxury+g); ok {
				need = o.WishResidents
			}
		}
		if t.owner == nil || lp.ID != t.owner.ID {
			need = ftol(float64(need) * k)
			k += foreignLuxuryInc
		}
		if c.Residents < need {
			continue
		}
		cv := float32(float64(float64(t.carry)*luxuryRate) + float64(t.luxury[g])) // no FMA
		t.luxury[g] = cv
		n := ftol(float64(cv))
		if n == 0 {
			continue
		}
		if r := float64(cv) - float64(n); r > 0 {
			t.luxury[g] = float32(r)
		} else {
			t.luxury[g] = 0
		}
		subClamped(&c.Resources[resourceLuxury+g], n)
	}
	if eat != 0 {
		t.carry = float32(float64(t.carry) - float64(eat))
		subClamped(&c.Resources[resourceFood], eat)
	}
	return foodPeriod
}

// UpdateMotivation is the motivation update without its messages and UI event
// (World.updateMotivation posts the messages).
func UpdateMotivation(save *assets.Savegame, owner *assets.PlayerState, c *assets.CityState) {
	c.MotivationSpent = 0
	r := c.Residents
	if owner == nil || owner.AI || r == 0 || !save.SlotFinished(c, assets.SlotTownHall) {
		c.Motivation[0], c.Motivation[1], c.Motivation[2], c.Motivation[4] = 0, 100, 100, 100
		return
	}
	crime := int32(uint32(int32(save.RoleTable.RoleCount(c, SlotCriminal))*100) / uint32(r))
	div := r / 5
	if div < 2 {
		div = 1
	}
	food := c.Resources[resourceFood] * 100 / div
	if food >= 100 {
		food = 100
	}
	crowd := int32(100 / (int64(len(c.Wishes)) + 1))
	overall := (crowd - crime + 100 + food) / 3
	if overall < 100 && c.Income != 0 {
		c.MotivationSpent = 1
		overall += c.MotivationMoney * 100 / c.Income
		if overall > 99 {
			overall = 100
		}
	}
	c.Motivation[0], c.Motivation[1], c.Motivation[2], c.Motivation[4] = crime, food, crowd, overall
}

// Decay: the messages 0x48 (no gold) or 0x47 (overall below 50),
// building condition loss and the house-condition average +0x4B0.
func (w *World) Decay(owner *assets.PlayerState, c *assets.CityState) {
	if w.objects == nil || owner == nil {
		return
	}
	overall := c.Motivation[4]
	if owner.Gold == 0 {
		w.messageCity(owner, c, MsgNoUpkeep, msgThrottle)
	} else if overall < 50 {
		w.messageCity(owner, c, MsgRuin, msgThrottle)
	}
	sum, n := int32(0), int32(0)
	for _, slot := range storedSlots(c) {
		if len(c.Slot(slot)) == 0 {
			continue
		}
		obj, ok := w.objectAtSlot(int(owner.ID), slot)
		if !ok || obj.Kind != 1 { // the owner layer's kind-1 list
			continue
		}
		for _, id := range c.Slot(slot) {
			if id > 0xFFFF {
				continue
			}
			e := w.entity(uint16(id))
			if e == nil {
				continue
			}
			if (overall < 50 || owner.Gold == 0) && obj.MaxHP/10 < e.HP {
				d := int32(-2)
				if overall < 30 {
					d = -4
				}
				e.HP += d
				if e.HP > obj.MaxHP {
					e.HP = obj.MaxHP
				} else if e.HP < 1 {
					// [deviation] the original then calls the building's
					// zero-HP handler (destroyBuilding); unreachable with
					// the shipped .odb (smallest +0xAC is 350), and not
					// called inside this city walk.
					e.HP = 0
				}
			}
			if e.BuildingState == assets.BuildingConstructing {
				sum += 100
			} else if obj.MaxHP != 0 {
				sum += e.HP * 100 / obj.MaxHP
			}
			n++
		}
	}
	if n != 0 {
		c.Motivation[3] = sum / n
	} else {
		c.Motivation[3] = 100
	}
}

// updateMotivation is the motivation update with its messages: a human city with
// residents and a finished Town hall reports food below 100 (0x1A, 0x1B
// below 50) and, at full food, a risen (0x2A) or fallen (0x2B) overall;
// each post marks the other ids. The 0x1C branch is unreachable in the
// original and is not posted. It also posts the city status event 0x5E
// (citylist.go) to its owner.
func (w *World) updateMotivation(owner *assets.PlayerState, c *assets.CityState) {
	prev := c.Motivation[4]
	UpdateMotivation(w.save, owner, c)
	if owner == nil || owner.AI || c.Residents == 0 || !w.save.SlotFinished(c, assets.SlotTownHall) {
		return
	}
	w.postCityStatus(owner, c)
	food := c.Motivation[1]
	if food < 100 {
		id := MsgFoodScarce
		if food < 50 {
			id = MsgFamine
		}
		w.messageCity(owner, c, id, msgThrottle)
		w.markMessage(owner, MsgContentUp, msgThrottle)
		w.markMessage(owner, MsgContentDown, msgThrottle)
		w.markMessage(owner, MsgDiscontent, msgThrottle)
	}
	now := c.Motivation[4]
	switch {
	case food != 100 || now == prev:
	case now > prev:
		w.messageCity(owner, c, MsgContentUp, msgThrottle)
		w.markMessage(owner, MsgContentDown, msgThrottle)
		w.markMessage(owner, MsgDiscontent, msgThrottle)
	default:
		w.messageCity(owner, c, MsgContentDown, msgThrottle)
		w.markMessage(owner, MsgContentUp, msgThrottle)
		w.markMessage(owner, MsgDiscontent, msgThrottle)
	}
}

// runMotivation: with no dispatcher (city +0x04) it rebuilds the
// available-transporter list +0x4D4.
// [deviation] The panel's "Avail. transp." (IdleTransporters) still
// evaluates the filter on demand instead of reading the stored list.
func (w *World) runMotivation(t *motivationTask) int {
	w.updateMotivation(t.owner, t.city)
	if t.city.TaskRefs[0] == -1 {
		w.avail[cityKey{t.owner.ID, t.city.ID}] = w.idleTransporters(t.owner, t.city)
	}
	t.counter++
	if t.counter == decayEvery {
		t.counter = 0
		w.Decay(t.owner, t.city)
	}
	return motivationPeriod
}

// entity returns the save entity with the given id.
func (w *World) entity(id uint16) *assets.Entity {
	if i, ok := w.entIdx[id]; ok {
		return &w.save.Entities[i]
	}
	for i := range w.save.Entities {
		if w.save.Entities[i].ID == id {
			return &w.save.Entities[i]
		}
	}
	return nil
}

// restoreCityTask rebuilds a saved type-1 or type-2 task.
func (w *World) restoreCityTask(st assets.SchedTask) *Task {
	p, ok := w.save.PlayerByID(int(st.Player))
	if !ok {
		return nil
	}
	c, ok := p.CityByID(st.City)
	if !ok {
		return nil
	}
	t := &Task{ID: st.ID, Type: st.Type, Override: st.Override, Dead: st.Dead}
	switch st.Type {
	case assets.TaskFood:
		ft := &foodTask{city: c, owner: p, carry: math.Float32frombits(st.Value)}
		t.Run = func() int { return w.runFood(ft) }
		t.Save = saveCityValue(c, func() uint32 { return f32bits(ft.carry) })
		w.foodTasks = append(w.foodTasks, ft)
	case assets.TaskMotivation:
		mt := &motivationTask{city: c, owner: p, counter: int32(st.Value)}
		t.Run = func() int { return w.runMotivation(mt) }
		t.Save = saveCityValue(c, func() uint32 { return uint32(mt.counter) })
		w.motivationTasks = append(w.motivationTasks, mt)
	case TaskIdleDispatch:
		t.Run = func() int { return w.runIdleDispatch(p, c) }
		t.Save = saveCity(c)
	default:
		return nil
	}
	return t
}
