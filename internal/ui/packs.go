package ui

import (
	"image"

	"github.com/Yeti47/open-nations/internal/i18n"
)

// Settings > Content packs, a port-addition screen: every pack found,
// enabled ones first in their order, with a toggle each and Up/Down to
// reorder the enabled ones.

// PackRows is the number of pack rows the screen shows at once.
const PackRows = 5

// PackRow is one pack on the Content packs screen.
type PackRow struct {
	// Label is the pack's name and version (Windows-1252).
	Label string
	// Info is the authors and description (or the pack's problem), shown
	// for the selected row.
	Info    string
	Enabled bool
}

// Content pack button ids: a row (select) is BtnPackRow + the row on
// screen (0..PackRows-1); On/Off, Up and Down act on the selected pack.
const (
	BtnContentPacks MenuButtonID = 10000 + iota
	BtnPackPrev
	BtnPackNext
	BtnPackToggle
	BtnPackUp
	BtnPackDown
	BtnPackRow MenuButtonID = 10100
)

// PackRowButton is the screen row of a row button; ok is false for other
// buttons.
func PackRowButton(b MenuButtonID) (row int, ok bool) {
	if b >= BtnPackRow && b < BtnPackRow+PackRows {
		return int(b - BtnPackRow), true
	}
	return 0, false
}

func buildPacksMenu(out *MenuLayout, st *MenuState, label func(uint32, string) string, lang string) {
	out.Labels = append(out.Labels, MenuLabel{Text: i18n.Text(lang, i18n.ContentPacks), Rect: image.Rect(230, 250, 565, 279),
		FontSize: 18, Align: AlignCenter, Color: menuColorHeading})
	onOff := func(v bool) string {
		if v {
			return label(80, "On")
		}
		return label(81, "Off")
	}
	for i := 0; i < PackRows; i++ {
		idx := st.PackFirst + i
		if idx >= len(st.Packs) {
			break
		}
		p := st.Packs[idx]
		y := 284 + 28*i
		out.Buttons = append(out.Buttons, MenuButton{ID: BtnPackRow + MenuButtonID(i), Label: p.Label + ": " + onOff(p.Enabled),
			Rect: image.Rect(230, y, 565, y+27), FontSize: 14, Align: AlignLeft, Selected: idx == st.PackSelected})
	}
	if sel := st.PackSelected; sel >= 0 && sel < len(st.Packs) {
		p := st.Packs[sel]
		toggle := label(80, "On")
		if p.Enabled {
			toggle = label(81, "Off")
		}
		out.Buttons = append(out.Buttons,
			MenuButton{ID: BtnPackToggle, Label: toggle, Rect: image.Rect(230, 426, 335, 452), FontSize: 14, Align: AlignCenter},
			MenuButton{ID: BtnPackUp, Label: i18n.Text(lang, i18n.PacksUp), Rect: image.Rect(345, 426, 450, 452),
				FontSize: 14, Align: AlignCenter, Disabled: !p.Enabled || sel == 0},
			MenuButton{ID: BtnPackDown, Label: i18n.Text(lang, i18n.PacksDown), Rect: image.Rect(460, 426, 565, 452),
				FontSize: 14, Align: AlignCenter, Disabled: !p.Enabled || sel+1 >= len(st.Packs) || !st.Packs[sel+1].Enabled})
	}
	info := st.PackErrors
	switch {
	case len(st.Packs) == 0:
		info = i18n.Text(lang, i18n.PacksNone) + " " + st.PacksDir
	case info == "" && st.PackSelected >= 0 && st.PackSelected < len(st.Packs):
		info = st.Packs[st.PackSelected].Info
	}
	if info != "" {
		out.Labels = append(out.Labels, MenuLabel{Text: info, Rect: image.Rect(230, 458, 565, 497),
			FontSize: 7, Color: menuColorNormal, Wrap: true})
	}
	if len(st.Packs) > PackRows {
		out.Buttons = append(out.Buttons,
			MenuButton{ID: BtnPackPrev, Label: "<", Rect: image.Rect(230, 500, 290, 530), FontSize: 14,
				Align: AlignCenter, Disabled: st.PackFirst == 0},
			MenuButton{ID: BtnPackNext, Label: ">", Rect: image.Rect(505, 500, 565, 530), FontSize: 14,
				Align: AlignCenter, Disabled: st.PackFirst+PackRows >= len(st.Packs)})
	}
}
