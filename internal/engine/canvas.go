// Package engine composes Alien Nations artwork into scenes.
//
// Scene composition is deliberately pure Go with no window dependency, so the
// same code path produces a PNG in tests and a texture in the game.
package engine

import (
	"bytes"
	"image"
)

// Canvas is an RGBA pixel buffer, row-major, top-down.
type Canvas struct {
	W, H int
	Pix  []byte
}

// NewCanvasFilled allocates a canvas already filled with one colour. Filling
// during allocation avoids a second pass over a large board buffer.
func NewCanvasFilled(w, h int, r, g, b, a byte) *Canvas {
	return &Canvas{W: w, H: h, Pix: bytes.Repeat([]byte{r, g, b, a}, w*h)}
}

// Image wraps the buffer for PNG encoding.
func (c *Canvas) Image() *image.NRGBA {
	return &image.NRGBA{Pix: c.Pix, Stride: c.W * 4, Rect: image.Rect(0, 0, c.W, c.H)}
}

// BlitDiamond draws a 64x64 terrain texture as an isometric diamond centred at
// (cx, cy). The diamond has half-width hw and half-height hh; its four vertices
// are the texture's four corners, so the square texture is sheared into the
// diamond exactly as the engine's texture-mapped quad does.
//
// Mapping (derived from the corner correspondence): with dx=px-cx, dy=py-cy,
//
//	u = w/2 + dx*(w/(2*hw)) + dy*(w/(2*hh))
//	v = h/2 - dx*(h/(2*hw)) + dy*(h/(2*hh))
//
// A pixel is inside the diamond when |dx|/hw + |dy|/hh <= 1.
func (c *Canvas) BlitDiamond(cx, cy, hw, hh, w, h int, src []byte) {
	if hw <= 0 || hh <= 0 || w <= 0 || h <= 0 || len(src) < w*h*4 {
		return
	}
	for dy := -hh; dy <= hh; dy++ {
		py := cy + dy
		if py < 0 || py >= c.H {
			continue
		}
		// Horizontal extent of the diamond at this row.
		span := hw - absInt(dy)*hw/hh
		for dx := -span; dx <= span; dx++ {
			px := cx + dx
			if px < 0 || px >= c.W {
				continue
			}
			u := w/2 + dx*w/(2*hw) + dy*w/(2*hh)
			v := h/2 - dx*h/(2*hw) + dy*h/(2*hh)
			if u < 0 || u >= w || v < 0 || v >= h {
				continue
			}
			si := (v*w + u) * 4
			di := (py*c.W + px) * 4
			c.Pix[di] = src[si]
			c.Pix[di+1] = src[si+1]
			c.Pix[di+2] = src[si+2]
			c.Pix[di+3] = 0xff
		}
	}
}

// FillDiamond fills an isometric diamond centred at (cx, cy) with a solid
// colour. It is used for unexplored cells, where the terrain texture is not
// sampled at all.
func (c *Canvas) FillDiamond(cx, cy, hw, hh int, r, g, b, a byte) {
	if hw <= 0 || hh <= 0 {
		return
	}
	for dy := -hh; dy <= hh; dy++ {
		py := cy + dy
		if py < 0 || py >= c.H {
			continue
		}
		span := hw - absInt(dy)*hw/hh
		for dx := -span; dx <= span; dx++ {
			px := cx + dx
			if px < 0 || px >= c.W {
				continue
			}
			i := (py*c.W + px) * 4
			c.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3] = r, g, b, a
		}
	}
}

