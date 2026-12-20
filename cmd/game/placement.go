package main

import (
	"fmt"
	"log"

	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// Placement mode: a build entry starts the original; the original follows
// the cursor cell, a left release posts 0x17 (0x13 for the Town hall) and
// ends the mode, a right release only ends it.

const slotTownHall = 0x28

// placement is the placement mode's slot, hovered cell and map byte 0
// (blocked), with the ghost in both tints.
type placement struct {
	slot          int
	x, y          int
	hover         bool
	blocked       bool
	ghost, ghostX engine.SpriteAt
}

// refreshBuildItems feeds the building panel (per entry) from player
// +0x258.
func (g *game) refreshBuildItems() {
	g.buildItems, g.hasBuildStock = nil, false
	if g.odb == nil {
		return
	}
	var researchDone func(int32) bool
	var alreadyBuilt func(int) bool
	var stock *[5]uint32
	if ps, ok := g.save.PlayerByID(g.player); ok {
		if g.info != nil {
			researchDone = func(id int32) bool { return ps.ResearchDone(id, g.info) }
		}
		// The original feeds the build panel from player +0x258.
		if city, ok := g.save.PanelCity(ps); ok {
			// Unique per role, as the simulation counts it.
			alreadyBuilt = func(slot int) bool { return g.odb.AlreadyBuilt(city, slot) }
			g.buildStock = city.BuildingStock5()
			stock = &g.buildStock
			g.hasBuildStock = true
		}
	}
	g.buildItems = ui.BuildItems(g.odb.Objects(), g.player, researchDone, alreadyBuilt, stock)
}

// startPlacement: any earlier ghost is dropped, the ghost is set 1's
// animation record (MS0 plus its door and other layers at frame 0,
// composited by the original's draw), and the hover check starts over.
func (g *game) startPlacement(slot int) {
	g.place = nil
	g.patrolMode, g.patrolAdded = false, 0 // leaves waypoint mode
	if g.objectSprites == nil {
		return
	}
	s, ok := g.objectSprites.BuildingSprite(g.player, slot, 1, 0, true)
	if !ok {
		s, ok = g.objectSprites.Sprite(g.player, slot, 0, 0)
	}
	if !ok {
		return
	}
	pl := &placement{slot: slot}
	pl.ghost, pl.ghostX = ghostSprite(s, false), ghostSprite(s, true)
	g.place = pl
	g.updatePlacement()
}

// ghostSprite composites all set-1 layers at frame 0 and applies the
// original on a 5:6:5 surface: only the green channel's top five bits are
// kept, moved into red when the placement is blocked.
func ghostSprite(s engine.SpriteAt, blocked bool) engine.SpriteAt {
	s = compositeSpriteLayers(s)
	src := s.Pix
	if s.Frame >= 0 && s.Frame < len(s.Frames) {
		src = s.Frames[s.Frame]
	}
	pix := make([]byte, len(src))
	for i := 0; i+3 < len(src); i += 4 {
		g := src[i+1] & 0xF8
		if blocked {
			pix[i] = g
		} else {
			pix[i+1] = g
		}
		pix[i+3] = src[i+3]
	}
	s.Pix, s.Frames, s.Frame, s.Speed, s.Layers = pix, nil, 0, 0, nil
	s.HasEntity = false
	if s.Name != "" {
		s.Name += "#ghost"
		if blocked {
			s.Name += "X"
		}
	}
	return s
}

// compositeSpriteLayers folds a sprite and its Layers (each at its current
// frame, 0 for placement ghosts) into one tight NRGBA image over their union
// bounds, adjusting HotX/HotY when a layer extends left or above the base.
func compositeSpriteLayers(s engine.SpriteAt) engine.SpriteAt {
	if len(s.Layers) == 0 {
		return s
	}
	base := s.Pix
	if s.Frame >= 0 && s.Frame < len(s.Frames) {
		base = s.Frames[s.Frame]
	}
	minX, minY, maxX, maxY := 0, 0, s.W, s.H
	for _, l := range s.Layers {
		if len(l.Pix()) == 0 || l.W <= 0 || l.H <= 0 {
			continue
		}
		if l.DX < minX {
			minX = l.DX
		}
		if l.DY < minY {
			minY = l.DY
		}
		if l.DX+l.W > maxX {
			maxX = l.DX + l.W
		}
		if l.DY+l.H > maxY {
			maxY = l.DY + l.H
		}
	}
	w, h := maxX-minX, maxY-minY
	if w <= 0 || h <= 0 {
		return s
	}
	comp := make([]byte, w*h*4)
	blitOverNRGBA(comp, w, h, base, s.W, s.H, -minX, -minY)
	for _, l := range s.Layers {
		lp := l.Pix()
		if len(lp) == 0 || l.W <= 0 || l.H <= 0 {
			continue
		}
		blitOverNRGBA(comp, w, h, lp, l.W, l.H, l.DX-minX, l.DY-minY)
	}
	s.Pix, s.Frames, s.Frame, s.Speed, s.Layers = comp, nil, 0, 0, nil
	s.W, s.H = w, h
	if s.HasHot {
		s.HotX -= minX
		s.HotY -= minY
	}
	return s
}

// blitOverNRGBA composites src (sw*sh*4) over dst (dw*dh*4) at (ox, oy) using
// non-premultiplied source-over blending.
func blitOverNRGBA(dst []byte, dw, dh int, src []byte, sw, sh, ox, oy int) {
	if len(src) < sw*sh*4 {
		return
	}
	for sy := 0; sy < sh; sy++ {
		dy := oy + sy
		if dy < 0 || dy >= dh {
			continue
		}
		for sx := 0; sx < sw; sx++ {
			dx := ox + sx
			if dx < 0 || dx >= dw {
				continue
			}
			si := (sy*sw + sx) * 4
			sa := int(src[si+3])
			if sa == 0 {
				continue
			}
			di := (dy*dw + dx) * 4
			da := int(dst[di+3])
			if sa == 255 || da == 0 {
				copy(dst[di:di+4], src[si:si+4])
				continue
			}
			inv := 255 - sa
			oa := sa + da*inv/255
			if oa == 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				dst[di+c] = byte((int(src[si+c])*sa + int(dst[di+c])*da*inv/255) / oa)
			}
			dst[di+3] = byte(oa)
		}
	}
}

