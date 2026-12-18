package gfx

import (
	"image"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
)

func TestFogViewFiltersLivePropsAndPicking(t *testing.T) {
	s := &assets.Savegame{N: 16, Cells: make([]assets.Cell, 256)}
	s.Cells[0] = assets.Cell{Fog: 0x102, Height: FlatHeight}
	r := &Renderer{props: make(map[string]*ebiten.Image)}
	r.SetFog(true)
	word := uint16(0)
	r.SetFogView(func(x, y int) uint16 { return word })
	props := []engine.SpriteAt{{TX: 0, TY: 0, W: 1, H: 1, Pix: []byte{255, 255, 255, 255},
		Name: "fog-prop", HasEntity: true, EntityID: 7, HasHot: true}}
	rect := image.Rect(40, 40, 90, 90)
	if got := r.EntityHits(s, props, 0, 0, 1, 100, 100, rect); len(got) != 0 {
		t.Fatalf("local visibility leaked into private picking: %+v", got)
	}
	word = 0x02
	draws := r.propDraws(s, props, 0, 0, 1, 100, 100, true)
	if len(draws) == 0 {
		t.Fatal("explored prop did not draw")
	}
	for _, p := range draws {
		if !p.dim {
			t.Fatal("an explored prop isn't dim")
		}
	}
	word = 0x102
	hits := r.EntityHits(s, props, 0, 0, 1, 100, 100, rect)
	if len(hits) != 1 || hits[0].ID != 7 {
		t.Fatalf("newly revealed prop could not be picked: %+v", hits)
	}
	word = 0
	r.SetFog(false)
	if got := r.EntityHits(s, props, 0, 0, 1, 100, 100, rect); len(got) != 1 {
		t.Fatal("fog-disabled picking still hides the prop")
	}
}