// BlitDiamondShade draws a 64x64 terrain texture as an isometric diamond like
// BlitDiamond, but applies Gouraud shading: the four vertices (top, right,
// bottom, left) each carry a brightness in 0..255 and the surface interpolates
// between them. This mirrors the engine's per-vertex shade colour. div is the
// value that maps a shade byte to full brightness (255 = shade/255, 128 =
// shade/128); use 0 to skip shading.
func (c *Canvas) BlitDiamondShade(cx, cy, hw, hh, w, h int, src []byte,
	shT, shR, shB, shL int, div int) {
	if div == 0 {
		c.BlitDiamond(cx, cy, hw, hh, w, h, src)
		return
	}
	if hw <= 0 || hh <= 0 || w <= 0 || h <= 0 || len(src) < w*h*4 {
		return
	}
	// Precompute the per-offset parts of the UV mapping and the bilinear
	// weights. The original loop divided for every pixel; these tables only
	// keep one division per pixel for the final brightness factor.
	nx, ny := 2*hw+1, 2*hh+1
	ux := make([]int, nx)
	vx := make([]int, nx)
	wux := make([]int, nx)
	for i := -hw; i <= hw; i++ {
		ux[i+hw] = i * w / (2 * hw)
		vx[i+hw] = -i * h / (2 * hw)
		wux[i+hw] = i * 32 / hw
	}
	uy := make([]int, ny)
	vy := make([]int, ny)
	wuy := make([]int, ny)
	for j := -hh; j <= hh; j++ {
		uy[j+hh] = j * w / (2 * hh)
		vy[j+hh] = j * h / (2 * hh)
		wuy[j+hh] = j * 32 / hh
	}
	for dy := -hh; dy <= hh; dy++ {
		py := cy + dy
		if py < 0 || py >= c.H {
			continue
		}
		span := hw - absInt(dy)*hw/hh
		yi := dy + hh
		for dx := -span; dx <= span; dx++ {
			px := cx + dx
			if px < 0 || px >= c.W {
				continue
			}
			xi := dx + hw
			u := w/2 + ux[xi] + uy[yi]
			v := h/2 + vx[xi] + vy[yi]
			if u < 0 || u >= w || v < 0 || v >= h {
				continue
			}
			// Bilinear interpolation of the four vertex shades over UV space.
			wu := 32 + wux[xi] + wuy[yi]
			wv := 32 - wux[xi] + wuy[yi]
			if wu < 0 {
				wu = 0
			} else if wu > 64 {
				wu = 64
			}
			if wv < 0 {
				wv = 0
			} else if wv > 64 {
				wv = 64
			}
			iw := (64 - wu) * (64 - wv)
			sh := shT*iw + shR*(wu*(64-wv)) + shB*(wu*wv) + shL*((64-wu)*wv)
			// sh is brightness*4096; fold in the divisor once, then scale each
			// channel with a multiply/shift.
			f := sh * 256 / (4096 * div)
			si := (v*w + u) * 4
			di := (py*c.W + px) * 4
			for ch := 0; ch < 3; ch++ {
				val := int(src[si+ch]) * f >> 8
				if val > 255 {
					val = 255
				}
				c.Pix[di+ch] = byte(val)
			}
			c.Pix[di+3] = 0xff
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Blit draws a sprite onto the canvas at (x, y) with source-over alpha.
// src must be w*h*4 bytes of RGBA. Pixels outside the canvas are clipped.
func (c *Canvas) Blit(x, y, w, h int, src []byte) {
	c.blit(x, y, w, h, src, 255)
}

// BlitDim is Blit at half brightness, for objects on explored but currently
// unseen cells.
func (c *Canvas) BlitDim(x, y, w, h int, src []byte) {
	c.blit(x, y, w, h, src, 127)
}

// blit is Blit with an RGB brightness multiplier in 0..255.
func (c *Canvas) blit(x, y, w, h int, src []byte, bright int) {
	if len(src) < w*h*4 {
		return
	}
	for sy := 0; sy < h; sy++ {
		dy := y + sy
		if dy < 0 || dy >= c.H {
			continue
		}
		for sx := 0; sx < w; sx++ {
			dx := x + sx
			if dx < 0 || dx >= c.W {
				continue
			}
			si := (sy*w + sx) * 4
			sa := int(src[si+3])
			if sa == 0 {
				continue
			}
			sr, sg, sb := int(src[si]), int(src[si+1]), int(src[si+2])
			if bright != 255 {
				sr, sg, sb = sr*bright/255, sg*bright/255, sb*bright/255
			}
			di := (dy*c.W + dx) * 4
			if sa == 0xff {
				c.Pix[di] = byte(sr)
				c.Pix[di+1] = byte(sg)
				c.Pix[di+2] = byte(sb)
				c.Pix[di+3] = 0xff
				continue
			}
			// source-over, non-premultiplied
			inv := 255 - sa
			c.Pix[di] = byte((sr*sa + int(c.Pix[di])*inv) / 255)
			c.Pix[di+1] = byte((sg*sa + int(c.Pix[di+1])*inv) / 255)
			c.Pix[di+2] = byte((sb*sa + int(c.Pix[di+2])*inv) / 255)
			c.Pix[di+3] = byte(sa + int(c.Pix[di+3])*inv/255)
		}
	}
}
