package engine

import "testing"

// TestPropsWrap checks a prop just outside the window is drawn at its wrapped
// position, and that a window crossing the seam repeats the world.
func TestPropsWrap(t *testing.T) {
	const n = 8
	magenta := []byte{255, 0, 255, 255}
	// origin (100,100), window tx0=-2, ty0=-2, 4x4; prop at (7,7) wraps to
	// (-1,-1), i.e. local (1,1) -> blit at (100, 165) for a 1x1 sprite.
	c := NewCanvasFilled(300, 300, 0, 0, 0, 0)
	drawProps(c, []SpriteAt{{TX: 7, TY: 7, W: 1, H: 1, Pix: magenta}},
		100, 100, -2, -2, 4, 4, DefaultStep, n)
	i := (165*300 + 100) * 4
	if c.Pix[i] != 255 || c.Pix[i+1] != 0 || c.Pix[i+2] != 255 {
		t.Fatalf("wrapped prop not drawn at (100,165): %v", c.Pix[i:i+4])
	}
	// Without wrapping the same prop is outside the window.
	c2 := NewCanvasFilled(300, 300, 0, 0, 0, 0)
	drawProps(c2, []SpriteAt{{TX: 7, TY: 7, W: 1, H: 1, Pix: magenta}},
		100, 100, -2, -2, 4, 4, DefaultStep, 0)
	for j := 0; j+3 < len(c2.Pix); j += 4 {
		if c2.Pix[j+3] != 0 {
			t.Fatalf("unwrapped prop was drawn at pixel %d", j/4)
		}
	}
}
