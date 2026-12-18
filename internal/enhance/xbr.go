package enhance

// xBR 2x by Hyllian, ported from xBRjs (src/index.js, "XBR2x by Hyllian"):
//
//	https://github.com/joseprio/xBRjs
//
//	Copyright 2020 Josep del Rio
//
//	Permission is hereby granted, free of charge, to any person obtaining a
//	copy of this software and associated documentation files (the
//	"Software"), to deal in the Software without restriction, including
//	without limitation the rights to use, copy, modify, merge, publish,
//	distribute, sublicense, and/or sell copies of the Software, and to
//	permit persons to whom the Software is furnished to do so, subject to
//	the following conditions:
//
//	The above copyright notice and this permission notice shall be included
//	in all copies or substantial portions of the Software.
//
//	THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
//	OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
//	MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
//	IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
//	CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
//	TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
//	SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// The port reproduces xBRjs bit for bit (TestXBR2xMatchesXBRjs): the same
// float64 YUV arithmetic in the same order (explicit float64 conversions
// keep Go from fusing multiply-adds, so amd64 and arm64 agree), JavaScript's
// ToInt32 truncation where it shifts a float, and its quirks (kernel2x's
// ph/pf difference ignores ScaleAlpha). Pixels are NRGBA read as little-
// endian uint32, as xBRjs reads canvas ImageData: R in the low byte.

import (
	"encoding/binary"
	"math"
)

// XBROptions are xBRjs's options. Its defaults are BlendColors true,
// ScaleAlpha false.
type XBROptions struct {
	// BlendColors blends the edge pixels; false copies them (sharper,
	// no new colours).
	BlendColors bool
	// ScaleAlpha lets semi-transparent pixels take part in the edge
	// detection; otherwise any alpha below 255 counts as different.
	ScaleAlpha bool
}

// SpriteXBR is the setting the map art uses: blended edges, and alpha in
// the edge detection so the semi-transparent shadows and sprite outlines
// are smoothed too.
var SpriteXBR = XBROptions{BlendColors: true, ScaleAlpha: true}

const (
	xbrThresholdY = 48
	xbrThresholdU = 7
	xbrThresholdV = 6
	xbrFar        = 1000000 // "very large value not attainable by the thresholds"
)

// ScaleXBR is the map art's Scaler: xBR 2x with SpriteXBR, applied twice
// for k = 4; other factors return pix unchanged.
func ScaleXBR(pix []byte, w, h, k int) []byte {
	for ; k >= 2 && k%2 == 0; k /= 2 {
		pix = XBR2x(pix, w, h, SpriteXBR)
		w, h = w*2, h*2
	}
	return pix
}

// XBR2x enlarges an NRGBA image 2x with xBR (xBRjs xbr2x).
func XBR2x(pix []byte, w, h int, o XBROptions) []byte {
	if w <= 0 || h <= 0 || len(pix) < w*h*4 {
		return pix
	}
	src := make([]uint32, w*h)
	for i := range src {
		src[i] = binary.LittleEndian.Uint32(pix[i*4:])
	}
	dst := make([]uint32, w*h*4)
	for y := range h {
		for x := range w {
			xbr2xPixel(src, x, y, w, h, dst, o)
		}
	}
	out := make([]byte, len(dst)*4)
	for i, p := range dst {
		binary.LittleEndian.PutUint32(out[i*4:], p)
	}
	return out
}

func xbrYUV(p uint32) (y, u, v float64) {
	r := float64(p & 0xFF)
	g := float64(p >> 8 & 0xFF)
	b := float64(p >> 16 & 0xFF)
	y = float64(float64(r*.299)+float64(g*.587)) + float64(b*.114)
	u = float64(float64(r*-.168736)+float64(g*-.331264)) + float64(b*.5)
	v = float64(float64(r*.5)+float64(g*-.418688)) + float64(b*-.081312)
	return
}

func xbrDiff(a, b uint32, scaleAlpha bool) float64 {
	aa, ab := a>>24, b>>24
	if aa == 0 && ab == 0 {
		return 0
	}
	if !scaleAlpha && (aa < 255 || ab < 255) {
		return xbrFar
	}
	if aa == 0 || ab == 0 {
		return xbrFar
	}
	ya, ua, va := xbrYUV(a)
	yb, ub, vb := xbrYUV(b)
	return float64(float64(math.Abs(ya-yb)*xbrThresholdY)+float64(math.Abs(ua-ub)*xbrThresholdU)) +
		float64(math.Abs(va-vb)*xbrThresholdV)
}

func xbrEqual(a, b uint32, scaleAlpha bool) bool {
	aa, ab := a>>24, b>>24
	if aa == 0 && ab == 0 {
		return true
	}
	if !scaleAlpha && (aa < 255 || ab < 255) {
		return false
	}
	if aa == 0 || ab == 0 {
		return false
	}
	ya, ua, va := xbrYUV(a)
	yb, ub, vb := xbrYUV(b)
	return math.Abs(ya-yb) <= xbrThresholdY && math.Abs(ua-ub) <= xbrThresholdU &&
		math.Abs(va-vb) <= xbrThresholdV
}

// toInt32 is JavaScript's ToInt32 for the non-negative values xBRjs
// shifts: truncation toward zero.
func toInt32(f float64) float64 { return float64(int32(f)) }

