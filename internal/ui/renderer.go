package ui

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/colorm"
	"github.com/hajimehoshi/ebiten/v2/vector"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/engine"
	"github.com/Yeti47/open-nations/internal/i18n"
)

var white = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}

// Renderer draws the original-resolution interface using the faction's own
// archive and the shipped bitmap fonts.
type Renderer struct {
	sprites       *SpriteArchive
	menuSprites   *SpriteArchive
	interfaceOD   *assets.DVOD
	labels        *assets.TextTable
	title         *FontRenderer
	medium        *FontRenderer // dv14pt
	small         *FontRenderer
	large         *FontRenderer // dv18pt
	gold          *FontRenderer // dv10pta
	caret         caretClock    // The original blink clock
	icons         map[string]*ebiten.Image
	minimapMarker *ebiten.Image
	compactPanel  *ebiten.Image
	// info is the local faction's DV.idb ([ ]): the research panels read
	// names and descriptions from it. Nil if absent.
	info *assets.InfoTable
	// lang is the install's text language, fixed from the original DV.tdb
	// at construction: a content pack may override label 75, the probe.
	lang string
}

// SetText replaces the renderer's DV.tdb and faction DV.idb with a content
// pack set's merged tables; nil keeps the current one. The text language
// stays the install's.
func (r *Renderer) SetText(labels *assets.TextTable, info *assets.InfoTable) {
	if r == nil {
		return
	}
	if labels != nil {
		r.labels = labels
	}
	if info != nil {
		r.info = info
	}
}

// View is the UI state consumed by Renderer.Draw. Gameplay state remains in
// cmd/game; this type contains only panel presentation and decoded lookups.
type View struct {
	Layout         Layout
	Minimap        *ebiten.Image
	MinimapCamX    float64
	MinimapCamY    float64
	MinimapZoom    float64
	MinimapToggles [4]bool
	Save           *assets.Savegame
	Menu           []MenuEntry
	Panel          PanelID
	Selection      []assets.Entity
	Objects        ObjectLookup
	ObjectSprites  *engine.ObjectSprites
	BuildItems     []BuildItem
	ListRow        int // list panel +0x2C: the original row offset (ListGrid)
	Gold           GoldView
	BuildStock     [5]uint32
	HasBuildStock  bool
	CityStats      *CityStats
	Depot          *Depot
	Residents      *Residents
	Motivation     *Motivation
	Training       *Training
	Production     *Production
	Overview       *BuildingOverview
	Diplomacy      *Diplomacy
	// DiplomacyTab is the selected diplomacy tab.
	DiplomacyTab int
	// Market is the open sale/purchase panel's event and MarketView its
	// state.
	Market       *Market
	MarketView   *MarketView
	UnitInfo     *UnitInfo
	GroupInfo    *GroupInfo
	BuildingInfo *BuildingInfo
	Research     *ResearchView
	History      *HistoryView
	// TradeRoute is the open trade-route panel's state (panel 13).
	TradeRoute *TradeRouteView
	// ListHover is the hovered list row (-1 for none) and ListHoverList
	// which of the panel's lists it is in (0 for single-list panels).
	ListHover     int
	ListHoverList int
	// CityList is the side panel's city listbox and CityHover its hovered
	// row (-1 for none; citylist.go).
	CityList  *CityList
	CityHover int
	// Faction is the local faction/object layer.
	Faction       int
	InfoCurrent   int
	InfoMaximum   int
	InfoHasValues bool
	Notice        string
	// Messages are the shown advisor lines (MessageLog.Lines).
	Messages []string
	// ChatLine is the open chat line of a network game: the prompt
	// (DV.tdb 201/244/245/246) and the typed text, "" when closed.
	ChatLine string
	// EndText is event 0x3C's message (mission won or lost), drawn as a
	// box over the map.
	EndText string
	// Rename is the original's modal city-rename INPUT1 dialog.
	Rename         *RenameDialog
	HoverCommand   int
	HoverBuildItem int
	Tooltip        string
}

