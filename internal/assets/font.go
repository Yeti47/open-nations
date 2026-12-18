package assets

import "fmt"

// Font is a .dvf bitmap font. Glyph bitmaps contain one 8-bit alpha sample
// per pixel, row-major, with Width*LineHeight samples.
type Font struct {
	LineHeight int
	// Ascent is the header's baseline field. Its exact use is inferred by the
	// format spec, but preserving it lets the UI match the original renderer.
	Ascent int
	Glyphs map[uint32]FontGlyph
}

// FontGlyph is one proportional character bitmap.
type FontGlyph struct {
	Code  uint32
	Width int
	Alpha []byte
}

// LoadFont parses a .dvf font. The original loader: it reads the 16-byte
// header, count 16-byte glyph records, then the contiguous alpha bitmaps. The
// on-disk offsets are validated even though the original replaces them with
// packed offsets while loading.
func LoadFont(path string) (*Font, error) {
	b, err := readFile(path)
	if err != nil {
		return nil, err
	}
	magic, err := mustU32(b, 0, "font magic")
	if err != nil {
		return nil, err
	}
	if magic != 0x666F6E74 {
		return nil, fmt.Errorf("%s: not a .dvf font (magic %#x)", path, magic)
	}
	count, _ := u32(b, 4)
	height, _ := u32(b, 8)
	ascent, _ := u32(b, 12)
	if count == 0 || uint64(count) > uint64((len(b)-16)/16) {
		return nil, fmt.Errorf("%s: glyph count %d out of range", path, count)
	}
	if height == 0 || height > 4096 {
		return nil, fmt.Errorf("%s: line height %d out of range", path, height)
	}
	tableEnd := 16 + int(count)*16
	f := &Font{LineHeight: int(height), Ascent: int(ascent), Glyphs: make(map[uint32]FontGlyph, count)}
	next := tableEnd
	for i := uint32(0); i < count; i++ {
		off := 16 + int(i)*16
		code, _ := u32(b, off)
		width, _ := u32(b, off+4)
		bitmap, _ := u32(b, off+8)
		if width == 0 || width > 4096 {
			return nil, fmt.Errorf("%s: glyph %d width %d out of range", path, i, width)
		}
		if int(bitmap) != next {
			return nil, fmt.Errorf("%s: glyph %d bitmap offset %#x, want %#x", path, i, bitmap, next)
		}
		size64 := uint64(width) * uint64(height)
		if size64 > uint64(len(b)-next) {
			return nil, fmt.Errorf("%s: glyph %d bitmap truncated", path, i)
		}
		size := int(size64)
		f.Glyphs[code] = FontGlyph{Code: code, Width: int(width), Alpha: b[next : next+size]}
		next += size
	}
	if next != len(b) {
		return nil, fmt.Errorf("%s: %d trailing bytes after glyph bitmaps", path, len(b)-next)
	}
	return f, nil
}

// Glyph returns the bitmap for an original single-byte character code.
func (f *Font) Glyph(code byte) (FontGlyph, bool) {
	if f == nil {
		return FontGlyph{}, false
	}
	g, ok := f.Glyphs[uint32(code)]
	return g, ok
}
