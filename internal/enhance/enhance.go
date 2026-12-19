// Package enhance holds the port's opt-in enhancements: built-in additions the
// original never had, all off by default. With the zero Set no draw, input or
// simulation path changes.
package enhance

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Yeti47/open-nations/internal/i18n"
)

// Scales are the fixed UI scales of the wide view in percent, in the menu's
// cycle order after "fit" (0).
var Scales = []int{100, 125, 150, 175, 200, 250, 300}

// MinScale and MaxScale bound a stored UI scale in percent.
const (
	MinScale = 100
	MaxScale = 400
)

// MaxTextureScale caps texture upscaling: Ebiten panics on an image larger
// than the GPU's maximum texture size, and the ×2 terrain atlas is already
// 4096².
const MaxTextureScale = 2

// Set is the player's choice, stored in port.json under "enhancements".
type Set struct {
	// WideView fills the window with map at the UI
	// scale.
	WideView bool `json:"wide_view,omitempty"`
	// Scale is the wide view's UI scale in percent: 0 fits the 768-row
	// panel to the window height, MinScale..MaxScale fixes it (lowered
	// when the 1024x768 client would not fit).
	Scale int `json:"scale,omitempty"`
	// Upscale scales map art ×2 with the chosen scaler when the wide view
	// draws the map at a scale above 1.
	Upscale bool `json:"upscale,omitempty"`
	// Scaler is the upscaling algorithm's id (Scalers); "" or an unknown
	// id is DefaultScaler.
	Scaler string `json:"scaler,omitempty"`
	// Fullscreen runs the game full screen at the monitor's native
	// resolution.
	Fullscreen bool `json:"fullscreen,omitempty"`
	// DragPan pans the map by dragging with the middle mouse button
	// instead of scrolling at the map's edges.
	DragPan bool `json:"drag_pan,omitempty"`
	// VolumeCut lowers every sound (effects, music, voice, videos) by this
	// many percent on top of the original's own sliders: 0 keeps the
	// original's levels, 100 is silent. Stored as the cut, not the volume,
	// so the zero Set changes nothing. Use MasterVolume/WithMasterVolume.
	VolumeCut int `json:"volume_cut,omitempty"`
}

// MasterVolume is the master volume in percent (100 = the original's
// levels).
func (s Set) MasterVolume() int { return 100 - min(max(s.VolumeCut, 0), 100) }

// WithMasterVolume sets the master volume in percent, clamped to 0..100.
func (s Set) WithMasterVolume(percent int) Set {
	s.VolumeCut = 100 - min(max(percent, 0), 100)
	return s
}

// MasterLevel is the master volume as a gain factor, 0..1.
func (s Set) MasterLevel() float64 { return float64(s.MasterVolume()) / 100 }

// Info describes one enhancement in the registry.
type Info struct {
	ID    string
	Label i18n.Key
	// SimAffecting marks an enhancement that changes the simulation; such
	// an entry enters the multiplayer hello digest (SimDigest).
	SimAffecting bool
}

// Scaler enlarges an NRGBA image (non-premultiplied, 4 bytes per pixel,
// stride w*4) by an integer factor and returns the new pixels.
type Scaler func(pix []byte, w, h, k int) []byte

// ScalerInfo is one upscaling algorithm the player can choose.
type ScalerInfo struct {
	ID    string
	Label i18n.Key
	Scale Scaler
}

// Scaler ids.
const (
	ScalerXBR = "xbr"
	ScalerEPX = "scale2x"
	// DefaultScaler is used when the set names none.
	DefaultScaler = ScalerXBR
)

// Scalers are the upscaling algorithms, in the menu's cycle order:
// xBR blends along edges, Scale2x only copies neighbouring pixels
// (sharper, no new colours).
var Scalers = []ScalerInfo{
	{ID: ScalerXBR, Label: i18n.EnhanceXBR, Scale: ScaleXBR},
	{ID: ScalerEPX, Label: i18n.EnhanceScale2x, Scale: ScaleEPX},
}

// ScalerFor is the registered scaler id, or the default one.
func ScalerFor(id string) ScalerInfo {
	for _, s := range Scalers {
		if s.ID == id {
			return s
		}
	}
	return ScalerFor(DefaultScaler)
}

// ActiveScaler is the set's scaler (the default when it names none).
func (s Set) ActiveScaler() ScalerInfo { return ScalerFor(s.Scaler) }

// NextUpscale is the menu's Smooth textures cycle: off, then each scaler,
// then off again.
func (s Set) NextUpscale() Set {
	if !s.Upscale {
		s.Upscale, s.Scaler = true, Scalers[0].ID
		return s
	}
	cur := s.ActiveScaler().ID
	for i, sc := range Scalers {
		if sc.ID == cur && i+1 < len(Scalers) {
			s.Scaler = Scalers[i+1].ID
			return s
		}
	}
	s.Upscale, s.Scaler = false, ""
	return s
}

