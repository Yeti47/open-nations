package main

// The window shown when no usable game install is found. Open Nations ships
// no game content, so this screen cannot use the original's fonts or art: it
// draws with the Go fonts and points the player at the store that sells the
// supported build.

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/pack"
)

// gogURL is the store page of the build the port supports (assets.ExeSHA256).
const gogURL = "https://www.gog.com/en/game/alien_nations"

const (
	noGameW, noGameH = 880, 600
	noGameMargin     = 40
)

type noGameButton struct {
	label  string
	rect   image.Rectangle
	action func()
}

// noGameScreen explains that the game files are missing and how to get them.
type noGameScreen struct {
	lang     string
	dir      string // absolute installs directory
	rejected []assets.RejectedInstall
	title    font.Face
	body     font.Face
	small    font.Face
	buttons  []noGameButton
	page     *ebiten.Image // the last frame
	hover    int           // the button page was drawn with
	quit     bool
}

// showNoGame runs the no-install window until the player closes it.
func showNoGame(dir string, rejected []assets.RejectedInstall) error {
	s, err := newNoGameScreen(dir, rejected, systemLanguage())
	if err != nil {
		return err
	}
	ebiten.SetWindowTitle("Open Nations")
	ebiten.SetWindowSize(noGameW, noGameH)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	return ebiten.RunGame(s)
}

func newNoGameScreen(dir string, rejected []assets.RejectedInstall, lang string) (*noGameScreen, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	s := &noGameScreen{lang: lang, dir: abs, rejected: rejected, hover: -1}
	if s.title, err = goFace(gobold.TTF, 26); err != nil {
		return nil, err
	}
	if s.body, err = goFace(goregular.TTF, 17); err != nil {
		return nil, err
	}
	if s.small, err = goFace(goregular.TTF, 14); err != nil {
		return nil, err
	}
	s.layoutButtons()
	return s, nil
}

func goFace(ttf []byte, size float64) (font.Face, error) {
	f, err := opentype.Parse(ttf)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
}

// systemLanguage picks German for a German desktop locale and English
// otherwise, the two languages the original ships in.
func systemLanguage() string {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if l := os.Getenv(v); l != "" {
			if strings.HasPrefix(strings.ToLower(l), "de") {
				return "de"
			}
			return "en"
		}
	}
	return "en"
}

// t is a port string as UTF-8: the catalog holds Windows-1252 bytes for the
// original fonts.
func (s *noGameScreen) t(k i18n.Key) string {
	return pack.FromCP1252(i18n.Text(s.lang, k))
}

func (s *noGameScreen) layoutButtons() {
	y := noGameH - noGameMargin - 44
	x := noGameMargin
	add := func(label string, w int, action func()) {
		s.buttons = append(s.buttons, noGameButton{label, image.Rect(x, y, x+w, y+44), action})
		x += w + 16
	}
	add(s.t(i18n.NoGameGOG), 300, func() { openExternal(gogURL) })
	add(s.t(i18n.NoGameOpenFolder), 250, func() {
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			log.Printf("game: %v", err)
			return
		}
		openExternal(s.dir)
	})
	add(s.t(i18n.NoGameQuit), 130, func() { s.quit = true })
}

func (s *noGameScreen) Update() error {
	if s.quit {
		return ebiten.Termination
	}
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
		p := image.Pt(ebiten.CursorPosition())
		for _, b := range s.buttons {
			if p.In(b.rect) {
				b.action()
			}
		}
	}
	return nil
}

var (
	noGameBG      = color.RGBA{0x1c, 0x1a, 0x24, 0xff}
	noGameText    = color.RGBA{0xe8, 0xe4, 0xd8, 0xff}
	noGameDim     = color.RGBA{0x9a, 0x96, 0x8c, 0xff}
	noGameAccent  = color.RGBA{0xf0, 0xb8, 0x40, 0xff}
	noGameButtonC = color.RGBA{0x3a, 0x36, 0x48, 0xff}
	noGameHover   = color.RGBA{0x55, 0x4e, 0x6c, 0xff}
)

