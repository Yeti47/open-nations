package assets

import "fmt"

// DVOD is the placed-object name table (dv.od). It files a sprite name into an 8 x 62
// (layer, slot) grid, the same grid a .dvm record's (subtype, id) addresses — so a mission
// placement resolves to its sprite here.
type DVOD struct {
	// names maps (layer, slot) to a sprite path such as `AZ\BU\BANK\BU0`.
	names map[[2]int]string
	// geom holds each record's +0x0C..+0x20 placement words.
	geom map[[2]int]ObjectGeometry
	// order preserves the record order, for reporting.
	order [][2]int
	// anims holds a kind-0 record's animation table.
	anims map[[2]int]*AnimTable
	// layers holds a kind-1 record's two animations (+0x24 set 0, the
	// BU0 construction stages; +0x28 set 1, the finished building).
	layers map[[2]int][2][]ODLayer
}

// ODLayer is one layer of a dv.od animation record (layers at +0x2C, 0x20
// bytes each): the dv.gd sprite (+0x10), its frame rate (+0x04, -1 = none
// layer record +0x18) and flags (+0x08, record +0x1C). The original files
// a building's layers by flag: 0x10 the door (display +0x1C0), 0x20 and
// 0x40 two layer lists (+0x1C4, +0x1D4). The low bits are the original's
// mode bits (1 ping-pong, 2 once).
type ODLayer struct {
	Name  string
	FPS   int
	Flags uint32
}

// LayerDoor is the door layer flag.
const LayerDoor = 0x10

// Door returns the finished building's door layer (set 1, flag 0x10).
func (d *DVOD) Door(layer, slot int) (ODLayer, bool) {
	for _, l := range d.layers[[2]int{layer, slot}][1] {
		if l.Flags&LayerDoor != 0 {
			return l, true
		}
	}
	return ODLayer{}, false
}

// Layers returns a kind-1 record's layers of animation set 0 or 1.
func (d *DVOD) Layers(layer, slot, set int) []ODLayer {
	if set < 0 || set > 1 {
		return nil
	}
	return d.layers[[2]int{layer, slot}][set]
}

// AnimSets is the number of animation sets of a kind-0 dv.od record: 0
// MG walk, 1 (alternative work), 2 WO work, 3 ID idle, 4 CA carry, each
// with eight facings.
const AnimSets = 5

// AnimTable is a kind-0 record's +0x24 name list: set*8 + facing. Name is
// the first sprite layer's dv.gd name ("" = none) and FPS its name record
// +0x30 (-1 = the engine default 7).
type AnimTable struct {
	Name [AnimSets][8]string
	FPS  [AnimSets][8]int
}

// AnimKeys lists the (layer, slot) records with an animation table, in
// record order.
func (d *DVOD) AnimKeys() [][2]int {
	var out [][2]int
	for _, k := range d.order {
		if d.anims[k] != nil {
			out = append(out, k)
		}
	}
	return out
}

// Anim returns the sprite of set and facing, falling back to facing 0 of
// the set when that facing has none.
func (d *DVOD) Anim(layer, slot, set, facing int) (name string, fps int, ok bool) {
	t := d.anims[[2]int{layer, slot}]
	if t == nil || set < 0 || set >= AnimSets {
		return "", 0, false
	}
	facing &= 7
	if t.Name[set][facing] == "" {
		facing = 0
	}
	if t.Name[set][facing] == "" {
		return "", 0, false
	}
	return t.Name[set][facing], t.FPS[set][facing], true
}

// ObjectGeometry is the placement data of a dv.od record. The original copies
// the hotspot into the per-object table, from which the display object takes
// +0xA0/+0xA4; the original then draws the frame with its canvas origin at
// anchor - hotspot - (+0xB8, +0xBC).
type ObjectGeometry struct {
	// HotX/HotY (+0x0C/+0x10) is the canvas pixel placed on the object's
	// ground anchor.
	HotX, HotY int
	// Box (+0x14..+0x20) is x0, y0, x1, y1 of the art in the canvas.
	Box [4]int
}

// Geometry returns the placement data filed at (layer, slot).
func (d *DVOD) Geometry(layer, slot int) (ObjectGeometry, bool) {
	g, ok := d.geom[[2]int{layer, slot}]
	return g, ok
}

// Name returns the sprite path filed at (layer, slot).
func (d *DVOD) Name(layer, slot uint32) (string, bool) {
	n, ok := d.names[[2]int{int(layer), int(slot)}]
	return n, ok
}

