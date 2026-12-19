package sim

// Unit action text for the info panel: the original and the task
// describers (each task's action text method).

// DV.tdb texts the describers use.
const (
	TextInBuilding = 280 // "Is in building: %s"
	TextNoTask     = 278 // "Without task"
	TextCarries    = 272 // "Carries %s to %s"
	TextFetches    = 281 // "Fetches %s from %s."
	TextOnTheWay   = 308 // "On the way"
	TextWayTo      = 269 // "On the way to %s"
	TextConstructs = 264 // "Constructs %s"
	TextRestores   = 310 // "Restores %s"
	TextCollects   = 263 // "Collects %s"
	// TextFactionRaw + layer names resource 0 (Cocoa, Mushrooms, Maggots).
	TextFactionRaw = 220
)

// ActionArg is one %s argument: an object's .odb name, or a resource.
type ActionArg struct {
	Layer, Slot int  // the object (.odb +0x14C), or for Resource the layer-6 slot
	Resource    bool // a resource; slot 0 reads DV.tdb[TextFactionRaw + Layer]
}

// Action is a describer's result: Text < 0 is the empty string.
type Action struct {
	Text int
	Args []ActionArg
}

var noAction = Action{Text: -1}

// Describe is the original's action text for unit id.
func (w *World) Describe(id uint16) Action {
	u := w.entity(id)
	if u == nil {
		return noAction
	}
	top, describe := w.topTask(id)
	if u.Unit.Target != -1 && (top == nil || top.Override > 0) {
		if b := w.entity(uint16(u.Unit.Target)); b != nil {
			return Action{Text: TextInBuilding, Args: []ActionArg{{Layer: b.Layer, Slot: b.Slot}}}
		}
	}
	if top != nil {
		return describe()
	}
	if mu := w.units[id]; mu != nil && mu.Moving && !mu.Driven {
		// A player move is a top-level 0x06 task in the original.
		return Action{Text: TextOnTheWay}
	}
	return Action{Text: TextNoTask}
}

// topTask returns unit +0x30 as the port holds it, with its describer.
func (w *World) topTask(id uint16) (*Task, func() Action) {
	if g := w.gathers[id]; g != nil {
		return g.task, g.describe
	}
	if c := w.carries[id]; c != nil && !c.child {
		return c.task, c.describe
	}
	if l := w.leaving[id]; l != nil {
		return &Task{}, func() Action { return noAction } // 0x0D: empty
	}
	if g := w.gotos[id]; g != nil {
		return g.task, func() Action { return w.describeChild(g.sub) }
	}
	if b := w.builds[id]; b != nil {
		return b.task, b.describe
	}
	if a := w.approaches[id]; a != nil {
		return a.task, a.a.describe
	}
	if n := w.news[id]; n != nil {
		return n.task, n.describe
	}
	if j := w.jails[id]; j != nil {
		return j.task, func() Action { return noAction } // base, empty
	}
	if h := w.hunts[id]; h != nil {
		return h.task, h.describe
	}
	if h := w.hunters[id]; h != nil {
		return h.task, h.describe
	}
	if c := w.criminals[id]; c != nil {
		return c.task, func() Action { return noAction } // base, empty
	}
	if a := w.attacks[id]; a != nil {
		return a.task, func() Action { return noAction } // [deviation] action text not read
	}
	if p := w.patrols[id]; p != nil {
		return p.task, p.describe
	}
	if s := w.sidesteps[id]; s != nil && s.task != nil {
		return s.task, func() Action { return noAction } // 0x0F: empty
	}
	return nil, nil
}

// describeChild is a child's action text.
func (w *World) describeChild(c child) Action {
	switch c := c.(type) {
	case *carryTask:
		return c.describe()
	case *approach:
		return c.describe()
	case *moveChild:
		return Action{Text: TextOnTheWay}
	}
	return noAction
}

// object returns an entity's .odb argument.
func (w *World) objectArg(id int32) (ActionArg, bool) {
	if id < 0 {
		return ActionArg{}, false
	}
	e := w.entity(uint16(id))
	if e == nil {
		return ActionArg{}, false
	}
	return ActionArg{Layer: e.Layer, Slot: e.Slot}, true
}

// resourceArg is res(r): the layer-6 name, or the unit's faction raw
// material for r == 0 (DV.tdb[220 + .odb +0xA0]).
func (w *World) resourceArg(unit uint16, r int32) ActionArg {
	layer := 0
	if u := w.entity(unit); u != nil {
		layer = u.Layer
		if o, ok := w.object(u.Layer, u.Slot); ok {
			layer = o.Layer
		}
	}
	return ActionArg{Layer: layer, Slot: int(r), Resource: true}
}

// describe is the unit info panel's action line for the task.
func (a *approach) describe() Action {
	arg, ok := a.w.objectArg(int32(a.target))
	if !ok {
		return noAction
	}
	return Action{Text: TextWayTo, Args: []ActionArg{arg}}
}

// describe is the unit info panel's action line for the task.
func (c *carryTask) describe() Action {
	w, j := c.w, c.job
	r := j.cargo
	if r == noResource {
		if u := w.entity(j.unit); u != nil && u.Load != 0 {
			r = u.Cargo
		}
		if r == noResource {
			return noAction
		}
	}
	res := w.resourceArg(j.unit, r)
	if c.stage == 1 {
		if dest, ok := w.objectArg(j.dest); ok {
			return Action{Text: TextCarries, Args: []ActionArg{res, dest}}
		}
		return noAction
	}
	if src, ok := w.objectArg(j.source); ok {
		return Action{Text: TextFetches, Args: []ActionArg{res, src}}
	}
	return noAction
}

// describe is the unit info panel's action line for the task.
func (b *buildTask) describe() Action {
	site := b.w.entity(b.building)
	if site == nil {
		return noAction
	}
	arg := ActionArg{Layer: site.Layer, Slot: site.Slot}
	if site.BuildingState == 1 {
		return Action{Text: TextConstructs, Args: []ActionArg{arg}}
	}
	if o, ok := b.w.object(site.Layer, site.Slot); ok && site.HP < o.MaxHP {
		return Action{Text: TextRestores, Args: []ActionArg{arg}}
	}
	return noAction
}

// describe: a carry in the child chain describes, else an approach, else
// the gather itself while it works the object.
func (g *gatherTask) describe() Action {
	w := g.w
	var firstApproach *approach
	for c := g.sub; c != nil; {
		switch t := c.(type) {
		case *carryTask:
			return t.describe()
		case *approach:
			if firstApproach == nil {
				firstApproach = t
			}
			c = t.sub
		default:
			c = nil
		}
	}
	if firstApproach != nil {
		return firstApproach.describe()
	}
	if g.object < 0 || (g.stage != gatherTake && g.stage != gatherWorking && g.stage != gatherFace) {
		return noAction
	}
	o := w.entity(uint16(g.object))
	if o == nil {
		return noAction
	}
	obj, ok := w.object(o.Layer, o.Slot)
	if !ok || obj.ProductionID < 0 {
		return noAction
	}
	return Action{Text: TextCollects, Args: []ActionArg{w.resourceArg(g.unit, obj.ProductionID)}}
}
