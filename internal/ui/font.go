package ui

import (
	"image"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/Yeti47/open-nations/internal/assets"
)

// FontRenderer draws the original single-byte DVF glyphs. Tracking,
// SpaceWidth and Fixed correspond to font-object +0x08/+0x0C/+0x10 in the
// original's measure and draw routines.
type FontRenderer struct {
	font       *assets.Font
	Tracking   int
	SpaceWidth int
	// Fixed is the fixed advance +0x10: unless -1, every glyph and space
	// advances Tracking + Fixed (dv10pta, sets 7 for the gold counter's
	// digits).
	Fixed  int
	images map[uint32]*ebiten.Image
}

// NewFontRenderer has the font object's constructor defaults: tracking
// +0x08 = 1, space width +0x0C = -1 (the width of glyph 'E'), fixed
// advance +0x10 = -1. Startup overrides only dv7pts2 (tracking 0, space 4)
// and dv10pta (fixed 7).
func NewFontRenderer(font *assets.Font) *FontRenderer {
	return &FontRenderer{font: font, Tracking: 1, SpaceWidth: -1, Fixed: -1, images: make(map[uint32]*ebiten.Image)}
}

// spaceAdvance is the pen step of a space: SpaceWidth, or with -1 the
// width of glyph 'E' (reads glyph table +0x114).
func (r *FontRenderer) spaceAdvance(e assets.FontGlyph) int {
	if r.SpaceWidth == -1 {
		return r.advance(e.Width)
	}
	return r.advance(r.SpaceWidth)
}

// advance is the pen step after a glyph of width w.
func (r *FontRenderer) advance(w int) int {
	if r.Fixed != -1 {
		return r.Tracking + r.Fixed
	}
	return r.Tracking + w
}

// resolveGlyph applies the fallbacks in the original before measuring or
// drawing. The original text is a byte stream, not UTF-8.
func (r *FontRenderer) resolveGlyph(code byte) (assets.FontGlyph, bool) {
	if r == nil || r.font == nil {
		return assets.FontGlyph{}, false
	}
	if code == ' ' {
		// The measuring routine uses glyph 'E' only for its line-height and
		// fallback metrics; SpaceWidth supplies the advance.
		code = 'E'
	}
	g, ok := r.font.Glyph(code)
	if ok {
		return g, true
	}
	switch code {
	case '\'', '`':
		code = 0xB4
	case 0xE4:
		code = 0xC4
	case 0xF6:
		code = 0xD6
	case 0xFC:
		code = 0xDC
	}
	if g, ok = r.font.Glyph(code); ok {
		return g, true
	}
	// Last fallback: a lower-case letter takes its upper-case glyph
	// (islower toupper). The game never sets a CRT locale (stays 0), so
	// only a..z map. The English fonts the port draws all have lower case;
	// the German dv10pt, dv10pta, dv14pt and dv18pt are capitals plus ÄÖÜß
	// only.
	if code >= 'a' && code <= 'z' {
		return r.font.Glyph(code - 0x20)
	}
	return assets.FontGlyph{}, false
}

// Measure returns the advance width and maximum glyph line height.
func (r *FontRenderer) Measure(text string) (int, int) {
	width, height := 0, 0
	for i := 0; i < len(text); i++ {
		code := text[i]
		g, ok := r.resolveGlyph(code)
		if code == ' ' {
			if ok {
				width += r.spaceAdvance(g)
				if r.font.LineHeight > height {
					height = r.font.LineHeight
				}
			}
			continue
		}
		if !ok {
			continue
		}
		width += r.advance(g.Width)
		if r.font.LineHeight > height {
			height = r.font.LineHeight
		}
	}
	return width, height
}

func (r *FontRenderer) glyphImage(g assets.FontGlyph) *ebiten.Image {
	if img := r.images[g.Code]; img != nil {
		return img
	}
	pix := make([]byte, g.Width*r.font.LineHeight*4)
	for i, a := range g.Alpha {
		// The original ignores <=0x10 and uses a solid pixel >=0xF0.
		switch {
		case a <= 0x10:
			a = 0
		case a >= 0xF0:
			a = 0xFF
		}
		pix[i*4], pix[i*4+1], pix[i*4+2], pix[i*4+3] = 0xFF, 0xFF, 0xFF, a
	}
	img := ebiten.NewImageFromImage(&image.NRGBA{Pix: pix, Stride: g.Width * 4,
		Rect: image.Rect(0, 0, g.Width, r.font.LineHeight)})
	r.images[g.Code] = img
	return img
}

