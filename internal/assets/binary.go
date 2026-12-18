// Package assets reads the Alien Nations data formats. It depends only on
// the standard library.
package assets

import (
	"encoding/binary"
	"fmt"
	"os"
)

// u32 reads a little-endian uint32 at off, reporting whether it fits.
func u32(b []byte, off int) (uint32, bool) {
	if off < 0 || off+4 > len(b) {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b[off:]), true
}

func u16(b []byte, off int) (uint16, bool) {
	if off < 0 || off+2 > len(b) {
		return 0, false
	}
	return binary.LittleEndian.Uint16(b[off:]), true
}

// mustU32 is u32 with a bound check that produces a descriptive error.
func mustU32(b []byte, off int, what string) (uint32, error) {
	v, ok := u32(b, off)
	if !ok {
		return 0, fmt.Errorf("%s: offset 0x%x out of range (%d bytes)", what, off, len(b))
	}
	return v, nil
}

// cstring returns the NUL-terminated string starting at off.
func cstring(b []byte, off int) (string, error) {
	if off < 0 || off >= len(b) {
		return "", fmt.Errorf("string offset 0x%x out of range", off)
	}
	for i := off; i < len(b); i++ {
		if b[i] == 0 {
			return string(b[off:i]), nil
		}
	}
	return "", fmt.Errorf("unterminated string at 0x%x", off)
}

// readFile loads a whole file.
func readFile(path string) ([]byte, error) {
	b, err := os.ReadFile(ResolvePath(path))
	if err != nil {
		return nil, err
	}
	if len(b) < 16 {
		return nil, fmt.Errorf("%s: too short to be a data file (%d bytes)", path, len(b))
	}
	return b, nil
}

// bgraToRGBA copies src (BGRA, as stored by the game) into dst (RGBA).
// The fourth byte is alpha; UI archives leave it at 0 and are blitted
// opaquely by the engine, so callers may force alpha with opaque.
func bgraToRGBA(dst, src []byte, opaque bool) {
	n := len(src) / 4
	for i := 0; i < n; i++ {
		b, g, r, a := src[i*4], src[i*4+1], src[i*4+2], src[i*4+3]
		if opaque {
			a = 0xff
		}
		dst[i*4] = r
		dst[i*4+1] = g
		dst[i*4+2] = b
		dst[i*4+3] = a
	}
}
