package ui

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2"
)

// Town-hall RENAME modal dialog (-> 0x4B). MESSAGEBOX sits at (200, 190) (400x249),
// INPUT1 at (234, 290) (337x65), text box at (267, 311)..(533, 330), prompt in (200,
// 190)..(600, 350), and OK button in (200, 360)..(600, 390).
const (
	RenameBoxX   = 200
	RenameBoxY   = 190
	RenameInputX = RenameBoxX + 34
	RenameInputY = RenameBoxY + 100
)

var (
	RenamePromptRect = image.Rect(RenameBoxX, RenameBoxY, RenameBoxX+400, RenameBoxY+160)
	RenameTextRect   = image.Rect(RenameInputX+33, RenameInputY+21, RenameInputX+299, RenameInputY+40)
	RenameOKRect     = image.Rect(RenameBoxX, RenameBoxY+170, RenameBoxX+400, RenameBoxY+200)
)

// RenameDialog is the modal city-rename state drawn by Renderer.Draw.
type RenameDialog struct {
	Text    string
	OKHover bool
}

func (r *Renderer) drawRenameDialog(dst *ebiten.Image, dlg RenameDialog) {
	r.sprite(dst, "MESSAGEBOX", RenameBoxX, RenameBoxY, false)
	r.sprite(dst, "INPUT1", RenameInputX, RenameInputY, false)
	r.title.DrawBox(dst, r.label(180, "Choose a new name for the city!"),
		RenamePromptRect.Min.X, RenamePromptRect.Min.Y, RenamePromptRect.Max.X, RenamePromptRect.Max.Y,
		AlignCenter, AlignMiddle, menuColorNormal)
	r.small.DrawField(dst, dlg.Text, r.caret.caret(),
		RenameTextRect.Min.X, RenameTextRect.Min.Y, RenameTextRect.Max.X, RenameTextRect.Max.Y,
		AlignCenter, AlignMiddle, menuColorNormal)
	okColor := menuColorNormal
	if dlg.OKHover {
		okColor = menuColorHover
	}
	r.title.DrawBox(dst, r.label(181, "OK"),
		RenameOKRect.Min.X, RenameOKRect.Min.Y, RenameOKRect.Max.X, RenameOKRect.Max.Y,
		AlignCenter, AlignMiddle, okColor)
}
