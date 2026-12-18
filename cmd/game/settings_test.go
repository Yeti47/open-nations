package main

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
	"github.com/Yeti47/open-nations/internal/ui"
)

func TestSettingsMenuPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "an.cfg")
	settings := assets.DefaultSettings()
	settings.EAX = 1
	a := &app{cfg: &sessionConfig{settingsPath: path, settings: settings, fixedWindow: true},
		menu: &ui.MenuState{Screen: ui.MenuPause, InGame: true}, paused: &game{}}
	click := func(x, y int) {
		t.Helper()
		if err := a.clickMenu(x, y); err != nil {
			t.Fatal(err)
		}
	}
	click(400, 366) // in-game Settings
	click(400, 365) // Sound
	if a.menu.Screen != ui.MenuSoundSettings {
		t.Fatalf("screen = %d, want Sound settings", a.menu.Screen)
	}
	a.changeVolume(0, ui.SoundTracks[0].Min.X)
	a.changeVolume(1, ui.SoundTracks[1].Max.X-1)
	a.applySettings()
	click(400, 513) // back to Settings
	click(400, 335) // Graphics
	click(400, 352) // resolution
	if a.paused.layout.MapWidth() != 608 {
		t.Fatal("paused session did not pick up 800×600")
	}
	click(400, 513)
	click(400, 395) // Control
	click(400, 352) // scroll over menu
	click(400, 395) // autosave 10 -> 20 minutes
	click(400, 513)
	click(400, 513)
	if a.menu.Screen != ui.MenuPause || !a.paused.scrollInMenu {
		t.Fatal("Settings did not return to pause or apply menu scrolling")
	}
	got, err := assets.LoadSettings(path)
	if err != nil || got.Effects != 0 || got.Music != 100 || got.Width != 800 ||
		got.Height != 600 || !got.ScrollInMenu || got.Autosave != 2 || got.EAX != 1 {
		t.Fatalf("persisted settings = %+v, err=%v", got, err)
	}
}

func TestShippedAudioAssets(t *testing.T) {
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "Sound")); os.IsNotExist(err) {
		t.Skip("original audio not present")
	}
	a := newGameAudio(dir, assets.DefaultSettings())
	if a.menuTrack != 2 || a.first != 3 || a.last != 11 {
		t.Fatalf("unexpected playlist: %d / %d..%d", a.menuTrack, a.first, a.last)
	}
	if got := briefingSoundKey(`Folder\Amazon0.DVM`); got != "mission/amazon0.wav" {
		t.Fatalf("briefing key = %q", got)
	}
	if got := briefingSoundKey(""); got != "" {
		t.Fatalf("map-less briefing key = %q", got)
	}
	for key := range a.files {
		if pcm := a.decodeClip(key); len(pcm) == 0 || len(pcm)%4 != 0 {
			t.Errorf("%s does not decode to stereo PCM", key)
		}
	}
	for _, key := range []string{"sfx_006.wav", "mentor/001.wav"} {
		if len(a.decodeClip(key)) == 0 {
			t.Errorf("missing %q", key)
		}
	}
	f, err := os.Open(filepath.Join(a.musicDir, "Track02.ogg"))
	if os.IsNotExist(err) {
		t.Skip("GOG music not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	stream, err := vorbis.DecodeWithSampleRate(audioRate, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(stream, make([]byte, 4096)); err != nil {
		t.Fatal(err)
	}
}

func TestOutroFallsBackOnBadFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, outroFiles[1]), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &sessionConfig{dir: dir}}
	a.startOutro(1)
	if a.outro != nil || a.menu.Screen != ui.MenuMain || a.menu.Notice != "Campaign complete!" {
		t.Fatalf("undecodable outro left the app in the wrong state: %+v", a.menu)
	}
}

func TestIntroFallsBackToMenu(t *testing.T) {
	a := &app{cfg: &sessionConfig{dir: t.TempDir()}}
	a.startIntro() // no intro.avi: the original calls at once
	if a.outro != nil || a.menu == nil || a.menu.Screen != ui.MenuMain || a.menu.Notice != "" {
		t.Fatalf("intro fallback: outro=%v menu=%+v", a.outro, a.menu)
	}
}

