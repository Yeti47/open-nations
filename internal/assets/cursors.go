package assets

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
)

// Cursor is a monochrome cursor from the local AN.exe resources.
type Cursor struct {
	Image   *image.NRGBA
	Hotspot image.Point
}

// LoadCursors reads the original's six cursors in the order the original
// loads them. The assets stay in the user's installation.
func LoadCursors(path string) ([6]Cursor, error) {
	var cursors [6]Cursor
	f, err := pe.Open(path)
	if err != nil {
		return cursors, err
	}
	defer f.Close()
	s := f.Section(".rsrc")
	if s == nil {
		return cursors, fmt.Errorf("%s: missing PE resources", path)
	}
	data, err := s.Data()
	if err != nil {
		return cursors, err
	}
	for i, id := range []uint32{0x84, 0x85, 0x81, 0x83, 0x82, 0x80} {
		group := cursorResource(data, s.VirtualAddress, 12, id) // RT_GROUP_CURSOR
		if len(group) < 20 || binary.LittleEndian.Uint16(group[2:]) != 2 || binary.LittleEndian.Uint16(group[4:]) != 1 {
			return cursors, fmt.Errorf("%s: unsupported cursor group %#x", path, id)
		}
		imageID := binary.LittleEndian.Uint16(group[18:])
		c, err := decodeCursor(cursorResource(data, s.VirtualAddress, 1, uint32(imageID))) // RT_CURSOR
		if err != nil {
			return cursors, fmt.Errorf("%s: cursor group %#x: %w", path, id, err)
		}
		cursors[i] = c
	}
	return cursors, nil
}

// cursorResource walks a PE resource's type, numeric ID and language tables.
// The shipped resources have a single language per ID.
func cursorResource(section []byte, rva, typ, id uint32) []byte {
	const directory = 1 << 31
	off := uint32(directory)
	for level, key := range []uint32{typ, id, 0} {
		if off&directory == 0 {
			return nil
		}
		off &^= directory
		if uint64(off)+16 > uint64(len(section)) {
			return nil
		}
		dir := section[off:]
		names := int(binary.LittleEndian.Uint16(dir[12:]))
		ids := int(binary.LittleEndian.Uint16(dir[14:]))
		if 16+8*(names+ids) > len(dir) {
			return nil
		}
		off = 0
		for i := names; i < names+ids; i++ {
			entry := dir[16+8*i:]
			if level == 2 || binary.LittleEndian.Uint32(entry) == key {
				off = binary.LittleEndian.Uint32(entry[4:])
				break
			}
		}
	}
	if off == 0 || off&directory != 0 || uint64(off)+16 > uint64(len(section)) {
		return nil
	}
	entry := section[off:]
	start := binary.LittleEndian.Uint32(entry) - rva
	size := binary.LittleEndian.Uint32(entry[4:])
	end := uint64(start) + uint64(size)
	if end > uint64(len(section)) {
		return nil
	}
	return section[start:end]
}

func decodeCursor(b []byte) (Cursor, error) {
	// Hotspot (4), BITMAPINFOHEADER (40), two RGBQUADs (8), then XOR and
	// AND bitplanes. DIB height counts both 32-row planes; rows are padded
	// to DWORDs and stored bottom up.
	const side, stride, planes = 32, 4, 52
	if len(b) < planes+2*stride*side || binary.LittleEndian.Uint32(b[4:]) != 40 ||
		binary.LittleEndian.Uint32(b[8:]) != side || binary.LittleEndian.Uint32(b[12:]) != 2*side ||
		binary.LittleEndian.Uint16(b[16:]) != 1 || binary.LittleEndian.Uint16(b[18:]) != 1 ||
		binary.LittleEndian.Uint32(b[20:]) != 0 {
		return Cursor{}, fmt.Errorf("expected a 32x32 monochrome cursor DIB")
	}
	hot := image.Pt(int(binary.LittleEndian.Uint16(b)), int(binary.LittleEndian.Uint16(b[2:])))
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	if !hot.In(img.Bounds()) {
		return Cursor{}, fmt.Errorf("hotspot %v outside cursor", hot)
	}
	for y := range side {
		for x := range side {
			off := planes + (side-1-y)*stride + x/8
			mask := byte(0x80 >> (x & 7))
			xor := b[off]&mask != 0
			if b[off+stride*side]&mask != 0 {
				if xor {
					return Cursor{}, fmt.Errorf("unsupported screen-inverting cursor pixel")
				}
				continue
			}
			value := uint8(0)
			if xor {
				value = 255
			}
			img.SetNRGBA(x, y, color.NRGBA{R: value, G: value, B: value, A: 255})
		}
	}
	return Cursor{Image: img, Hotspot: hot}, nil
}
