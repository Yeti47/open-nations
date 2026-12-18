package sim

import "github.com/Yeti47/open-nations/internal/assets"

// DVM placement (step 7 –): ports the original's seven phases: resources,
// Town halls, other buildings, outdoor units, indoor unit dwellings,
// trailer (clusters, initial camera, initial tasks), and .mdb relations.

func (w *World) placeDVM(dvm *assets.DVM, ms assets.Mission) {
	n := w.n()
	var unitRecs, thRecs, bldRecs []assets.Placement

	// Phase 1: split type 0/1 records and place type 2 (or subtype 6) resources.
	for _, r := range dvm.Records {
		typ := r.Type
		if r.Subtype == 6 {
			typ = 2
		}
		switch typ {
		case 0:
			unitRecs = append(unitRecs, r)
		case 1:
			if r.ID == slotTownHall {
				thRecs = append(thRecs, r)
			} else {
				bldRecs = append(bldRecs, r)
			}
		case 2:
			w.createResource(Point{wrap(int(r.X), n), wrap(int(r.Y), n)}, int(r.ID), false)
		}
	}

	// Phase 2: Town halls (create cities, resident founder, finish, start stock).
	for _, r := range thRecs {
		p, ok := w.save.PlayerByID(int(r.Subtype))
		if !ok {
			continue
		}
		c := w.newCity(p, [3]int{int(r.X), int(r.Y), int(r.Param)}, int32(r.Owner))
		if c == nil || len(c.BuildingSlots[slotTownHall]) == 0 {
			continue
		}
		thID := uint16(c.BuildingSlots[slotTownHall][0])
		thObj, _ := w.object(int(p.ID), slotTownHall)
		if thObj.ResidentSlot != -1 {
			if th := w.entity(thID); th != nil {
				w.spawnDVMIndoorUnit(p, c, th, thObj, int(thObj.ResidentSlot), false)
			}
		}
		if th := w.entity(thID); th != nil {
			w.finishConstruction(th, thObj)
		}
		if th := w.entity(thID); th != nil && th.Anim.Group != buildingFinishedSet {
			w.setAnimState(thID, buildingFinishedSet)
		}
		if th := w.entity(thID); th != nil {
			w.finishBuilding(th, thObj)
		}
		cityIdx := len(p.Cities) - 1
		if cityIdx >= 0 && cityIdx < 2 && p.ID >= 0 && int(p.ID) < len(ms.Factions) {
			copy(c.Resources[:9], ms.Factions[p.ID].StartStock[cityIdx][:])
		}
	}

	// Phase 3: Other buildings (place, clamp HP, resident, finish, garrison).
	var dwellings [8][]uint16
	var indoorUnits [8][]uint16
	lastBldCity := int32(-1)
	for _, r := range bldRecs {
		p, ok := w.save.PlayerByID(int(r.Subtype))
		if !ok {
			continue
		}
		c, ok := p.CityByID(int32(r.Owner))
		if !ok {
			continue
		}
		bid, ok := w.placeSite(p, c, [3]int{int(r.X), int(r.Y), int(r.Param)}, int(r.ID))
		if !ok {
			continue
		}
		b := w.entity(bid)
		bObj, _ := w.object(int(p.ID), int(r.ID))
		addHP(b, bObj, bObj.MaxHP)
		lastBldCity = c.ID
		if r := bObj.BehavesAs(); r == slotDwelling || r == slotLargeDwelling {
			if bObj.Layer >= 0 && bObj.Layer < len(dwellings) {
				dwellings[bObj.Layer] = append(dwellings[bObj.Layer], bid)
			}
		}
		c.AddToSlot(bObj.Slot, uint32(bid))
		if bObj.ResidentSlot != -1 {
			if uid, ok := w.spawnDVMIndoorUnit(p, c, b, bObj, int(bObj.ResidentSlot), true); ok {
				if uObj, ok := w.object(int(p.ID), int(bObj.ResidentSlot)); ok && uObj.Layer >= 0 && uObj.Layer < len(indoorUnits) {
					indoorUnits[uObj.Layer] = append(indoorUnits[uObj.Layer], uid)
				}
			}
		}
		if b = w.entity(bid); b != nil {
			w.finishConstruction(b, bObj)
		}
		if b = w.entity(bid); b != nil && bObj.Class == classOutpost {
			for i := int32(0); i < bObj.MaxOccupants; i++ {
				if uid, ok := w.spawnDVMOutpostUnit(p, c, b, bObj); ok {
					if uObj, ok := w.object(int(p.ID), slotSajikiUnit); ok && uObj.Layer >= 0 && uObj.Layer < len(indoorUnits) {
						indoorUnits[uObj.Layer] = append(indoorUnits[uObj.Layer], uid)
					}
					b = w.entity(bid)
				}
			}
		}
		if b = w.entity(bid); b != nil {
			b.Workers = 0
			w.finishBuilding(b, bObj)
		}
	}

	// Phase 4: Outdoor units (spawn, facing, assign Dwelling workplace).
	for _, r := range unitRecs {
		p, ok := w.save.PlayerByID(int(r.Subtype))
		if !ok {
			continue
		}
		c, _ := p.CityByID(int32(r.Owner))
		uid, ok := w.spawnDVMOutdoorUnit(p, c, int(r.X), int(r.Y), int(r.ID))
		if !ok {
			continue
		}
		u := w.entity(uid)
		uObj, _ := w.object(int(p.ID), int(r.ID))
		if uObj.Layer >= 0 && uObj.Layer < len(dwellings) {
			w.assignDVMWorkplace(uid, &dwellings[uObj.Layer], u.CityID)
		}
	}

	// Phase 5: Assign indoor units from Phase 3 to Dwellings. The original compares
	// dwelling city against the city of the last Phase 3 building.
	for layer := range indoorUnits {
		for _, uid := range indoorUnits[layer] {
			w.assignDVMWorkplace(uid, &dwellings[layer], lastBldCity)
		}
	}

	// Phase 6: Trailer (clusters, height-shifted initial camera, initial tasks).
	w.save.Clusters = dvm.Clusters
	vx, vy := int(dvm.ViewX), int(dvm.ViewY)
	shift := (int(w.cellAt(wrap(vx, n), wrap(vy, n)).Height) - 128) / 44
	w.save.CameraX, w.save.CameraY = vx-shift, vy-shift

	for _, dt := range dvm.Tasks {
		uid := w.save.Cells[wrap(int(dt.UnitY), n)*n+wrap(int(dt.UnitX), n)].Entity
		u := w.entity(uid)
		if u == nil || u.Kind != 0 {
			continue
		}
		switch {
		case u.Slot >= patrolFirst && u.Slot <= patrolLast:
			pt := &patrolTask{w: w, unit: u.ID, count: 2}
			pt.pts[0] = patrolPoint{int32(u.X), int32(u.Y), int32(u.Z)}
			pt.pts[1] = patrolPoint{dt.TargetX, dt.TargetY, dt.TargetZ}
			t := &Task{ID: w.nextTaskID(), Type: TaskPatrol}
			pt.bind(t)
			w.patrols[u.ID] = pt
			u.Unit.Task = t.ID
			w.sched.Schedule(t, int(w.rng.next()%5)+1)
		case u.Slot == slotHunter:
			ht := &huntingTask{w: w, unit: u.ID, ground: Point{int(dt.TargetX), int(dt.TargetY)}, z: dt.TargetZ}
			t := &Task{ID: w.nextTaskID(), Type: TaskHunting}
			ht.bind(t)
			w.hunters[u.ID] = ht
			u.Unit.Task = t.ID
			w.sched.Schedule(t, int(w.rng.next()%5)+1)
		default:
			rid := w.save.Cells[wrap(int(dt.TargetY), n)*n+wrap(int(dt.TargetX), n)].Entity
			res := w.entity(rid)
			if res == nil {
				continue
			}
			gt := &gatherTask{w: w, unit: u.ID, object: int32(res.ID), resource: res.Cargo, retarget: true}
			if u.Load != 0 {
				gt.stage = gatherTake
			}
			t := &Task{ID: w.nextTaskID(), Type: TaskGather}
			gt.id = t.ID
			gt.bind(t)
			w.gathers[u.ID] = gt
			u.Unit.Task = t.ID
			w.sched.Schedule(t, int(w.rng.next()%5)+1)
		}
	}

	// Phase 7: Relations from .mdb faction blocks (+0xB2C + 0x154*i + 4*j).
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			if i != j {
				w.setRelation(int32(i), int32(j), ms.Factions[i].Relations[j])
			}
		}
	}
}