func (s *noGameScreen) Draw(screen *ebiten.Image) {
	hover := -1
	p := image.Pt(ebiten.CursorPosition())
	for i, b := range s.buttons {
		if p.In(b.rect) {
			hover = i
		}
	}
	if s.page == nil || hover != s.hover {
		s.page = ebiten.NewImageFromImage(s.frame(hover))
		s.hover = hover
	}
	screen.DrawImage(s.page, nil)
}

// frame draws the whole window with button hover highlighted (-1: none).
func (s *noGameScreen) frame(hover int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, noGameW, noGameH))
	draw.Draw(img, img.Bounds(), image.NewUniform(noGameBG), image.Point{}, draw.Src)
	w := noGameW - 2*noGameMargin
	y := noGameMargin
	y = para(img, s.title, s.t(i18n.NoGameTitle), noGameAccent, y, w) + 14
	y = para(img, s.body, s.t(i18n.NoGameIntro), noGameText, y, w) + 12
	y = para(img, s.body, s.t(i18n.NoGameBuy), noGameText, y, w) + 6
	for _, l := range []string{"en", "de"} {
		y = para(img, s.body, fmt.Sprintf("    %s  (%s)", filepath.Join(s.dir, l), i18n.Name(l)), noGameAccent, y, w)
	}
	y = para(img, s.body, s.t(i18n.NoGameRestart), noGameText, y+6, w) + 12
	if len(s.rejected) > 0 {
		y = para(img, s.small, s.t(i18n.NoGameRejected), noGameText, y, w)
		for _, r := range s.rejected {
			line := fmt.Sprintf("    %v", r.Err)
			if r.Lang != "" {
				line = fmt.Sprintf("    %s: %v", r.Lang, r.Err)
			}
			y = para(img, s.small, line, noGameDim, y, w)
		}
	}
	para(img, s.small, s.t(i18n.NoGameDisclaimer), noGameDim, noGameH-noGameMargin-44-48, w)

	m := s.body.Metrics()
	h := (m.Ascent + m.Descent).Ceil()
	for i, b := range s.buttons {
		c := noGameButtonC
		if i == hover {
			c = noGameHover
		}
		draw.Draw(img, b.rect, image.NewUniform(c), image.Point{}, draw.Src)
		adv := font.MeasureString(s.body, b.label).Ceil()
		drawText(img, s.body, b.label, noGameText, b.rect.Min.X+(b.rect.Dx()-adv)/2, b.rect.Min.Y+(b.rect.Dy()-h)/2)
	}
	return img
}

// drawText draws str with its top-left corner at (x, y).
func drawText(img draw.Image, face font.Face, str string, c color.Color, x, y int) {
	d := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face,
		Dot: fixed.P(x, y+face.Metrics().Ascent.Ceil())}
	d.DrawString(str)
}

// para draws str word-wrapped to width w at y and returns the y below it.
// Leading spaces indent every line.
func para(img draw.Image, face font.Face, str string, c color.Color, y, w int) int {
	m := face.Metrics()
	lineH := (m.Ascent + m.Descent).Ceil() + 4
	indent := str[:len(str)-len(strings.TrimLeft(str, " "))]
	line := indent
	flush := func() {
		drawText(img, face, line, c, noGameMargin, y)
		y += lineH
		line = indent
	}
	for _, word := range strings.Fields(str) {
		next := line + word
		if strings.TrimSpace(line) != "" {
			next = line + " " + word
			if font.MeasureString(face, next).Ceil() > w {
				flush()
				next = line + word
			}
		}
		line = next
	}
	if strings.TrimSpace(line) != "" {
		flush()
	}
	return y
}

func (s *noGameScreen) Layout(int, int) (int, int) { return noGameW, noGameH }

// openExternal opens a URL or folder with the desktop's default handler.
func openExternal(target string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("game: open %s: %v", target, err)
		return
	}
	go cmd.Wait()
}
