package ui

import (
	"image"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
)

func TestMinimapViewportDiamond(t *testing.T) {
	s := &assets.Savegame{N: 8, Cells: make([]assets.Cell, 64)}
	for i := range s.Cells {
		s.Cells[i].Height = 128
	}
	// The original uses the horizontal viewport extent for both diagonals:
	// half = viewW/(2*32*zoom) + 2, so the marker is a square diamond.
	got := MinimapViewport(s, 0, 0, 1, 64, 44, 8)
	want := [4]image.Point{{0, -3}, {3, 0}, {0, 3}, {-3, 0}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("viewport corner %d = %v, want %v", i, got[i], want[i])
		}
	}
	// The camera cell is shifted by (height-128)/44 tile rows.
	s.Cells[0].Height = 172
	got = MinimapViewport(s, 0, 0, 1, 64, 44, 8)
	want = [4]image.Point{{1, -2}, {4, 1}, {1, 4}, {-2, 1}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("height-shifted corner %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestMinimapViewportUsesTransposedAxes(t *testing.T) {
	s := &assets.Savegame{N: 256, Cells: make([]assets.Cell, 256*256)}
	for i := range s.Cells {
		s.Cells[i].Height = 128
	}
	camX, camY := gfx.TileCenter(10, 20) // camera cell (10,20)
	got := MinimapViewport(s, camX, camY, 1, 64, 44, 256)
	// The original displays cell y as x and cell x as y; the half-size is 3.
	want := [4]image.Point{{20, 7}, {23, 10}, {20, 13}, {17, 10}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("transposed corner %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestBuildMinimapTransposesAxes(t *testing.T) {
	tiles := &assets.GlobalTiles{Tiles: []assets.Tile{
		{Width: 1, Height: 1, Pix: []byte{0, 0, 0, 255}},
		{Width: 1, Height: 1, Pix: []byte{255, 255, 255, 255}},
	}}
	s := &assets.Savegame{N: 8, Cells: make([]assets.Cell, 64)}
	for i := range s.Cells {
		s.Cells[i].Height = 128
		s.Cells[i].Fog = 0x100
	}
	for y := 5; y <= 6; y++ {
		for x := 2; x <= 3; x++ {
			s.Cells[y*8+x].Packed = 1<<8 | 128
		}
	}
	img := BuildMinimap(s, tiles, 8, false)
	at := func(x, y int) uint8 { return img.Pix[img.PixOffset(x, y)] }
	if at(5, 2) != 255 {
		t.Fatalf("bright cell block not at transposed (5,2): %d", at(5, 2))
	}
	if at(2, 5) != 0 {
		t.Fatalf("sampled cell block at untransposed (2,5): %d", at(2, 5))
	}
}

func TestBuildMinimapColourAndFog(t *testing.T) {
	tiles := &assets.GlobalTiles{Tiles: []assets.Tile{{Width: 1, Height: 1,
		Pix: []byte{200, 100, 50, 255}}}}
	s := &assets.Savegame{N: 1, Cells: []assets.Cell{{Packed: 0, Fog: 0x100, Height: 128}}}
	img := BuildMinimap(s, tiles, 1, true)
	if got := img.Pix; got[0] != 200 || got[1] != 100 || got[2] != 50 || got[3] != 255 {
		t.Fatalf("visible minimap pixel = %v", got[:4])
	}
	s.Cells[0].Fog = 0x02
	img = BuildMinimap(s, tiles, 1, true)
	if got := img.Pix; got[0] != 100 || got[1] != 50 || got[2] != 25 {
		t.Fatalf("explored minimap pixel = %v", got[:4])
	}
	s.Cells[0].Fog = 0
	img = BuildMinimap(s, tiles, 1, true)
	if got := img.Pix; got[0] != 0 || got[1] != 0 || got[2] != 0 {
		t.Fatalf("unseen minimap pixel = %v", got[:4])
	}
}

func TestMinimapUsesPlayerFog(t *testing.T) {
	tiles := &assets.GlobalTiles{Tiles: []assets.Tile{{Width: 1, Height: 1, Pix: []byte{40, 40, 40, 255}}}}
	s := &assets.Savegame{N: 16, Cells: make([]assets.Cell, 256),
		Entities: []assets.Entity{{ID: 1, Kind: 0, Layer: 1, Slot: 9, X: 8, Y: 10, Active: true, HasArt: true}}}
	for i := range s.Cells {
		s.Cells[i] = assets.Cell{Height: 128, Fog: 0x102}
	}
	objects := fakeObjects{{1, 9}: {Layer: 1, Slot: 9, Kind: 0}}
	base := BuildMinimapBase(tiles, 16)
	opts := DefaultMinimapOptions(true)
	if got := RenderMinimap(base, s, objects, opts).NRGBAAt(10, 8); got.B != 255 || got.R != 0 {
		t.Fatalf("local minimap lost the visible unit marker: %v", got)
	}
	opts.FogView = func(_, _ int) uint16 { return 0x02 }
	if got := RenderMinimap(base, s, objects, opts).NRGBAAt(10, 8); got.R != 20 || got.G != 20 || got.B != 20 {
		t.Fatalf("explored-only viewer should see dim terrain without a unit marker: %v", got)
	}
	opts.FogView = func(_, _ int) uint16 { return 0 }
	if got := RenderMinimap(base, s, objects, opts).NRGBAAt(10, 8); got.R != 0 || got.G != 0 || got.B != 0 {
		t.Fatalf("unexplored viewer should see black: %v", got)
	}
	opts.FogView = func(x, y int) uint16 {
		if x == 8 && y == 10 {
			return 0x02
		}
		return 0x102
	}
	if got := RenderMinimap(base, s, objects, opts).NRGBAAt(11, 8); got.R != 40 || got.G != 40 || got.B != 40 {
		t.Fatalf("a hidden unit's marker leaked into a visible neighbour: %v", got)
	}
}

func TestRenderMinimapMarkersTerritoryAndControls(t *testing.T) {
	tiles := &assets.GlobalTiles{Tiles: []assets.Tile{{Width: 1, Height: 1, Pix: []byte{40, 40, 40, 255}}}}
	s := &assets.Savegame{
		N:     16,
		Cells: make([]assets.Cell, 16*16),
		Entities: []assets.Entity{
			{ID: 1, Kind: 1, Layer: 0, Slot: 40, X: 2, Y: 4, Active: true, HasArt: true},  // Amazons building (red)
			{ID: 2, Kind: 0, Layer: 1, Slot: 9, X: 8, Y: 10, Active: true, HasArt: true},  // Pimons unit (blue)
			{ID: 3, Kind: 2, Layer: 6, Slot: 20, X: 12, Y: 6, Active: true, HasArt: true}, // Tree (green)
		},
		Territory: assets.Territory{
			Regions: []assets.TerritoryRegion{{ID: 1, Faction: 2}},
			Map:     make([]byte, 8*8),
		},
	}
	for i := range s.Cells {
		s.Cells[i].Height = 128
		s.Cells[i].Fog = 0x100 // all visible
	}
	for i := range s.Territory.Map {
		s.Territory.Map[i] = assets.MapUnclaimed
	}
	s.Territory.Map[7*8+7] = 1 // cell (14,14) owned by faction 2 (yellow)
	// Cell (8,10) and its 2x2 sample block are only explored, not visible.
	for dy := 0; dy <= 1; dy++ {
		for dx := 0; dx <= 1; dx++ {
			s.Cells[(10+dy)*16+(8+dx)].Fog = 0x02
		}
	}
	s.Cells[6*16+12].Fog = 0x02
	// Building cell (2,4) also explored-only -> half-lit red.
	s.Cells[4*16+2].Fog = 0x02

	objects := fakeObjects{
		{0, 40}: {Layer: 0, Slot: 40, Kind: 1},
		{1, 9}:  {Layer: 1, Slot: 9, Kind: 0},
		{6, 20}: {Layer: 6, Slot: 20, Kind: 2, Class: 8},
	}
	base := BuildMinimapBase(tiles, 16)
	opts := MinimapOptions{Fog: true, ShowBuildings: true, ShowUnits: true, ShowResources: true, ShowTerritory: true}
	img := RenderMinimap(base, s, objects, opts)
	px := func(x, y int) [3]uint8 {
		i := img.PixOffset(x, y)
		return [3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]}
	}
	// Building at (2,4) -> transposed (4,2), explored-only -> half-lit red (127,0,0).
	if got := px(4, 2); got != [3]uint8{127, 0, 0} {
		t.Fatalf("explored building = %v, want [127 0 0]", got)
	}
	// Unit at (8,10) -> transposed (10,8), explored-only -> hidden (half-lit terrain 20,20,20).
	if got := px(10, 8); got != [3]uint8{20, 20, 20} {
		t.Fatalf("explored unit = %v, want [20 20 20]", got)
	}
	// Make unit and tree visible:
	s.Cells[10*16+8].Fog = 0x100
	s.Cells[6*16+12].Fog = 0x100
	img = RenderMinimap(base, s, objects, opts)
	if got := px(10, 8); got != [3]uint8{0, 180, 255} {
		t.Fatalf("visible unit = %v, want [0 180 255]", got)
	}
	// Tree at (12,6) -> transposed (6,12), 50/50 blend of terrain (40,40,40) and (90,255,60) = (65,147,50).
	if got := px(6, 12); got != [3]uint8{65, 147, 50} {
		t.Fatalf("visible tree = %v, want [65 147 50]", got)
	}
	// Territory at (14,14), 50/50 blend of (40,40,40) and yellow (255,255,0) = (147,147,20).
	if got := px(14, 14); got != [3]uint8{147, 147, 20} {
		t.Fatalf("territory = %v, want [147 147 20]", got)
	}

	// MinimapCellAt uses the same transpose.
	if cx, cy, ok := MinimapCellAt(s, MinimapX+MinimapSize*10/16+1, MinimapY+MinimapSize*8/16+1); !ok || cx != 8 || cy != 10 {
		t.Fatalf("MinimapCellAt = (%d,%d,%v), want (8,10,true)", cx, cy, ok)
	}

	// ZoomSlider snaps to S/64 across [0.25..1.0].
	var zs ZoomSlider
	zs.Start(0.25, 100)
	if z, ok := zs.DragTo(100 + zoomSliderTravel); !ok || z != 1.0 {
		t.Fatalf("ZoomSlider max = (%v, %v), want (1.0, true)", z, ok)
	}
	zs.End()
}