// IDs of the registered enhancements; ledger ids are "ENH-" + ID.
const (
	WideView   = "wide_view"
	Upscale    = "upscale"
	Fullscreen = "fullscreen"
	DragPan    = "drag_pan"
	// MasterVolume scales every sound; its Set field is VolumeCut.
	MasterVolume = "master_volume"
	// ContentPacks are modder data that override the original tables.
	// They are not a Set flag: the enabled list is port.json "packs",
	// and their digest joins hello separately.
	ContentPacks = "content_packs"
	// SimScripts are the packs' Starlark scripts, on with the pack
	// that carries them.
	SimScripts = "sim_scripts"
)

// All is the registry of enhancements, in menu order.
var All = []Info{
	{ID: WideView, Label: i18n.EnhanceWideView},
	{ID: Upscale, Label: i18n.EnhanceUpscale},
	{ID: Fullscreen, Label: i18n.EnhanceFullscreen},
	{ID: DragPan, Label: i18n.EnhanceDragPan},
	{ID: MasterVolume, Label: i18n.EnhanceMasterVolume},
	{ID: ContentPacks, Label: i18n.ContentPacks, SimAffecting: true},
	{ID: SimScripts, Label: i18n.SimScripts, SimAffecting: true},
}

// Enabled reports whether the enhancement id is on in s.
func (s Set) Enabled(id string) bool {
	switch id {
	case WideView:
		return s.WideView
	case Upscale:
		return s.Upscale
	case Fullscreen:
		return s.Fullscreen
	case DragPan:
		return s.DragPan
	case MasterVolume:
		return s.VolumeCut != 0
	}
	return false
}

// Valid clamps out-of-range values a hand-edited port.json may hold.
func (s Set) Valid() Set {
	if s.Scale != 0 && (s.Scale < MinScale || s.Scale > MaxScale) {
		s.Scale = 0
	}
	if s.Scaler != "" && ScalerFor(s.Scaler).ID != s.Scaler {
		s.Scaler = ""
	}
	s.VolumeCut = min(max(s.VolumeCut, 0), 100)
	return s
}

// NextScale is the menu's cycle: auto (0), then the Scales below fit,
// then auto again. fit is the window's auto scale (ui.WideFit); a fixed
// scale at or above it would only be lowered to auto, so it is skipped.
// The ×2 texture cap (MaxTextureScale) is separate: the UI scale may
// exceed it (4K fits at 2.81).
func (s Set) NextScale(fit float64) int {
	for _, v := range Scales {
		if v > s.Scale && float64(v)/100 < fit {
			return v
		}
	}
	return 0
}

// TextureScale is the factor map art is upscaled by at UI scale uiScale
// (pixels per logical pixel): 1 (off) unless the wide view is on with
// upscaling above scale 1.
func (s Set) TextureScale(uiScale float64) int {
	if !s.WideView || !s.Upscale || uiScale <= 1 {
		return 1
	}
	return MaxTextureScale
}

// SimDigest is the part of the set the multiplayer hello digest covers:
// the sorted ids of the enabled sim-affecting enhancements, "" while there
// is none.
func (s Set) SimDigest() string {
	var ids []string
	for _, e := range All {
		if e.SimAffecting && s.Enabled(e.ID) {
			ids = append(ids, e.ID)
		}
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// Parse applies the -enhance flag to base: a comma list of "wide",
// "upscale" or "upscale=<scaler id>", "fullscreen", "scale=auto" (or
// "scale=fit") or "scale=N" (percent), "volume=N" (master volume in
// percent) and "off"
// (everything off), read left to right.
func Parse(flag string, base Set) (Set, error) {
	s := base
	for _, f := range strings.Split(flag, ",") {
		f = strings.TrimSpace(f)
		switch {
		case f == "":
		case f == "off":
			s = Set{}
		case f == "wide" || f == WideView:
			s.WideView = true
		case f == Upscale:
			s.Upscale = true
		case strings.HasPrefix(f, Upscale+"="):
			id := strings.TrimPrefix(f, Upscale+"=")
			if ScalerFor(id).ID != id {
				return base, fmt.Errorf("enhance: unknown scaler %q (xbr, scale2x)", id)
			}
			s.Upscale, s.Scaler = true, id
		case f == Fullscreen:
			s.Fullscreen = true
		case f == "drag" || f == DragPan:
			s.DragPan = true
		case strings.HasPrefix(f, "volume="):
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(f, "volume="), "%"))
			if err != nil || n < 0 || n > 100 {
				return base, fmt.Errorf("enhance: volume must be 0..100 (percent), got %q", f)
			}
			s = s.WithMasterVolume(n)
		case f == "scale=auto" || f == "scale=fit":
			s.Scale = 0
		case strings.HasPrefix(f, "scale="):
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(f, "scale="), "%"))
			if err != nil || (n != 0 && (n < MinScale || n > MaxScale)) {
				return base, fmt.Errorf("enhance: scale must be auto or %d..%d (percent), got %q", MinScale, MaxScale, f)
			}
			s.Scale = n
		default:
			return base, fmt.Errorf("enhance: unknown enhancement %q (wide, upscale[=xbr|scale2x], fullscreen, drag, scale=auto|N, volume=N, off)", f)
		}
	}
	return s, nil
}
