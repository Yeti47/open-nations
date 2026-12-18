package pack

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"

	"go.yaml.in/yaml/v3"
)

// Pack sounds. Sound ids are presentation only (.odb +0x08, the object's
// effect, played at its sound_frame): they never enter the digest.

// Sound id ranges: the shipped effects are Sfx_001..069; pack sounds are
// allocated from 70 in pack, file and record order.
const (
	OriginalSounds  = 69
	CustomSoundBase = 70
	MaxSoundID      = 999 // the sfx_NNN.wav key
)

// checkWAV accepts what ebiten's audio/wav decodes: RIFF/WAVE, PCM
// (format 1), mono or stereo, 8 or 16 bit.
func checkWAV(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var head [12]byte
	if _, err := io.ReadFull(f, head[:]); err != nil || string(head[0:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return fmt.Errorf("not a RIFF/WAVE file")
	}
	for {
		var ch [8]byte
		if _, err := io.ReadFull(f, ch[:]); err != nil {
			return fmt.Errorf("no fmt chunk")
		}
		size := int64(binary.LittleEndian.Uint32(ch[4:]))
		if string(ch[0:4]) != "fmt " {
			if _, err := f.Seek(size+size&1, io.SeekCurrent); err != nil {
				return fmt.Errorf("no fmt chunk")
			}
			continue
		}
		if size < 16 {
			return fmt.Errorf("short fmt chunk")
		}
		var fmtc [16]byte
		if _, err := io.ReadFull(f, fmtc[:]); err != nil {
			return fmt.Errorf("short fmt chunk")
		}
		format := binary.LittleEndian.Uint16(fmtc[0:])
		channels := binary.LittleEndian.Uint16(fmtc[2:])
		bits := binary.LittleEndian.Uint16(fmtc[14:])
		switch {
		case format != 1:
			return fmt.Errorf("format %d is not PCM (1); extensible, float and compressed WAVs are not played", format)
		case channels != 1 && channels != 2:
			return fmt.Errorf("%d channels (mono or stereo)", channels)
		case bits != 8 && bits != 16:
			return fmt.Errorf("%d bits per sample (8 or 16)", bits)
		}
		return nil
	}
}

// soundFile resolves and checks a pack sound path and gives it an id,
// once per file and pack.
func (l *loader) soundFile(d doc, n *yaml.Node, rel string) (int, bool) {
	path, err := inside(l.dir, l.dir, rel)
	if err != nil {
		l.errs.add(d.at(n), "%v", err)
		return 0, false
	}
	if id, ok := l.soundIDs[path]; ok {
		return id, true
	}
	if err := checkWAV(path); err != nil {
		l.errs.add(d.at(n), "%s: %v", rel, err)
		return 0, false
	}
	if l.nextSound > MaxSoundID {
		l.errs.add(d.at(n), "more than %d pack sounds", MaxSoundID-CustomSoundBase+1)
		return 0, false
	}
	id := l.nextSound
	l.nextSound++
	l.soundIDs[path] = id
	l.sounds[id] = path
	return id, true
}

// soundsFile decodes sound/sounds.yaml: replace: {<original id>: <file>} and
// named: {<name>: <file>}, the pack's sounds for sim scripts (message(...,
// sound = name)). A named file gets an id like an object's sound: once per
// file, in file order.
func (l *loader) soundsFile(d doc) {
	if d.root == nil {
		return
	}
	d.fields(d.root, l.errs, map[string]bool{"replace": true, "named": true}, func(section string, _, v *yaml.Node) {
		if section == "named" {
			l.namedSounds(d, v)
			return
		}
		for _, p := range d.pairs(v, l.errs) {
			id, ok := d.integer(p.key, l.errs)
			if !ok {
				continue
			}
			if id < 1 || id > OriginalSounds {
				l.errs.add(d.at(p.key), "sound %d is not an original effect (1..%d)", id, OriginalSounds)
				continue
			}
			rel, ok := d.str(p.val, l.errs)
			if !ok {
				continue
			}
			path, err := inside(l.dir, l.dir, rel)
			if err != nil {
				l.errs.add(d.at(p.val), "%v", err)
				continue
			}
			if err := checkWAV(path); err != nil {
				l.errs.add(d.at(p.val), "%s: %v", rel, err)
				continue
			}
			l.sounds[int(id)] = path // a later pack wins
		}
	})
}

// namedSounds decodes sounds.yaml's named: section.
func (l *loader) namedSounds(d doc, v *yaml.Node) {
	for _, p := range d.pairs(v, l.errs) {
		name, ok := d.str(p.key, l.errs)
		if !ok {
			continue
		}
		if !idPattern.MatchString(name) {
			l.errs.add(d.at(p.key), "sound name %q must match [a-z0-9_]+", name)
			continue
		}
		rel, ok := d.str(p.val, l.errs)
		if !ok {
			continue
		}
		id, ok := l.soundFile(d, p.val, rel)
		if !ok {
			continue
		}
		if l.soundNames[l.pack] == nil {
			l.soundNames[l.pack] = map[string]int{}
		}
		l.soundNames[l.pack][name] = id
	}
}
