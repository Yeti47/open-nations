package assets

import (
	"fmt"
)

// dvmMagic is "SMVD" read little-endian.
const dvmMagic = 0x44564D53

// DVM is a mission map: spawn directives, clusters, initial camera and tasks.
type DVM struct {
	Version      uint32
	Records      []Placement
	Trailer      []PointGroup
	Clusters     [5][][3]int32
	ViewX, ViewY int32
	Tasks        []DVMTask
}

// DVMTask is one 24-byte initial unit task from the .dvm trailer
// (lines 541–651).
type DVMTask struct {
	UnitX, UnitY, UnitZ       int32
	TargetX, TargetY, TargetZ int32
}

// Placement is one 28-byte map record.
//
// Type is the .odb kind, Subtype the .odb layer (faction 0..2 for types 0/1, 6
// for type 2) and ID the .odb slot. Owner holds the record's +0x0C field: city
// id for types 0/1, 0xFFFFFFFF for decorations.
type Placement struct {
	Type    uint32
	Subtype uint32
	ID      uint32
	Owner   uint32
	X       uint32
	Y       uint32
	Param   uint32
}

// Sprite resolves a placement to its sprite path through the dv.od grid. The
// placement's Subtype is the dv.od layer and ID its slot.
func (p Placement) Sprite(d *DVOD) (string, bool) {
	return d.Name(p.Subtype, p.ID)
}

// Point is a trailer vertex.
type Point struct{ X, Y uint32 }

// PointGroup is one `[n][n * (x, y, 0)]` run in the editor trailer.
type PointGroup struct {
	Raw    uint32 // the count as stored, including zero-length groups
	Points []Point
}

// LoadDVM parses a .dvm mission map.
func LoadDVM(path string) (*DVM, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	magic, err := mustU32(b, 0, "magic")
	if err != nil {
		return nil, err
	}
	if magic != dvmMagic {
		return nil, fmt.Errorf("%s: not a .dvm (magic %#x)", path, magic)
	}
	version, _ := u32(b, 4)
	if version != 100 {
		return nil, fmt.Errorf("%s: unsupported .dvm version %d", path, version)
	}
	count, _ := u32(b, 8)
	if int(count)*28+12 > len(b) {
		return nil, fmt.Errorf("%s: record count %d overruns the file", path, count)
	}

	d := &DVM{Version: version, Records: make([]Placement, 0, count)}
	for i := 0; i < int(count); i++ {
		off := 12 + i*28
		var p Placement
		fields := []*uint32{&p.Type, &p.Subtype, &p.ID, &p.Owner, &p.X, &p.Y, &p.Param}
		for k, dst := range fields {
			v, ok := u32(b, off+4*k)
			if !ok {
				return nil, fmt.Errorf("%s: record %d truncated", path, i)
			}
			*dst = v
		}
		d.Records = append(d.Records, p)
	}

	// Trailer (lines 466–651): 5 cluster lists, 8-byte initial camera cell,
	// and taskCount * 24-byte initial unit tasks.
	off := 12 + int(count)*28
	for len(d.Trailer) < 5 && off+4 <= len(b) {
		n, _ := u32(b, off)
		if n > 4096 || off+4+int(n)*12 > len(b) {
			break
		}
		g := PointGroup{Raw: n}
		ci := len(d.Trailer)
		for i := 0; i < int(n); i++ {
			po := off + 4 + i*12
			x, _ := u32(b, po)
			y, _ := u32(b, po+4)
			z, _ := u32(b, po+8)
			g.Points = append(g.Points, Point{X: x, Y: y})
			d.Clusters[ci] = append(d.Clusters[ci], [3]int32{int32(x), int32(y), int32(z)})
		}
		d.Trailer = append(d.Trailer, g)
		off += 4 + int(n)*12
	}
	if len(d.Trailer) == 5 && off+12 <= len(b) {
		vx, _ := u32(b, off)
		vy, _ := u32(b, off+4)
		d.ViewX, d.ViewY = int32(vx), int32(vy)
		off += 8
		tcnt, _ := u32(b, off)
		off += 4
		if off+int(tcnt)*24 <= len(b) {
			d.Tasks = make([]DVMTask, 0, tcnt)
			for i := 0; i < int(tcnt); i++ {
				to := off + i*24
				d.Tasks = append(d.Tasks, DVMTask{
					UnitX:   int32(u32At(b, to)),
					UnitY:   int32(u32At(b, to+4)),
					UnitZ:   int32(u32At(b, to+8)),
					TargetX: int32(u32At(b, to+12)),
					TargetY: int32(u32At(b, to+16)),
					TargetZ: int32(u32At(b, to+20)),
				})
			}
		}
	}
	return d, nil
}
