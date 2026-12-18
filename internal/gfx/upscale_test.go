package gfx

import (
	"bytes"
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/enhance"
)

// TestUpscalePickingUnchanged: the upscale enhancement only enlarges the
// GPU image. Layout, hotspot and the alpha > 192 picking mask stay on the
// source sprite.
func TestUpscalePickingUnchanged(t *testing.T) {
	s := &assets.Savegame{N: 16, Cells: make([]assets.Cell, 256)}
	for i := range s.Cells {
		s.Cells[i].Height = FlatHeight
	}
	// A 6x5 sprite: an opaque diagonal band, everything else clear.
	const w, h = 6, 5
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x == y || x == y+1 {
				i := (y*w + x) * 4
				copy(pix[i:i+4], []byte{200, 100, 50, 255})
			}
		}
	}
	props := []engine.SpriteAt{{TX: 2, TY: 3, W: w, H: h, Pix: pix, Name: "band",
		HasEntity: true, EntityID: 9, HasHot: true, HotX: 3, HotY: 4}}
	plain := &Renderer{props: map[string]*ebiten.Image{}, texScale: 1}
	up := &Renderer{props: map[string]*ebiten.Image{}, texScale: 2, scaler: enhance.ScaleXBR}
	for _, zoom := range []float64{0.5, 1, 2} {
		a := plain.propDraws(s, props, 0, 0, zoom, 400, 300, false)
		b := up.propDraws(s, props, 0, 0, zoom, 400, 300, false)
		if len(a) != len(b) || len(a) == 0 {
			t.Fatalf("zoom %v: %d vs %d draws", zoom, len(a), len(b))
		}
		for i := range a {
			pa, pb := a[i], b[i]
			if pa.x != pb.x || pa.y != pb.y || pa.w != pb.w || pa.h != pb.h ||
				pa.sourceW != pb.sourceW || !bytes.Equal(pa.pix, pb.pix) {
				t.Fatalf("zoom %v: draw %d differs: %+v vs %+v", zoom, i, pa, pb)
			}
			if got := pb.img.Bounds().Dx(); got != 2*w {
				t.Fatalf("upscaled image is %d px wide, want %d", got, 2*w)
			}
		}
		for y := 0; y < 300; y += 3 {
			for x := 0; x < 400; x += 3 {
				r := image.Rect(x, y, x+1, y+1)
				ha := plain.EntityHits(s, props, 0, 0, zoom, 400, 300, r)
				hb := up.EntityHits(s, props, 0, 0, zoom, 400, 300, r)
				if len(ha) != len(hb) {
					t.Fatalf("zoom %v: pick at (%d,%d) %v vs %v", zoom, x, y, ha, hb)
				}
			}
		}
	}
}

// TestScaledSlotPixels: a scaled atlas uploads the 64-px tile (a generated
// blend is blended at 64 px first) scaled, then padded with the scaled edge.
func TestScaledSlotPixels(t *testing.T) {
	tile := make([]byte, tileSize*tileSize*4)
	for i := 0; i < len(tile); i += 4 {
		p := i / 4
		tile[i], tile[i+1], tile[i+2], tile[i+3] = byte(p%64*4), byte(p/64*4), byte((p*7)%256), 255
	}
	plain := &terrainAtlas{k: 1}
	if !bytes.Equal(plain.slotPixels(tile), padTile(tile)) {
		t.Fatal("unscaled slot differs from padTile")
	}
	a := &terrainAtlas{k: 2, scaler: enhance.ScaleXBR}
	got := a.slotPixels(tile)
	want := padTileSize(enhance.ScaleXBR(tile, tileSize, tileSize, 2), 2*tileSize)
	if !bytes.Equal(got, want) {
		t.Fatal("scaled slot is not pad(scale(tile))")
	}
	slot := 2*tileSize + 2*pad
	if len(got) != slot*slot*4 {
		t.Fatalf("slot is %d bytes, want %d", len(got), slot*slot*4)
	}
	// The left border repeats the scaled tile's first column.
	row := 5
	if !bytes.Equal(got[(row*slot)*4:(row*slot)*4+4], got[(row*slot+1)*4:(row*slot+1)*4+4]) {
		t.Fatal("left border does not repeat the scaled edge")
	}
	// Two scaled 2048² atlases of 130-px slots hold as many slots as the
	// original (961).
	if n := (atlasSize * 2 / slot) * (atlasSize * 2 / slot); n < maxSlots {
		t.Fatalf("×2 atlas holds %d slots, fewer than %d", n, maxSlots)
	}
}

// TestSetTextureScaleRebuildsOnScalerChange: switching the algorithm at the
// same factor replaces the textures; the same pair is a no-op.
func TestSetTextureScaleRebuildsOnScalerChange(t *testing.T) {
	tiles := &assets.GlobalTiles{Tiles: []assets.Tile{{Width: tileSize, Height: tileSize, Pix: make([]byte, tileSize*tileSize*4)}}}
	r := NewRenderer(tiles)
	r.SetTextureScale(2, enhance.ScalerXBR, enhance.ScaleXBR)
	atlas := r.atlas
	r.props["x"] = ebiten.NewImage(1, 1)
	r.SetTextureScale(2, enhance.ScalerXBR, enhance.ScaleXBR)
	if r.atlas != atlas || len(r.props) != 1 {
		t.Fatal("same scaler rebuilt the textures")
	}
	r.SetTextureScale(2, enhance.ScalerEPX, enhance.ScaleEPX)
	if r.atlas == atlas || len(r.props) != 0 || r.atlas.k != 2 {
		t.Fatal("scaler change did not rebuild the textures")
	}
	r.SetTextureScale(1, enhance.ScalerEPX, enhance.ScaleEPX)
	if r.TextureScale() != 1 || r.atlas.k != 1 {
		t.Fatal("factor 1 did not return to the original art")
	}
}

func TestFilterForKeepsOriginalRule(t *testing.T) {
	for _, z := range []float64{0.25, 0.5, 0.75, 1} {
		want := ebiten.FilterNearest
		if z < 1 {
			want = ebiten.FilterLinear
		}
		if got := filterFor(z); got != want {
			t.Errorf("zoom %v: filter %v, want %v", z, got, want)
		}
	}
	// The wide view: whole magnifications stay crisp, fractional ones
	// (1440p's 1.875, ×2 art drawn at 0.9375) are filtered.
	for ratio, want := range map[float64]ebiten.Filter{
		2: ebiten.FilterNearest, 3: ebiten.FilterNearest,
		1.875: ebiten.FilterLinear, 1.40625: ebiten.FilterLinear, 0.9375: ebiten.FilterLinear,
	} {
		if got := filterFor(ratio); got != want {
			t.Errorf("ratio %v: filter %v, want %v", ratio, got, want)
		}
	}
}
