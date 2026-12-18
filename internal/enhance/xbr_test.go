package enhance

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

// xbrTestImage mirrors the reference generator used to produce the xBRjs
// hashes below (node, xBRjs src/index.js at github.com/joseprio/xBRjs):
// kind 0 and 1 are noisy diagonal stripes over two palettes (one with
// transparent and half-transparent entries), kind 2 a noisy gradient whose
// neighbours are close in YUV.
func xbrTestImage(kind, w, h int, seed uint32) []byte {
	s := seed
	rnd := func() uint32 {
		s = s*1103515245 + 12345
		return s >> 16 & 0x7fff
	}
	pals := [2][6]uint32{
		{0xff1e6b2a, 0xff2f8f3c, 0xff0a2a8a, 0xffd0d8e0, 0x00000000, 0x80102030},
		{0xff000000, 0xffffffff, 0xff808080, 0xff7f8081, 0xff0000ff, 0xffff0000},
	}
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var v uint32
			if kind == 2 {
				n := rnd() % 9
				c := uint32(x*7+y*3+int(n)) & 0xff
				v = 0xff000000 | c | (c*3&0xff)<<8 | (255-c)<<16
			} else {
				var noise uint32
				if rnd()%4 == 0 {
					noise = rnd() % 6
				}
				v = pals[kind%2][(uint32((x*3+y*5)/7)+noise)%6]
			}
			binary.LittleEndian.PutUint32(out[(x+y*w)*4:], v)
		}
	}
	return out
}

// TestXBR2xMatchesXBRjs checks the port bit for bit against xBRjs's
// xbr2x on every option combination.
func TestXBR2xMatchesXBRjs(t *testing.T) {
	for _, tc := range []struct {
		kind, w, h  int
		seed        uint32
		blend, salp bool
		sha         string
	}{
		{0, 37, 29, 1, true, false, "f435382743947a7d79081456fdd42a7c951585a129ea19bf8128500712a49e61"},
		{0, 37, 29, 1, true, true, "ec4854ffffdd7e57d09a007ae1041d4c4946ebc208d71d4b6d4250609cb067b9"},
		{0, 37, 29, 1, false, false, "602c667ba43f74bb5aa46ef9c752ccdf2032adf8ed8fd5795f1495fab1fc6593"},
		{0, 37, 29, 1, false, true, "caf24782b926abc46096ed2a388b2ce85f622f36ecfef7c8647ba65fe522483c"},
		{1, 23, 31, 7, true, false, "94a0a88222d411b0f03f8727a296041feba49d07135c25da8065a6d44e2b5ed1"},
		{1, 23, 31, 7, true, true, "94a0a88222d411b0f03f8727a296041feba49d07135c25da8065a6d44e2b5ed1"},
		{1, 23, 31, 7, false, false, "d11a71a6a52f92f2915fa90a76c355aa41ad711435905f3275d6de71f29a3bc6"},
		{1, 23, 31, 7, false, true, "d11a71a6a52f92f2915fa90a76c355aa41ad711435905f3275d6de71f29a3bc6"},
		{2, 40, 20, 3, true, false, "39ed95fdaa137057a9045e82337d467c0487311b12174b8c8f08bbf4d94b51b1"},
		{2, 40, 20, 3, true, true, "39ed95fdaa137057a9045e82337d467c0487311b12174b8c8f08bbf4d94b51b1"},
		{2, 40, 20, 3, false, false, "c71b7ebe128b7a6d5e782892b31200194bd8b8e750352f3bae1f8a2101af0d2f"},
		{2, 40, 20, 3, false, true, "c71b7ebe128b7a6d5e782892b31200194bd8b8e750352f3bae1f8a2101af0d2f"},
		{0, 1, 1, 9, true, false, "26f2a63d5bad9ea5201a3e6427b27a7884ce4e0057b5d9acebcaf3f8f2702e9d"},
		{0, 1, 1, 9, false, true, "26f2a63d5bad9ea5201a3e6427b27a7884ce4e0057b5d9acebcaf3f8f2702e9d"},
		{1, 2, 3, 11, true, false, "dc56d7445530e7174efe4cf5b3468456292f43060ee626a1f7a90399e693bb86"},
		{1, 2, 3, 11, false, true, "b95a7f024ba4bf025300f12e9e3c3a1ed28b51bcc6ee05b0d57011e441af0a62"},
	} {
		img := xbrTestImage(tc.kind, tc.w, tc.h, tc.seed)
		out := XBR2x(img, tc.w, tc.h, XBROptions{BlendColors: tc.blend, ScaleAlpha: tc.salp})
		if len(out) != tc.w*tc.h*16 {
			t.Fatalf("%+v: %d bytes", tc, len(out))
		}
		sum := sha256.Sum256(out)
		if got := hex.EncodeToString(sum[:]); got != tc.sha {
			t.Errorf("kind %d %dx%d seed %d blend %v alpha %v: sha %s, want %s",
				tc.kind, tc.w, tc.h, tc.seed, tc.blend, tc.salp, got, tc.sha)
		}
	}
}

func TestXBR2xFlatAndClear(t *testing.T) {
	flat := xbrTestImage(1, 1, 1, 0) // one opaque pixel
	out := XBR2x(flat, 1, 1, SpriteXBR)
	for i := 0; i < 16; i += 4 {
		if string(out[i:i+4]) != string(flat) {
			t.Fatalf("flat pixel changed: %v", out)
		}
	}
	clear := make([]byte, 3*3*4)
	for _, b := range XBR2x(clear, 3, 3, SpriteXBR) {
		if b != 0 {
			t.Fatal("transparent image gained colour")
		}
	}
}

func TestScaleXBRFactors(t *testing.T) {
	img := xbrTestImage(0, 5, 4, 2)
	if got := ScaleXBR(img, 5, 4, 1); len(got) != len(img) {
		t.Errorf("k=1: %d bytes", len(got))
	}
	if got := ScaleXBR(img, 5, 4, 2); len(got) != 4*len(img) {
		t.Errorf("k=2: %d bytes", len(got))
	}
	if got := ScaleXBR(img, 5, 4, 4); len(got) != 16*len(img) {
		t.Errorf("k=4: %d bytes", len(got))
	}
}
