package ui

import (
	"fmt"
	"image"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// SpriteArchive is a decoded faction interface.gd. UI archives are small and
// their frames are uploaded once; the 97 MB dv.gd world archive deliberately
// does not use this eager loader.
type SpriteArchive struct {
	frames  map[string][]*ebiten.Image
	origins map[string]image.Point
}

// LoadSpriteArchive decodes every live entry. Full INTERFACE backgrounds use
// the engine's opaque UI blit because their stored alpha is all zero. Icons and
// separators retain their real alpha masks; forcing the whole archive opaque
// would fill their transparent regions.
func LoadSpriteArchive(path string) (*SpriteArchive, error) {
	g, err := assets.LoadGD(path)
	if err != nil {
		return nil, err
	}
	a := &SpriteArchive{frames: make(map[string][]*ebiten.Image), origins: make(map[string]image.Point)}
	for i := range g.Entries {
		e := &g.Entries[i]
		if e.Flags != 0 {
			continue
		}
		if _, exists := a.frames[e.Name]; exists {
			continue // assets.GD.Find also returns the first live entry.
		}
		opaque := e.Name == "INTERFACE1024" || e.Name == "INTERFACE800" ||
			e.Name == "MAINMENU" || e.Name == "BRIEFINGSCREEN" ||
			e.Name == "BRIEFINGSCREENAO" || e.Name == "RASSENWAHL"
		decoded, err := g.Frames(e, opaque)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		frames := make([]*ebiten.Image, len(decoded))
		cw, ch := e.ContentWidth(), e.ContentHeight()
		if cw <= 0 || cw > e.Width() {
			cw = e.Width()
		}
		if ch <= 0 || ch > e.Height() {
			ch = e.Height()
		}
		for i, f := range decoded {
			// The original sizes UI sprite widgets to (p3 - p1) x (p4 - p2),
			// top-left aligned in the p5 x p6 RLE canvas.
			img := &image.NRGBA{Pix: f.Pix, Stride: e.Width() * 4,
				Rect: image.Rect(0, 0, cw, ch)}
			frames[i] = ebiten.NewImageFromImage(img)
		}
		a.frames[e.Name] = frames
		a.origins[e.Name] = image.Pt(int(int32(e.Payload[1])), int(int32(e.Payload[2])))
	}
	return a, nil
}

// Origin is a sprite's content offset (p1, p2) in its canvas. Most widget
// sprites have (0, 0); a composite element such as the side panel's
// SCHATZKISTE uses it as its position in the parent.
func (a *SpriteArchive) Origin(name string) image.Point {
	if a == nil {
		return image.Point{}
	}
	return a.origins[name]
}

// Image returns a sprite frame, or nil when the name/frame is absent. Interface
// art varies by faction, so callers can deliberately provide a fallback.
func (a *SpriteArchive) Image(name string, frame int) *ebiten.Image {
	if a == nil || frame < 0 {
		return nil
	}
	frames := a.frames[name]
	if frame >= len(frames) {
		return nil
	}
	return frames[frame]
}
