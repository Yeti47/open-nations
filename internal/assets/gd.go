package assets

import (
	"fmt"
	"io"
	"os"
)

// GD is a .gd sprite archive.
type GD struct {
	// Names holds the archive's name blob, indexed by each entry's NameIndex.
	Names []string

	// Entries are the per-sprite records in file order.
	Entries []Entry

	data    []byte
	dataOff int
}

// Entry is one sprite record: a 12-byte head plus a 52-byte payload.
type Entry struct {
	Name   string
	Flags  uint32
	Offset int // file offset of the record, for diagnostics

	// Payload is the 13-word entry payload. Fields 1..4 are the image box
	// (left, top, right, bottom) in the object canvas; field 5 is the frame
	// width and field 6 the frame height; field 9 is the frame count and field
	// 11 the offset of the sprite block from the data area.
	Payload [13]uint32
}

// ContentWidth is p3 - p1, the blitted image width. Decoded pixels are top-left
// aligned in the p5 x p6 RLE canvas; for every non-full-canvas interface sprite
// (e.g. SIDE_PFEILOBEN 18x12 in 100x100), p3-p1 x p4-p2 is the tight widget
// rectangle.
func (e Entry) ContentWidth() int { return int(int32(e.Payload[3]) - int32(e.Payload[1])) }

// ContentHeight is p4 - p2, the blitted image height.
func (e Entry) ContentHeight() int { return int(int32(e.Payload[4]) - int32(e.Payload[2])) }

// Width is the frame width used to decode the RLE stream (p5).
func (e Entry) Width() int { return int(e.Payload[5]) }

// Height is the frame height (p6).
func (e Entry) Height() int { return int(e.Payload[6]) }

// FrameCount is the number of frames (p9).
func (e Entry) FrameCount() int { return int(e.Payload[9]) }

// Block returns the offset of this entry's sprite block in the file.
func (e Entry) Block(g *GD) int { return g.dataOff + int(e.Payload[11]) }

// LoadGD parses a .gd archive's directory. Frames are decoded lazily by
// Entry.Frames so that listing a 97 MB archive stays cheap.
func LoadGD(path string) (*GD, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return parseGD(b, path)
}

// LoadGDIndex reads only an archive's directory (header, names and entry
// records, everything before the data area), so an install check can list
// dv.gd's 1,940 entries without reading its 97 MB of frames. The result has
// Names and Entries; Frames on it fails.
func LoadGDIndex(path string) (*GD, error) {
	f, err := os.Open(ResolvePath(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, 0x18)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, fmt.Errorf("%s: header: %w", path, err)
	}
	dataOff, _ := u32(head, 0x10)
	if dataOff < 0x18 || dataOff > 64<<20 {
		return nil, fmt.Errorf("%s: data area offset 0x%x out of range", path, dataOff)
	}
	b := make([]byte, dataOff)
	copy(b, head)
	if _, err := io.ReadFull(f, b[0x18:]); err != nil {
		return nil, fmt.Errorf("%s: directory: %w", path, err)
	}
	g, err := parseGD(b, path)
	if err != nil {
		return nil, err
	}
	g.data = nil
	return g, nil
}

func parseGD(b []byte, path string) (*GD, error) {

	headerSize, err := mustU32(b, 0x00, "header size")
	if err != nil {
		return nil, err
	}
	namesOff, err := mustU32(b, 0x04, "name blob offset")
	if err != nil {
		return nil, err
	}
	idxOff, err := mustU32(b, 0x08, "name index offset")
	if err != nil {
		return nil, err
	}
	entOff, err := mustU32(b, 0x0C, "entry table offset")
	if err != nil {
		return nil, err
	}
	dataOff, err := mustU32(b, 0x10, "data area offset")
	if err != nil {
		return nil, err
	}
	count, err := mustU32(b, 0x14, "entry count")
	if err != nil {
		return nil, err
	}
	if headerSize != namesOff {
		return nil, fmt.Errorf("%s: header size %d != name offset %d", path, headerSize, namesOff)
	}
	if int(idxOff)+4*int(count) != int(entOff) {
		return nil, fmt.Errorf("%s: name index array does not abut the entry table", path)
	}

	// The name blob's NUL-terminated strings, split once up front.
	var names []string
	for off := int(namesOff); off < int(idxOff); {
		s, err := cstring(b, off)
		if err != nil {
			return nil, fmt.Errorf("%s: name blob: %w", path, err)
		}
		names = append(names, s)
		off += len(s) + 1
	}

	g := &GD{Names: names, data: b, dataOff: int(dataOff)}
	g.Entries = make([]Entry, 0, count)

	rec := int(entOff)
	for i := 0; i < int(count); i++ {
		payloadOff, ok := u32(b, rec)
		if !ok {
			return nil, fmt.Errorf("%s: entry %d head out of range at 0x%x", path, i, rec)
		}
		flags, _ := u32(b, rec+4)
		nameIdx, _ := u32(b, rec+8)

		e := Entry{Flags: flags, Offset: rec}
		nameBlobOff, err := mustU32(b, int(idxOff)+4*int(nameIdx), "name index")
		if err != nil {
			return nil, fmt.Errorf("%s: entry %d: %w", path, i, err)
		}
		name, err := cstring(b, int(namesOff)+int(nameBlobOff))
		if err != nil {
			return nil, fmt.Errorf("%s: entry %d: %w", path, i, err)
		}
		e.Name = name

		if flags == 0 {
			for k := 0; k < 13; k++ {
				v, ok := u32(b, rec+int(payloadOff)+4*k)
				if !ok {
					return nil, fmt.Errorf("%s: entry %d payload out of range", path, i)
				}
				e.Payload[k] = v
			}
		}

		g.Entries = append(g.Entries, e)
		rec += int(payloadOff)
		if flags == 0 {
			rec += 52
		}
	}
	return g, nil
}

