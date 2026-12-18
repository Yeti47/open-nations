package ui

import (
	"image"
	"image/color"
	"math"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
)

// MinimapOptions selects fog and the four right-panel minimap overlay toggles
// (+0x70..+0x73).
type MinimapOptions struct {
	Fog           bool
	FogView       assets.FogLookup
	ShowBuildings bool // +0x70, GEBAEUDE (default true)
	ShowUnits     bool // +0x71, EINHEITEN (default true)
	ShowResources bool // +0x72, HAENDLER (default false)
	ShowTerritory bool // +0x73, STADTGEBIETE (default false)
}

// DefaultMinimapOptions returns the original's initial toggle state.
func DefaultMinimapOptions(fog bool) MinimapOptions {
	return MinimapOptions{Fog: fog, ShowBuildings: true, ShowUnits: true}
}

// Toggles returns the four toggle flags in panel order (buildings, units,
// resources, territory).
func (o MinimapOptions) Toggles() [4]bool {
	return [4]bool{o.ShowBuildings, o.ShowUnits, o.ShowResources, o.ShowTerritory}
}

// Toggle flips toggle i (0..3).
func (o *MinimapOptions) Toggle(i int) {
	switch i {
	case 0:
		o.ShowBuildings = !o.ShowBuildings
	case 1:
		o.ShowUnits = !o.ShowUnits
	case 2:
		o.ShowResources = !o.ShowResources
	case 3:
		o.ShowTerritory = !o.ShowTerritory
	}
}

// MinimapBase caches the original's per-tile average colours so live minimap
// refreshes do not re-scan every .os tile pixel.
type MinimapBase struct {
	avg  [][3]uint32
	size int
}

// BuildMinimapBase precomputes tile average colours for tiles.
func BuildMinimapBase(tiles *assets.GlobalTiles, size int) *MinimapBase {
	if size <= 0 {
		size = MinimapSize
	}
	b := &MinimapBase{size: size}
	if tiles == nil {
		return b
	}
	b.avg = make([][3]uint32, len(tiles.Tiles))
	for i, tile := range tiles.Tiles {
		count := uint32(tile.Width * tile.Height)
		if count == 0 {
			continue
		}
		var sums [3]uint32
		for p := 0; p < tile.Width*tile.Height; p++ {
			sums[0] += uint32(tile.Pix[p*4])
			sums[1] += uint32(tile.Pix[p*4+1])
			sums[2] += uint32(tile.Pix[p*4+2])
		}
		b.avg[i] = [3]uint32{sums[0] / count, sums[1] / count, sums[2] / count}
	}
	return b
}

// BuildMinimap samples the save into the dynamic surface used by the original.
// Tile colours are pre-averaged, each output pixel covers the original inclusive
// source range, and the slope term is clamp(diff*8+192, 128, 239).
func BuildMinimap(s *assets.Savegame, tiles *assets.GlobalTiles, size int, fog bool) *image.NRGBA {
	return RenderMinimap(BuildMinimapBase(tiles, size), s, nil, MinimapOptions{Fog: fog})
}

// Minimap marker colours (+0x58..+0x62, Win32 0x00BBGGRR).
var minimapFactionColor = [3]color.RGBA{
	{R: 0xFF, G: 0x00, B: 0x00, A: 0xFF}, // 0x0000FF: Amazons (0x04)
	{R: 0x00, G: 0xB4, B: 0xFF, A: 0xFF}, // 0xFFB400: Pimons (0x08)
	{R: 0xFF, G: 0xFF, B: 0x00, A: 0xFF}, // 0x00FFFF: Sajiki (0x10)
}

var minimapResourceColor = [4]color.RGBA{
	{},                                   // 0: none
	{R: 0x5A, G: 0xFF, B: 0x3C, A: 0xFF}, // 0x20 (0x3CFF5A): trees (class 8)
	{R: 0xEF, G: 0xF7, B: 0xFF, A: 0xFF}, // 0x40 (0xFFF7EF): stone (class 13)
	{R: 0xFF, G: 0xDC, B: 0x78, A: 0xFF}, // 0x60 (0x78DCFF): animals/bushes (class 7/9)
}

