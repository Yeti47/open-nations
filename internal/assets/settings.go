package assets

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

const settingsSize = 46

// Settings is the an.cfg record. Backend flags and progression are preserved
// when the portable controls are edited.
type Settings struct {
	Graphics, Detail, EAX, Presentation byte
	Sound, ScrollInMenu                 bool
	Effects, Voice, Music               uint32
	Progress                            [4]uint32
	Autosave, Width, Height             uint32
}

func DefaultSettings() Settings {
	return Settings{Detail: 1, Presentation: 1, Sound: true, Effects: 100, Voice: 100, Music: 67,
		Progress: [4]uint32{0, 0, 0, 4}, Autosave: 1, Width: 1024, Height: 768}
}

func LoadSettings(path string) (Settings, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Settings{}, err
	}
	if len(b) != settingsSize {
		return Settings{}, fmt.Errorf("%s: settings size %d, want %d", path, len(b), settingsSize)
	}
	word := func(off int) uint32 { return binary.LittleEndian.Uint32(b[off:]) }
	s := Settings{Graphics: b[0], Detail: b[1], EAX: b[2], Presentation: b[45], Sound: b[3] != 0,
		ScrollInMenu: b[4] != 0, Effects: word(5), Voice: word(9), Music: word(13),
		Autosave: word(33), Width: word(37), Height: word(41)}
	for i := range s.Progress {
		s.Progress[i] = word(17 + 4*i)
	}
	return s, nil
}

func (s Settings) Marshal() []byte {
	b := make([]byte, settingsSize)
	b[0], b[1], b[2], b[45] = s.Graphics, s.Detail, s.EAX, s.Presentation
	if s.Sound {
		b[3] = 1
	}
	if s.ScrollInMenu {
		b[4] = 1
	}
	for i, word := range [...]uint32{s.Effects, s.Voice, s.Music, s.Progress[0], s.Progress[1], s.Progress[2], s.Progress[3], s.Autosave, s.Width, s.Height} {
		binary.LittleEndian.PutUint32(b[5+4*i:], word)
	}
	return b
}

// Write replaces an.cfg only once its new record has been written.
func (s Settings) Write(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".an-cfg-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(s.Marshal())
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
