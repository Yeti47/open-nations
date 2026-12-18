package gfx

import (
	"image"
	"testing"
)

func TestPropMaskHitThreshold(t *testing.T) {
	pix := make([]byte, 2*2*4)
	pix[3] = 192
	pix[(2+1)*4+3] = 193
	p := propDraw{x: 10, y: 10, w: 2, h: 2, pix: pix, sourceW: 2, sourceH: 2}
	if propMaskHit(p, image.Rect(10, 10, 11, 11)) {
		t.Fatal("alpha 192 counted as a hit")
	}
	if !propMaskHit(p, image.Rect(11, 11, 12, 12)) {
		t.Fatal("alpha 193 did not count as a hit")
	}
	if propMaskHit(p, image.Rect(12, 12, 13, 13)) {
		t.Fatal("point outside the sprite hit")
	}
}

func TestPropMaskHitScalesDestination(t *testing.T) {
	pix := make([]byte, 4)
	pix[3] = 255
	p := propDraw{x: 10, y: 20, w: 4, h: 6, pix: pix, sourceW: 1, sourceH: 1}
	if !propMaskHit(p, image.Rect(13, 25, 14, 26)) {
		t.Fatal("scaled opaque sprite did not hit")
	}
}
