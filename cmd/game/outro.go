package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/color"
	"io"
	"log"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/ebitengine/oto/v3"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/i18n"
)

var outroFiles = [...]string{"outro-am.avi", "outro-pi.avi", "outro-sa.avi"}

// introFile is the startup video: the original plays Data\intro.avi in a
// video item whose completion opens the main menu; without the file it
// opens the menu at once.
const introFile = "intro.avi"

// The video item's destination RECT +0x14..+0x20: the frame at
// (0, 60) of the 640×480 window.
const (
	videoScreenW, videoScreenH = 640, 480
	videoX, videoY             = 0, 0x3C
)

// audioWaitLimit bounds how long the video waits for the audio context
// before it plays silently on the wall clock.
const audioWaitLimit = time.Second

// videoPlayback is the queue item: the AVI is decoded in process and
// drawn in the game window.
type videoPlayback struct {
	avi     *assets.AVI
	dec     *assets.Cinepak
	buf     []byte
	decoded int // frames applied to dec
	img     *ebiten.Image
	dirty   bool

	now     func() time.Time
	opened  time.Time // when playback was requested
	started time.Time // wall-clock origin once playing
	playing bool

	ctx    *gameAudio
	pcm    io.ReadSeeker // resampled PCM until the player exists
	volume float64
	audio  *oto.Player
	read   *countingReader
}

// countingReader counts the bytes oto has pulled; minus the player's
// buffer that is the audio position.
type countingReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// openVideo indexes path and prepares its PCM stream. sound/percent are
// the settings' sound switch and voice volume.
func openVideo(path string, audio *gameAudio, sound bool, percent uint32) (*videoPlayback, error) {
	avi, err := assets.OpenAVI(path)
	if err != nil {
		return nil, err
	}
	if avi.VideoCodec != "cvid" || len(avi.Frames) == 0 || avi.Width <= 0 || avi.Height <= 0 {
		_ = avi.Close()
		return nil, errors.New("not a Cinepak video")
	}
	p := &videoPlayback{avi: avi, dec: assets.NewCinepak(avi.Width, avi.Height), now: time.Now}
	p.opened = p.now()
	if audio != nil && sound && percent != 0 && len(avi.Audio) > 0 && audio.context() != nil {
		pcm, err := videoPCM(avi)
		if err != nil {
			log.Printf("game: video audio unavailable: %v", err)
		} else {
			p.ctx, p.pcm, p.volume = audio, pcm, volume(percent)
		}
	}
	return p, nil
}