// testCinepakAVI builds a two-frame 8×4 Cinepak AVI at 15 fps: frame 0 is
// a V1 key frame (left block red, right block blue), frame 1 an inter
// frame that changes only the right block to the codebook's grey entry.
func testCinepakAVI() []byte {
	chunk := func(id string, body []byte) []byte {
		b := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(body)))
		b = append(b, body...)
		if len(body)%2 == 1 {
			b = append(b, 0)
		}
		return b
	}
	list := func(kind string, parts ...[]byte) []byte {
		body := []byte(kind)
		for _, p := range parts {
			body = append(body, p...)
		}
		return chunk("LIST", body)
	}
	be24 := func(b []byte, v int) []byte { return append(b, byte(v>>16), byte(v>>8), byte(v)) }
	frame := func(stripID byte, chunks []byte) []byte {
		f := be24([]byte{0}, 10+12+len(chunks))
		f = binary.BigEndian.AppendUint16(f, 8)
		f = binary.BigEndian.AppendUint16(f, 4)
		f = binary.BigEndian.AppendUint16(f, 1)
		s := be24([]byte{stripID}, 12+len(chunks))
		s = binary.BigEndian.AppendUint16(s, 0) // relative top
		s = binary.BigEndian.AppendUint16(s, 0)
		s = binary.BigEndian.AppendUint16(s, 4)
		s = binary.BigEndian.AppendUint16(s, 8)
		return append(append(f, s...), chunks...)
	}
	// V1 codebook (0x22): entry 0 pure red, 1 pure blue, 2 grey (y 128).
	cb := []byte{76, 76, 76, 76, 218, 95, 29, 29, 29, 29, 127, 241, 128, 128, 128, 128, 0, 0}
	cbChunk := be24([]byte{0x22}, 4+len(cb))
	cbChunk = append(cbChunk, cb...)
	key := be24([]byte{0x32}, 4+2)
	key = append(key, 0, 1)
	inter := be24([]byte{0x31}, 4+4+1)
	inter = append(inter, 0x40, 0, 0, 0, 2) // skip; coded, V1; index 2
	f0 := frame(0x10, append(append([]byte{}, cbChunk...), key...))
	f1 := frame(0x11, inter)

	strh := func(kind, handler string, scale, rate uint32) []byte {
		b := append([]byte(kind), handler...)
		b = append(b, make([]byte, 12)...)
		b = binary.LittleEndian.AppendUint32(b, scale)
		b = binary.LittleEndian.AppendUint32(b, rate)
		return chunk("strh", append(b, make([]byte, 28)...))
	}
	bih := binary.LittleEndian.AppendUint32(nil, 40)
	bih = binary.LittleEndian.AppendUint32(bih, 8)
	bih = binary.LittleEndian.AppendUint32(bih, 4)
	bih = append(bih, 1, 0, 24, 0)
	bih = append(bih, "cvid"...)
	bih = append(bih, make([]byte, 20)...)
	wfx := []byte{1, 0, 2, 0}
	wfx = binary.LittleEndian.AppendUint32(wfx, 22050)
	wfx = binary.LittleEndian.AppendUint32(wfx, 88200)
	wfx = append(wfx, 4, 0, 16, 0)
	hdrl := list("hdrl", chunk("avih", make([]byte, 56)),
		list("strl", strh("vids", "cvid", 1, 15), chunk("strf", bih)),
		list("strl", strh("auds", "\x00\x00\x00\x00", 1, 22050), chunk("strf", wfx)))
	movi := list("movi", chunk("00dc", f0), chunk("01wb", make([]byte, 5880)), chunk("00dc", f1))
	body := append([]byte("AVI "), hdrl...)
	body = append(body, movi...)
	return chunk("RIFF", body)
}

func TestVideoPlaysInWindow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, outroFiles[2]), testCinepakAVI(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &sessionConfig{dir: dir}}
	a.startOutro(2)
	if a.outro == nil {
		t.Fatal("outro did not start")
	}
	t.Cleanup(a.closeMedia)
	p := a.outro
	clock := time.Unix(0, 0)
	p.now = func() time.Time { return clock }
	px := func(x, y int) [3]byte {
		i := y*p.dec.Image().Stride + x*4
		return [3]byte(p.dec.Image().Pix[i : i+3])
	}
	if ended, err := p.update(); ended || err != nil || p.decoded != 1 {
		t.Fatalf("first update: ended=%v err=%v decoded=%d", ended, err, p.decoded)
	}
	if px(0, 0) != [3]byte{255, 0, 0} || px(7, 3) != [3]byte{0, 0, 255} {
		t.Fatalf("key frame = %v %v", px(0, 0), px(7, 3))
	}
	clock = clock.Add(70 * time.Millisecond) // second frame due at 66.7 ms
	if ended, err := p.update(); ended || err != nil || p.decoded != 2 {
		t.Fatalf("second update: ended=%v err=%v decoded=%d", ended, err, p.decoded)
	}
	if px(0, 0) != [3]byte{255, 0, 0} || px(7, 3) != [3]byte{128, 128, 128} {
		t.Fatalf("inter frame = %v %v", px(0, 0), px(7, 3))
	}
	clock = clock.Add(70 * time.Millisecond)
	if ended, err := p.update(); !ended || err != nil {
		t.Fatalf("end: ended=%v err=%v", ended, err)
	}
}

// TestVideoPCMResamples reads a shipped video's PCM through the resampler
// the player feeds to the audio context (22050 Hz → audioRate).
func TestVideoPCMResamples(t *testing.T) {
	path := testdata.EN("Data", outroFiles[0])
	if _, err := os.Stat(path); err != nil {
		t.Skip("original video not present")
	}
	avi, err := assets.OpenAVI(path)
	if err != nil {
		t.Fatal(err)
	}
	defer avi.Close()
	pcm, err := videoPCM(avi)
	if err != nil {
		t.Fatal(err)
	}
	n, err := pcm.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	if seconds := float64(n) / (audioRate * 4); seconds < 28 || seconds > 30 {
		t.Fatalf("resampled audio is %.2f s, want about 29", seconds)
	}
	if _, err := pcm.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(pcm, make([]byte, 1<<16)); err != nil {
		t.Fatal(err)
	}
}

// TestInterfaceSoundIDs pins the interface sounds to their sound table
// entries.
func TestInterfaceSoundIDs(t *testing.T) {
	got := []int{buttonSound, selectSound, moveOrderSound, targetOrderSound, groupRecallSound, groupAssignSound}
	want := []int{42, 43, 57, 58, 68, 69}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("sound ids %v, want %v", got, want)
		}
	}
}
