package pack

// Names resolves the object and research ids of a pack set both ways,
// originals (ids.go) and the set's own records (Result.IDs), for sim
// scripts. The zero value knows the originals.
type Names struct {
	ids    *IDs
	objRev map[[2]int]string
	resRev map[[2]int]string
}

// Names is the resolver of r's ids.
func (r *Result) Names() *Names {
	n := &Names{objRev: map[[2]int]string{}, resRev: map[[2]int]string{}}
	if r == nil || r.IDs == nil {
		return n
	}
	n.ids = r.IDs
	for id, ls := range r.IDs.Objects {
		n.objRev[ls] = id
	}
	for id, fr := range r.IDs.Research {
		n.resRev[fr] = id
	}
	return n
}

// Object is the id of (layer, slot).
func (n *Names) Object(layer, slot int) string {
	if id, ok := n.objRev[[2]int{layer, slot}]; ok {
		return id
	}
	return ObjectID(layer, slot)
}

// ObjectByID resolves an object id.
func (n *Names) ObjectByID(id string) (layer, slot int, ok bool) {
	if n.ids != nil {
		if ls, found := n.ids.Objects[id]; found {
			return ls[0], ls[1], true
		}
	}
	return objectByName(id)
}

// Research is the id of faction fac's research id.
func (n *Names) Research(fac int, id int32) string {
	if s, ok := n.resRev[[2]int{fac, int(id)}]; ok {
		return s
	}
	return ResearchID(fac, id)
}

// ResearchByID resolves a research id.
func (n *Names) ResearchByID(id string) (fac int, rid int32, ok bool) {
	if n.ids != nil {
		if fr, found := n.ids.Research[id]; found {
			return fr[0], int32(fr[1]), true
		}
	}
	return researchByName(id)
}

// ResourceByName is the resource index (layer 6 slot) of "wood", ...
func ResourceByName(name string) (int, bool) {
	for i, s := range resourceNames {
		if s != "" && s == name {
			return i, true
		}
	}
	return 0, false
}

// ResourceName is resource r's id ("wood", ...), "" for none.
func ResourceName(r int) string {
	if r >= 0 && r < len(resourceNames) {
		return resourceNames[r]
	}
	return ""
}
