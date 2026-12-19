package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ebitengine/oto/v3"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"

	"github.com/Yeti47/open-nations/internal/assets"
)

const audioRate = 44100

// buttonSound is the sound table entry of a pressed interface button.
const buttonSound = 42

// Interface sounds (sound table).
const (
	selectSound      = 43 // a non-empty selection
	moveOrderSound   = 57 // move order 0x14, also from the minimap
	targetOrderSound = 58 // target order 0x15
	groupRecallSound = 68 // control group recall
	groupAssignSound = 69 // control group assign (Ctrl)
)

type musicMode int

const (
	musicStopped musicMode = iota
	musicMenu
	musicGame
)

type soundPlayer struct {
	*oto.Player
	file *os.File
	gain float64
}

func (p *soundPlayer) close() {
	if p != nil {
		_ = p.Close()
		if p.file != nil {
			_ = p.file.Close()
		}
	}
}

// gameAudio owns session-independent audio. Effects and speech are small
// PCM clips; music streams from disk and is closed on mode changes.
type gameAudio struct {
	ctx                    *oto.Context
	ready                  <-chan struct{}
	failed                 bool
	soundDir, musicDir     string
	settings               assets.Settings
	files                  map[string]string
	packFiles              map[string]string // content packs' sounds by key
	clips                  map[string][]byte
	effects                []*soundPlayer
	voice, music           *soundPlayer
	mentorQueue            []int
	menuTrack, first, last int
	nextTrack              int
	musicMode              musicMode
	nextAmbient            time.Time
	// master scales every level: 1 is the original's levels.
	// [enhancement] master_volume
	master float64
}

func newGameAudio(dir string, settings assets.Settings) *gameAudio {
	a := &gameAudio{settings: settings, master: 1}
	a.useData(dir)
	return a
}

// useData points the audio at an install's Data directory (its Sound/,
// CDAudio.ini and ../Bin/music) and drops the cached clips. A language
// switch calls it on the running audio: oto allows one context per process.
func (a *gameAudio) useData(dir string) {
	a.stopVoice()
	a.stopMusic()
	a.stopEffects()
	a.soundDir = assets.ResolvePath(filepath.Join(dir, "Sound"))
	a.musicDir = assets.ResolvePath(filepath.Join(dir, "..", "Bin", "music"))
	a.menuTrack, a.first, a.last = 2, 3, 11
	a.files, a.clips = make(map[string]string), make(map[string][]byte)
	_ = filepath.WalkDir(a.soundDir, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".wav") {
			rel, _ := filepath.Rel(a.soundDir, path)
			a.files[strings.ToLower(filepath.ToSlash(rel))] = path
		}
		return nil
	})
	if b, err := os.ReadFile(assets.ResolvePath(filepath.Join(dir, "CDAudio.ini"))); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			key, value, _ := strings.Cut(line, "=")
			n, _ := strconv.Atoi(strings.TrimSpace(value))
			if n < 1 || n > 99 {
				continue
			}
			switch strings.ToUpper(strings.TrimSpace(key)) {
			case "MENU":
				a.menuTrack = n
			case "FIRST":
				a.first = n
			case "LAST":
				a.last = n
			}
		}
	}
}

func (a *gameAudio) context() *oto.Context {
	if a.failed {
		return nil
	}
	if a.ctx == nil {
		ctx, ready, err := oto.NewContext(&oto.NewContextOptions{SampleRate: audioRate,
			ChannelCount: 2, Format: oto.FormatSignedInt16LE, ApplicationName: "Open Nations"})
		if err != nil {
			a.disable(err)
			return nil
		}
		a.ctx, a.ready = ctx, ready
	}
	return a.ctx
}

// isReady reports whether the context can play now, consuming its ready
// signal (as update does) without blocking.
func (a *gameAudio) isReady() bool {
	if a == nil || a.failed || a.ctx == nil {
		return false
	}
	if a.ready != nil {
		select {
		case <-a.ready:
			a.ready = nil
		default:
			return false
		}
	}
	return a.ctx.Err() == nil
}