// LoadDVOD parses dv.od. Layout: a 28-byte header, then `recCount`
// variable-length records (0xC4/0x2C/0x28 bytes by kind), whose nameIndex field
// resolves through two indirection tables to a NUL-terminated sprite path.
func LoadDVOD(path string) (*DVOD, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	blobOff, _ := u32(b, 0x04)
	nameIdxArr, _ := u32(b, 0x08)
	recBase, _ := u32(b, 0x0C)
	base2, _ := u32(b, 0x10)
	recCount, _ := u32(b, 0x18)

	d := &DVOD{names: make(map[[2]int]string, recCount), geom: make(map[[2]int]ObjectGeometry, recCount),
		anims: map[[2]int]*AnimTable{}, layers: map[[2]int][2][]ODLayer{}}
	p := int(recBase)
	for i := uint32(0); i < recCount; i++ {
		if p+0x28 > len(b) {
			return nil, fmt.Errorf("%s: record %d out of range at 0x%x", path, i, p)
		}
		kind, _ := u32(b, p+0x04)
		packed, _ := u32(b, p+0x08)
		nameIndex, _ := u32(b, p+0x24)
		size := uint32(0x28)
		switch kind {
		case 0:
			size = 0xC4
		case 1:
			size = 0x2C
		case 2:
			size = 0x28
		}
		name, nerr := dvodName(b, base2, nameIdxArr, blobOff, nameIndex)
		if nerr != nil {
			return nil, fmt.Errorf("%s: record %d: %w", path, i, nerr)
		}
		key := [2]int{int(packed >> 16), int(packed & 0xFFFF)}
		d.names[key] = name
		g := ObjectGeometry{HotX: int(int32(u32At(b, p+0x0C))), HotY: int(int32(u32At(b, p+0x10)))}
		for k := range g.Box {
			g.Box[k] = int(int32(u32At(b, p+0x14+4*k)))
		}
		d.geom[key] = g
		if kind == 0 {
			t := &AnimTable{}
			for k := 0; k < AnimSets*8; k++ {
				ni, _ := u32(b, p+0x24+4*k)
				if ni == 0xFFFFFFFF {
					continue
				}
				nm, err := dvodName(b, base2, nameIdxArr, blobOff, ni)
				if err != nil {
					continue
				}
				t.Name[k/8][k%8] = nm
				// The name record's first layer: fps at +0x30.
				t.FPS[k/8][k%8] = int(int32(u32At(b, int(base2)+int(ni)+0x30)))
			}
			d.anims[key] = t
		}
		if kind == 1 {
			var sets [2][]ODLayer
			for k := 0; k < 2; k++ {
				ni, _ := u32(b, p+0x24+4*k)
				if ni != 0xFFFFFFFF {
					sets[k] = dvodLayers(b, base2, nameIdxArr, blobOff, ni)
				}
			}
			d.layers[key] = sets
		}
		d.order = append(d.order, key)
		p += int(size)
	}
	return d, nil
}

// dvodLayers reads the animation record at base2 + ni: the layer count at
// +0x10 and the layers at +0x2C.
func dvodLayers(b []byte, base2, nameIdxArr, blobOff, ni uint32) []ODLayer {
	rec := int(base2) + int(ni)
	n, ok := u32(b, rec+0x10)
	if !ok || n > 64 {
		return nil
	}
	var out []ODLayer
	for j := 0; j < int(n); j++ {
		l := rec + 0x2C + j*0x20
		name, err := dvodName(b, base2, nameIdxArr, blobOff, uint32(l+0x10-int(base2)-0x3C))
		if err != nil {
			continue
		}
		out = append(out, ODLayer{Name: name, FPS: int(int32(u32At(b, l+0x04))), Flags: u32At(b, l+0x08)})
	}
	return out
}

// dvodName resolves a record's nameIndex through the two indirection tables.
func dvodName(b []byte, base2, nameIdxArr, blobOff, nameIndex uint32) (string, error) {
	a, ok := u32(b, int(base2)+0x3C+int(nameIndex))
	if !ok {
		return "", fmt.Errorf("name index %d out of range (a)", nameIndex)
	}
	off, ok := u32(b, int(nameIdxArr)+int(a)*4)
	if !ok {
		return "", fmt.Errorf("name offset %d out of range (b)", a)
	}
	if int(blobOff)+int(off) >= len(b) {
		return "", fmt.Errorf("name blob offset %d out of range", off)
	}
	return cstring(b, int(blobOff)+int(off))
}