// xbrInterpolate blends a (weight q1) and b (weight q2). The weights sum to
// a power of two, so integer division equals xBRjs's float division and
// truncation.
func xbrInterpolate(a, b, q1, q2 uint32) uint32 {
	aa, ab := a>>24, b>>24
	var r, g, bl uint32
	switch {
	case aa == 0:
		r, g, bl = b&0xFF, b>>8&0xFF, b>>16&0xFF
	case ab == 0:
		r, g, bl = a&0xFF, a>>8&0xFF, a>>16&0xFF
	default:
		r = (q2*(b&0xFF) + q1*(a&0xFF)) / (q1 + q2)
		g = (q2*(b>>8&0xFF) + q1*(a>>8&0xFF)) / (q1 + q2)
		bl = (q2*(b>>16&0xFF) + q1*(a>>16&0xFF)) / (q1 + q2)
	}
	al := (q2*ab + q1*aa) / (q1 + q2)
	return r | g<<8 | bl<<16 | al<<24
}

func blend64(dst, src uint32, o XBROptions) uint32 {
	if o.BlendColors {
		return xbrInterpolate(dst, src, 3, 1)
	}
	return dst
}

func blend128(dst, src uint32, o XBROptions) uint32 {
	if o.BlendColors {
		return xbrInterpolate(dst, src, 1, 1)
	}
	return dst
}

func blend192(dst, src uint32, o XBROptions) uint32 {
	if o.BlendColors {
		return xbrInterpolate(dst, src, 1, 3)
	}
	return src
}

// kernel2x is xBRjs's kernel2Xv5: one corner's rule, updating the three
// output pixels n1, n2, n3 of that corner.
func kernel2x(pe, pi, ph, pf, pg, pc, pd, pb, f4, i4, h5, i5, n1, n2, n3 uint32, o XBROptions) (uint32, uint32, uint32) {
	if pe == ph || pe == pf {
		return n1, n2, n3
	}
	sa := o.ScaleAlpha
	// xBRjs passes no scaleAlpha to the ph/pf term (false): kept.
	e := float64(float64(float64(xbrDiff(pe, pc, sa)+xbrDiff(pe, pg, sa))+xbrDiff(pi, h5, sa))+xbrDiff(pi, f4, sa)) +
		float64(toInt32(xbrDiff(ph, pf, false))*4)
	i := float64(float64(float64(xbrDiff(ph, pd, sa)+xbrDiff(ph, i5, sa))+xbrDiff(pf, i4, sa))+xbrDiff(pf, pb, sa)) +
		float64(toInt32(xbrDiff(pe, pi, sa))*4)
	px := ph
	if xbrDiff(pe, pf, sa) <= xbrDiff(pe, ph, sa) {
		px = pf
	}
	if e < i && (!xbrEqual(pf, pb, sa) && !xbrEqual(ph, pd, sa) ||
		xbrEqual(pe, pi, sa) && (!xbrEqual(pf, i4, sa) && !xbrEqual(ph, i5, sa)) ||
		xbrEqual(pe, pg, sa) || xbrEqual(pe, pc, sa)) {
		ke := xbrDiff(pf, pg, sa)
		ki := xbrDiff(ph, pc, sa)
		ex2 := pe != pc && pb != pc
		ex3 := pe != pg && pd != pg
		left := toInt32(ke)*2 <= ki && ex3
		up := ke >= toInt32(ki)*2 && ex2
		if left || up {
			if left {
				n3, n2 = blend192(n3, px, o), blend64(n2, px, o)
			}
			if up {
				n3, n1 = blend192(n3, px, o), blend64(n1, px, o)
			}
		} else {
			n3 = blend128(n3, px, o)
		}
	} else if e <= i {
		n3 = blend64(n3, px, o)
	}
	return n1, n2, n3
}

// xbr2xPixel is xBRjs's computeXbr2x: the 21-pixel neighbourhood (edges
// repeated) and the four corner kernels.
func xbr2xPixel(src []uint32, x, y, w, h int, dst []uint32, o XBROptions) {
	cl := func(v, n int) int { return max(0, min(v, n-1)) }
	xm1, xm2, xp1, xp2 := cl(x-1, w), cl(x-2, w), cl(x+1, w), cl(x+2, w)
	ym1, ym2, yp1, yp2 := cl(y-1, h), cl(y-2, h), cl(y+1, h), cl(y+2, h)
	at := func(px, py int) uint32 { return src[px+py*w] }
	a1, b1, c1 := at(xm1, ym2), at(x, ym2), at(xp1, ym2)
	a0, pa, pb, pc, c4 := at(xm2, ym1), at(xm1, ym1), at(x, ym1), at(xp1, ym1), at(xp2, ym1)
	d0, pd, pe, pf, f4 := at(xm2, y), at(xm1, y), at(x, y), at(xp1, y), at(xp2, y)
	g0, pg, ph, pi, i4 := at(xm2, yp1), at(xm1, yp1), at(x, yp1), at(xp1, yp1), at(xp2, yp1)
	g5, h5, i5 := at(xm1, yp2), at(x, yp2), at(xp1, yp2)

	e0, e1, e2, e3 := pe, pe, pe, pe
	e1, e2, e3 = kernel2x(pe, pi, ph, pf, pg, pc, pd, pb, f4, i4, h5, i5, e1, e2, e3, o)
	e0, e3, e1 = kernel2x(pe, pc, pf, pb, pi, pa, ph, pd, b1, c1, f4, c4, e0, e3, e1, o)
	e2, e1, e0 = kernel2x(pe, pa, pb, pd, pc, pg, pf, ph, d0, a0, b1, a1, e2, e1, e0, o)
	e3, e0, e2 = kernel2x(pe, pg, pd, ph, pa, pi, pb, pf, h5, g5, d0, g0, e3, e0, e2, o)

	dw := w * 2
	dx, dy := x*2, y*2
	dst[dx+dy*dw] = e0
	dst[dx+1+dy*dw] = e1
	dst[dx+(dy+1)*dw] = e2
	dst[dx+1+(dy+1)*dw] = e3
}