func (a *gameAudio) disable(err error) {
	log.Printf("game: audio unavailable: %v", err)
	a.failed = true
	a.close()
}

func volume(percent uint32) float64 { return float64(min(percent, 100)) / 100 }

// level is a slider's volume scaled by the master volume.
func (a *gameAudio) level(percent uint32) float64 {
	return volume(percent) * a.master // [enhancement] master_volume
}

// setMaster changes the master volume (0..1) and rescales what plays.
// [enhancement] master_volume
func (a *gameAudio) setMaster(level float64) {
	if a == nil || a.master == level {
		return
	}
	a.master = min(max(level, 0), 1)
	a.apply(a.settings)
}

func (a *gameAudio) clip(key string, level float64) *soundPlayer {
	if a == nil || a.failed || !a.settings.Sound || level <= 0 {
		return nil
	}
	pcm := a.decodeClip(key)
	if len(pcm) == 0 {
		return nil
	}
	ctx := a.context()
	if ctx == nil {
		return nil
	}
	p := ctx.NewPlayer(bytes.NewReader(pcm))
	p.SetVolume(level)
	p.Play()
	return &soundPlayer{Player: p}
}

// setPackSounds plays the content packs' WAVs for their effect ids: new
// ids from 70 and replacements of the shipped 1..69.
// [enhancement] content_packs
func (a *gameAudio) setPackSounds(sounds map[int]string) {
	if a == nil {
		return
	}
	a.stopEffects()
	a.packFiles = map[string]string{}
	for id, path := range sounds {
		a.packFiles[sfxKey(id)] = path
	}
	a.clips = make(map[string][]byte)
}

func sfxKey(id int) string { return fmt.Sprintf("sfx_%03d.wav", id) }

func (a *gameAudio) decodeClip(key string) []byte {
	pcm, cached := a.clips[key]
	if !cached {
		path := a.packFiles[key]
		if path == "" {
			path = a.files[key]
		}
		if path != "" {
			if f, err := os.Open(path); err == nil {
				if s, err := wav.DecodeWithSampleRate(audioRate, f); err == nil {
					if decoded, err := io.ReadAll(s); err == nil {
						pcm = decoded
					}
				}
				_ = f.Close()
			}
		}
		a.clips[key] = pcm
	}
	return pcm
}

func (a *gameAudio) effect(id int) { a.effectAt(id, 1) }

func (a *gameAudio) effectAt(id int, gain float64) {
	if a == nil || id <= 0 || len(a.effects) >= 24 {
		return
	}
	if p := a.clip(sfxKey(id), a.level(a.settings.Effects)*gain); p != nil {
		p.gain = gain
		a.effects = append(a.effects, p)
	}
}

func briefingSoundKey(mapFile string) string {
	name := filepath.Base(strings.ReplaceAll(mapFile, "\\", "/"))
	if ext := filepath.Ext(name); ext != "" && len(name) > len(ext) {
		return "mission/" + strings.ToLower(strings.TrimSuffix(name, ext)) + ".wav"
	}
	return ""
}

func (a *gameAudio) briefing(mapFile string) {
	if a != nil {
		a.stopVoice()
		a.voice = a.clip(briefingSoundKey(mapFile), a.level(a.settings.Voice))
	}
}

func (a *gameAudio) stopEffects() {
	if a != nil {
		for _, p := range a.effects {
			p.close()
		}
		a.effects = nil
	}
}

func (a *gameAudio) mentor(id int, queue bool) {
	if a == nil || !a.settings.Sound || a.settings.Voice == 0 {
		return
	}
	if a.voice != nil && a.voice.IsPlaying() {
		if queue && len(a.mentorQueue) < 32 {
			a.mentorQueue = append(a.mentorQueue, id)
		}
		return
	}
	a.voice.close()
	a.voice = a.clip(fmt.Sprintf("mentor/%03d.wav", id), a.level(a.settings.Voice))
}

func (a *gameAudio) stopVoice() {
	if a != nil {
		a.voice.close()
		a.voice, a.mentorQueue = nil, nil
	}
}

