package ui

import (
	"github.com/hajimehoshi/ebiten/v2"
)

// GoldView is what the in-game side panel (class) shows of the local
// player's gold: the treasure chest SCHATZKISTE (side panel +0x68, drawn
// by its draw over the background at the sprite's own content rect p1..p4
// = panel-local (110,260)..(172,318)) and the counter the original steps
// toward the gold.
type GoldView struct {
	// ChestFrame is the chest's frame 0..6 (0 closed).
	ChestFrame int
	// Text is the counter's "%d" static control (side panel +0x18C), or
	// "" before the first gold event 0x3F.
	Text string
}

// The counter is a the original static text at side-panel-local
// (18,280)..(118,296), right-aligned and vertically centred, white, in
// dv10pta.
const (
	GoldTextX0 = 18
	GoldTextY0 = 280
	GoldTextX1 = 118
	GoldTextY1 = 296
)

func (r *Renderer) drawGold(dst *ebiten.Image, g GoldView) {
	if img := r.sprites.Image("SCHATZKISTE", g.ChestFrame); img != nil {
		op := &ebiten.DrawImageOptions{}
		o := r.sprites.Origin("SCHATZKISTE")
		op.GeoM.Translate(float64(PanelX+o.X), float64(o.Y))
		dst.DrawImage(img, op)
	}
	if g.Text != "" && r.gold != nil {
		r.gold.DrawBox(dst, g.Text, PanelX+GoldTextX0, GoldTextY0, PanelX+GoldTextX1, GoldTextY1,
			AlignRight, AlignMiddle, white)
	}
}
