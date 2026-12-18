package enhance

// Scale2x is the EPX / AdvanceMAME Scale2x rule, written from its
// published description, with "equal" relaxed to "similar" so the
// pre-rendered, dithered art gets smoothed edges. For a pixel E with
// neighbours B (up), D (left), F (right), H (down):
//
//	E0 = D≈B ∧ B≉F ∧ D≉H ? D: E E1 = B≈F ∧ B≉D ∧ F≉H ? F: E
//	E2 = D≈H ∧ D≉B ∧ H≉F ? D: E E3 = H≈F ∧ D≉H ∧ B≉F ? F: E
//
// Neighbours outside the image repeat the edge pixel. It never mixes
// colours: every output pixel is one of the input's.
func Scale2x(pix []byte, w, h int) []byte {
	if w <= 0 || h <= 0 || len(pix) < w*h*4 {
		return pix
	}
	out := make([]byte, w*h*16)
	at := func(x, y int) []byte {
		x = max(0, min(x, w-1))
		y = max(0, min(y, h-1))
		i := (y*w + x) * 4
		return pix[i : i+4 : i+4]
	}
	ow := w * 2
	put := func(x, y int, c []byte) {
		i := (y*ow + x) * 4
		copy(out[i:i+4], c)
	}
	for y := range h {
		for x := range w {
			e := at(x, y)
			b, d, f, hh := at(x, y-1), at(x-1, y), at(x+1, y), at(x, y+1)
			e0, e1, e2, e3 := e, e, e, e
			if !similar(b, f) && !similar(d, hh) {
				if similar(d, b) {
					e0 = d
				}
				if similar(b, f) {
					e1 = f
				}
				if similar(d, hh) {
					e2 = d
				}
				if similar(hh, f) {
					e3 = f
				}
			}
			put(2*x, 2*y, e0)
			put(2*x+1, 2*y, e1)
			put(2*x, 2*y+1, e2)
			put(2*x+1, 2*y+1, e3)
		}
	}
	return out
}

// ScaleEPX is Scale2x as a Scaler: applied twice for k = 4, other factors
// return pix unchanged.
func ScaleEPX(pix []byte, w, h, k int) []byte {
	for ; k >= 2 && k%2 == 0; k /= 2 {
		pix = Scale2x(pix, w, h)
		w, h = w*2, h*2
	}
	return pix
}

// similar compares two NRGBA pixels: fully transparent pixels are equal to
// each other whatever their colour and differ from every visible one;
// visible pixels are similar when their alpha and YUV differences stay
// within the thresholds the hqx family uses (Y 48, U 7, V 6, on 0..255).
func similar(a, b []byte) bool {
	if a[3] == 0 || b[3] == 0 {
		return a[3] == b[3]
	}
	if absDiff(int(a[3]), int(b[3])) > 32 {
		return false
	}
	ya, ua, va := yuv(a)
	yb, ub, vb := yuv(b)
	return absDiff(ya, yb) <= 48*1000 && absDiff(ua, ub) <= 7*1000 && absDiff(va, vb) <= 6*1000
}

// yuv returns Y, U, V scaled by 1000 (integer arithmetic, no floats).
func yuv(c []byte) (y, u, v int) {
	r, g, b := int(c[0]), int(c[1]), int(c[2])
	y = 299*r + 587*g + 114*b
	u = -169*r - 331*g + 500*b
	v = 500*r - 419*g - 81*b
	return
}

func absDiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}