func NewRenderer(dataDir, faction string) (*Renderer, error) {
	base := filepath.Join(dataDir, faction)
	sprites, err := LoadSpriteArchive(filepath.Join(base, "interface.gd"))
	if err != nil {
		return nil, err
	}
	od, err := assets.LoadDVOD(filepath.Join(base, "interface.OD"))
	if err != nil {
		return nil, err
	}
	labels, err := assets.LoadTextTable(filepath.Join(dataDir, "DV.tdb"))
	if err != nil {
		return nil, err
	}
	titleFont, err := assets.LoadFont(filepath.Join(dataDir, "dv10pt.dvf"))
	if err != nil {
		return nil, err
	}
	smallFont, err := assets.LoadFont(filepath.Join(dataDir, "dv7pts2.dvf"))
	if err != nil {
		return nil, err
	}
	largeFont, err := assets.LoadFont(filepath.Join(dataDir, "dv18pt.dvf"))
	if err != nil {
		return nil, err
	}
	var mediumRenderer *FontRenderer
	if mf, merr := assets.LoadFont(filepath.Join(dataDir, "dv14pt.dvf")); merr == nil {
		mediumRenderer = NewFontRenderer(mf)
	}
	// The gold counter's font (dv10pta, fixed advance 7).
	var goldRenderer *FontRenderer
	if gf, gerr := assets.LoadFont(filepath.Join(dataDir, "dv10pta.dvf")); gerr == nil {
		goldRenderer = NewFontRenderer(gf)
		goldRenderer.Fixed = 7
	}
	var menuSprites *SpriteArchive
	menuPath := assets.ResolvePath(filepath.Join(dataDir, "mainmenu.gd"))
	if _, serr := os.Stat(menuPath); serr == nil {
		ms, merr := LoadSpriteArchive(menuPath)
		if merr != nil {
			return nil, merr
		}
		menuSprites = ms
	}
	info, err := assets.LoadInfoTable(filepath.Join(base, "DV.idb"))
	if err != nil {
		info = nil
	}
	// dv7pts2 is the one font the original retunes: tracking +0x08
	// = 0, space width +0x0C = 4.
	small := NewFontRenderer(smallFont)
	small.Tracking, small.SpaceWidth = 0, 4
	return &Renderer{sprites: sprites, menuSprites: menuSprites, interfaceOD: od, labels: labels,
		title: NewFontRenderer(titleFont), medium: mediumRenderer, small: small,
		large: NewFontRenderer(largeFont), gold: goldRenderer,
		icons: make(map[string]*ebiten.Image), info: info, lang: assets.TextLanguage(labels)}, nil
}

