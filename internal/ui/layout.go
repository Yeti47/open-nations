// Package ui implements the original-resolution game UI shell. Host input is
// converted to the selected logical client before panel or map hit-testing.
package ui

import (
	"fmt"
	"math"

	"github.com/Yeti47/open-nations/internal/enhance"
)

const (
	// The default 1024x768 layout also defines the coordinate system used
	// by the fixed-width panel widgets.
	LogicalWidth  = 1024
	LogicalHeight = 768

	// The original reserves a fixed 192-pixel interface on the right.
	PanelWidth = 192
	MapWidth   = LogicalWidth - PanelWidth
	PanelX     = MapWidth

	// Root-panel geometry.
	MinimapX     = PanelX + 6
	MinimapY     = 6
	MinimapSize  = 152
	DetailX      = PanelX + 4
	DetailY      = 335
	DetailWidth  = PanelWidth
	DetailHeight = LogicalHeight - DetailY
)

// Layout selects the logical game client independently of the host window.
// Its zero value uses INTERFACE1024.
//
// The wide layout is the wide-view enhancement: the logical client is the
// window divided by a UI scale (window pixels per logical pixel,
// fractional), the panel keeps its widgets' coordinates at the right edge
// and the map takes the rest. Layout stays comparable, so a window resize
// is detected with ==.
type Layout struct {
	compact bool
	wide    bool
	w, h    int
	scale   float64
}

// WideLayout is the wide view for a host window of hostW x hostH device
// pixels. percent 0 fits: the 768-row panel fills the window height (the
// 1024-wide client the width, on a window narrower than 4:3); a fixed
// percent is lowered to that fit, so the client never drops below
// 1024x768. ok is false when the window is smaller than 1024x768, and the
// caller keeps the normal layout.
func WideLayout(hostW, hostH, percent int) (l Layout, ok bool) { // [enhancement] wide_view
	if hostW < LogicalWidth || hostH < LogicalHeight {
		return Layout{}, false
	}
	heightFit := hostW*LogicalHeight >= hostH*LogicalWidth
	fit := WideFit(hostW, hostH)
	if percent < enhance.MinScale || float64(percent)/100 >= fit {
		// Fit, in integers so the fitting side is exact.
		if heightFit {
			return Layout{wide: true, w: hostW * LogicalHeight / hostH, h: LogicalHeight, scale: fit}, true
		}
		return Layout{wide: true, w: LogicalWidth, h: hostH * LogicalWidth / hostW, scale: fit}, true
	}
	sc := float64(percent) / 100
	return Layout{wide: true, w: int(float64(hostW) / sc), h: int(float64(hostH) / sc), scale: sc}, true
}

// WideFit is the wide view's auto scale for a host window: the 768-row
// panel fills the height, or the 1024-wide client the width on a window
// narrower than 4:3.
func WideFit(hostW, hostH int) float64 {
	return math.Min(float64(hostH)/LogicalHeight, float64(hostW)/LogicalWidth)
}

// Wide reports whether this is the wide-view layout.
func (l Layout) Wide() bool { return l.wide }

// Scale is the wide view's UI scale: the map is drawn at Scale window
// pixels per logical pixel. It is 1 for the other layouts.
func (l Layout) Scale() float64 {
	if l.wide {
		return l.scale
	}
	return 1
}

// OffsetPanel reports whether the panel is drawn on its own and moved to
// the client's right edge (800x600 and the wide view).
func (l Layout) OffsetPanel() bool { return l.compact || l.wide }

// PanelHeight is the height of the panel art and its widgets: the client
// height, except in the wide view, whose client may be taller than the
// 768-row INTERFACE1024.
func (l Layout) PanelHeight() int {
	if l.compact {
		return 600
	}
	return LogicalHeight
}

func LayoutForWidth(width int) (Layout, error) {
	switch width {
	case 800:
		return Layout{compact: true}, nil
	case LogicalWidth:
		return Layout{}, nil
	default:
		return Layout{}, fmt.Errorf("interface width must be 800 or 1024, got %d", width)
	}
}

func (l Layout) Width() int {
	if l.wide {
		return l.w
	}
	if l.compact {
		return 800
	}
	return LogicalWidth
}

func (l Layout) Height() int {
	if l.wide {
		return l.h
	}
	if l.compact {
		return 600
	}
	return LogicalHeight
}

func (l Layout) MapWidth() int { return l.Width() - PanelWidth }

// PanelInputX maps a client coordinate to the widgets' fixed panel space.
// It also works outside the panel during an active slider drag.
func (l Layout) PanelInputX(x int) int { return x + LogicalWidth - l.Width() }

func (l Layout) panelRows(originY, stride int) int {
	return (l.PanelHeight() - DetailY - originY) / stride
}

// Transform scales the logical client uniformly into a host window and centres
// the unused letterbox area. Keeping this conversion ahead of input dispatch
// prevents panel and map hit-tests from depending on the host resolution.
type Transform struct {
	Scale         float64
	OriginX       float64
	OriginY       float64
	HostW         int
	HostH         int
	Valid         bool
	width, height int
}

// NewTransform computes the logical-to-host transform for a window.
func NewTransform(hostW, hostH int) Transform {
	return (Layout{}).Transform(hostW, hostH)
}

func (l Layout) Transform(hostW, hostH int) Transform {
	w, h := l.Width(), l.Height()
	t := Transform{HostW: hostW, HostH: hostH, width: w, height: h}
	if hostW <= 0 || hostH <= 0 {
		return t
	}
	if l.wide {
		// The wide view's scale is the UI scale; the window's remainder
		// (under one logical pixel) is split around the client.
		t.Scale = l.scale // [enhancement] wide_view
		t.OriginX = math.Floor((float64(hostW) - float64(w)*t.Scale) / 2)
		t.OriginY = math.Floor((float64(hostH) - float64(h)*t.Scale) / 2)
		t.Valid = t.Scale > 0
		return t
	}
	t.Scale = math.Min(float64(hostW)/float64(w), float64(hostH)/float64(h))
	t.OriginX = (float64(hostW) - float64(w)*t.Scale) / 2
	t.OriginY = (float64(hostH) - float64(h)*t.Scale) / 2
	t.Valid = t.Scale > 0
	return t
}

// LogicalPoint converts host window coordinates to logical client coordinates.
// Points in the letterbox or outside the logical client do not hit a control.
func (t Transform) LogicalPoint(hostX, hostY int) (int, int, bool) {
	if !t.Valid {
		return 0, 0, false
	}
	x := (float64(hostX) - t.OriginX) / t.Scale
	y := (float64(hostY) - t.OriginY) / t.Scale
	if x < 0 || y < 0 || x >= float64(t.width) || y >= float64(t.height) {
		return 0, 0, false
	}
	return int(math.Floor(x)), int(math.Floor(y)), true
}