// Draw draws text at its top-left logical position and returns its advance.
func (r *FontRenderer) Draw(dst *ebiten.Image, text string, x, y int, c color.Color) int {
	width, _ := r.Measure(text)
	pen := x
	cr, cg, cb, _ := c.RGBA()
	for i := 0; i < len(text); i++ {
		code := text[i]
		g, ok := r.resolveGlyph(code)
		if code == ' ' {
			if ok {
				pen += r.spaceAdvance(g)
			}
			continue
		}
		if !ok {
			continue
		}
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Translate(float64(pen), float64(y))
		op.ColorScale.Scale(float32(cr)/65535, float32(cg)/65535, float32(cb)/65535, 1)
		dst.DrawImage(r.glyphImage(g), op)
		pen += r.advance(g.Width)
	}
	return width
}

// Horizontal and vertical values are the original's alignment enums.
type Horizontal int
type Vertical int

const (
	AlignLeft   Horizontal = 0
	AlignCenter Horizontal = 1
	AlignRight  Horizontal = 2

	AlignTop    Vertical = 3
	AlignMiddle Vertical = 4
	AlignBottom Vertical = 5
)

// DrawBox aligns text inside an inclusive rectangle, as the original does.
func (r *FontRenderer) DrawBox(dst *ebiten.Image, text string, x0, y0, x1, y1 int,
	h Horizontal, v Vertical, c color.Color) {
	r.drawAligned(dst, text, text, x0, y0, x1, y1, h, v, c)
}

// DrawField draws a text field's text with its caret. The field keeps its
// text position from the text alone ("A" when empty): the original / the
// key handler the original store it in +0x38/+0x3C, and the draw the
// original appends the caret (" " or "_") at that position, so the blink
// never moves the text.
func (r *FontRenderer) DrawField(dst *ebiten.Image, text, caret string, x0, y0, x1, y1 int,
	h Horizontal, v Vertical, c color.Color) {
	measured := text
	if measured == "" {
		measured = "A"
	}
	r.drawAligned(dst, measured, text+caret, x0, y0, x1, y1, h, v, c)
}

// drawAligned positions by the extent of measured and draws text there.
func (r *FontRenderer) drawAligned(dst *ebiten.Image, measured, text string, x0, y0, x1, y1 int,
	h Horizontal, v Vertical, c color.Color) {
	x, y := r.alignedOrigin(measured, x0, y0, x1, y1, h, v)
	r.Draw(dst, text, x, y, c)
}

// alignedOrigin is the top-left pen position of measured aligned in the
// inclusive rectangle.
func (r *FontRenderer) alignedOrigin(measured string, x0, y0, x1, y1 int, h Horizontal, v Vertical) (int, int) {
	w, hgt := r.Measure(measured)
	x, y := x0, y0
	switch h {
	case AlignCenter:
		x = x0 + (x1-x0+1-w)/2
	case AlignRight:
		x = x1 - w + 1
	}
	switch v {
	case AlignMiddle:
		y = y0 + (y1-y0+1-hgt)/2
	case AlignBottom:
		y = y1 - hgt + 1
	}
	return x, y
}

// WrapLines ports the line breaker the original of the wrapped-text widget
// the original. Words (split at ' ' and '\n') are added with their trailing
// space while the measured line fits width; the word that overflows moves to
// the next line unless it is the line's only word. '\n' ends a line. It also
// returns the widget's line step (+0x44): the tallest measured line.
func (r *FontRenderer) WrapLines(text string, width int) ([]string, int) {
	var lines []string
	step := 0
	p := 0
	for p < len(text) && text[p] != 0 {
		buf := make([]byte, 0, 64)
		words := 0
		for {
			wordStart := len(buf)
			forced := false
			for p < len(text) && text[p] != ' ' && text[p] != '\n' && text[p] != 0 {
				buf = append(buf, text[p])
				p++
			}
			if p < len(text) && text[p] == '\n' {
				forced = true
			}
			if p < len(text) && (text[p] == ' ' || text[p] == '\n') {
				buf = append(buf, ' ')
				p++
			}
			words++
			w, h := r.Measure(string(buf))
			end := p >= len(text) || text[p] == 0
			if width < w || end || forced {
				if w > width && words >= 2 {
					p -= len(buf) - wordStart
					buf = buf[:wordStart]
				}
				if h > step {
					step = h
				}
				lines = append(lines, string(buf))
				break
			}
		}
	}
	return lines, step
}

// DrawWrapped draws a the original widget: the lines of WrapLines for the
// box width x1-x0+1, left aligned, one line step apart from y0 (the draw
// method).
func (r *FontRenderer) DrawWrapped(dst *ebiten.Image, text string, x0, y0, x1 int, c color.Color) {
	lines, step := r.WrapLines(text, x1-x0+1)
	for i, line := range lines {
		r.Draw(dst, line, x0, y0+i*step, c)
	}
}
