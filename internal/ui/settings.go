package ui

import (
	"fmt"
	"image"

	"github.com/Yeti47/open-nations/internal/i18n"
)

// Sound sliders retain the original's art anchors; slider position maps to
// the same 0–100 values stored in an.cfg.
var SoundTracks = [...]image.Rectangle{
	image.Rect(352, 334, 566, 374),
	image.Rect(352, 374, 566, 414),
	image.Rect(352, 414, 566, 454),
}

// MasterTrack is the Sound > Enhancements slider's track: the first
// sound slider's place.
var MasterTrack = SoundTracks[0]

func SoundVolumeAt(track, x int) uint32 {
	r := SoundTracks[track]
	travel := r.Dx() - 1
	return uint32((min(max(x-r.Min.X, 0), travel)*100 + travel/2) / travel)
}

func buildSettingsMenu(out *MenuLayout, st *MenuState, label func(uint32, string) string, lang string) {
	button := func(id MenuButtonID, text string, x0, y, x1 int) {
		out.Buttons = append(out.Buttons, MenuButton{ID: id, Label: text,
			Rect: image.Rect(x0, y, x1, y+30), FontSize: 14, Align: AlignCenter})
	}
	heading := func(text string) {
		out.Labels = append(out.Labels, MenuLabel{Text: text, Rect: image.Rect(230, 250, 565, 279),
			FontSize: 18, Align: AlignCenter, Color: menuColorHeading})
	}
	onOff := func(v bool) string {
		if v {
			return label(80, "On")
		}
		return label(81, "Off")
	}
	s := st.Settings
	switch st.Screen {
	case MenuSettings:
		heading(label(68, "Settings"))
		button(BtnGraphicsSettings, label(78, "Graphics"), 230, 320, 565)
		button(BtnSoundSettings, label(79, "Sound"), 230, 350, 565)
		button(BtnControlSettings, label(287, "Control"), 230, 380, 565)
		button(BtnDeleteSave, label(323, "Delete Savegame"), 230, 410, 565) // The original
		if len(st.Languages) > 0 && !st.InGame {
			// Port addition below the original four: switching rebuilds
			// the UI, so not in game. The picker also leads to the game
			// folders, so it is there with one install too.
			button(BtnLanguage, i18n.Text(lang, i18n.Language)+": "+i18n.Name(st.Language), 230, 440, 565)
		}
		if !st.InGame {
			// Port addition: packs apply when a session starts, so not
			// in game.
			y := 440
			if len(st.Languages) > 0 {
				y = 470
			}
			button(BtnContentPacks, i18n.Text(lang, i18n.ContentPacks), 230, y, 565)
		}
	case MenuGraphicsSettings:
		heading(label(78, "Graphics"))
		if st.Enhance.WideView {
			// The wide view renders at the window's native pixels, so
			// the resolution is the window's: windowed or full
			// screen.
			mode := i18n.Text(lang, i18n.EnhanceWindow)
			if st.Enhance.Fullscreen {
				mode = i18n.Text(lang, i18n.EnhanceFullscreen)
			}
			button(BtnResolution, label(292, "Resolution:")+" "+mode, 230, 340, 565)
		} else {
			button(BtnResolution, fmt.Sprintf("%s %d x %d", label(292, "Resolution:"), s.Width, s.Height), 230, 340, 565)
		}
		// Port addition below the original's one button.
		button(BtnEnhancements, i18n.Text(lang, i18n.Enhancements), 230, 380, 565)
	case MenuEnhancements:
		e := st.Enhance
		heading(i18n.Text(lang, i18n.Enhancements))
		button(BtnEnhanceWide, i18n.Text(lang, i18n.EnhanceWideView)+": "+onOff(e.WideView), 230, 320, 565)
		scale := i18n.Text(lang, i18n.EnhanceAuto)
		if e.Scale > 0 {
			scale = fmt.Sprintf("%d%%", e.Scale)
		}
		button(BtnEnhanceScale, i18n.Text(lang, i18n.EnhanceScale)+" "+scale, 230, 350, 565)
		smooth := onOff(false)
		if e.Upscale {
			smooth = i18n.Text(lang, e.ActiveScaler().Label)
		}
		button(BtnEnhanceUpscale, i18n.Text(lang, i18n.EnhanceUpscale)+": "+smooth, 230, 380, 565)
		button(BtnEnhanceFullscreen, i18n.Text(lang, i18n.EnhanceFullscreen)+": "+onOff(e.Fullscreen), 230, 410, 565)
	case MenuControlSettings:
		heading(label(287, "Control"))
		button(BtnMenuScroll, label(288, "Scroll in menu")+": "+onOff(s.ScrollInMenu), 230, 340, 565)
		autosave := min(s.Autosave, 3)
		values := [...]string{"Off", "10 min", "20 min", "30 min"}
		button(BtnAutosave, label(289, "Automatic save")+": "+label(283+autosave, values[autosave]), 230, 380, 565)
		// Port addition below the original's two buttons.
		button(BtnControlEnhancements, i18n.Text(lang, i18n.Enhancements), 230, 420, 565)
	case MenuControlEnhancements:
		heading(i18n.Text(lang, i18n.Enhancements))
		button(BtnEnhanceDragPan, i18n.Text(lang, i18n.EnhanceDragPan)+": "+onOff(st.Enhance.DragPan), 230, 320, 565)
	case MenuSoundEnhancements:
		// [enhancement] master_volume
		heading(i18n.Text(lang, i18n.Enhancements))
		v := st.Enhance.MasterVolume()
		y := MasterTrack.Min.Y - 2
		out.Labels = append(out.Labels, MenuLabel{Text: fmt.Sprintf("%s %d", i18n.Text(lang, i18n.EnhanceMasterVolume), v),
			Rect: image.Rect(230, y-34, 565, y-6), FontSize: 14, Align: AlignCenter, Color: menuColorNormal})
		out.Sprites = append(out.Sprites, MenuSprite{Name: "SOUNDSLIDER", X: 340, Y: y},
			MenuSprite{Name: "SCHIEBERING-SOUND1", X: MasterTrack.Min.X - 18 + (MasterTrack.Dx()-1)*v/100, Y: y + 3})
	case MenuContentPacks:
		buildPacksMenu(out, st, label, lang)
	case MenuSoundSettings:
		heading(label(82, "Sound adjustments"))
		button(BtnSoundEnabled, label(83, "Total:")+" "+onOff(s.Sound), 230, 298, 565)
		for i, item := range []struct {
			name    string
			percent uint32
		}{{label(84, "Effects:"), s.Effects}, {label(85, "Music:"), s.Music}, {label(86, "Mentor:"), s.Voice}} {
			y := 332 + 40*i
			out.Labels = append(out.Labels, MenuLabel{Text: fmt.Sprintf("%s %d", item.name, min(item.percent, 100)),
				Rect: image.Rect(230, y+8, 335, y+36), FontSize: 14, Align: AlignLeft, Color: menuColorNormal})
			out.Sprites = append(out.Sprites, MenuSprite{Name: "SOUNDSLIDER", X: 340, Y: y},
				MenuSprite{Name: "SCHIEBERING-SOUND1", X: SoundTracks[i].Min.X - 18 + (SoundTracks[i].Dx()-1)*int(min(item.percent, 100))/100, Y: y + 3})
		}
		// Port addition below the original's sliders.
		button(BtnSoundEnhancements, i18n.Text(lang, i18n.Enhancements), 230, 460, 565)
	}
	button(BtnBack, label(75, "Back"), 340, 500, 460)
}
