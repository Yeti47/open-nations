package gfx

// Selected-object tint, decoded from the original's 16-bit surface code.
//
// ShadeLift lifts the blue channel (= 0x001F) of each sprite pixel whose shade byte > 0x1F. ScreenTint
// is the original's 16-bit alpha/additive screen composite. Comparing
// re/captures/screenshots/screenshot1.png and re/captures/screenshots/screenshot1_selected.png confirmed
// that ShadeLift alone on the sprite's 5-6-5 pixels reproduces all 13,573 changed building pixels with 0
// mismatches.

// Masks565 are the runtime channel masks for the 5-6-5 surface measured from
// a screenshot of the original. The game keeps one global per channel
// (red, green and blue).
var Masks565 = [3]uint16{0xF800, 0x07E0, 0x001F}

// ScreenTint is the per-pixel mix, the path taken when is set. The original
// (the other path) is not verified to use the same equation. dst is the screen
// pixel, src the effect pixel and shade the effect's shade byte. Shade >= 0xF0
// copies src, shade < 0x10 leaves dst unchanged, and anything between darkens
// dst by k/16 with k = (-shade)>>4 per channel before adding src. The channel
// fields are 6 bits apart in one word, so the products can overlap; that is
// part of the original's arithmetic and is reproduced as written.
func ScreenTint(dst, src uint16, shade byte, m [3]uint16) uint16 {
	switch {
	case shade >= 0xF0:
		return src
	case shade < 0x10:
		return dst
	}
	k := uint32(byte(-shade) >> 4)
	d := uint32(dst)
	p := (((d&uint32(m[0]))<<6|d&uint32(m[1]))<<6 | d&uint32(m[2])) * k
	out := uint16(p>>4)&m[2] | uint16(p>>10)&m[1] | uint16(p>>16)&m[0]
	return out + src
}

// ShadeLift is the shade pass, applied to a pixel of the effect buffer
// when its shade byte is above 0x1F. The mask is the third runtime mask
// with its lowest bit cleared, so the two halves can be added without
// carrying between channels.
func ShadeLift(px uint16, shade byte, third uint16) uint16 {
	if shade <= 0x1F {
		return px
	}
	b := uint32(third)
	mask := (b - 1) & b
	sum := (uint32(shade)*b>>8)&mask + uint32(px)&mask
	return uint16(sum>>1) + (^third & px)
}

// Pack565 converts an 8-bit R, G, B, A pixel into the 16-bit 5-6-5 buffer
// representation produced by the original (cases 0 and 1): each channel is
// clamped to <= A (matching the `ch + (~A & 0xFF) > 0xFF` saturation), then
// packed into the top 5, 6, 5 bits of R, G, B.
func Pack565(r, g, b, a byte) uint16 {
	if r > a {
		r = a
	}
	if g > a {
		g = a
	}
	if b > a {
		b = a
	}
	return uint16(r>>3)<<11 | uint16(g>>2)<<5 | uint16(b>>3)
}

// Unpack565 expands a 16-bit 5-6-5 pixel to 8-bit R, G, B using the standard
// bit-replication expansion observed in the VM display surface.
func Unpack565(px uint16) (r, g, b byte) {
	r5 := byte((px >> 11) & 0x1F)
	g6 := byte((px >> 5) & 0x3F)
	b5 := byte(px & 0x1F)
	return (r5 << 3) | (r5 >> 2), (g6 << 2) | (g6 >> 4), (b5 << 3) | (b5 >> 2)
}

// ApplySelectionTintNRGBA applies ShadeLift to an RGBA/NRGBA sprite buffer (4
// bytes per pixel) and returns a new buffer. Pixels with alpha > 0x1F are
// packed to 5-6-5 with Pack565, lifted with ShadeLift(px, a, Masks565[2]),
// and unpacked back to 8-bit RGB with the original alpha.
func ApplySelectionTintNRGBA(src []byte) []byte {
	dst := make([]byte, len(src))
	for i := 0; i+3 < len(src); i += 4 {
		a := src[i+3]
		if a <= 0x1F {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i], src[i+1], src[i+2], a
			continue
		}
		px := Pack565(src[i], src[i+1], src[i+2], a)
		lifted := ShadeLift(px, a, Masks565[2])
		r, g, b := Unpack565(lifted)
		dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, a
	}
	return dst
}
