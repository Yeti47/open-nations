package main

import (
	"image"
	"log"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/gfx"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

// assignGroup saves the current selection into control group idx (0..9) when
// it holds local non-Criminal units (bucket 0) or local buildings (bucket 3),
// matching the original.
func (g *game) assignGroup(idx int) bool {
	if idx < 0 || idx >= len(g.groups) || len(g.selection) == 0 {
		return false
	}
	bucket, _, ok := g.selectionBucket(g.selection[0])
	if !ok || (bucket != 0 && bucket != 3) {
		return false
	}
	ids := make([]uint16, 0, len(g.selection))
	for _, e := range g.selection {
		if b, _, ok := g.selectionBucket(e); ok && b == bucket {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		return false
	}
	g.groups[idx] = ids
	g.groupBucket[idx] = bucket
	return true
}

// recallGroup selects control group idx (0..9) and centres the camera on the
// first entity when idx was already the last recalled group.
func (g *game) recallGroup(idx int) bool {
	if idx < 0 || idx >= len(g.groups) || g.save == nil {
		return false
	}
	wantBucket := g.groupBucket[idx]
	if wantBucket != 0 && wantBucket != 3 {
		wantBucket = 0
	}
	kept := make([]uint16, 0, len(g.groups[idx]))
	entities := make([]assets.Entity, 0, len(g.groups[idx]))
	for _, id := range g.groups[idx] {
		e, ok := g.save.EntityByID(id)
		if !ok || !e.Active {
			continue
		}
		if b, _, ok := g.selectionBucket(e); ok && b == wantBucket {
			kept = append(kept, id)
			entities = append(entities, e)
		}
	}
	g.groups[idx] = kept
	if len(entities) == 0 {
		return false
	}
	wasSame := g.lastGroup == idx+1
	g.setSelection(entities)
	g.lastGroup = idx + 1
	if wasSame {
		g.camX, g.camY = gfx.TileCenter(entities[0].X, entities[0].Y)
	}
	return true
}

func (g *game) handleGroupKeys() {
	_, ctrl := shiftOrCtrl()
	for i := 0; i < len(g.groups); i++ {
		if inpututil.IsKeyJustPressed(ebiten.KeyDigit0 + ebiten.Key(i)) {
			if ctrl {
				if g.assignGroup(i) {
					g.audio.effect(groupAssignSound)
				}
			} else if g.recallGroup(i) {
				g.audio.effect(groupRecallSound)
			}
		}
	}
}

// removeFromGroups removes id from all 10 control groups and the active
// selection.
func (g *game) removeFromGroups(id uint16) {
	for i := range g.groups {
		if len(g.groups[i]) == 0 {
			continue
		}
		kept := g.groups[i][:0]
		for _, gid := range g.groups[i] {
			if gid != id {
				kept = append(kept, gid)
			}
		}
		g.groups[i] = kept
	}
	if len(g.selection) == 0 {
		return
	}
	keptSel := make([]assets.Entity, 0, len(g.selection))
	removed := false
	for _, e := range g.selection {
		if e.ID == id {
			removed = true
			continue
		}
		keptSel = append(keptSel, e)
	}
	if removed {
		g.setSelection(keptSel)
	}
}

// restoreControlGroups loads saved control groups 0..9 from
// Raw.Selection.
func (g *game) restoreControlGroups() {
	if g.save == nil {
		return
	}
	for i := 0; i < len(g.groups); i++ {
		raw := g.save.Raw.Selection.Lists[i]
		if len(raw) == 0 {
			continue
		}
		var ids []uint16
		bucket := -1
		for _, rawID := range raw {
			e, ok := g.save.EntityByID(uint16(rawID))
			if !ok || !e.Active {
				continue
			}
			b, _, ok := g.selectionBucket(e)
			if !ok || (b != 0 && b != 3) {
				continue
			}
			if bucket < 0 {
				bucket = b
			}
			if b == bucket {
				ids = append(ids, e.ID)
			}
		}
		if len(ids) > 0 {
			g.groups[i] = ids
			g.groupBucket[i] = bucket
		}
	}
}

// syncSelectionToSave writes control groups 0..9 and the active selection
// bucket into Raw.Selection.
func (g *game) syncSelectionToSave() {
	if g.save == nil {
		return
	}
	var sel assets.SelectionLists
	for i := 0; i < len(g.groups); i++ {
		if len(g.groups[i]) == 0 {
			continue
		}
		list := make([]uint32, len(g.groups[i]))
		for k, id := range g.groups[i] {
			list[k] = uint32(id)
		}
		sel.Lists[i] = list
	}
	sel.Active = 10 //  default when no selection is active
	if len(g.selection) > 0 {
		// Map selectionBucket (0..5) to the original's list indices (10..15).
		bucketToSlot := [6]int{10, 12, 14, 11, 13, 15}
		if b, _, ok := g.selectionBucket(g.selection[0]); ok && b >= 0 && b < len(bucketToSlot) {
			slot := bucketToSlot[b]
			list := make([]uint32, len(g.selection))
			for i, e := range g.selection {
				list[i] = uint32(e.ID)
			}
			sel.Lists[slot] = list
			if g.lastGroup > 0 && g.lastGroup <= len(g.groups) {
				sel.Active = uint32(g.lastGroup - 1)
			} else {
				sel.Active = uint32(slot)
			}
		}
	}
	g.save.Raw.Selection = sel
}

// openRenameDialog opens the original's modal INPUT1 city-rename dialog.
func (g *game) openRenameDialog(buildingID uint16, cityName string) {
	if len(cityName) > sim.MaxCityNameLen {
		cityName = cityName[:sim.MaxCityNameLen]
	}
	g.rename = &ui.RenameDialog{Text: cityName}
	g.renameBuildingID = buildingID
	g.renamePressedOK = false
	g.leftDown = false
	g.rightDown = false
}

func (g *game) updateRenameInput() {
	if g.rename == nil {
		return
	}
	g.rename.OKHover = g.mouseIn && image.Pt(g.mouseX, g.mouseY).In(ui.RenameOKRect)
	g.runesBuf = ebiten.AppendInputChars(g.runesBuf[:0])
	g.rename.Text = appendTyped(g.rename.Text, g.runesBuf, sim.MaxCityNameLen)
	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) && len(g.rename.Text) > 0 {
		g.rename.Text = g.rename.Text[:len(g.rename.Text)-1]
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		g.rename = nil
		g.renamePressedOK = false
		return
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyKPEnter) {
		g.commitRename()
		return
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) && g.mouseIn {
		g.renamePressedOK = image.Pt(g.mouseX, g.mouseY).In(ui.RenameOKRect)
	}
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
		ok := g.renamePressedOK && g.mouseIn && image.Pt(g.mouseX, g.mouseY).In(ui.RenameOKRect)
		g.renamePressedOK = false
		if ok {
			g.commitRename()
		}
	}
}

func (g *game) commitRename() {
	if g.rename == nil {
		return
	}
	name := g.rename.Text
	id := g.renameBuildingID
	g.rename = nil
	g.renamePressedOK = false
	if g.sim != nil {
		ok := g.issue(sim.Command{Op: sim.CmdRename, IDs: []uint16{id}, Text: []byte(name)}) != 0
		log.Printf("ui: event 0x4B rename building %d -> %q: %v", id, name, ok)
	}
	g.buildBuildingInfo()
}
