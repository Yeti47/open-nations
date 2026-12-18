package assets

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var shippedVideos = []string{"intro.avi", "outro-am.avi", "outro-pi.avi", "outro-sa.avi"}

func openShippedAVI(t *testing.T, name string) *AVI {
	t.Helper()
	path := filepath.Join(dataDir(t), name)
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s not present", name)
	}
	a, err := OpenAVI(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

// TestAVIIndexesShippedVideos checks the stream layout every shipped video
// has and that every frame decodes.
func TestAVIIndexesShippedVideos(t *testing.T) {
	for _, name := range shippedVideos {
		t.Run(name, func(t *testing.T) {
			a := openShippedAVI(t, name)
			if a.VideoCodec != "cvid" || a.Width != 640 || a.Height != 360 || a.FPSNum/a.FPSDen != 15 {
				t.Fatalf("video = %q %dx%d %d/%d", a.VideoCodec, a.Width, a.Height, a.FPSNum, a.FPSDen)
			}
			if a.SampleRate != 22050 || a.Channels != 2 || a.BitsPerSample != 16 || len(a.Audio) == 0 {
				t.Fatalf("audio = %d Hz %d ch %d bit, %d chunks", a.SampleRate, a.Channels, a.BitsPerSample, len(a.Audio))
			}
			var pcm int64
			for _, c := range a.Audio {
				pcm += int64(c.Size)
			}
			video := float64(len(a.Frames)) * a.FrameDuration()
			audio := float64(pcm) / float64(a.SampleRate*4)
			if d := video - audio; d < -1 || d > 1 {
				t.Fatalf("video %.2f s vs audio %.2f s", video, audio)
			}
			dec := NewCinepak(a.Width, a.Height)
			var buf []byte
			for i, c := range a.Frames {
				var err error
				if buf, err = a.ReadChunk(c, buf); err != nil {
					t.Fatal(err)
				}
				if err := dec.Decode(buf); err != nil {
					t.Fatalf("frame %d: %v", i, err)
				}
			}
		})
	}
}

// TestCinepakMatchesFFmpeg compares every decoded frame with FFmpeg's
// cinepak decoder (rgb24). Test-only reference; skipped without ffmpeg.
func TestCinepakMatchesFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	videos := shippedVideos
	if testing.Short() {
		videos = videos[1:2]
	}
	for _, name := range videos {
		t.Run(name, func(t *testing.T) {
			a := openShippedAVI(t, name)
			cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-i", filepath.Join(dataDir(t), name),
				"-map", "0:v:0", "-fps_mode", "passthrough", "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			r := bufio.NewReaderSize(out, 1<<20)
			dec := NewCinepak(a.Width, a.Height)
			want := make([]byte, a.Width*a.Height*3)
			got := make([]byte, len(want))
			var buf []byte
			compared := 0
			for i, c := range a.Frames {
				if buf, err = a.ReadChunk(c, buf); err != nil {
					t.Fatal(err)
				}
				if err := dec.Decode(buf); err != nil {
					t.Fatalf("frame %d: %v", i, err)
				}
				if len(buf) == 0 {
					continue // FFmpeg emits no frame for an empty packet
				}
				if _, err := io.ReadFull(r, want); err != nil {
					t.Fatalf("ffmpeg frame %d: %v", compared, err)
				}
				pix := dec.Image().Pix
				for p := range a.Width * a.Height {
					copy(got[p*3:p*3+3], pix[p*4:p*4+3])
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("frame %d differs from ffmpeg: %s", i, firstDiff(got, want, a.Width))
				}
				compared++
			}
			if n, _ := io.Copy(io.Discard, r); n != 0 {
				t.Fatalf("ffmpeg has %d extra bytes after %d frames", n, compared)
			}
			t.Logf("%d frames identical", compared)
		})
	}
}

func firstDiff(got, want []byte, width int) string {
	for i := range got {
		if got[i] != want[i] {
			p := i / 3
			return fmt.Sprintf("pixel (%d,%d) channel %d: %d vs %d", p%width, p/width, i%3, got[i], want[i])
		}
	}
	return "none"
}
