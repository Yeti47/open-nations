package enhance

import (
	"bytes"
	"testing"
)

func px(r, g, b, a byte) []byte { return []byte{r, g, b, a} }

func img(rows ...[][]byte) []byte {
	var out []byte
	for _, row := range rows {
		for _, p := range row {
			out = append(out, p...)
		}
	}
	return out
}

func TestScale2xFlatStaysFlat(t *testing.T) {
	c := px(10, 200, 30, 255)
	out := Scale2x(img([][]byte{c, c, c}, [][]byte{c, c, c}), 3, 2)
	if len(out) != 6*4*4 {
		t.Fatalf("len = %d, want %d", len(out), 6*4*4)
	}
	for i := 0; i < len(out); i += 4 {
		if !bytes.Equal(out[i:i+4], c) {
			t.Fatalf("pixel %d = %v, want %v", i/4, out[i:i+4], c)
		}
	}
}

// TestScale2xStaircase: a diagonal line gets its inner corner filled.
func TestScale2xStaircase(t *testing.T) {
	k, w := px(0, 0, 0, 255), px(255, 255, 255, 255)
	out := Scale2x(img(
		[][]byte{w, w, w},
		[][]byte{w, w, k},
		[][]byte{w, k, k},
	), 3, 3)
	at := func(x, y int) []byte { i := (y*6 + x) * 4; return out[i : i+4] }
	// Centre (1,1) is white with F = H = black: E3 takes black.
	if !bytes.Equal(at(3, 3), k) || !bytes.Equal(at(2, 2), w) {
		t.Errorf("centre E3 = %v E0 = %v", at(3, 3), at(2, 2))
	}
}

func TestScale2xAlpha(t *testing.T) {
	clear1, clear2 := px(1, 2, 3, 0), px(200, 100, 50, 0)
	if !similar(clear1, clear2) || similar(clear1, px(1, 2, 3, 255)) || similar(px(0, 0, 0, 255), px(0, 0, 0, 100)) {
		t.Fatal("alpha rules broken")
	}
	o := px(90, 60, 30, 255)
	out := Scale2x(img([][]byte{clear1, o, clear2}), 3, 1)
	for _, x := range []int{2, 3} {
		for _, y := range []int{0, 1} {
			i := (y*6 + x) * 4
			if !bytes.Equal(out[i:i+4], o) {
				t.Errorf("(%d,%d) = %v, want %v", x, y, out[i:i+4], o)
			}
		}
	}
}

// TestScalersRegistry: every registered scaler doubles the size, and
// ScalerFor falls back to the default for an unknown id.
func TestScalersRegistry(t *testing.T) {
	src := xbrTestImage(0, 7, 5, 3)
	for _, s := range Scalers {
		if got := s.Scale(src, 7, 5, 2); len(got) != 4*len(src) {
			t.Errorf("%s: %d bytes, want %d", s.ID, len(got), 4*len(src))
		}
	}
	if ScalerFor("nope").ID != DefaultScaler || ScalerFor("").ID != DefaultScaler {
		t.Error("unknown id does not fall back to the default scaler")
	}
	if ScalerFor(ScalerEPX).ID != ScalerEPX {
		t.Error("scale2x not found")
	}
}