// RenderMinimap builds the minimap image with terrain, fog, entity markers and
// territory overlay.
func RenderMinimap(base *MinimapBase, s *assets.Savegame, objects ObjectLookup, opts MinimapOptions) *image.NRGBA {
	size := MinimapSize
	if base != nil && base.size > 0 {
		size = base.size
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	if s == nil || s.N <= 0 || base == nil || len(base.avg) == 0 {
		return img
	}
	step := s.N / size

	var bldgMask, dynMask []uint8
	if objects != nil && (opts.ShowBuildings || opts.ShowUnits || opts.ShowResources) {
		bldgMask = make([]uint8, size*size)
		dynMask = make([]uint8, size*size)
		stamp := func(dst []uint8, cx, cy int, mask uint8) {
			mx := ((cy%s.N + s.N) % s.N) * size / s.N
			my := ((cx%s.N + s.N) % s.N) * size / s.N
			for dy := -1; dy <= 1; dy++ {
				py := (my + dy + size) % size
				for dx := -1; dx <= 1; dx++ {
					if dx*dx+dy*dy > 1 {
						continue
					}
					px := (mx + dx + size) % size
					dst[py*size+px] |= mask
				}
			}
		}
		for i := range s.Entities {
			e := &s.Entities[i]
			if !e.Active || !e.HasArt {
				continue
			}
			switch e.Kind {
			case 0:
				if !opts.ShowUnits {
					continue
				}
			case 1:
				if !opts.ShowBuildings {
					continue
				}
			case 2:
				if !opts.ShowResources {
					continue
				}
			default:
				continue
			}
			obj, ok := objects.At(e.Layer, e.Slot)
			if !ok {
				continue
			}
			var mask uint8
			switch obj.Layer {
			case 0:
				mask = 0x04
			case 1:
				mask = 0x08
			case 2:
				mask = 0x10
			case 6:
				switch obj.Class {
				case 8:
					mask = 0x20
				case 13:
					mask = 0x40
				case 7, 9:
					mask = 0x60
				}
			}
			if mask == 0 {
				continue
			}
			if e.Kind == 1 {
				stamp(bldgMask, e.X, e.Y, mask)
			} else if !opts.Fog || s.FogCell(e.X, e.Y, opts.FogView).FogVisible() {
				// The cross may spill into nearby visible pixels; its anchor
				// must be visible before a moving object contributes a marker.
				stamp(dynMask, e.X, e.Y, mask)
			}
		}
	}

	var cityFaction map[uint8]int
	if opts.ShowTerritory && len(s.Territory.Regions) > 0 {
		cityFaction = make(map[uint8]int, len(s.Territory.Regions))
		for i := range s.Territory.Regions {
			rg := &s.Territory.Regions[i]
			if rg.Faction < 3 {
				cityFaction[uint8(rg.ID)] = int(rg.Faction)
			}
		}
	}
	halfN := s.N / 2
	hasTerrMap := len(cityFaction) > 0 && halfN > 0 && len(s.Territory.Map) == halfN*halfN

	// The original stores the surface as buffer[cellX*size + cellY], i.e. the
	// displayed row is cell x and the column is cell y. Keep that transpose so
	// camera movement and terrain orientation match the original minimap.
	for py := 0; py < size; py++ {
		x0 := s.N * py / size
		for px := 0; px < size; px++ {
			y0 := s.N * px / size
			var sums [3]uint32
			count := uint32(0)
			for y := y0; y <= y0+step; y++ {
				for x := x0; x <= x0+step; x++ {
					cell := s.At(x, y)
					index := cell.TileIndex()
					if index < 0 || index >= len(base.avg) {
						continue
					}
					factor := uint32(256)
					if opts.Fog {
						if opts.FogView != nil {
							cell.Fog = opts.FogView(x, y)
						}
						switch {
						case cell.FogVisible():
						case cell.FogExplored():
							factor = 128
						default:
							factor = 0
						}
					}
					sums[0] += base.avg[index][0] * factor / 256
					sums[1] += base.avg[index][1] * factor / 256
					sums[2] += base.avg[index][2] * factor / 256
					count++
				}
			}
			if count == 0 {
				continue
			}
			diff := int(s.At(x0, y0).Height) - int(s.At(x0+1, y0-1).Height)
			shade := diff*8 + 192
			if shade < 128 {
				shade = 128
			} else if shade > 239 {
				shade = 239
			}
			pr := uint8(uint64(sums[0]/count) * uint64(shade) / 192)
			pg := uint8(uint64(sums[1]/count) * uint64(shade) / 192)
			pb := uint8(uint64(sums[2]/count) * uint64(shade) / 192)

			if bldgMask != nil {
				c0 := s.FogCell(x0, y0, opts.FogView)
				vis := !opts.Fog || c0.FogVisible()
				exp := !opts.Fog || c0.FogExplored()
				pidx := py*size + px
				bm := bldgMask[pidx]
				dm := dynMask[pidx]
				m := bm
				if vis {
					m |= dm
				}
				switch {
				case vis && m&0x1C != 0:
					fc := factionMarkerColor(m)
					pr, pg, pb = fc.R, fc.G, fc.B
				case !vis && exp && bm&0x1C != 0:
					fc := factionMarkerColor(bm)
					pr, pg, pb = fc.R>>1, fc.G>>1, fc.B>>1
				case vis && dm&0x60 != 0:
					rc := minimapResourceColor[(dm&0x60)>>5]
					pr = uint8((uint16(pr) + uint16(rc.R)) >> 1)
					pg = uint8((uint16(pg) + uint16(rc.G)) >> 1)
					pb = uint8((uint16(pb) + uint16(rc.B)) >> 1)
				case vis && hasTerrMap && m&0x1C == 0:
					tid := s.Territory.Map[(y0>>1)*halfN+(x0>>1)]
					if tid != assets.MapUnclaimed {
						if f, ok := cityFaction[tid]; ok {
							fc := minimapFactionColor[f]
							pr = uint8((uint16(pr) + uint16(fc.R)) >> 1)
							pg = uint8((uint16(pg) + uint16(fc.G)) >> 1)
							pb = uint8((uint16(pb) + uint16(fc.B)) >> 1)
						}
					}
				}
			} else if hasTerrMap {
				c0 := s.FogCell(x0, y0, opts.FogView)
				if !opts.Fog || c0.FogVisible() {
					tid := s.Territory.Map[(y0>>1)*halfN+(x0>>1)]
					if tid != assets.MapUnclaimed {
						if f, ok := cityFaction[tid]; ok {
							fc := minimapFactionColor[f]
							pr = uint8((uint16(pr) + uint16(fc.R)) >> 1)
							pg = uint8((uint16(pg) + uint16(fc.G)) >> 1)
							pb = uint8((uint16(pb) + uint16(fc.B)) >> 1)
						}
					}
				}
			}

			i := img.PixOffset(px, py)
			img.Pix[i] = pr
			img.Pix[i+1] = pg
			img.Pix[i+2] = pb
			img.Pix[i+3] = 0xFF
		}
	}
	return img
}

func factionMarkerColor(mask uint8) color.RGBA {
	switch {
	case mask&0x04 != 0:
		return minimapFactionColor[0]
	case mask&0x08 != 0:
		return minimapFactionColor[1]
	default:
		return minimapFactionColor[2]
	}
}

// MinimapCellAt converts a logical screen coordinate inside the minimap box to
// the corresponding map cell (using BuildMinimap's transposed axes).
func MinimapCellAt(s *assets.Savegame, screenX, screenY int) (cx, cy int, ok bool) {
	if s == nil || s.N <= 0 {
		return 0, 0, false
	}
	px := screenX - MinimapX
	py := screenY - MinimapY
	if px < 0 || py < 0 || px >= MinimapSize || py >= MinimapSize {
		return 0, 0, false
	}
	return (py * s.N) / MinimapSize, (px * s.N) / MinimapSize, true
}

// MinimapToggleRects returns the screen rectangles of the four minimap overlay
// toggles (GEBAEUDE, EINHEITEN, HAENDLER, STADTGEBIETE).
func MinimapToggleRects() [4]image.Rectangle {
	const size = 20
	ys := [4]int{54, 82, 109, 137}
	var out [4]image.Rectangle
	for i, y := range ys {
		out[i] = image.Rect(PanelX+166, y, PanelX+166+size, y+size)
	}
	return out
}

// MinimapToggleAt returns the toggle index 0..3 under (x, y), or -1.
func MinimapToggleAt(x, y int) int {
	pt := image.Pt(x, y)
	for i, rc := range MinimapToggleRects() {
		if pt.In(rc) {
			return i
		}
	}
	return -1
}

// Zoom slider geometry ((54, 165)..(161, 195), range 16..64).
const (
	zoomSliderX0     = 54
	zoomSliderY0     = 165
	zoomSliderX1     = 161
	zoomMin          = 16
	zoomMax          = 64
	zoomSliderTravel = (zoomSliderX1 - sliderKnobW) - zoomSliderX0 + 1 // 87
)

// ZoomKnobPos returns the panel-local x position of the zoom RING knob.
func ZoomKnobPos(zoom float64) int {
	s := int(math.Round(zoom * zoomMax))
	if s < zoomMin {
		s = zoomMin
	} else if s > zoomMax {
		s = zoomMax
	}
	return zoomSliderTravel * (s - zoomMin) / (zoomMax - zoomMin)
}

// ZoomKnobRect returns the screen rectangle of the right-panel zoom RING knob.
func ZoomKnobRect(zoom float64) image.Rectangle {
	x := PanelX + zoomSliderX0 + ZoomKnobPos(zoom)
	return image.Rect(x, zoomSliderY0, x+sliderKnobW, zoomSliderY0+sliderKnobW)
}

// ZoomSlider tracks an active drag on the right-panel zoom slider.
type ZoomSlider struct {
	dragging bool
	dragP0   int
	dragX0   int
}

// Dragging reports whether the zoom knob is being dragged.
func (z ZoomSlider) Dragging() bool { return z.dragging }

// Start begins dragging the zoom knob from its current zoom value.
func (z *ZoomSlider) Start(zoom float64, mouseX int) {
	z.dragging = true
	z.dragP0 = ZoomKnobPos(zoom)
	z.dragX0 = mouseX
}

// DragTo returns the snapped original zoom scale S/64 for mouseX.
func (z *ZoomSlider) DragTo(mouseX int) (float64, bool) {
	if !z.dragging {
		return 0, false
	}
	p := min(max(z.dragP0+mouseX-z.dragX0, 0), zoomSliderTravel)
	s := zoomMin + (zoomSliderTravel/2+(zoomMax-zoomMin)*p)/zoomSliderTravel
	return float64(s) / float64(zoomMax), true
}

// End stops dragging the zoom knob.
func (z *ZoomSlider) End() { z.dragging = false }

// MinimapViewport returns the four minimap-space corners of the viewport
// diamond, in top/right/bottom/left order. The original sizes the diamond from
// the horizontal viewport extent only (its +0x30 half-size is
// viewW/(2*TileStepX*zoom) scaled to the surface, plus the 2-pixel border), so
// the marker is a perfect square even though the screen viewport is not. The
// camera cell is shifted by (height-128)/44 rows first.
func MinimapViewport(s *assets.Savegame, camX, camY, zoom float64,
	viewW, viewH, size int) [4]image.Point {
	var out [4]image.Point
	if s == nil || s.N <= 0 || zoom <= 0 || viewW <= 0 || viewH <= 0 || size <= 0 {
		return out
	}
	cx, cy := gfx.WorldToCell(camX, camY)
	shift := float64(int(s.At(cx, cy).Height)-128) / 44
	scale := float64(size) / float64(s.N)
	half := float64(viewW)/(2*zoom*float64(gfx.TileStepX))*scale + 2
	// Same transpose as BuildMinimap: displayed x is cell y, displayed y is x.
	mx := (float64(cy) + shift) * scale
	my := (float64(cx) + shift) * scale
	out[0] = image.Pt(int(math.Round(mx)), int(math.Round(my-half)))
	out[1] = image.Pt(int(math.Round(mx+half)), int(math.Round(my)))
	out[2] = image.Pt(int(math.Round(mx)), int(math.Round(my+half)))
	out[3] = image.Pt(int(math.Round(mx-half)), int(math.Round(my)))
	return out
}
