//go:build ignore

// gen_sounds synthesizes the example pack's sounds, port-authored, with
// no original audio as input. Run from this folder:
//
//	go run gen_sounds.go
//
// horn.wav, the call of the script message "a Heavy archer reports for
// duty", is a two-note brass call, G3 then D4:
//   - additive harmonics whose brightness follows the loudness, as a
//     brass tone's does;
//   - a lip-buzz attack with a slight upward scoop;
//   - delayed vibrato and a little breath noise.
//
// It is 16-bit mono PCM at 22050 Hz, 0.9 s long. The noise comes from a
// fixed LCG seed, so the file is the same on every run.
//
// heavy_bow.wav, the Heavy archer's shot, is not made here: it was
// generated with Suno by the author, then trimmed to 0.8 s mono.
package main

import (
	"encoding/binary"
	"log"
	"math"
	"os"
)

const (
	rate  = 22050
	drive = 1.3 // gentle tanh saturation
)

// lcg is a fixed-seed noise source in −1..1.
type lcg uint32

func (s *lcg) next() float64 {
	*s = *s*1664525 + 1013904223
	return float64(int32(*s)) / (1 << 31)
}

func main() {
	for _, f := range []struct {
		name string
		pcm  []int16
	}{{"horn.wav", horn()}} {
		if err := writeWAV(f.name, f.pcm); err != nil {
			log.Fatal(err)
		}
	}
}

// horn is the two-note call: each note is (start, length, frequency) in
// seconds and Hz.
func horn() []int16 {
	const (
		length = 0.90
		level  = 0.6 // a held tone: below the shots' peak, so its RMS sits near theirs
	)
	notes := []struct{ start, dur, f float64 }{{0, 0.24, 196}, {0.26, 0.62, 293.66}}
	n := int(length * rate)
	out := make([]float64, n)
	noise := lcg(0x686f726e)
	for _, nt := range notes {
		i0, m := int(nt.start*rate), int(nt.dur*rate)
		phase := 0.0
		for j := 0; j < m && i0+j < n; j++ {
			t := float64(j) / rate
			// Loudness: 35 ms attack, then a slow swell, 60 ms release.
			a := (1 - math.Exp(-t/0.035)) * (0.85 + 0.15*math.Min(1, t/0.2))
			if r := nt.dur - t; r < 0.06 {
				a *= r / 0.06
			}
			// Pitch: a scoop from 3 % flat, vibrato after 150 ms.
			f := nt.f * (1 - 0.03*math.Exp(-t/0.025))
			if t > 0.15 {
				f *= 1 + 0.006*math.Sin(2*math.Pi*5.2*(t-0.15))*math.Min(1, (t-0.15)/0.15)
			}
			phase += 2 * math.Pi * f / rate
			v := 0.0
			for k := 1; k <= 14; k++ {
				if float64(k)*f > rate/2.2 {
					break
				}
				// Brightness follows loudness: high harmonics need a full
				// breath, so the attack opens up from dark to brassy.
				v += math.Pow(a, 1+0.45*float64(k-1)) / math.Sqrt(float64(k)) * math.Sin(float64(k)*phase)
			}
			v += 0.04 * a * noise.next() // breath
			out[i0+j] += v
		}
	}
	max := 0.0
	for _, v := range out {
		max = math.Max(max, math.Abs(v))
	}
	pcm := make([]int16, n)
	for i, v := range out {
		pcm[i] = int16(math.Round(level * math.Tanh(drive*v/max) / math.Tanh(drive) * 32767))
	}
	return pcm
}

func writeWAV(path string, pcm []int16) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	data := uint32(2 * len(pcm))
	le := binary.LittleEndian
	hdr := []byte("RIFF....WAVEfmt ")
	le.PutUint32(hdr[4:], 36+data)
	hdr = le.AppendUint32(hdr, 16)     // fmt chunk size
	hdr = le.AppendUint16(hdr, 1)      // PCM
	hdr = le.AppendUint16(hdr, 1)      // mono
	hdr = le.AppendUint32(hdr, rate)   // sample rate
	hdr = le.AppendUint32(hdr, rate*2) // byte rate
	hdr = le.AppendUint16(hdr, 2)      // block align
	hdr = le.AppendUint16(hdr, 16)     // bits
	hdr = append(hdr, "data"...)
	hdr = le.AppendUint32(hdr, data)
	if _, err := f.Write(hdr); err != nil {
		f.Close()
		return err
	}
	if err := binary.Write(f, le, pcm); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
