package main

// The game folder window: shown when no usable game install is found, or
// from Settings > Language > Game folders. Open Nations ships no game
// content, so this window cannot use the original's fonts or art: it draws
// with the Go fonts. The player adds their installation's folder by typing,
// pasting or browsing; the choice goes into port.json "installs". It also
// points at the store that sells the supported build.

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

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
	setupW, setupH = 880, 660
	setupMargin    = 40
	setupMaxRows   = 6 // folder rows shown
)

type setupButton struct {
	label    string
	rect     image.Rectangle
	disabled bool
	small    bool
	action   func()
}

// setupResult is what an asynchronous helper (clipboard, folder dialog)
// returns to the window.
type setupResult struct {
	text string
	err  error
	add  bool // browse: add the folder at once
}

// setupScreen is the game folder window.
type setupScreen struct {
	lang     string
	portPath string
	port     portSettings
	dirs     []string // default folders searched for original/<lang>
	entries  []installEntry

	input   []rune
	status  string
	statusC color.Color

	paste, browse *desktopCommand
	pending       chan setupResult
	busy          bool

	title, body, small font.Face
	buttons            []setupButton
	page               *ebiten.Image
	drawnKey           string
	start, quit        bool
}

// runSetup runs the window until the player starts the game (true) or
// quits (false).
func runSetup(portPath string, lang string) (bool, error) {
	s, err := newSetupScreen(portPath, loadPortSettings(portPath), defaultInstallDirs(), lang)
	if err != nil {
		return false, err
	}
	ebiten.SetWindowTitle("Open Nations")
	ebiten.SetWindowSize(setupW, setupH)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	if err := ebiten.RunGame(s); err != nil {
		return false, err
	}
	return s.start, nil
}