// Find returns the first live entry with the given name.
func (g *GD) Find(name string) (*Entry, bool) {
	for i := range g.Entries {
		if g.Entries[i].Flags == 0 && g.Entries[i].Name == name {
			return &g.Entries[i], true
		}
	}
	return nil, false
}

// Frame is one decoded frame: RGBA pixels, row-major, top-down.
type Frame struct {
	Index uint32
	Pix   []byte
}

// Frames decodes every frame of the entry. If opaque is true the alpha
// channel is forced to 255, which is what the engine does for UI archives
// that store alpha 0 throughout.
func (g *GD) Frames(e *Entry, opaque bool) ([]Frame, error) {
	w, h := e.Width(), e.Height()
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return nil, fmt.Errorf("sprite %q: implausible size %dx%d", e.Name, w, h)
	}
	block := e.Block(g)
	hdrSize, err := mustU32(g.data, block+0x0C, "block header size")
	if err != nil {
		return nil, fmt.Errorf("sprite %q: %w", e.Name, err)
	}
	if hdrSize != 52 {
		return nil, fmt.Errorf("sprite %q: block header size %d, want 52", e.Name, hdrSize)
	}
	blockEnd, err := mustU32(g.data, block+0x08, "block size")
	if err != nil {
		return nil, fmt.Errorf("sprite %q: %w", e.Name, err)
	}

	frames := make([]Frame, 0, e.FrameCount())
	// Frames are delta-coded: the original decodes frame N-1 first, then
	// applies frame N's RLE stream to that buffer. Keep one cumulative buffer
	// and snapshot it for each frame.
	buf := make([]byte, w*h*4)
	off := block + 52
	for i := 0; i < e.FrameCount(); i++ {
		id, ok := u32(g.data, off)
		if !ok {
			return nil, fmt.Errorf("sprite %q: frame %d head out of range", e.Name, i)
		}
		size, ok := u32(g.data, off+4)
		if !ok || size < 16 {
			return nil, fmt.Errorf("sprite %q: frame %d bad size %d", e.Name, i, size)
		}
		if off+int(size) > block+int(blockEnd) {
			return nil, fmt.Errorf("sprite %q: frame %d overruns block", e.Name, i)
		}
		// Frame = [id][size][RLE][id][size]; the RLE stream is the middle.
		rle := g.data[off+8 : off+int(size)-8]
		if err := decodeRLEInto(rle, buf, w, h, opaque); err != nil {
			return nil, fmt.Errorf("sprite %q frame %d: %w", e.Name, i, err)
		}
		pix := make([]byte, len(buf))
		copy(pix, buf)
		frames = append(frames, Frame{Index: id, Pix: pix})
		off += int(size)
	}
	return frames, nil
}

// decodeRLE expands the sprite run-length stream.
//
//	opcode = (n<<4)|code
//	  0: n+1 literal BGRA pixels
//	  1: one BGRA pixel repeated n+2 times
//	  2: advance n+1 scanlines
//	  3: advance n+1 pixels
//	  4: end of frame
//
// decodeRLEInto applies one RLE stream to dst. Animation frames are deltas over
// the previous frame, so dst must already hold that frame (zeroed for frame 0).
func decodeRLEInto(src, dst []byte, w, h int, opaque bool) error {
	x, y := 0, 0
	pos := 0

	put := func(b, g, r, a byte) {
		if x >= 0 && x < w && y >= 0 && y < h {
			o := (y*w + x) * 4
			dst[o], dst[o+1], dst[o+2] = r, g, b
			if opaque {
				dst[o+3] = 0xff
			} else {
				dst[o+3] = a
			}
		}
		x++
	}

	for pos+2 <= len(src) {
		op, _ := u16(src, pos)
		pos += 2
		n := int(op >> 4)
		switch op & 0xF {
		case 0:
			for i := 0; i < n+1; i++ {
				if pos+4 > len(src) {
					return fmt.Errorf("literal run truncated")
				}
				put(src[pos], src[pos+1], src[pos+2], src[pos+3])
				pos += 4
			}
		case 1:
			if pos+4 > len(src) {
				return fmt.Errorf("fill run truncated")
			}
			b, g, r, a := src[pos], src[pos+1], src[pos+2], src[pos+3]
			pos += 4
			for i := 0; i < n+2; i++ {
				put(b, g, r, a)
			}
		case 2:
			y += n + 1
			x = 0
		case 3:
			x += n + 1
		case 4:
			return nil
		default:
			return fmt.Errorf("invalid opcode %d", op&0xF)
		}
	}
	return nil
}