// drawMinimapViewport draws the original's camera outline: the visible map
// region projected into the 152x152 minimap, with toroidal copies at the seam.
func (r *Renderer) drawMinimapViewport(dst *ebiten.Image, v View) {
	if v.Save == nil || v.MinimapZoom <= 0 {
		return
	}
	pts := MinimapViewport(v.Save, v.MinimapCamX, v.MinimapCamY, v.MinimapZoom,
		v.Layout.MapWidth(), v.Layout.Height(), MinimapSize)
	if r.minimapMarker == nil {
		r.minimapMarker = ebiten.NewImage(MinimapSize, MinimapSize)
	}
	m := r.minimapMarker
	m.Fill(color.RGBA{})
	c := color.RGBA{R: 235, G: 235, B: 235, A: 255}
	for _, ox := range []int{-MinimapSize, 0, MinimapSize} {
		for _, oy := range []int{-MinimapSize, 0, MinimapSize} {
			minX, minY := pts[0].X+ox, pts[0].Y+oy
			maxX, maxY := minX, minY
			for _, p := range pts[1:] {
				x, y := p.X+ox, p.Y+oy
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
			if maxX < 0 || maxY < 0 || minX >= MinimapSize || minY >= MinimapSize {
				continue
			}
			for i := 0; i < 4; i++ {
				j := (i + 1) % 4
				vector.StrokeLine(m,
					float32(pts[i].X+ox), float32(pts[i].Y+oy),
					float32(pts[j].X+ox), float32(pts[j].Y+oy),
					1, c, false)
			}
		}
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(MinimapX, MinimapY)
	dst.DrawImage(m, op)
}

// TextLang is the language of the renderer's DV.tdb for the port's own
// strings (internal/i18n), English when it is not recognised.
func (r *Renderer) TextLang() string {
	if r != nil && r.lang != "" {
		return r.lang
	}
	if r != nil && r.labels != nil {
		if l := assets.TextLanguage(r.labels); l != "" {
			return l
		}
	}
	return i18n.Fallback
}

// Label returns DV.tdb text id, or fallback when it is missing.
func (r *Renderer) Label(id uint32, fallback string) string { return r.label(id, fallback) }

func (r *Renderer) label(id uint32, fallback string) string {
	if r != nil && r.labels != nil {
		if s, ok := r.labels.Text(id); ok {
			return s
		}
	}
	return fallback
}

// widgetTint is the button draw's flag tint (context +0x60(1, 1,
// colour)): the picture blended 50 % with the colour, nothing drawn
// behind it. Measured on two captures of the original (2026-12-13,
// Pimmons and Amazons training lists): disabled items have every channel
// at 0.50-0.54x, unaffordable ones 0.50x plus about 64 in red.
type widgetTint uint8

const (
	tintNone     widgetTint = iota
	tintDisabled            // flags 0x28 / 0x20: colour 0
	tintShort               // flag 0x10: colour 0x80, COLORREF red
)

func tintOf(dim bool) widgetTint {
	if dim {
		return tintDisabled
	}
	return tintNone
}

// drawTinted draws img with op's geometry under tint t.
func drawTinted(dst, img *ebiten.Image, op *ebiten.DrawImageOptions, t widgetTint) {
	if t == tintNone {
		dst.DrawImage(img, op)
		return
	}
	colorm.DrawImage(dst, img, tintMatrix(t), &colorm.DrawImageOptions{GeoM: op.GeoM, Filter: op.Filter})
}

// tintMatrix is (src + colour) / 2 for the tint's flag colour.
func tintMatrix(t widgetTint) colorm.ColorM {
	var cm colorm.ColorM
	if t == tintNone {
		return cm
	}
	cm.Scale(0.5, 0.5, 0.5, 1)
	if t == tintShort {
		c := colorRef(0x80)
		cm.Translate(float64(c.R)/2/255, float64(c.G)/2/255, float64(c.B)/2/255, 0)
	}
	return cm
}

func (r *Renderer) sprite(dst *ebiten.Image, name string, x, y int, dim bool) {
	r.spriteTint(dst, name, x, y, tintOf(dim))
}

func (r *Renderer) spriteTint(dst *ebiten.Image, name string, x, y int, t widgetTint) {
	img := r.sprites.Image(name, 0)
	if img == nil {
		return
	}
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Translate(float64(x), float64(y))
	drawTinted(dst, img, op, t)
}

// Draw renders the static root, context command strip, active detail panel and
// optional port-only command notice. Map rendering is deliberately left to gfx.
func (r *Renderer) Draw(dst *ebiten.Image, v View) {
	panel := dst
	if v.Layout.OffsetPanel() {
		// Keep the widgets' established coordinates while moving the whole
		// fixed-width panel to the right edge of the client.
		pr := image.Rect(PanelX, 0, LogicalWidth, v.Layout.PanelHeight())
		if r.compactPanel == nil || r.compactPanel.Bounds() != pr {
			if r.compactPanel != nil {
				r.compactPanel.Deallocate()
			}
			r.compactPanel = ebiten.NewImageWithOptions(pr, nil)
		}
		panel = r.compactPanel
		panel.Clear()
	}
	r.drawPanel(panel, v)
	if v.Layout.Wide() {
		// The wide view's frame is transparent over the map, which is
		// drawn underneath at window resolution; the panel column is
		// black, also below the 768-row panel art.
		dst.SubImage(image.Rect(v.Layout.MapWidth(), 0, v.Layout.Width(), v.Layout.Height())).(*ebiten.Image).Fill(color.Black) // [enhancement] wide_view
	}
	if v.Layout.OffsetPanel() {
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(float64(v.Layout.MapWidth()), 0)
		dst.DrawImage(panel, op)
	}
	// the message list over the map.
	for k, line := range v.Messages {
		r.small.Draw(dst, line, MessageX, MessageY0+MessageStep*k, white)
	}
	// The original with: the chat line, prompt + text, at (0, height -
	// 20) over the map.
	if v.ChatLine != "" {
		r.small.Draw(dst, v.ChatLine, 0, v.Layout.Height()-20, white)
	}
	if v.EndText != "" {
		r.drawEndBox(dst, v.EndText, v.Layout)
	}
	if v.Rename != nil {
		r.drawRenameDialog(dst, *v.Rename)
	}
	if v.Notice != "" {
		r.small.Draw(dst, v.Notice, 9, v.Layout.Height()-19, color.RGBA{A: 0xFF})
		r.small.Draw(dst, v.Notice, 8, v.Layout.Height()-20, white)
	}
	if v.Tooltip != "" {
		r.drawTooltip(dst, v.Tooltip, v.Layout)
	}
}

func (r *Renderer) drawPanel(dst *ebiten.Image, v View) {
	background := "INTERFACE1024"
	if v.Layout.compact {
		background = "INTERFACE800"
	}
	r.sprite(dst, background, PanelX, 0, false)
	r.drawGold(dst, v.Gold)
	if v.Minimap != nil {
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(MinimapX, MinimapY)
		dst.DrawImage(v.Minimap, op)
		r.drawMinimapViewport(dst, v)
	}
	for i, tab := range []struct {
		name string
		x, y int
	}{
		{"GEBAEUDE", 166, 54}, {"EINHEITEN", 166, 82}, {"HAENDLER", 166, 109},
		{"STADTGEBIETE", 166, 137},
	} {
		r.sprite(dst, tab.name, PanelX+tab.x, tab.y, !v.MinimapToggles[i])
	}
	r.sprite(dst, "OPTIONEN", PanelX+11, 162, false)
	r.drawCityList(dst, v.CityList, v.CityHover)
	if v.MinimapZoom > 0 {
		r.sprite(dst, "RING", PanelX+zoomSliderX0+ZoomKnobPos(v.MinimapZoom), zoomSliderY0, false)
	}
	for i, entry := range v.Menu {
		r.sprite(dst, entry.Sprite, CommandStripX+i*CommandStride, CommandStripY, !entry.Enabled)
	}

	switch v.Panel {
	case PanelBuild:
		r.drawBuild(dst, v)
	case PanelCityStats:
		if v.CityStats != nil {
			r.drawCityStats(dst, *v.CityStats)
		}
	case PanelResources:
		if v.Depot != nil {
			r.drawDepot(dst, *v.Depot, v.Objects, v.Faction)
		}
	case PanelResidents:
		if v.Residents != nil {
			r.drawResidents(dst, *v.Residents, v)
		}
	case PanelMotivation:
		if v.Motivation != nil {
			r.drawMotivation(dst, *v.Motivation, v)
		}
	case PanelTraining:
		if v.Training != nil {
			r.drawTraining(dst, *v.Training, v)
		}
	case PanelBuildingOverview:
		if v.Overview != nil {
			r.drawOverview(dst, *v.Overview, v)
		}
	case PanelProduction:
		if v.Production != nil {
			r.drawProduction(dst, *v.Production, v)
		}
	case PanelDiplomacy:
		if v.Diplomacy != nil {
			r.drawDiplomacy(dst, *v.Diplomacy, v)
		}
	case PanelSell, PanelBuy:
		if v.Market != nil && v.MarketView != nil {
			r.drawMarket(dst, *v.Market, *v.MarketView, v)
		}
	case PanelTrade:
		if v.TradeRoute != nil {
			r.drawTradeRoute(dst, v.TradeRoute, v.ListHoverList, v.ListHover)
		}
	case PanelResearch:
		if v.Research != nil {
			r.drawResearch(dst, v.Research, v.ListHover)
		}
	case PanelHistory:
		if v.History != nil {
			r.drawHistory(dst, v.History, v.ListHover)
		}
	case PanelUnitInfo:
		if v.UnitInfo != nil {
			r.drawUnitInfo(dst, *v.UnitInfo, v)
		} else if len(v.Selection) != 0 {
			r.drawInfo(dst, v)
		}
	case PanelGroupInfo:
		if v.GroupInfo != nil {
			r.drawGroupInfo(dst, *v.GroupInfo, v)
		}
	case PanelObjectInfo:
		if len(v.Selection) != 0 {
			r.drawInfo(dst, v)
		}
	case PanelBuildingInfo:
		if v.BuildingInfo != nil {
			r.drawBuildingInfo(dst, *v.BuildingInfo, v)
		} else if len(v.Selection) != 0 {
			r.drawInfo(dst, v)
		}
	}
}

func (r *Renderer) panelTitle(dst *ebiten.Image, sprite string, labelID uint32, fallback string) {
	r.sprite(dst, sprite, DetailX+2, DetailY, false)
	r.title.Draw(dst, r.label(labelID, fallback), DetailX+35, DetailY+10, white)
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+30, false)
}

// BubbleLayer is interface.od layer 0: the 15x15 BUBBLE\MI\... resource icons
// the build panel (header costs) and the training panel (costs material line)
// draw; ResourceLayer 6 holds the 30x30 RS\MI\... icons of the market and
// info panels.
const BubbleLayer = 0

// bubble is the layer-0 icon name of a resource.
func (r *Renderer) bubble(resource int) string {
	if r == nil || r.interfaceOD == nil {
		return ""
	}
	name, _ := r.interfaceOD.Name(BubbleLayer, uint32(resource))
	return name
}

func (r *Renderer) drawBuild(dst *ebiten.Image, v View) {
	r.panelTitle(dst, "GEBAEUDEBAUEN", 1, "Buildings")
	for i := 0; i < 3; i++ {
		x := DetailX + 25 + i*50
		r.sprite(dst, r.bubble(i+1), x, DetailY+35, false)
		val := "-"
		if v.HasBuildStock {
			val = fmt.Sprintf("%d", v.BuildStock[i+1])
		}
		r.small.DrawBox(dst, val, x+15, DetailY+35, x+40, DetailY+50, AlignLeft, AlignTop, white)
	}
	grid := v.Layout.BuildGrid()
	start, end := grid.Window(v.ListRow, len(v.BuildItems))
	for index := start; index < end; index++ {
		local := index - start
		x := BuildOriginX + (local%BuildColumns)*BuildStrideX
		y := BuildOriginY + (local/BuildColumns)*BuildStrideY
		item := v.BuildItems[index]
		// statuses 2/4 disable the item, 3 tints it, and so is every
		// cost icon the city's stock (event +0x5A) does not cover.
		t := tintNone
		switch item.Status {
		case StatusResearch, StatusAlreadyBuilt:
			t = tintDisabled
		case StatusResources:
			t = tintShort
		}
		r.iconTint(dst, v, v.Faction, item.Object.Slot, x, y, t)
		if item.Status == StatusResearch {
			continue // no cost lines while status == 2
		}
		costLine := 0
		for resource := 0; resource < 5; resource++ {
			cost := item.Object.Costs[resource]
			if cost == 0 {
				continue
			}
			cy := y + costLine*15
			short := tintNone
			if v.HasBuildStock && v.BuildStock[resource] < cost ||
				!v.HasBuildStock && item.Status == StatusResources {
				short = tintShort
			}
			r.spriteTint(dst, r.bubble(resource), x+50, cy, short)
			r.small.Draw(dst, fmt.Sprintf("%d", cost), x+70, cy, white)
			costLine++
		}
	}
	r.drawPager(dst, v.Layout, grid, v.ListRow, len(v.BuildItems))
}

// drawPager draws the the original pager buttons that exist for the row:
// PFEILRECHTS (an up arrow, row--) at (x+101, bottom-14) and PFEILLINKS (a
// down arrow, row++) at (x+20, bottom-13), bottom = H-1.
func (r *Renderer) drawPager(dst *ebiten.Image, l Layout, g ListGrid, row, count int) {
	if g.Up(row) {
		r.sprite(dst, "PFEILRECHTS", DetailX+101, l.PanelHeight()-15, false)
	}
	if g.Down(row, count) {
		r.sprite(dst, "PFEILLINKS", DetailX+20, l.PanelHeight()-14, false)
	}
}

// drawCityStats renders panel 3 from a type-0x11 event.
func (r *Renderer) drawCityStats(dst *ebiten.Image, ev CityStats) {
	r.panelTitle(dst, "STADTSTATISTIK", 10, "Finances")
	knobW := 0
	if ring := r.sprites.Image("RING", 0); ring != nil {
		knobW = ring.Bounds().Dx()
	}
	for _, s := range []struct {
		y     int
		value uint8
	}{{cityStatsMotivationY, ev.MotivationRate}, {cityStatsResearchY, ev.ResearchRate}} {
		x, y := DetailX+cityStatsSliderX, DetailY+s.y
		r.sprite(dst, "SLIDERHANDEL", x, y, false)
		kx, ky := sliderKnob(int(s.value), knobW)
		r.sprite(dst, "RING", x+kx, y+ky, false)
	}
	for _, t := range cityStatsTexts(ev) {
		text := t.Text
		if t.Label >= 0 {
			text = r.label(uint32(t.Label), "")
		}
		font := r.small
		if t.Title {
			font = r.title
		}
		if t.Box {
			font.DrawBox(dst, text, DetailX+t.X, DetailY+t.Y, DetailX+t.X1, DetailY+t.Y1, t.H, t.V, t.Color)
		} else {
			font.Draw(dst, text, DetailX+t.X, DetailY+t.Y, t.Color)
		}
	}
	r.sprite(dst, "LEISTE", DetailX-3, DetailY+130, false)
	r.sprite(dst, "KOSTEN", DetailX+2, DetailY+135, false)
}

func (r *Renderer) drawInfo(dst *ebiten.Image, v View) {
	r.panelTitle(dst, "INFO", 2, "Information")
	if len(v.Selection) == 0 || v.Objects == nil {
		return
	}
	e := v.Selection[0]
	obj, ok := v.Objects.At(e.Layer, e.Slot)
	if !ok {
		return
	}
	if obj.Kind == 2 && ((obj.Slot >= 9 && obj.Slot <= 12) || obj.Class == 7) {
		slot := obj.Slot
		if obj.Slot >= 9 && obj.Slot <= 12 {
			slot = 9
		}
		if name, ok := r.interfaceOD.Name(6, uint32(slot)); ok {
			r.sprite(dst, name, DetailX+73, DetailY+50, false)
		}
	} else if v.ObjectSprites != nil {
		var sprite engine.SpriteAt
		var ok bool
		if obj.Kind == 2 && obj.Class == 0x0D {
			sprite, ok = v.ObjectSprites.SpriteNamed(`RS\VE\STEIN1\MS0`)
		} else {
			sprite, ok = v.ObjectSprites.Sprite(e.Layer, e.Slot, int(e.Direction), int(e.Frame))
		}
		if ok {
			r.objectImage(dst, sprite, DetailX+73, DetailY+50, 45, 45, tintNone)
		}
	}
	r.small.DrawBox(dst, obj.Name, DetailX, DetailY+93, DetailX+192, DetailY+120,
		AlignCenter, AlignMiddle, white)
	if obj.Production != 0 && v.InfoHasValues {
		if obj.ProductionID > 0 {
			if name, ok := r.interfaceOD.Name(6, uint32(obj.ProductionID)); ok {
				r.sprite(dst, name, DetailX+65, DetailY+130, false)
			}
		}
		text := fmt.Sprintf("%d  %d", v.InfoCurrent, v.InfoMaximum)
		r.small.DrawBox(dst, text, DetailX+95, DetailY+130, DetailX+180, DetailY+160,
			AlignLeft, AlignMiddle, white)
	}
}

// objectImage caches a decoded world sprite and fits it inside a UI icon cell.
// The original's exact large-building source clipping remains an M3 probe; the
// scaling is isolated here rather than changing the world renderer.
// icon draws a panel icon (engine.ObjectSprites.Icon: dv.od layer faction
// + 3, the 45x45 dv.gd frame) with its top-left at (x, y).
func (r *Renderer) icon(dst *ebiten.Image, v View, faction, slot, x, y int, dim bool) {
	r.iconTint(dst, v, faction, slot, x, y, tintOf(dim))
}

func (r *Renderer) iconTint(dst *ebiten.Image, v View, faction, slot, x, y int, t widgetTint) {
	if v.ObjectSprites == nil {
		return
	}
	if s, ok := v.ObjectSprites.Icon(faction, slot); ok {
		r.objectImage(dst, s, x, y, s.W, s.H, t)
	}
}

func (r *Renderer) objectImage(dst *ebiten.Image, sprite engine.SpriteAt,
	x, y, maxW, maxH int, t widgetTint) {
	if sprite.W <= 0 || sprite.H <= 0 {
		return
	}
	key := fmt.Sprintf("%s#%d", sprite.Name, sprite.Frame)
	img := r.icons[key]
	if img == nil {
		img = ebiten.NewImageFromImage(&image.NRGBA{Pix: sprite.Pix, Stride: sprite.W * 4,
			Rect: image.Rect(0, 0, sprite.W, sprite.H)})
		r.icons[key] = img
	}
	scale := 1.0
	if float64(maxW)/float64(sprite.W) < scale {
		scale = float64(maxW) / float64(sprite.W)
	}
	if float64(maxH)/float64(sprite.H) < scale {
		scale = float64(maxH) / float64(sprite.H)
	}
	dx := float64(x) + (float64(maxW)-float64(sprite.W)*scale)/2
	dy := float64(y) + (float64(maxH)-float64(sprite.H)*scale)/2
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(dx, dy)
	drawTinted(dst, img, op, t)
}

// EndBoxRect returns the logical screen bounds of event 0x3C's message box.
func (r *Renderer) EndBoxRect(text string, l Layout) image.Rectangle {
	w, h := r.title.Measure(text)
	okW, _ := r.title.Measure(r.label(181, "OK"))
	if okW > w {
		w = okW
	}
	bw, bh := w+48, h+64
	x0, y0 := (l.MapWidth()-bw)/2, (l.Height()-bh)/2
	return image.Rect(x0, y0, x0+bw, y0+bh)
}

// drawEndBox is the port's stand-in for the original's message box: the
// text centred on the map over a dark box with an OK prompt.
func (r *Renderer) drawEndBox(dst *ebiten.Image, text string, l Layout) {
	rc := r.EndBoxRect(text, l)
	vector.DrawFilledRect(dst, float32(rc.Min.X), float32(rc.Min.Y), float32(rc.Dx()), float32(rc.Dy()), color.RGBA{A: 0xD0}, false)
	vector.StrokeRect(dst, float32(rc.Min.X), float32(rc.Min.Y), float32(rc.Dx()), float32(rc.Dy()), 1, white, false)
	r.title.Draw(dst, text, rc.Min.X+24, rc.Min.Y+20, white)
	ok := r.label(181, "OK") // the original's button, DV.tdb +0x2D4
	okW, okH := r.title.Measure(ok)
	r.title.Draw(dst, ok, rc.Min.X+(rc.Dx()-okW)/2, rc.Max.Y-okH-14, white)
}

// DrawBriefing draws the original's 800x600 briefing screen centred in dst.
func (r *Renderer) DrawBriefing(dst *ebiten.Image, title, body string) {
	r.DrawMenuScreen(dst, &MenuState{
		Screen:        MenuBriefing,
		BriefingTitle: title,
		BriefingBody:  body,
	})
}
