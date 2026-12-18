package assets

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// AVI is an indexed RIFF "AVI " file with one video and one PCM audio
// stream: the intro/outro videos played by the queue item. Chunks are
// read on demand.
type AVI struct {
	f              *os.File
	Width, Height  int
	FPSNum, FPSDen uint32 // strh rate / scale of the video stream
	VideoCodec     string // strh fccHandler or strf biCompression
	Frames         []AVIChunk

	// Audio is the PCM stream (WAVEFORMATEX format tag 1); Audio is nil
	// when the file has none.
	Audio         []AVIChunk
	SampleRate    int
	Channels      int
	BitsPerSample int
}

// AVIChunk is one movi data chunk: file offset of its payload and size.
type AVIChunk struct {
	Off  int64
	Size uint32
}

type aviStream struct {
	kind    string // strh fccType: "vids" / "auds"
	handler string
	rate    uint32
	scale   uint32
	format  []byte
}

// OpenAVI indexes path. The caller closes the result.
func OpenAVI(path string) (*AVI, error) {
	f, err := os.Open(ResolvePath(path))
	if err != nil {
		return nil, err
	}
	a, err := indexAVI(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	a.f = f
	return a, nil
}

// Close closes the file.
func (a *AVI) Close() error {
	if a == nil || a.f == nil {
		return nil
	}
	return a.f.Close()
}

// ReadChunk reads one chunk's payload into buf (grown as needed).
func (a *AVI) ReadChunk(c AVIChunk, buf []byte) ([]byte, error) {
	if cap(buf) < int(c.Size) {
		buf = make([]byte, c.Size)
	}
	buf = buf[:c.Size]
	_, err := a.f.ReadAt(buf, c.Off)
	return buf, err
}

// FrameDuration is the duration of one video frame in seconds.
func (a *AVI) FrameDuration() float64 {
	if a.FPSNum == 0 {
		return 1.0 / 15
	}
	return float64(a.FPSDen) / float64(a.FPSNum)
}

func indexAVI(r io.ReaderAt) (*AVI, error) {
	var hdr [12]byte
	if _, err := r.ReadAt(hdr[:], 0); err != nil {
		return nil, err
	}
	if string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "AVI " {
		return nil, errors.New("not a RIFF AVI file")
	}
	end := int64(binary.LittleEndian.Uint32(hdr[4:])) + 8
	ix := &aviIndex{r: r}
	if err := ix.walk(12, end, 0); err != nil {
		return nil, err
	}
	a := &AVI{}
	video, audio := -1, -1
	for i, s := range ix.streams {
		switch {
		case s.kind == "vids" && video < 0:
			video = i
		case s.kind == "auds" && audio < 0:
			audio = i
		}
	}
	if video < 0 {
		return nil, errors.New("no video stream")
	}
	v := ix.streams[video]
	if len(v.format) < 20 {
		return nil, errors.New("short video format")
	}
	a.Width = int(int32(binary.LittleEndian.Uint32(v.format[4:])))
	a.Height = int(int32(binary.LittleEndian.Uint32(v.format[8:])))
	if a.Height < 0 {
		a.Height = -a.Height
	}
	a.FPSNum, a.FPSDen = v.rate, v.scale
	a.VideoCodec = v.handler
	if a.VideoCodec == "" || a.VideoCodec == "\x00\x00\x00\x00" {
		a.VideoCodec = string(v.format[16:20])
	}
	a.Frames = ix.chunks[video]
	if audio >= 0 {
		s := ix.streams[audio]
		if len(s.format) < 16 {
			return nil, errors.New("short audio format")
		}
		if tag := binary.LittleEndian.Uint16(s.format); tag != 1 {
			return nil, fmt.Errorf("audio format tag %d is not PCM", tag)
		}
		a.Channels = int(binary.LittleEndian.Uint16(s.format[2:]))
		a.SampleRate = int(binary.LittleEndian.Uint32(s.format[4:]))
		a.BitsPerSample = int(binary.LittleEndian.Uint16(s.format[14:]))
		a.Audio = ix.chunks[audio]
	}
	return a, nil
}

type aviIndex struct {
	r       io.ReaderAt
	streams []aviStream
	chunks  map[int][]AVIChunk
}

// walk visits the header chunks in [off, end); the movi list (and its
// "rec " sub-lists) goes to movi, whose "##xx" chunks are stream data.
func (ix *aviIndex) walk(off, end int64, depth int) error {
	if depth > 8 {
		return errors.New("RIFF lists nested too deep")
	}
	var h [12]byte
	for off+8 <= end {
		n, err := ix.r.ReadAt(h[:], off)
		if n < 8 {
			if err == io.EOF {
				return nil // truncated tail
			}
			return err
		}
		id := string(h[0:4])
		size := int64(binary.LittleEndian.Uint32(h[4:8]))
		body := off + 8
		next := body + size + size&1
		if body+size > end {
			size = end - body
		}
		switch {
		case id == "LIST" && size >= 4 && n == 12:
			list := string(h[8:12])
			switch list {
			case "hdrl":
				if err := ix.walk(body+4, body+size, depth+1); err != nil {
					return err
				}
			case "strl":
				ix.streams = append(ix.streams, aviStream{})
				if err := ix.walk(body+4, body+size, depth+1); err != nil {
					return err
				}
			case "movi", "rec ":
				if err := ix.movi(body+4, body+size, depth+1); err != nil {
					return err
				}
			}
		case id == "strh" && len(ix.streams) > 0:
			b := make([]byte, min(size, 64))
			if _, err := ix.r.ReadAt(b, body); err != nil && err != io.EOF {
				return err
			}
			if len(b) >= 28 {
				s := &ix.streams[len(ix.streams)-1]
				s.kind, s.handler = string(b[0:4]), string(b[4:8])
				s.scale = binary.LittleEndian.Uint32(b[20:])
				s.rate = binary.LittleEndian.Uint32(b[24:])
			}
		case id == "strf" && len(ix.streams) > 0:
			b := make([]byte, min(size, 4096))
			if _, err := ix.r.ReadAt(b, body); err != nil && err != io.EOF {
				return err
			}
			ix.streams[len(ix.streams)-1].format = b
		}
		off = next
	}
	return nil
}

func (ix *aviIndex) movi(off, end int64, depth int) error {
	if ix.chunks == nil {
		ix.chunks = make(map[int][]AVIChunk)
	}
	var h [12]byte
	for off+8 <= end {
		n, err := ix.r.ReadAt(h[:], off)
		if n < 8 {
			if err == io.EOF {
				return nil
			}
			return err
		}
		id := string(h[0:4])
		size := int64(binary.LittleEndian.Uint32(h[4:8]))
		body := off + 8
		next := body + size + size&1
		if body+size > end {
			size = end - body
		}
		if id == "LIST" {
			if n == 12 && string(h[8:12]) == "rec " {
				if err := ix.movi(body+4, body+size, depth+1); err != nil {
					return err
				}
			}
		} else if stream, ok := aviStreamNumber(id); ok {
			switch id[2:] {
			case "dc", "db", "wb":
				ix.chunks[stream] = append(ix.chunks[stream], AVIChunk{Off: body, Size: uint32(size)})
			}
		}
		off = next
	}
	return nil
}

func aviStreamNumber(id string) (int, bool) {
	if id[0] < '0' || id[0] > '9' || id[1] < '0' || id[1] > '9' {
		return 0, false
	}
	return int(id[0]-'0')*10 + int(id[1]-'0'), true
}
