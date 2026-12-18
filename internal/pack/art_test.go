package pack

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
)

// pngBytes is a w x h straight-alpha PNG.
func pngBytes(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	img.Set(0, 0, color.NRGBA{255, 0, 0, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// wavBytes is a short PCM WAV with the given format tag and bit depth.
func wavBytes(format, bits uint16) string {
	var b bytes.Buffer
	data := make([]byte, 64)
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + len(data)))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(format)
	w(uint16(1))
	w(uint32(22050))
	w(uint32(22050 * uint32(bits) / 8))
	w(uint16(bits / 8))
	w(bits)
	b.WriteString("data")
	w(uint32(len(data)))
	b.Write(data)
	return b.String()
}

func TestPackArtAndSounds(t *testing.T) {
	root := t.TempDir()
	writePack(t, root, "p", "", map[string]string{
		"objects/units.yaml": "new:\n  x: {extends: amazons.archer, sound: sound/draw.wav, art: art/x.yaml}\n" +
			"override:\n  amazons.barracks: {art: art/barracks.yaml, sound: sound/draw.wav}\n",
		"text/en.yaml": "objects:\n  p.x: {name: X}\n",
		"art/x.yaml": "hotspot: [8, 14]\nicon: icon.png\nsets:\n  walk: {sheet: walk.png, frame: [16, 16], frames: 2}\n" +
			"  work: inherit\n",
		"art/walk.png": pngBytes(t, 32, 128),
		"art/icon.png": pngBytes(t, 45, 45),
		"art/barracks.yaml": "hotspot: [40, 60]\nsite: {sheet: site.png, frame: [8, 8], frames: 10}\n" +
			"finished: {image: done.png}\ndoor: {sheet: door.png, frame: [4, 4], frames: 3, offset: [10, 20], fps: 10}\n" +
			"work: [{sheet: smoke.png, frame: [4, 4], frames: 2, offset: [1, 2], mode: pingpong}]\n",
		"art/site.png":      pngBytes(t, 80, 8),
		"art/done.png":      pngBytes(t, 64, 64),
		"art/door.png":      pngBytes(t, 12, 4),
		"art/smoke.png":     pngBytes(t, 8, 4),
		"sound/draw.wav":    wavBytes(1, 16),
		"sound/move.wav":    wavBytes(1, 8),
		"sound/sounds.yaml": "replace: {57: sound/move.wav}\n",
	})
	r := mustApply(t, root, "p")
	plain := t.TempDir()
	writePack(t, plain, "p", "", map[string]string{
		"objects/units.yaml": "new:\n  x: {extends: amazons.archer}\n",
		"text/en.yaml":       "objects:\n  p.x: {name: X}\n",
	})
	if d := mustApply(t, plain, "p").Digest; r.Digest != d {
		t.Errorf("art and sounds changed the digest: %s, without %s", r.Digest, d)
	}
	slot := r.IDs.Objects["p.x"]
	ux := r.Art[slot]
	if ux == nil || ux.Name != "p/p.x" || ux.HotX != 8 || ux.HotY != 14 || filepath.Base(ux.Icon) != "icon.png" {
		t.Fatalf("unit art = %+v", ux)
	}
	if s := ux.Sets[0]; s == nil || s.Frames != 2 || s.Rows != Facings || s.FrameW != 16 || !ux.Inherit[2] || ux.HasSet(3) {
		t.Errorf("unit sets = %+v inherit %v", ux.Sets, ux.Inherit)
	}
	b := r.Art[[2]int{0, 39}]
	if b == nil || b.Site == nil || b.Site.Frames != SiteStages || filepath.Base(b.Finished) != "done.png" ||
		b.Door == nil || b.Door.OffX != 10 || b.Door.FPS != 10 || len(b.Work) != 1 || b.Work[0].Mode != ModePingPong {
		t.Fatalf("building art = %+v", b)
	}
	if filepath.Base(r.Sounds[CustomSoundBase]) != "draw.wav" || filepath.Base(r.Sounds[57]) != "move.wav" || len(r.Sounds) != 2 {
		t.Errorf("sounds = %v", r.Sounds)
	}
	o, _ := r.ODB.At(slot[0], slot[1])
	bo, _ := r.ODB.At(0, 39)
	if o.Variant != CustomSoundBase || bo.Variant != CustomSoundBase {
		t.Errorf("sound ids = %d, %d; want one file, one id %d", o.Variant, bo.Variant, CustomSoundBase)
	}
}

func TestPackArtRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, art string
		files     map[string]string
		want      []string
	}{
		{"no hotspot", "icon: i.png\n", map[string]string{"art/i.png": "x"}, []string{"hotspot is required"}},
		{"sheet size", "hotspot: [0, 0]\nsets:\n  walk: {sheet: w.png, frame: [16, 16], frames: 2}\n",
			map[string]string{"art/w.png": "32x16"}, []string{"a.yaml:3", "need 32x128"}},
		{"icon size", "hotspot: [0, 0]\nicon: i.png\n", map[string]string{"art/i.png": "60x45"}, []string{"outside 1x1..50x50"}},
		{"not png", "hotspot: [0, 0]\nicon: i.png\n", map[string]string{"art/i.png": "x"}, []string{"a.yaml:2"}},
		{"unknown set", "hotspot: [0, 0]\nsets:\n  run: inherit\n", nil, []string{`unknown key "run"`}},
		{"site field", "hotspot: [0, 0]\nsite: inherit\n", nil, []string{`unknown key "site"`}},
		{"outside", "hotspot: [0, 0]\nicon: ../../i.png\n", nil, []string{"leaves the pack"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			files := map[string]string{"objects/o.yaml": "override:\n  amazons.archer: {art: art/a.yaml}\n", "art/a.yaml": tc.art}
			for k, v := range tc.files {
				var w, h int
				if n, _ := fmt.Sscanf(v, "%dx%d", &w, &h); n == 2 {
					v = pngBytes(t, w, h)
				}
				files[k] = v
			}
			writePack(t, root, "p", "", files)
			_, err := applyIDs(t, root, "p")
			if err == nil {
				t.Fatal("accepted")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
	// A building's site must have the ten build stages.
	root := t.TempDir()
	writePack(t, root, "p", "", map[string]string{
		"objects/o.yaml": "override:\n  amazons.barracks: {art: a.yaml}\n",
		"a.yaml":         "hotspot: [0, 0]\nsite: {sheet: s.png, frame: [8, 8], frames: 9}\n",
		"s.png":          pngBytes(t, 72, 8),
	})
	if _, err := applyIDs(t, root, "p"); err == nil || !strings.Contains(err.Error(), "exactly 10 frames") {
		t.Errorf("site with 9 frames: %v", err)
	}
	// Float WAVs are refused (ebiten's decoder cannot play them).
	root = t.TempDir()
	writePack(t, root, "p", "", map[string]string{
		"objects/o.yaml": "override:\n  amazons.archer: {sound: f.wav}\n",
		"f.wav":          wavBytes(3, 32),
	})
	if _, err := applyIDs(t, root, "p"); err == nil || !strings.Contains(err.Error(), "not PCM") {
		t.Errorf("float WAV: %v", err)
	}
}