func (a *gameAudio) stopMusic() {
	if a != nil {
		a.music.close()
		a.music, a.musicMode = nil, musicStopped
	}
}

func (a *gameAudio) apply(settings assets.Settings) {
	if a == nil {
		return
	}
	a.settings = settings
	if !settings.Sound || settings.Effects == 0 {
		a.stopEffects()
	} else {
		for _, p := range a.effects {
			p.SetVolume(a.level(settings.Effects) * p.gain)
		}
	}
	if !settings.Sound || settings.Voice == 0 {
		a.stopVoice()
	} else if a.voice != nil {
		a.voice.SetVolume(a.level(settings.Voice))
	}
	if a.music != nil {
		a.music.SetVolume(audibleVolume(settings.Sound, settings.Music) * a.master)
	}
}

func audibleVolume(enabled bool, percent uint32) float64 {
	if !enabled {
		return 0
	}
	return volume(percent)
}

func (a *gameAudio) update(mode musicMode, now time.Time) {
	if a == nil || a.failed {
		return
	}
	if a.ready != nil {
		select {
		case <-a.ready:
			a.ready = nil
		default:
			return
		}
	}
	if a.ctx != nil && a.ctx.Err() != nil {
		a.disable(a.ctx.Err())
		return
	}
	kept := a.effects[:0]
	for _, p := range a.effects {
		if p.IsPlaying() {
			kept = append(kept, p)
		} else {
			p.close()
		}
	}
	clear(a.effects[len(kept):])
	a.effects = kept
	if a.voice != nil && !a.voice.IsPlaying() {
		a.voice.close()
		a.voice = nil
	}
	for a.voice == nil && len(a.mentorQueue) > 0 {
		id := a.mentorQueue[0]
		a.mentorQueue = a.mentorQueue[1:]
		a.mentor(id, false)
	}
	if mode != a.musicMode {
		a.music.close()
		a.music, a.musicMode, a.nextTrack = nil, mode, a.first
		a.nextAmbient = time.Time{}
	}
	if mode == musicGame && a.settings.Sound && a.settings.Effects != 0 {
		if a.nextAmbient.IsZero() {
			a.nextAmbient = now.Add(time.Duration(5000+rand.IntN(15000)) * time.Millisecond)
		} else if !now.Before(a.nextAmbient) {
			a.effect(32 + rand.IntN(8))
			a.nextAmbient = now.Add(time.Duration(5000+rand.IntN(15000)) * time.Millisecond)
		}
	}
	if mode == musicStopped || !a.settings.Sound || a.settings.Music == 0 || a.nextTrack < 0 {
		return
	}
	if a.music != nil && a.music.IsPlaying() {
		return
	}
	a.music.close()
	a.music = nil
	if mode == musicMenu {
		a.music = a.openTrack(a.menuTrack)
	} else {
		last := max(a.first, a.last)
		for range last - a.first + 1 {
			a.music = a.openTrack(a.nextTrack)
			a.nextTrack = a.first + (a.nextTrack-a.first+1)%(last-a.first+1)
			if a.music != nil {
				break
			}
		}
	}
	if a.music == nil {
		a.nextTrack = -1 // no tracks for this mode in this installation
	}
}

func (a *gameAudio) openTrack(track int) *soundPlayer {
	f, err := os.Open(assets.ResolvePath(filepath.Join(a.musicDir, fmt.Sprintf("Track%02d.ogg", track))))
	if err != nil {
		return nil
	}
	s, err := vorbis.DecodeWithSampleRate(audioRate, f)
	if err != nil {
		_ = f.Close()
		return nil
	}
	ctx := a.context()
	if ctx == nil {
		_ = f.Close()
		return nil
	}
	p := ctx.NewPlayer(s)
	p.SetVolume(a.level(a.settings.Music))
	p.Play()
	return &soundPlayer{Player: p, file: f}
}

func (a *gameAudio) close() {
	if a != nil {
		a.stopVoice()
		a.stopMusic()
		a.stopEffects()
	}
}