func (w *World) spawnDVMIndoorUnit(p *assets.PlayerState, c *assets.CityState, b *assets.Entity, bObj assets.ODBObject, slot int, phase3 bool) (uint16, bool) {
	id, ok := w.allocID()
	if !ok {
		return 0, false
	}
	x, y := b.X, b.Y
	uobj, _ := w.object(int(p.ID), slot)
	workplace := int32(-1)
	if bObj.MaxWorkers != 0 {
		workplace = int32(b.ID)
	}
	resident := int32(-1)
	if phase3 && bObj.Flags&flagResident != 0 {
		resident = int32(id)
	}
	e := assets.Entity{
		ID: id, Kind: 0, Sub: subUnit, X: x, Y: y, Z: b.Z, W: 1, H: 1,
		Layer: int(p.ID), Slot: slot, Owner: p.ID, CityID: c.ID, BuildingState: -1,
		Active: true, HasArt: false, BodyDecoded: true, HP: uobj.MaxHP,
		Threat: int32(threatClass(slot, 0)), Cargo: -1,
		Unit: assets.UnitState{Active: true, Task: -1, Job: 0, Target: int32(b.ID), Workplace: workplace},
	}
	b.Occupants = append(b.Occupants, uint32(id))
	if workplace != -1 {
		b.WorkerList = append(b.WorkerList, uint32(id))
	}
	if resident != -1 {
		b.Resident = resident
	}
	bID := b.ID
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	c.AddToSlot(slot, uint32(id))
	c.Population++
	c.Residents++
	c.CityFlag++
	p.Field14++
	w.recomputeWishes(p, c)
	if resident != -1 {
		w.startSpawner(bID, spawnerResident)
	}
	return id, true
}