// updatePlacement: the cursor cell, its placement check, and the
// switch to another own city whose territory holds the cell (event
// 0x0D).
func (g *game) updatePlacement() {
	pl := g.place
	if pl == nil {
		return
	}
	pl.hover = false
	if !g.mouseIn || g.mouseX >= g.layout.MapWidth() {
		return
	}
	x, y, ok := ui.ScreenCell(g.save, g.mouseX, g.mouseY, g.camX, g.camY, g.zoom, g.layout.MapWidth(), g.layout.Height())
	if !ok || g.sim == nil {
		return
	}
	pl.x, pl.y, pl.hover = x, y, true
	pl.blocked = g.sim.PlacementBlocked(g.player, pl.slot, x, y)
	if id, faction, ok := g.sim.TerritoryCity(x, y); ok && int(faction) == g.player {
		if ps, ok := g.save.PlayerByID(g.player); ok && ps.ActiveCityID != id {
			g.issue(sim.Command{Op: sim.CmdActiveCity, Args: []int32{id}})
			g.refreshBuildItems()
		}
	}
}

// releasePlacement is the left release in placement mode: a clear cell posts
// 0x17 (slot, x, y) or, for the Town hall, 0x13 (x, y, 1) for the first
// selected unit; either way the mode ends. A blocked cell keeps it.
func (g *game) releasePlacement() {
	pl := g.place
	g.updatePlacement()
	if pl == nil || !pl.hover || pl.blocked || g.sim == nil {
		return
	}
	g.place = nil
	if pl.slot == slotTownHall {
		ok := len(g.selection) != 0 && g.issue(sim.Command{Op: sim.CmdFoundCity, IDs: []uint16{g.selection[0].ID}, Args: []int32{int32(pl.x), int32(pl.y)}}) != 0
		g.notice = fmt.Sprintf("event 0x13 at (%d,%d): founded=%t", pl.x, pl.y, ok)
		log.Printf("ui: event 0x13 cell=(%d,%d) founded=%t", pl.x, pl.y, ok)
	} else {
		r := g.issue(sim.Command{Op: sim.CmdPlace, Args: []int32{int32(pl.slot), int32(pl.x), int32(pl.y)}})
		id, ok := uint16(r), r >= 0
		g.notice = fmt.Sprintf("event 0x17 slot %d at (%d,%d): site=%d placed=%t", pl.slot, pl.x, pl.y, id, ok)
		log.Printf("ui: event 0x17 slot=%d cell=(%d,%d) site=%d placed=%t", pl.slot, pl.x, pl.y, id, ok)
	}
	g.refreshBuildItems()
}

// cancelPlacement is the right release in placement mode.
func (g *game) cancelPlacement() {
	g.place = nil
}

// placementGhost is the ghost to draw over the map, if any (draws after
// the map at the hovered cell's anchor).
func (g *game) placementGhost() (engine.SpriteAt, bool) {
	pl := g.place
	if pl == nil || !pl.hover {
		return engine.SpriteAt{}, false
	}
	s := pl.ghost
	if pl.blocked {
		s = pl.ghostX
	}
	s.TX, s.TY = pl.x, pl.y
	return s, true
}