func newSetupScreen(portPath string, port portSettings, dirs []string, lang string) (*setupScreen, error) {
	s := &setupScreen{lang: lang, portPath: portPath, port: port, dirs: dirs,
		pending: make(chan setupResult, 1)}
	var err error
	if s.title, err = goFace(gobold.TTF, 26); err != nil {
		return nil, err
	}
	if s.body, err = goFace(goregular.TTF, 17); err != nil {
		return nil, err
	}
	if s.small, err = goFace(goregular.TTF, 14); err != nil {
		return nil, err
	}
	s.paste = clipboardCommand()
	s.browse = folderPickerCommand(s.t(i18n.SetupBrowseTitle))
	s.rescan()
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
func (s *setupScreen) t(k i18n.Key) string {
	return pack.FromCP1252(i18n.Text(s.lang, k))
}

func (s *setupScreen) rescan() {
	s.entries = scanInstalls(installSources{paths: s.port.Installs, dirs: s.dirs})
}

func (s *setupScreen) usable() bool {
	return slices.ContainsFunc(s.entries, installEntry.used)
}

var (
	setupBG      = color.RGBA{0x1c, 0x1a, 0x24, 0xff}
	setupText    = color.RGBA{0xe8, 0xe4, 0xd8, 0xff}
	setupDim     = color.RGBA{0x9a, 0x96, 0x8c, 0xff}
	setupAccent  = color.RGBA{0xf0, 0xb8, 0x40, 0xff}
	setupGood    = color.RGBA{0x8c, 0xd8, 0x7c, 0xff}
	setupBad     = color.RGBA{0xf0, 0x78, 0x68, 0xff}
	setupButtonC = color.RGBA{0x3a, 0x36, 0x48, 0xff}
	setupHover   = color.RGBA{0x55, 0x4e, 0x6c, 0xff}
	setupField   = color.RGBA{0x0e, 0x0d, 0x14, 0xff}
)

func (s *setupScreen) setStatus(text string, c color.Color) { s.status, s.statusC = text, c }

// addFolder checks a folder and, if it is an install, stores it. An install
// of a language already configured replaces that entry (the player moved
// it, or chose another copy).
func (s *setupScreen) addFolder(raw string) {
	raw = cleanPastedPath(raw)
	if raw == "" {
		return
	}
	var in assets.Install
	var err error
	for _, c := range installCandidates(raw) {
		if in, err = assets.InstallAt(c); err == nil {
			break
		}
	}
	if err != nil {
		s.setStatus(s.t(i18n.SetupNotUsable)+": "+err.Error(), setupBad)
		return
	}
	root := absPath(in.Root)
	paths := s.port.Installs[:0:0]
	replaced := false
	for _, p := range s.port.Installs {
		if absPath(expandHome(p)) == root {
			s.setStatus(s.t(i18n.SetupAlreadyListed), setupDim)
			s.input = nil
			return
		}
		if old, err := assets.InstallAt(absPath(expandHome(p))); err == nil && strings.EqualFold(old.Lang, in.Lang) {
			replaced = true
			continue
		}
		paths = append(paths, p)
	}
	s.port.Installs = append(paths, root)
	msg := fmt.Sprintf(s.t(i18n.SetupAdded), i18n.Name(in.Lang))
	if replaced {
		msg = fmt.Sprintf(s.t(i18n.SetupReplaced), i18n.Name(in.Lang))
	}
	s.save(msg)
	s.input = nil
}

func (s *setupScreen) removeFolder(root string) {
	s.port.Installs = slices.DeleteFunc(s.port.Installs, func(p string) bool {
		return absPath(expandHome(p)) == root
	})
	s.save("")
}

// save writes port.json, keeping whatever else it holds, and rescans.
func (s *setupScreen) save(ok string) {
	cur := loadPortSettings(s.portPath)
	cur.Installs = s.port.Installs
	if err := savePortSettings(s.portPath, cur); err != nil {
		s.setStatus(s.t(i18n.SetupNotSaved)+": "+err.Error(), setupBad)
	} else if ok != "" {
		s.setStatus(ok, setupGood)
	} else {
		s.setStatus("", nil)
	}
	s.rescan()
}

// async runs a desktop helper without blocking the window.
func (s *setupScreen) async(c *desktopCommand, timeout time.Duration, add bool) {
	if c == nil || s.busy {
		return
	}
	s.busy = true
	go func() {
		text, err := c.run(timeout)
		s.pending <- setupResult{text: text, err: err, add: add}
	}()
}

func (s *setupScreen) Update() error {
	if s.quit || s.start {
		return ebiten.Termination
	}
	select {
	case r := <-s.pending:
		s.busy = false
		switch {
		case r.err != nil && r.text == "":
			// A cancelled folder dialog exits non-zero: not worth a word.
			log.Printf("game: %v", r.err)
		case r.add:
			s.input = []rune(cleanPastedPath(r.text))
			s.addFolder(r.text)
		default:
			s.input = append(s.input, []rune(cleanPastedPath(r.text))...)
		}
	default:
	}

	s.input = ebiten.AppendInputChars(s.input)
	s.input = slices.DeleteFunc(s.input, unicode.IsControl)
	if d := inpututil.KeyPressDuration(ebiten.KeyBackspace); len(s.input) > 0 && (d == 1 || d > 30 && d%3 == 0) {
		s.input = s.input[:len(s.input)-1]
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		s.input = nil
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) {
		s.addFolder(string(s.input))
	}
	ctrl := ebiten.IsKeyPressed(ebiten.KeyControl) || ebiten.IsKeyPressed(ebiten.KeyMeta)
	if ctrl && inpututil.IsKeyJustPressed(ebiten.KeyV) {
		s.async(s.paste, 5*time.Second, false)
	}
	if inpututil.IsMouseButtonJustReleased(ebiten.MouseButtonLeft) {
		p := image.Pt(ebiten.CursorPosition())
		for _, b := range s.buttons {
			if p.In(b.rect) && !b.disabled {
				b.action()
				break
			}
		}
	}
	return nil
}

func (s *setupScreen) Draw(screen *ebiten.Image) {
	hover := -1
	p := image.Pt(ebiten.CursorPosition())
	for i, b := range s.buttons {
		if p.In(b.rect) {
			hover = i
		}
	}
	caret := time.Now().UnixMilli()/500%2 == 0
	key := fmt.Sprint(hover, caret, string(s.input), s.status, s.busy, len(s.entries), s.port.Installs)
	if s.page == nil || key != s.drawnKey {
		img := s.frame(hover, caret)
		if s.page == nil {
			s.page = ebiten.NewImage(setupW, setupH)
		}
		s.page.WritePixels(img.Pix)
		s.drawnKey = key
	}
	screen.DrawImage(s.page, nil)
}

// frame draws the whole window and lays out its buttons (hover: the
// highlighted button, -1 none).
func (s *setupScreen) frame(hover int, caret bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, setupW, setupH))
	draw.Draw(img, img.Bounds(), image.NewUniform(setupBG), image.Point{}, draw.Src)
	s.buttons = s.buttons[:0]
	w := setupW - 2*setupMargin
	y := setupMargin
	usable := s.usable()
	if usable {
		y = para(img, s.title, s.t(i18n.SetupTitle), setupAccent, y, w) + 14
	} else {
		y = para(img, s.title, s.t(i18n.NoGameTitle), setupAccent, y, w) + 14
		y = para(img, s.body, s.t(i18n.NoGameIntro), setupText, y, w) + 10
		y = para(img, s.body, s.t(i18n.NoGameBuy), setupText, y, w) + 10
	}

	// The folders searched and what was found in them.
	y = para(img, s.body, s.t(i18n.SetupFolders), setupText, y, w) + 2
	lineH := lineHeight(s.small) + 6
	if len(s.entries) == 0 {
		y = para(img, s.small, "    "+s.t(i18n.SetupNone), setupDim, y, w)
	}
	for i, e := range s.entries {
		if i == setupMaxRows {
			y = para(img, s.small, fmt.Sprintf("    … +%d", len(s.entries)-i), setupDim, y, w)
			break
		}
		var what string
		c := color.Color(setupGood)
		switch {
		case e.Err != nil:
			what, c = s.t(i18n.SetupNotUsable), setupBad
		case e.Shadowed:
			what, c = i18n.Name(e.Install.Lang)+" – "+s.t(i18n.SetupShadowed), setupDim
		default:
			what = i18n.Name(e.Install.Lang)
		}
		right := setupW - setupMargin
		if e.Configured {
			root := e.Root
			b := setupButton{label: s.t(i18n.SetupRemove), small: true,
				rect:   image.Rect(right-110, y, right, y+lineH-2),
				action: func() { s.removeFolder(root) }}
			s.buttons = append(s.buttons, b)
			right -= 120
		} else {
			what += " (" + s.t(i18n.SetupFoundIn) + ")"
		}
		x := setupMargin + 20
		drawText(img, s.small, fitLeft(s.small, e.Root, (right-x)/2), setupText, x, y+3)
		drawText(img, s.small, fitRight(s.small, what, (right-x)/2-12), c, x+(right-x)/2+12, y+3)
		y += lineH
		if e.Err != nil {
			// The reason on a line of its own: "not the supported
			// build" is what the player needs to read.
			drawText(img, s.small, fitRight(s.small, e.Err.Error(), right-x-20), setupBad, x+20, y)
			y += lineH - 2
		}
	}
	y += 12

	// The input line: type, paste or browse.
	y = para(img, s.small, s.t(i18n.SetupInput), setupText, y, w) + 2
	field := image.Rect(setupMargin, y, setupW-setupMargin, y+34)
	draw.Draw(img, field, image.NewUniform(setupDim), image.Point{}, draw.Src)
	draw.Draw(img, field.Inset(1), image.NewUniform(setupField), image.Point{}, draw.Src)
	text := string(s.input)
	if caret {
		text += "|"
	}
	drawText(img, s.body, fitLeft(s.body, text, field.Dx()-16), setupText, field.Min.X+8, field.Min.Y+(field.Dy()-lineHeight(s.body))/2)
	y = field.Max.Y + 10
	x := setupMargin
	row := func(label string, bw int, disabled bool, action func()) {
		s.buttons = append(s.buttons, setupButton{label: label, rect: image.Rect(x, y, x+bw, y+34),
			disabled: disabled, action: action})
		x += bw + 12
	}
	row(s.t(i18n.SetupAdd), 150, len(s.input) == 0, func() { s.addFolder(string(s.input)) })
	if s.browse != nil {
		row(s.t(i18n.SetupBrowse), 190, s.busy, func() { s.async(s.browse, 0, true) })
	}
	if s.paste != nil {
		row(s.t(i18n.SetupPaste), 150, s.busy, func() { s.async(s.paste, 5*time.Second, false) })
	}
	y += 44
	if s.status != "" {
		para(img, s.small, s.status, s.statusC, y, w)
	}

	bottom := setupH - setupMargin - 44
	para(img, s.small, s.t(i18n.NoGameDisclaimer), setupDim, bottom-56, w)
	x, y = setupMargin, bottom
	big := func(label string, bw int, disabled bool, action func()) {
		s.buttons = append(s.buttons, setupButton{label: label, rect: image.Rect(x, y, x+bw, y+44),
			disabled: disabled, action: action})
		x += bw + 16
	}
	big(s.t(i18n.NoGameGOG), 300, false, func() { openExternal(gogURL) })
	big(s.t(i18n.SetupStart), 180, !usable, func() { s.start = true })
	big(s.t(i18n.NoGameQuit), 130, false, func() { s.quit = true })

	for i, b := range s.buttons {
		c := setupButtonC
		if i == hover && !b.disabled {
			c = setupHover
		}
		draw.Draw(img, b.rect, image.NewUniform(c), image.Point{}, draw.Src)
		face := s.body
		if b.small {
			face = s.small
		}
		tc := color.Color(setupText)
		if b.disabled {
			tc = setupDim
		}
		adv := font.MeasureString(face, b.label).Ceil()
		drawText(img, face, b.label, tc, b.rect.Min.X+(b.rect.Dx()-adv)/2, b.rect.Min.Y+(b.rect.Dy()-lineHeight(face))/2)
	}
	return img
}

func lineHeight(face font.Face) int {
	m := face.Metrics()
	return (m.Ascent + m.Descent).Ceil()
}

// fitLeft shortens str to width w by dropping its start (paths: the end
// is the telling part).
func fitLeft(face font.Face, str string, w int) string {
	if font.MeasureString(face, str).Ceil() <= w {
		return str
	}
	r := []rune(str)
	for len(r) > 0 && font.MeasureString(face, "…"+string(r)).Ceil() > w {
		r = r[1:]
	}
	return "…" + string(r)
}

// fitRight shortens str to width w by dropping its end.
func fitRight(face font.Face, str string, w int) string {
	if font.MeasureString(face, str).Ceil() <= w {
		return str
	}
	r := []rune(str)
	for len(r) > 0 && font.MeasureString(face, string(r)+"…").Ceil() > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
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
	lineH := lineHeight(face) + 4
	indent := str[:len(str)-len(strings.TrimLeft(str, " "))]
	line := indent
	flush := func() {
		drawText(img, face, line, c, setupMargin, y)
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

func (s *setupScreen) Layout(int, int) (int, int) { return setupW, setupH }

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