func (w *World) spawnDVMOutpostUnit(p *assets.PlayerState, c *assets.CityState, b *assets.Entity, bObj assets.ODBObject) (uint16, bool) {
	id, ok := w.allocID()
	if !ok {
		return 0, false
	}
	uobj, _ := w.object(int(p.ID), slotSajikiUnit)
	dir := uint8(w.rng.next() & 7)
	e := assets.Entity{
		ID: id, Kind: 0, Sub: subUnit, X: b.X, Y: b.Y, Z: b.Z, W: 1, H: 1,
		Layer: int(p.ID), Slot: slotSajikiUnit, Owner: p.ID, CityID: c.ID, BuildingState: -1,
		Direction: dir, Active: true, HasArt: false, BodyDecoded: true, HP: uobj.MaxHP,
		Threat: int32(threatClass(slotSajikiUnit, 0)), Cargo: -1,
		Unit: assets.UnitState{Active: true, Task: -1, Job: 0, Target: int32(b.ID), Workplace: -1},
	}
	bID := b.ID
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	b, u := w.entity(bID), w.entity(id)
	w.resident(b, u)
	c.AddToSlot(slotSajikiUnit, uint32(id))
	c.Population++
	c.Residents++
	c.CityFlag++
	p.Field14++
	w.recomputeWishes(p, c)
	return id, true
}

func (w *World) spawnDVMOutdoorUnit(p *assets.PlayerState, c *assets.CityState, x, y, slot int) (uint16, bool) {
	id, ok := w.allocID()
	if !ok {
		return 0, false
	}
	n := w.n()
	wx, wy := wrap(x, n), wrap(y, n)
	idx := wy*n + wx
	uobj, _ := w.object(int(p.ID), slot)
	dir := uint8(w.rng.next() & 7)
	z := int(w.save.Cells[idx].Height)
	cid := int32(-1)
	if c != nil {
		cid = c.ID
	}
	e := assets.Entity{
		ID: id, Kind: 0, Sub: subUnit, X: wx, Y: wy, Z: z, W: 1, H: 1,
		Layer: int(p.ID), Slot: slot, Owner: p.ID, CityID: cid, BuildingState: -1,
		Direction: dir, Active: true, HasArt: true, BodyDecoded: true, HP: uobj.MaxHP,
		Threat: int32(threatClass(slot, 0)), Cargo: -1,
		Unit: assets.UnitState{Active: true, Task: -1, Job: 0, Target: -1, Workplace: -1},
	}
	w.save.AddEntity(e)
	w.entIdx[id] = len(w.save.Entities) - 1
	w.save.Cells[idx].Entity = id
	w.save.Cells[idx].Fog |= fogAnchor
	w.occ[idx] = id
	cost := defaultStepCost
	if uobj.StepCost[0] > 0 {
		cost = uobj.StepCost
	}
	u := &Unit{ID: id, X: wx, Y: wy, Z: z, Dir: dir, FrameCount: 1, StepCost: cost}
	w.units[id] = u
	w.order = append(w.order, id)
	p.Field14++
	if c != nil {
		c.AddToSlot(slot, uint32(id))
		c.Population++
		c.Residents++
		c.CityFlag++
		w.recomputeWishes(p, c)
	}
	ent := w.entity(id)
	w.unitReveal(ent)
	w.applyRoadWear(ent, wx, wy)
	w.intrude(ent)
	if slot == SlotCriminal {
		w.startCriminal(id)
	}
	if w.OnEntityPlaced != nil {
		w.OnEntityPlaced(id)
	}
	w.scriptEntityEvent(ScriptUnitCreated, ent) // [enhancement] sim_scripts
	return id, true
}

func (w *World) assignDVMWorkplace(uid uint16, list *[]uint16, cityID int32) {
	u := w.entity(uid)
	if u == nil || len(*list) == 0 {
		return
	}
	for i, did := range *list {
		d := w.entity(did)
		if d == nil || d.CityID != cityID {
			continue
		}
		d.Workers++
		d.WorkerList = append(d.WorkerList, uint32(uid))
		u.Unit.Workplace = int32(did)
		dObj, _ := w.object(d.Layer, d.Slot)
		if d.Workers == dObj.MaxWorkers {
			*list = append((*list)[:i], (*list)[i+1:]...)
		}
		return
	}
}
