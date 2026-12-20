//go:build ignore

// gen_art builds the offices pack's building art from the three finished
// pictures in raw/ (generated from text descriptions; no original art was
// used as input). A raw/<name>_render.png, a 3D model rendered by
// ../../tools/bake.go, is already on the canvas and is taken as it is, and
// so are its construction stages raw/<name>_stages.png; otherwise
// raw/<name>.png (a PixelLab picture) is fitted onto the canvas and its
// stages are cut from it. Run from this folder:
//
//	go run gen_art.go
//
// For each building it writes:
//   - <name>.png, the finished picture on the pack's canvas (W x H) with
//     the picture's lowest point on the hotspot, the bottom corner of the
//     2x2 footprint;
//   - <name>_site.png, the 10 construction stages in one row: the
//     building rising from its foundation (no plot, stakes or scaffold:
//     the original's sites have none);
//   - <name>_icon.png, the panel icon: the picture reduced into 45x45.
//
// Everything is computed from the pictures, so the files are the same on
// every run.
package main

import (
	"image"
	"image/png"
	"log"
	"os"

	xdraw "golang.org/x/image/draw"
)

// The canvas and its ground anchor (art/*.yaml hotspot), the bottom corner
// of a 2x2 footprint: the footprint diamond is 128 x 88 above it.
const (
	W, H       = 192, 184
	hotX, hotY = 96, 176
	stages     = 10
)

var buildings = []string{"office", "blackmarket", "massage_parlor"}

func main() {
	for _, n := range buildings {
		var fin *image.NRGBA
		if _, err := os.Stat("raw/" + n + "_render.png"); err == nil {
			fin = load("raw/" + n + "_render.png")
		} else {
			fin = fit(load("raw/" + n + ".png"))
		}
		save(n+".png", fin)
		save(n+"_site.png", sites(fin, stageFrames(n)))
		save(n+"_icon.png", icon(fin))
	}
}

func load(path string) *image.NRGBA {
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		log.Fatalf("%s: %v", path, err)
	}
	out := image.NewNRGBA(img.Bounds())
	xdraw.Draw(out, out.Bounds(), img, img.Bounds().Min, xdraw.Src)
	return out
}

func save(path string, img image.Image) {
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}

// opaque reports a pixel the renderer would pick (alpha above 192).
func opaque(img *image.NRGBA, x, y int) bool { return img.NRGBAAt(x, y).A > 192 }

// fit scales the picture to span = 144 px (a 2x2 footprint is 128 wide;
// the roof may overhang it) and moves it onto the canvas with the middle of
// its box over the hotspot and its lowest opaque row on it.
func fit(src *image.NRGBA) *image.NRGBA {
	box := opaqueBox(src)
	if box.Empty() {
		log.Fatal("an empty picture")
	}
	const span = 144
	w, h := span, box.Dy()*span/box.Dx()
	scaled := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), src, box, xdraw.Src, nil)
	low := opaqueBox(scaled).Max.Y - 1
	dx, dy := hotX-w/2, hotY-1-low
	if dy < 0 || dx < 0 || dx+w > W {
		log.Fatalf("the picture does not fit the %dx%d canvas", W, H)
	}
	out := image.NewNRGBA(image.Rect(0, 0, W, H))
	xdraw.Draw(out, scaled.Bounds().Add(image.Pt(dx, dy)), scaled, image.Point{}, xdraw.Over)
	return out
}

// opaqueBox is the bounding box of the pixels the renderer would pick.
func opaqueBox(img *image.NRGBA) image.Rectangle {
	var r image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if opaque(img, x, y) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

// stageFrames loads raw/<name>_stages.png, the construction stages
// bake.go rendered from the 3D model (frame 0 its foundation, then rising
// evenly), or returns nil when there is none.
func stageFrames(name string) []*image.NRGBA {
	path := "raw/" + name + "_stages.png"
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	sheet := load(path)
	if sheet.Rect.Dx() != W*stages || sheet.Rect.Dy() != H {
		log.Fatalf("%s: want %dx%d", path, W*stages, H)
	}
	out := make([]*image.NRGBA, stages)
	for k := range out {
		out[k] = sheet.SubImage(image.Rect(k*W, 0, (k+1)*W, H)).(*image.NRGBA)
	}
	return out
}

// sites draws the stages: with rendered frames (stageFrames) stage k is
// frame k, from the model's foundation up; otherwise stage k is the lowest
// (k+1)/11 of the finished picture. There is no plot, stake or scaffold:
// the original's sites show only the rising building.
func sites(fin *image.NRGBA, frames []*image.NRGBA) *image.NRGBA {
	top := H
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			if opaque(fin, x, y) {
				top = min(top, y)
			}
		}
	}
	height := hotY - top
	out := image.NewNRGBA(image.Rect(0, 0, W*stages, H))
	for k := 0; k < stages; k++ {
		ox := k * W
		if frames != nil {
			f := frames[k]
			for y := 0; y < H; y++ {
				for x := 0; x < W; x++ {
					out.SetNRGBA(ox+x, y, f.NRGBAAt(f.Rect.Min.X+x, y))
				}
			}
			continue
		}
		for y := hotY - height*(k+1)/(stages+1); y < H; y++ {
			for x := 0; x < W; x++ {
				out.SetNRGBA(ox+x, y, fin.NRGBAAt(x, y))
			}
		}
	}
	return out
}

// icon reduces the picture's opaque box into 45x45 (41x41 content,
// centred), with an approximate bilinear filter.
func icon(fin *image.NRGBA) *image.NRGBA {
	r := image.Rectangle{Min: image.Pt(W, H)}
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			if fin.NRGBAAt(x, y).A != 0 {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	w, h := 41, 41
	if r.Dx() > r.Dy() {
		h = 41 * r.Dy() / r.Dx()
	} else {
		w = 41 * r.Dx() / r.Dy()
	}
	out := image.NewNRGBA(image.Rect(0, 0, 45, 45))
	dst := image.Rect((45-w)/2, (45-h)/2, (45-w)/2+w, (45-h)/2+h)
	xdraw.CatmullRom.Scale(out, dst, fin, r, xdraw.Over, nil)
	return out
}