// videoPCM reads the AVI's PCM chunks into a WAV image and resamples it to
// the audio context's rate.
func videoPCM(avi *assets.AVI) (io.ReadSeeker, error) {
	if avi.BitsPerSample != 16 || avi.Channels < 1 || avi.Channels > 2 || avi.SampleRate <= 0 {
		return nil, errors.New("unsupported PCM layout")
	}
	var size int
	for _, c := range avi.Audio {
		size += int(c.Size)
	}
	const header = 44
	w := make([]byte, header, header+size)
	copy(w, "RIFF")
	binary.LittleEndian.PutUint32(w[4:], uint32(header-8+size))
	copy(w[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(w[16:], 16)
	binary.LittleEndian.PutUint16(w[20:], 1)
	binary.LittleEndian.PutUint16(w[22:], uint16(avi.Channels))
	binary.LittleEndian.PutUint32(w[24:], uint32(avi.SampleRate))
	align := avi.Channels * 2
	binary.LittleEndian.PutUint32(w[28:], uint32(avi.SampleRate*align))
	binary.LittleEndian.PutUint16(w[32:], uint16(align))
	binary.LittleEndian.PutUint16(w[34:], 16)
	copy(w[36:], "data")
	binary.LittleEndian.PutUint32(w[40:], uint32(size))
	for _, c := range avi.Audio {
		chunk, err := avi.ReadChunk(c, w[len(w):len(w)+int(c.Size)])
		if err != nil {
			return nil, err
		}
		w = w[:len(w)+len(chunk)]
	}
	return wav.DecodeWithSampleRate(audioRate, bytes.NewReader(w))
}

// clock is the playback time: the audio position, else the wall clock.
func (p *videoPlayback) clock() float64 {
	if p.audio != nil {
		played := p.read.n.Load() - int64(p.audio.BufferedSize())
		return max(float64(played)/float64(audioRate*4), 0)
	}
	return p.now().Sub(p.started).Seconds()
}

// update starts the audio when the context is ready, decodes the frames
// due by the clock and reports whether the video has ended.
func (p *videoPlayback) update() (bool, error) {
	if !p.playing {
		if p.pcm != nil && !p.ctx.isReady() {
			if p.now().Sub(p.opened) < audioWaitLimit {
				return false, nil
			}
			p.pcm = nil // play silently
		}
		if p.pcm != nil {
			p.read = &countingReader{r: p.pcm}
			p.audio = p.ctx.ctx.NewPlayer(p.read)
			p.audio.SetVolume(p.volume)
			p.audio.Play()
			p.pcm = nil
		}
		p.started, p.playing = p.now(), true
	}
	due := int(p.clock()/p.avi.FrameDuration()) + 1
	due = min(due, len(p.avi.Frames))
	for p.decoded < due {
		var err error
		if p.buf, err = p.avi.ReadChunk(p.avi.Frames[p.decoded], p.buf); err != nil {
			return true, err
		}
		if err := p.dec.Decode(p.buf); err != nil {
			return true, err
		}
		p.decoded++
		p.dirty = true
	}
	if p.decoded < len(p.avi.Frames) {
		return false, nil
	}
	if p.audio != nil && p.audio.IsPlaying() {
		return false, nil
	}
	// The last frame stays up for its own duration on the silent path.
	return p.audio != nil || p.clock() >= float64(len(p.avi.Frames))*p.avi.FrameDuration(), nil
}

// draw renders the 640×480 video screen scaled into the window.
func (p *videoPlayback) draw(screen *ebiten.Image) {
	screen.Fill(color.Black)
	if p.decoded == 0 {
		return
	}
	if p.img == nil {
		p.img = ebiten.NewImage(p.avi.Width, p.avi.Height)
		p.dirty = true
	}
	if p.dirty {
		p.img.WritePixels(p.dec.Image().Pix)
		p.dirty = false
	}
	sw, sh := float64(screen.Bounds().Dx()), float64(screen.Bounds().Dy())
	scale := min(sw/videoScreenW, sh/videoScreenH)
	if scale <= 0 {
		return
	}
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Translate(videoX, videoY)
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate((sw-videoScreenW*scale)/2, (sh-videoScreenH*scale)/2)
	screen.DrawImage(p.img, op)
}

// close is the destructor the original's cleanup (stream released).
func (p *videoPlayback) close() {
	if p.audio != nil {
		p.audio.Pause()
		_ = p.audio.Close()
		p.audio = nil
	}
	if p.img != nil {
		p.img.Deallocate()
		p.img = nil
	}
	_ = p.avi.Close()
}

func (a *app) startOutro(faction int) {
	a.menu = newMainMenu()
	a.menuNotice(a.menu, i18n.CampaignComplete, nil)
	if faction < 0 || faction >= len(outroFiles) {
		return
	}
	a.playVideo(outroFiles[faction])
}

// startIntro: the intro video, then the menu.
func (a *app) startIntro() {
	a.menu = newMainMenu()
	a.playVideo(introFile)
}

// playVideo plays a Data video over the menu set by the caller (the
// completion callback's screen); a missing or undecodable file skips it.
func (a *app) playVideo(name string) {
	if a.cfg == nil {
		return
	}
	if a.cfg.audio != nil {
		a.cfg.audio.stopMusic()
		a.cfg.audio.stopEffects()
	}
	s := a.cfg.settings
	playback, err := openVideo(filepath.Join(a.cfg.dir, name), a.cfg.audio, s.Sound, s.Voice)
	if err != nil {
		log.Printf("game: video %s unavailable: %v", name, err)
		return
	}
	a.outro = playback
}

func (a *app) updateOutro() error {
	// The creators call ShowCursor(0); the destructor shows it again and
	// the menu's update restores the visible cursor.
	if ebiten.CursorMode() != ebiten.CursorModeHidden {
		ebiten.SetCursorMode(ebiten.CursorModeHidden)
	}
	ended := inpututil.IsKeyJustPressed(ebiten.KeyEscape) || inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft)
	if !ended {
		var err error
		if ended, err = a.outro.update(); err != nil {
			log.Printf("game: video ended: %v", err)
		}
	}
	if ended {
		a.stopVideo()
	}
	return nil
}

func (a *app) stopVideo() {
	if a.outro != nil {
		a.outro.close()
		a.outro = nil
		ebiten.SetCursorMode(ebiten.CursorModeVisible)
	}
}

func (a *app) closeMedia() {
	if a.outro != nil { // the game loop has ended: no cursor change
		a.outro.close()
		a.outro = nil
	}
	if a.cfg != nil {
		a.cfg.audio.close()
	}
}
