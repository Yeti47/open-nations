package assets

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
)

// Cinepak decodes the "cvid" frames of the intro/outro AVIs into an RGBA
// image that keeps the previous frame for inter-coded blocks. Codebooks
// persist per strip index across frames.
type Cinepak struct {
	img    *image.RGBA
	strips []cinepakStrip
}

// cinepakEntry is a codebook entry: a 2×2 block of RGB pixels in the order
// top-left, top-right, bottom-left, bottom-right.
type cinepakEntry [4][3]byte

type cinepakStrip struct {
	v4, v1 [256]cinepakEntry
}

const cinepakMaxStrips = 32

// NewCinepak makes a decoder for width×height frames, initially black.
func NewCinepak(width, height int) *Cinepak {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xFF
	}
	return &Cinepak{img: img}
}

// Image is the current frame; it is updated in place by Decode.
func (c *Cinepak) Image() *image.RGBA { return c.img }

// Decode applies one frame. An empty frame repeats the previous one.
func (c *Cinepak) Decode(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if len(data) < 10 {
		return errors.New("cinepak: short frame header")
	}
	flags := data[0]
	numStrips := int(binary.BigEndian.Uint16(data[8:]))
	numStrips = min(numStrips, cinepakMaxStrips)
	if len(c.strips) < numStrips {
		c.strips = append(c.strips, make([]cinepakStrip, numStrips-len(c.strips))...)
	}
	data = data[10:]
	y0 := 0
	for i := range numStrips {
		if len(data) < 12 {
			return fmt.Errorf("cinepak: short strip %d header", i)
		}
		var x1, y1, x2, y2 int
		y1 = int(binary.BigEndian.Uint16(data[4:]))
		if y1 == 0 { // relative to the previous strip
			y1 = y0
			y2 = y0 + int(binary.BigEndian.Uint16(data[8:]))
		} else {
			y2 = int(binary.BigEndian.Uint16(data[8:]))
		}
		x1 = int(binary.BigEndian.Uint16(data[6:]))
		x2 = int(binary.BigEndian.Uint16(data[10:]))
		size := int(data[1])<<16 | int(data[2])<<8 | int(data[3]) - 12
		if size < 0 {
			return fmt.Errorf("cinepak: strip %d size", i)
		}
		data = data[12:]
		size = min(size, len(data))
		if i > 0 && flags&0x01 == 0 {
			c.strips[i] = c.strips[i-1]
		}
		if err := c.strip(&c.strips[i], x1, y1, x2, y2, data[:size]); err != nil {
			return err
		}
		data = data[size:]
		y0 = y2
	}
	return nil
}

func (c *Cinepak) strip(s *cinepakStrip, x1, y1, x2, y2 int, data []byte) error {
	b := c.img.Bounds()
	if x2 > b.Dx() || y2 > b.Dy() || x1 >= x2 || y1 >= y2 {
		return errors.New("cinepak: strip outside the frame")
	}
	for len(data) >= 4 {
		id := data[0]
		size := int(data[1])<<16 | int(data[2])<<8 | int(data[3]) - 4
		if size < 0 {
			return errors.New("cinepak: chunk size")
		}
		data = data[4:]
		size = min(size, len(data))
		chunk := data[:size]
		switch id {
		case 0x20, 0x21, 0x24, 0x25:
			cinepakCodebook(&s.v4, id, chunk)
		case 0x22, 0x23, 0x26, 0x27:
			cinepakCodebook(&s.v1, id, chunk)
		case 0x30, 0x31, 0x32:
			return c.vectors(s, id, x1, y1, x2, y2, chunk)
		}
		data = data[size:]
	}
	return nil
}

func clampByte(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// cinepakCodebook updates a codebook. Bit 0 of the chunk id selects a
// partial update (a 32-bit mask before every 32 entries), bit 2 four-byte
// luma-only entries instead of six-byte Y0..Y3,U,V entries.
func cinepakCodebook(cb *[256]cinepakEntry, id byte, data []byte) {
	n := 6
	if id&0x04 != 0 {
		n = 4
	}
	var flag, mask uint32
	for i := range cb {
		if id&0x01 != 0 {
			if mask >>= 1; mask == 0 {
				if len(data) < 4 {
					return
				}
				flag = binary.BigEndian.Uint32(data)
				data = data[4:]
				mask = 0x80000000
			}
			if flag&mask == 0 {
				continue
			}
		}
		if len(data) < n {
			return
		}
		e := &cb[i]
		if n == 4 {
			for k := range 4 {
				e[k] = [3]byte{data[k], data[k], data[k]}
			}
		} else {
			u, v := int(int8(data[4])), int(int8(data[5]))
			for k := range 4 {
				y := int(data[k])
				e[k] = [3]byte{clampByte(y + v*2), clampByte(y - u/2 - v), clampByte(y + u*2)}
			}
		}
		data = data[n:]
	}
}

// vectors decodes 4×4 blocks: 0x30 intra (mask bit 1 = V4, 0 = V1), 0x31
// inter (a skip bit, then the V1/V4 bit, from the same mask stream), 0x32
// V1 only. Rows beyond the frame height reuse the last row, as the common
// decoders do for heights that are not a multiple of 4.
func (c *Cinepak) vectors(s *cinepakStrip, id byte, x1, y1, x2, y2 int, data []byte) error {
	var flag, mask uint32
	next := func() bool {
		if mask >>= 1; mask == 0 {
			if len(data) < 4 {
				return false
			}
			flag = binary.BigEndian.Uint32(data)
			data = data[4:]
			mask = 0x80000000
		}
		return true
	}
	height := c.img.Bounds().Dy()
	for y := y1; y < y2; y += 4 {
		var rows [4]int
		for k := range rows {
			rows[k] = min(y+k, height-1)
		}
		for x := x1; x < x2; x += 4 {
			if id&0x01 != 0 {
				if !next() {
					return errors.New("cinepak: vector data ends")
				}
				if flag&mask == 0 {
					continue // unchanged block
				}
			}
			v1 := id&0x02 != 0
			if !v1 {
				if !next() {
					return errors.New("cinepak: vector data ends")
				}
				v1 = flag&mask == 0
			}
			if v1 {
				if len(data) < 1 {
					return errors.New("cinepak: vector data ends")
				}
				e := &s.v1[data[0]]
				data = data[1:]
				// Each entry pixel covers 2×2 output pixels; bottom rows
				// first so a clamped row ends with its own data.
				for r := 3; r >= 0; r-- {
					for col := range 4 {
						c.put(x+col, rows[r], e[(r/2)*2+col/2])
					}
				}
				continue
			}
			if len(data) < 4 {
				return errors.New("cinepak: vector data ends")
			}
			cb := [4]*cinepakEntry{&s.v4[data[0]], &s.v4[data[1]], &s.v4[data[2]], &s.v4[data[3]]}
			data = data[4:]
			for r := 3; r >= 0; r-- {
				for col := range 4 {
					e := cb[(r/2)*2+col/2]
					c.put(x+col, rows[r], e[(r%2)*2+col%2])
				}
			}
		}
	}
	return nil
}

func (c *Cinepak) put(x, y int, p [3]byte) {
	if x >= c.img.Rect.Dx() {
		return
	}
	i := y*c.img.Stride + x*4
	c.img.Pix[i], c.img.Pix[i+1], c.img.Pix[i+2] = p[0], p[1], p[2]
}
