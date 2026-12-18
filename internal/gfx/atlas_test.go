package gfx

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestTransitionMaskTable(t *testing.T) {
	var seen [16]bool
	for i, m := range transitionMasks {
		if m == 0 || m == 15 {
			t.Fatalf("transition tile %d maps to mask %d, want a mixed block", i, m)
		}
		if seen[m] {
			t.Fatalf("transition mask %d appears more than once", m)
		}
		seen[m] = true
	}
	for m := 1; m < 15; m++ {
		if !seen[m] {
			t.Fatalf("transition mask %d is missing", m)
		}
	}
}

func TestWaterMaskOrder(t *testing.T) {
	cases := []struct {
		w    [4]bool
		want uint8
	}{
		{[4]bool{true, false, false, false}, 1},
		{[4]bool{false, true, false, false}, 2},
		{[4]bool{false, false, true, false}, 4},
		{[4]bool{false, false, false, true}, 8},
		{[4]bool{false, true, true, false}, 6},
		{[4]bool{true, false, false, true}, 9},
		{[4]bool{true, true, true, true}, 15},
	}
	for _, c := range cases {
		if got := waterMask(c.w[0], c.w[1], c.w[2], c.w[3]); got != c.want {
			t.Fatalf("waterMask(%v) = %d, want %d", c.w, got, c.want)
		}
	}
}

func TestTransitionSetLoads(t *testing.T) {
	dir := testdata.EN("Data")
	if _, err := os.Stat(filepath.Join(dir, "transition1.os")); err != nil {
		t.Skip("original data not present")
	}
	for f := 1; f <= waterFrames; f++ {
		set, err := assets.LoadOS(filepath.Join(dir, fmt.Sprintf("transition%d.os", f)))
		if err != nil {
			t.Fatal(err)
		}
		if len(set.Tiles) != len(transitionMasks) {
			t.Fatalf("transition%d.os has %d tiles, want %d", f, len(set.Tiles), len(transitionMasks))
		}
		for i, tile := range set.Tiles {
			if tile.Width != tileSize || tile.Height != tileSize {
				t.Fatalf("transition%d tile %d is %dx%d, want %dx%d",
					f, i, tile.Width, tile.Height, tileSize, tileSize)
			}
			if len(tile.Pix) != tileSize*tileSize*4 {
				t.Fatalf("transition%d tile %d has %d pixels, want %d",
					f, i, len(tile.Pix), tileSize*tileSize*4)
			}
		}
	}
	for f := 1; f <= waterFrames; f++ {
		set, err := assets.LoadOS(filepath.Join(dir, fmt.Sprintf("wasser%d.os", f)))
		if err != nil {
			t.Fatal(err)
		}
		if len(set.Tiles) != waterVariants {
			t.Fatalf("wasser%d.os has %d tiles, want %d", f, len(set.Tiles), waterVariants)
		}
	}
}

func TestShoreMask(t *testing.T) {
	cases := []struct {
		types [4]int
		mask  uint8
		ok    bool
	}{
		{[4]int{0, 0, 0, 0}, 0, false},      // all road
		{[4]int{11, 11, 11, 11}, 15, false}, // all water
		{[4]int{0, 11, 0, 11}, 10, true},    // road/water
		{[4]int{0, 11, 11, 0}, 6, true},     // road/water
		{[4]int{3, 11, 0, 11}, 10, false},   // grass breaks the key
		{[4]int{0, 11, 3, 11}, 10, false},   // grass breaks the key
		{[4]int{0, 12, 13, 14}, 14, true},   // water frames 11..14
		{[4]int{-1, 11, 0, 11}, 10, false},  // invalid land
	}
	for _, c := range cases {
		mask, ok := shoreMask(c.types[0], c.types[1], c.types[2], c.types[3], 11)
		if mask != c.mask || ok != c.ok {
			t.Fatalf("shoreMask(%v) = (%d,%v), want (%d,%v)", c.types, mask, ok, c.mask, c.ok)
		}
	}
}
