//go:build ignore

// bake renders a textured 3D model (a binary glTF, .glb) into a content
// pack's building picture or unit sheet in the game's projection, the way
// the original's art was pre-rendered: an orthographic camera whose ground
// cells come out as the 64 x 44 diamonds of the map, one key light from the
// upper left with soft shadows, a sky/ground ambient darkened where the
// model hides the sky (the soft corners of a radiosity render) and a little
// gloss. It serves every pack in content-packs/; each art YAML records the
// flags it was baked with. Run from the pack's art folder, for example
// content-packs/offices/art:
//
//	go run ../../tools/bake.go -glb office.glb -out raw/office_render.png \
//	    -stages raw/office_stages.png
//
// -stages also writes the 10 construction stages in one row: frame 0 is
// the model's foundation (cut off at -foundation of its height, 0.1), which
// marks a new site the way the original's laid foundations do, and the
// frames after it rise evenly towards the full height, their shadows cut
// alike and the insides of the walls dark where the cut opens them.
//
// -unit bakes a unit instead: a rigged model's animation (glTF skin and
// animation, e.g. Meshy's walk) at the 8 facings MG0..MG7 in rows, -frames
// samples of one loop each, scaled to -height pixels and standing on
// -anchor in each -frame; -icon also writes its 45 x 45 panel icon:
//
//	go run ../../tools/bake.go -unit -glb clerk_walk.glb -out clerk_walk.png \
//	    -icon clerk_icon.png -height 40
//
// A one-shot action (a shot) is sampled over -window t0,t1 seconds, first
// and last frame included, or at the -times given, instead of as a loop;
// -turn turns the model first, to aim a side-on shot along the facing.
// -bow puts a bow, built here, into a Mixamo rig's left hand (bowProp):
// the heavy archers pack's shot, for example:
//
//	go run ../../tools/bake.go -unit -bow -bowaim 3 -bind -turn 90 \
//	    -glb shot.glb -out heavy_archer_shot.png -height 46 -frame 64x60 -anchor 32,56 \
//	    -times 1.3,1.55,1.8,2.05,2.3,2.6,3.6,4.0,4.2,4.4,4.65,4.95
//
// Sets of one unit share one hotspot, so bake each with -bind: the size
// and the ground point then come from the rig's rest pose, the same for
// every clip of the model, instead of from the clip's first frame.
//
// The models themselves are not in the pack (each building's art YAML names
// where its model came from); the rendered pictures in raw/ are.
//
// The model is scaled so that its base (the lowest tenth of its height)
// fills the 2 x 2 footprint and stands with the footprint's bottom corner on
// the canvas hotspot; the offices pack's gen_art.go then takes the picture
// as it is. -rot turns
// the model by quarter turns about the vertical before that, to choose
// which side faces the viewer (glTF's front, +Z, is the lit lower-left
// face).
//
// The renderer is a plain supersampled rasterizer, so the output is the same
// on every run.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"log"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"

	_ "golang.org/x/image/webp"
)

// The canvas and hotspot of the pack's building art (gen_art.go).
const (
	W, H       = 192, 184
	hotX, hotY = 96, 176
	foot       = 2 // footprint cells per side
)

// The projection: one ground cell is a 64 x 44 diamond, so the camera looks
// down at asin(44/64) and a unit of height is 64/sqrt2 * cos of that.
var (
	sinT = 44.0 / 64.0
	cosT = math.Sqrt(1 - sinT*sinT)
	vk   = 64 / math.Sqrt2 * cosT
)

func main() {
	glbPath := flag.String("glb", "", "the model (.glb)")
	out := flag.String("out", "", "the picture to write (.png)")
	rot := flag.Int("rot", 0, "quarter turns about the vertical")
	fill := flag.Float64("fill", 1, "base size relative to the footprint")
	ss := flag.Int("ss", 4, "supersampling per axis")
	sat := flag.Float64("sat", 1, "texture saturation (1 = as modelled)")
	light := flag.String("light", "", "direction towards the key light, x,y,z (default upper left)")
	lift := flag.Float64("lift", 0, "cells to sink the model (positive) below the ground")
	stages := flag.String("stages", "", "also write the construction stages to this sheet (.png)")
	foundation := flag.Float64("foundation", 0.1, "stages: the share of the height that stage 0 (the foundation) shows")
	unit := flag.Bool("unit", false, "bake a unit's sheet (8 facings x -frames of animation -anim) instead of a building")
	frame := flag.String("frame", "40x48", "unit: frame size WxH")
	anchor := flag.String("anchor", "20,46", "unit: the ground point under the model in frame pixels")
	height := flag.Float64("height", 40, "unit: the standing model's height on screen in pixels")
	frames := flag.Int("frames", 8, "unit: animation frames per facing")
	animName := flag.String("anim", "", "unit: the animation (name or index; default the first)")
	icon := flag.String("icon", "", "unit: also write the 45x45 panel icon")
	window := flag.String("window", "", "unit: a one-shot action's time window t0,t1 in seconds (default: one loop of the whole clip)")
	times := flag.String("times", "", "unit: a one-shot action's sample times in seconds, comma separated (sets -frames)")
	turn := flag.Float64("turn", 0, "unit: degrees to turn the model clockwise (seen from above) before the facings, e.g. to aim a side-on shot along the facing")
	bind := flag.Bool("bind", false, "unit: size and ground point from the rest pose, not the clip's first frame")
	bow := flag.Bool("bow", false, "unit: put a bow into the rig's left hand (mixamorig:LeftHand)")
	bowAxis := flag.String("bowaxis", "", "unit: the bow's direction in the hand bone's own frame, x,y,z")
	bowAim := flag.Float64("bowaim", -1, "unit: take -bowaxis from the clip: the bow is upright at this time (s)")
	flag.Parse()
	if *glbPath == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if *light != "" {
		var l vec
		if _, err := fmt.Sscanf(*light, "%g,%g,%g", &l[0], &l[1], &l[2]); err != nil {
			log.Fatalf("-light: %v", err)
		}
		toLight = l.norm()
	}
	sc, err := loadGLB(*glbPath)
	if err != nil {
		log.Fatal(err)
	}
	if *unit && *bow {
		if sc.bow, err = newBow(sc); err != nil {
			log.Fatal(err)
		}
		switch {
		case *bowAxis != "":
			var a vec
			if _, err := fmt.Sscanf(*bowAxis, "%g,%g,%g", &a[0], &a[1], &a[2]); err != nil {
				log.Fatalf("-bowaxis: %v", err)
			}
			sc.bow.axis = a.norm()
		case *bowAim >= 0:
			sc.bow.upright(sc, 0, *bowAim)
		}
	}
	if *unit {
		var u unitBake
		if _, err := fmt.Sscanf(*frame, "%dx%d", &u.fw, &u.fh); err != nil {
			log.Fatalf("-frame: %v", err)
		}
		if _, err := fmt.Sscanf(*anchor, "%g,%g", &u.ax, &u.ay); err != nil {
			log.Fatalf("-anchor: %v", err)
		}
		u.height, u.frames, u.ss, u.sat, u.bind = *height, *frames, *ss, *sat, *bind
		u.turn = *turn * math.Pi / 180
		u.t0, u.t1 = -1, -1
		if *times != "" {
			for _, f := range strings.Split(*times, ",") {
				v, err := strconv.ParseFloat(strings.TrimSpace(f), 64)
				if err != nil {
					log.Fatalf("-times: %v", err)
				}
				u.times = append(u.times, v)
			}
			u.frames = len(u.times)
		}
		if *window != "" {
			if _, err := fmt.Sscanf(*window, "%g,%g", &u.t0, &u.t1); err != nil || u.t1 <= u.t0 || u.frames < 2 {
				log.Fatalf("-window: want t0,t1 with t0 < t1 and at least 2 frames")
			}
		}
		u.anim = -1
		for i, a := range sc.anims {
			if a.name == *animName || fmt.Sprint(i) == *animName || (*animName == "" && i == 0) {
				u.anim = i
			}
		}
		if *animName != "" && u.anim < 0 {
			log.Fatalf("no animation %q", *animName)
		}
		u.bake(sc, *out, *icon)
		return
	}
	m := sc.pose(-1, 0)
	m.place(*rot, *fill, *lift)
	m.clip = math.Inf(1)
	write(*out, render(m, *ss, *sat))
	log.Printf("%d triangles, %d textures -> %s", len(m.tris), len(m.tex), *out)
	if *stages != "" {
		// Frame k shows the model cut level at f + (1-f) k/10 of its
		// height, shadows included: frame 0 is its foundation (the lowest
		// share f), so that a new site is seen and can be picked.
		top := 0.0
		for _, t := range m.tris {
			for _, v := range t.v {
				top = math.Max(top, v.p[1])
			}
		}
		sheet := image.NewNRGBA(image.Rect(0, 0, W*siteStages, H))
		for k := 0; k < siteStages; k++ {
			f := *foundation
			m.clip = top * (f + (1-f)*float64(k)/siteStages)
			frame := render(m, *ss, *sat)
			for y := 0; y < H; y++ {
				for x := 0; x < W; x++ {
					sheet.SetNRGBA(k*W+x, y, frame.NRGBAAt(x, y))
				}
			}
		}
		write(*stages, sheet)
		log.Printf("%d stages -> %s", siteStages, *stages)
	}
}

// siteStages is the number of construction stages of a building's site.
const siteStages = 10

func write(path string, img image.Image) {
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

type vec [3]float64

func (a vec) add(b vec) vec     { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec) sub(b vec) vec     { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) mul(s float64) vec { return vec{a[0] * s, a[1] * s, a[2] * s} }
func (a vec) dot(b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) cross(b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec) times(b vec) vec { return vec{a[0] * b[0], a[1] * b[1], a[2] * b[2]} }
func (a vec) norm() vec {
	l := math.Sqrt(a.dot(a))
	if l == 0 {
		return a
	}
	return a.mul(1 / l)
}

type vertex struct {
	p, n vec
	uv   [2]float64
}

type tri struct {
	v   [3]vertex
	mat int
}

type material struct {
	factor [4]float64
	tex    int // -1 none
}

type model struct {
	tris []tri
	mats []material
	tex  []*image.NRGBA
	clip float64 // nothing above this height is drawn or casts a shadow
}

// --- glTF ---

type gltf struct {
	Scene  int `json:"scene"`
	Scenes []struct {
		Nodes []int `json:"nodes"`
	} `json:"scenes"`
	Nodes []struct {
		Children    []int     `json:"children"`
		Mesh        *int      `json:"mesh"`
		Matrix      []float64 `json:"matrix"`
		Translation []float64 `json:"translation"`
		Rotation    []float64 `json:"rotation"`
		Scale       []float64 `json:"scale"`
		Skin        *int      `json:"skin"`
		Name        string    `json:"name"`
	} `json:"nodes"`
	Skins []struct {
		Joints              []int `json:"joints"`
		InverseBindMatrices *int  `json:"inverseBindMatrices"`
	} `json:"skins"`
	Animations []struct {
		Name     string `json:"name"`
		Channels []struct {
			Sampler int `json:"sampler"`
			Target  struct {
				Node *int   `json:"node"`
				Path string `json:"path"`
			} `json:"target"`
		} `json:"channels"`
		Samplers []struct {
			Input         int    `json:"input"`
			Output        int    `json:"output"`
			Interpolation string `json:"interpolation"`
		} `json:"samplers"`
	} `json:"animations"`
	Meshes []struct {
		Primitives []struct {
			Attributes map[string]int `json:"attributes"`
			Indices    *int           `json:"indices"`
			Material   *int           `json:"material"`
			Mode       *int           `json:"mode"`
			Extensions map[string]any `json:"extensions"`
		} `json:"primitives"`
	} `json:"meshes"`
	Accessors []struct {
		BufferView    *int   `json:"bufferView"`
		ByteOffset    int    `json:"byteOffset"`
		ComponentType int    `json:"componentType"`
		Normalized    bool   `json:"normalized"`
		Count         int    `json:"count"`
		Type          string `json:"type"`
	} `json:"accessors"`
	BufferViews []struct {
		Buffer     int `json:"buffer"`
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
		ByteStride int `json:"byteStride"`
	} `json:"bufferViews"`
	Materials []struct {
		PBR struct {
			BaseColorFactor  []float64 `json:"baseColorFactor"`
			BaseColorTexture *struct {
				Index int `json:"index"`
			} `json:"baseColorTexture"`
		} `json:"pbrMetallicRoughness"`
	} `json:"materials"`
	Textures []struct {
		Source     *int `json:"source"`
		Extensions map[string]struct {
			Source int `json:"source"`
		} `json:"extensions"`
	} `json:"textures"`
	Images []struct {
		BufferView *int   `json:"bufferView"`
		MimeType   string `json:"mimeType"`
	} `json:"images"`
}

// scene is a loaded glTF: its node tree, meshes, skins and animations,
// posed into triangles by pose.
type scene struct {
	mats  []material
	tex   []*image.NRGBA
	nodes []node
	roots []int
	prims []prim
	skins []skin
	anims []anim
	names []string // node names
	// bow, when set, adds a bow to every pose (-bow).
	bow *bowProp
}

type node struct {
	t, s     vec
	r        [4]float64
	matrix   *[16]float64
	children []int
}

type prim struct {
	node, skin, mat int // skin -1: none
	pos, nrm, uv    [][]float64
	joints, weights [][]float64
	idx             []int
}

type skin struct {
	joints []int
	ibm    [][16]float64
}

type channel struct {
	node        int
	path        string // translation, rotation or scale
	times       []float64
	vals        [][]float64
	step, cubic bool
}

type anim struct {
	name     string
	channels []channel
	dur      float64
}

func loadGLB(path string) (*scene, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 20 || string(data[:4]) != "glTF" {
		return nil, fmt.Errorf("%s: not a binary glTF", path)
	}
	var js, bin []byte
	for off := 12; off+8 <= len(data); {
		n := int(binary.LittleEndian.Uint32(data[off:]))
		body := data[off+8 : off+8+n]
		switch string(data[off+4 : off+8]) { // the chunk type
		case "JSON":
			js = body
		case "BIN\x00":
			bin = body
		}
		off += 8 + n
	}
	var g gltf
	if err := json.Unmarshal(js, &g); err != nil {
		return nil, err
	}
	sc := &scene{}
	for _, mt := range g.Materials {
		mm := material{factor: [4]float64{1, 1, 1, 1}, tex: -1}
		if len(mt.PBR.BaseColorFactor) == 4 {
			copy(mm.factor[:], mt.PBR.BaseColorFactor)
		}
		if t := mt.PBR.BaseColorTexture; t != nil {
			mm.tex = t.Index
		}
		sc.mats = append(sc.mats, mm)
	}
	if len(sc.mats) == 0 {
		sc.mats = []material{{factor: [4]float64{0.8, 0.8, 0.8, 1}, tex: -1}}
	}
	view := func(i int) []byte {
		bv := g.BufferViews[i]
		return bin[bv.ByteOffset : bv.ByteOffset+bv.ByteLength]
	}
	for _, t := range g.Textures {
		src := -1
		if t.Source != nil {
			src = *t.Source
		}
		for _, e := range t.Extensions {
			src = e.Source
		}
		if src < 0 || g.Images[src].BufferView == nil {
			return nil, fmt.Errorf("texture without an embedded image")
		}
		img, _, err := image.Decode(bytes.NewReader(view(*g.Images[src].BufferView)))
		if err != nil {
			return nil, fmt.Errorf("image %d (%s): %v", src, g.Images[src].MimeType, err)
		}
		n := image.NewNRGBA(img.Bounds())
		for y := n.Rect.Min.Y; y < n.Rect.Max.Y; y++ {
			for x := n.Rect.Min.X; x < n.Rect.Max.X; x++ {
				n.Set(x, y, img.At(x, y))
			}
		}
		sc.tex = append(sc.tex, n)
	}
	// floats reads accessor a as count x k floats.
	floats := func(a int, k int) ([][]float64, error) {
		ac := g.Accessors[a]
		if ac.BufferView == nil {
			return nil, fmt.Errorf("sparse accessor %d", a)
		}
		bv := g.BufferViews[*ac.BufferView]
		size := map[int]int{5126: 4, 5123: 2, 5122: 2, 5121: 1, 5120: 1, 5125: 4}[ac.ComponentType]
		stride := bv.ByteStride
		if stride == 0 {
			stride = size * k
		}
		base := bin[bv.ByteOffset+ac.ByteOffset:]
		out := make([][]float64, ac.Count)
		for i := range out {
			row := make([]float64, k)
			for j := 0; j < k; j++ {
				b := base[i*stride+j*size:]
				switch ac.ComponentType {
				case 5126:
					row[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
				case 5123:
					row[j] = float64(binary.LittleEndian.Uint16(b))
					if ac.Normalized {
						row[j] /= 65535
					}
				case 5122:
					row[j] = float64(int16(binary.LittleEndian.Uint16(b)))
					if ac.Normalized {
						row[j] = math.Max(row[j]/32767, -1)
					}
				case 5121:
					row[j] = float64(b[0])
					if ac.Normalized {
						row[j] /= 255
					}
				case 5120:
					row[j] = float64(int8(b[0]))
					if ac.Normalized {
						row[j] = math.Max(row[j]/127, -1)
					}
				case 5125:
					row[j] = float64(binary.LittleEndian.Uint32(b))
				default:
					return nil, fmt.Errorf("accessor %d: component type %d", a, ac.ComponentType)
				}
			}
			out[i] = row
		}
		return out, nil
	}
	for _, nd := range g.Nodes {
		n := node{s: vec{1, 1, 1}, r: [4]float64{0, 0, 0, 1}, children: nd.Children}
		if len(nd.Matrix) == 16 {
			var m [16]float64
			copy(m[:], nd.Matrix)
			n.matrix = &m
		}
		if len(nd.Translation) == 3 {
			n.t = vec{nd.Translation[0], nd.Translation[1], nd.Translation[2]}
		}
		if len(nd.Rotation) == 4 {
			copy(n.r[:], nd.Rotation)
		}
		if len(nd.Scale) == 3 {
			n.s = vec{nd.Scale[0], nd.Scale[1], nd.Scale[2]}
		}
		sc.nodes = append(sc.nodes, n)
		sc.names = append(sc.names, nd.Name)
	}
	for _, s := range g.Skins {
		sk := skin{joints: s.Joints}
		if s.InverseBindMatrices != nil {
			rows, err := floats(*s.InverseBindMatrices, 16)
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				var m [16]float64
				copy(m[:], r)
				sk.ibm = append(sk.ibm, m)
			}
		} else {
			for range s.Joints {
				sk.ibm = append(sk.ibm, identity())
			}
		}
		sc.skins = append(sc.skins, sk)
	}
	for _, a := range g.Animations {
		an := anim{name: a.Name}
		for _, c := range a.Channels {
			if c.Target.Node == nil {
				continue
			}
			sm := a.Samplers[c.Sampler]
			k := map[string]int{"translation": 3, "rotation": 4, "scale": 3}[c.Target.Path]
			if k == 0 {
				continue // morph weights
			}
			ts, err := floats(sm.Input, 1)
			if err != nil {
				return nil, err
			}
			vs, err := floats(sm.Output, k)
			if err != nil {
				return nil, err
			}
			ch := channel{node: *c.Target.Node, path: c.Target.Path, vals: vs,
				step: sm.Interpolation == "STEP", cubic: sm.Interpolation == "CUBICSPLINE"}
			for _, t := range ts {
				ch.times = append(ch.times, t[0])
				an.dur = math.Max(an.dur, t[0])
			}
			an.channels = append(an.channels, ch)
		}
		sc.anims = append(sc.anims, an)
	}
	for ni, nd := range g.Nodes {
		if nd.Mesh == nil {
			continue
		}
		skinIdx := -1
		if nd.Skin != nil {
			skinIdx = *nd.Skin
		}
		for _, p := range g.Meshes[*nd.Mesh].Primitives {
			if p.Mode != nil && *p.Mode != 4 {
				continue
			}
			if _, ok := p.Extensions["KHR_draco_mesh_compression"]; ok {
				return nil, fmt.Errorf("Draco-compressed meshes are not supported")
			}
			pr := prim{node: ni, skin: skinIdx}
			var err error
			if pr.pos, err = floats(p.Attributes["POSITION"], 3); err != nil {
				return nil, err
			}
			if a, ok := p.Attributes["NORMAL"]; ok {
				if pr.nrm, err = floats(a, 3); err != nil {
					return nil, err
				}
			}
			if a, ok := p.Attributes["TEXCOORD_0"]; ok {
				if pr.uv, err = floats(a, 2); err != nil {
					return nil, err
				}
			}
			if skinIdx >= 0 {
				if pr.joints, err = floats(p.Attributes["JOINTS_0"], 4); err != nil {
					return nil, err
				}
				if pr.weights, err = floats(p.Attributes["WEIGHTS_0"], 4); err != nil {
					return nil, err
				}
			}
			if p.Indices != nil {
				ix, err := floats(*p.Indices, 1)
				if err != nil {
					return nil, err
				}
				for _, v := range ix {
					pr.idx = append(pr.idx, int(v[0]))
				}
			} else {
				for i := range pr.pos {
					pr.idx = append(pr.idx, i)
				}
			}
			if p.Material != nil {
				pr.mat = *p.Material
			}
			sc.prims = append(sc.prims, pr)
		}
	}
	if len(g.Scenes) > 0 {
		sc.roots = g.Scenes[g.Scene].Nodes
	} else {
		child := map[int]bool{}
		for _, n := range g.Nodes {
			for _, c := range n.Children {
				child[c] = true
			}
		}
		for i := range g.Nodes {
			if !child[i] {
				sc.roots = append(sc.roots, i)
			}
		}
	}
	if len(sc.prims) == 0 {
		return nil, fmt.Errorf("%s: no triangles", path)
	}
	return sc, nil
}

// sample is the channel's value at time t.
func (c *channel) sample(t float64) []float64 {
	n := len(c.times)
	val := func(i int) []float64 {
		if c.cubic {
			return c.vals[3*i+1] // the value between the tangents
		}
		return c.vals[i]
	}
	if t <= c.times[0] || n == 1 {
		return val(0)
	}
	if t >= c.times[n-1] {
		return val(n - 1)
	}
	i := sort.SearchFloat64s(c.times, t)
	if c.times[i] == t {
		return val(i)
	}
	i--
	a, b := val(i), val(i+1)
	if c.step {
		return a
	}
	u := (t - c.times[i]) / (c.times[i+1] - c.times[i])
	out := make([]float64, len(a))
	if c.path == "rotation" {
		var q0, q1 [4]float64
		copy(q0[:], a)
		copy(q1[:], b)
		q := slerp(q0, q1, u)
		copy(out, q[:])
		return out
	}
	for k := range a {
		out[k] = a[k] + (b[k]-a[k])*u
	}
	return out
}

func slerp(a, b [4]float64, u float64) [4]float64 {
	d := a[0]*b[0] + a[1]*b[1] + a[2]*b[2] + a[3]*b[3]
	if d < 0 {
		d = -d
		b = [4]float64{-b[0], -b[1], -b[2], -b[3]}
	}
	wa, wb := 1-u, u
	if d < 0.9995 {
		th := math.Acos(d)
		wa, wb = math.Sin((1-u)*th)/math.Sin(th), math.Sin(u*th)/math.Sin(th)
	}
	var q [4]float64
	l := 0.0
	for k := range q {
		q[k] = wa*a[k] + wb*b[k]
		l += q[k] * q[k]
	}
	l = math.Sqrt(l)
	for k := range q {
		q[k] /= l
	}
	return q
}

// world is every node's world matrix at time t of animation an (an < 0:
// the rest pose).
func (sc *scene) world(an int, t float64) [][16]float64 {
	nodes := append([]node(nil), sc.nodes...)
	if an >= 0 {
		for _, c := range sc.anims[an].channels {
			v := c.sample(t)
			n := &nodes[c.node]
			switch c.path {
			case "translation":
				n.t = vec{v[0], v[1], v[2]}
			case "rotation":
				n.r = [4]float64{v[0], v[1], v[2], v[3]}
			case "scale":
				n.s = vec{v[0], v[1], v[2]}
			}
			n.matrix = nil
		}
	}
	world := make([][16]float64, len(nodes))
	var walk func(i int, parent [16]float64)
	walk = func(i int, parent [16]float64) {
		n := nodes[i]
		local := trs(n.t, n.r, n.s)
		if n.matrix != nil {
			local = *n.matrix
		}
		world[i] = mulM(parent, local)
		for _, c := range n.children {
			walk(c, world[i])
		}
	}
	for _, r := range sc.roots {
		walk(r, identity())
	}
	return world
}

// pose builds the model's triangles with animation an (-1: none) at time
// t seconds, skinned meshes deformed by their joints.
func (sc *scene) pose(an int, t float64) *model {
	world := sc.world(an, t)
	m := &model{mats: sc.mats, tex: sc.tex, clip: math.Inf(1)}
	for _, p := range sc.prims {
		// Each vertex's transform: the node's, or its joints' blend.
		var jm [][16]float64
		if p.skin >= 0 {
			sk := sc.skins[p.skin]
			for j, n := range sk.joints {
				jm = append(jm, mulM(world[n], sk.ibm[j]))
			}
		}
		nodeM := world[p.node]
		nodeN := normalMatrix(nodeM)
		xf := func(j int) (vec, vec) {
			pos := vec{p.pos[j][0], p.pos[j][1], p.pos[j][2]}
			var nrm vec
			if p.nrm != nil {
				nrm = vec{p.nrm[j][0], p.nrm[j][1], p.nrm[j][2]}
			}
			if jm == nil {
				return xform(nodeM, pos, 1), xform(nodeN, nrm, 0).norm()
			}
			var m [16]float64
			for k := 0; k < 4; k++ {
				w := p.weights[j][k]
				if w == 0 {
					continue
				}
				jt := jm[int(p.joints[j][k])]
				for e := range m {
					m[e] += w * jt[e]
				}
			}
			return xform(m, pos, 1), xform(normalMatrix(m), nrm, 0).norm()
		}
		for i := 0; i+2 < len(p.idx); i += 3 {
			var t tri
			t.mat = p.mat
			for k := 0; k < 3; k++ {
				j := p.idx[i+k]
				t.v[k].p, t.v[k].n = xf(j)
				if p.uv != nil {
					t.v[k].uv = [2]float64{p.uv[j][0], p.uv[j][1]}
				}
			}
			if p.nrm == nil {
				fn := t.v[1].p.sub(t.v[0].p).cross(t.v[2].p.sub(t.v[0].p)).norm()
				for k := range t.v {
					t.v[k].n = fn
				}
			}
			m.tris = append(m.tris, t)
		}
	}
	if sc.bow != nil {
		sc.bow.add(m, world)
	}
	return m
}

// Column-major 4x4 matrices, as glTF stores them.
func identity() [16]float64 { return [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1} }

func mulM(a, b [16]float64) [16]float64 {
	var r [16]float64
	for c := 0; c < 4; c++ {
		for rr := 0; rr < 4; rr++ {
			for k := 0; k < 4; k++ {
				r[c*4+rr] += a[k*4+rr] * b[c*4+k]
			}
		}
	}
	return r
}

func trs(t vec, q [4]float64, s vec) [16]float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return [16]float64{
		(1 - 2*(y*y+z*z)) * s[0], 2 * (x*y + z*w) * s[0], 2 * (x*z - y*w) * s[0], 0,
		2 * (x*y - z*w) * s[1], (1 - 2*(x*x+z*z)) * s[1], 2 * (y*z + x*w) * s[1], 0,
		2 * (x*z + y*w) * s[2], 2 * (y*z - x*w) * s[2], (1 - 2*(x*x+y*y)) * s[2], 0,
		t[0], t[1], t[2], 1,
	}
}

func xform(m [16]float64, v vec, w float64) vec {
	return vec{
		m[0]*v[0] + m[4]*v[1] + m[8]*v[2] + m[12]*w,
		m[1]*v[0] + m[5]*v[1] + m[9]*v[2] + m[13]*w,
		m[2]*v[0] + m[6]*v[1] + m[10]*v[2] + m[14]*w,
	}
}

// normalMatrix is the inverse transpose of m's upper 3x3, in a 4x4.
func normalMatrix(m [16]float64) [16]float64 {
	a := [3][3]float64{{m[0], m[4], m[8]}, {m[1], m[5], m[9]}, {m[2], m[6], m[10]}}
	var c [3][3]float64 // cofactors = det * inverse transpose
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			i1, i2, j1, j2 := (i+1)%3, (i+2)%3, (j+1)%3, (j+2)%3
			c[i][j] = a[i1][j1]*a[i2][j2] - a[i1][j2]*a[i2][j1]
		}
	}
	r := identity()
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[j*4+i] = c[i][j]
		}
	}
	return r
}

// place turns the model, scales its base onto the footprint (cells
// 0..foot on X and Z) and stands it on the ground (Y = 0).
func (m *model) place(rot int, fill, lift float64) {
	turn := func(p vec) vec {
		for i := 0; i < ((rot%4)+4)%4; i++ {
			p = vec{p[2], p[1], -p[0]}
		}
		return p
	}
	lo, hi := vec{math.Inf(1), math.Inf(1), math.Inf(1)}, vec{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for i := range m.tris {
		for k := range m.tris[i].v {
			v := &m.tris[i].v[k]
			v.p, v.n = turn(v.p), turn(v.n)
			for a := 0; a < 3; a++ {
				lo[a], hi[a] = math.Min(lo[a], v.p[a]), math.Max(hi[a], v.p[a])
			}
		}
	}
	// The base: the extent of the vertices in the lowest tenth, from the
	// 2nd to the 98th percentile on each axis, so that a few thin parts
	// sticking out (thorns, a sign) do not shrink the building.
	cut := lo[1] + (hi[1]-lo[1])*0.1
	var bx, bz []float64
	for _, t := range m.tris {
		for _, v := range t.v {
			if v.p[1] <= cut {
				bx, bz = append(bx, v.p[0]), append(bz, v.p[2])
			}
		}
	}
	sort.Float64s(bx)
	sort.Float64s(bz)
	pct := func(a []float64, q float64) float64 { return a[int(q*float64(len(a)-1))] }
	blo := vec{pct(bx, 0.02), 0, pct(bz, 0.02)}
	bhi := vec{pct(bx, 0.98), 0, pct(bz, 0.98)}
	s := foot * fill / math.Max(bhi[0]-blo[0], bhi[2]-blo[2])
	cx, cz := (blo[0]+bhi[0])/2, (blo[2]+bhi[2])/2
	for i := range m.tris {
		for k := range m.tris[i].v {
			p := m.tris[i].v[k].p
			m.tris[i].v[k].p = vec{(p[0]-cx)*s + foot/2.0, (p[1]-lo[1])*s - lift, (p[2]-cz)*s + foot/2.0}
		}
	}
	log.Printf("base %.3f x %.3f, height %.3f model units; scale %.4f", bhi[0]-blo[0], bhi[2]-blo[2], hi[1]-lo[1], s)
}

// --- rendering ---

// clipped reports the point at barycentric b of t above the model's clip
// height.
func (m *model) clipped(t tri, b [3]float64) bool {
	return b[0]*t.v[0].p[1]+b[1]*t.v[1].p[1]+b[2]*t.v[2].p[1] > m.clip
}

// project maps a world point to canvas pixels (x, y) and a depth (smaller
// is nearer the camera).
func project(p vec) (x, y, z float64) {
	x = cam.ox + (p[0]-p[2])*32*cam.s
	y = cam.oy + (p[0]+p[2]-cam.zc)*22*cam.s - p[1]*vk*cam.s
	z = -(p[0]+p[2])/math.Sqrt2*cosT - p[1]*sinT
	return
}

// camera is the canvas: its size, the pixel of world point (zc/2, 0, zc/2)
// and the scale (1 = the map's: a cell is 64 x 44 pixels).
type camera struct {
	w, h       int
	ox, oy, zc float64
	s          float64
}

// cam is the building canvas until main sets a unit's.
var cam = camera{w: W, h: H, ox: hotX, oy: hotY, zc: 2 * foot, s: 1}

var (
	toEye    = vec{cosT / math.Sqrt2, sinT, cosT / math.Sqrt2} // from the scene to the camera
	toLight  = vec{-0.3, 0.8, 0.5}.norm()                      // high, upper left and in front
	skyLight = vec{0.42, 0.44, 0.50}                           // ambient from above
	ground   = vec{0.22, 0.19, 0.15}                           // ambient from below
	sun      = vec{0.95, 0.90, 0.82}                           // key light
)

// shadowMap is a depth map seen from direction dir (towards the light).
type shadowMap struct {
	dir, u, v  vec // towards the light, and the map's axes
	res        int
	minU, minV float64
	scale      float64
	depth      []float64 // largest dir coordinate per texel (nearest the light)
}

func newShadowMap(m *model, dir vec, res int) *shadowMap {
	sm := &shadowMap{dir: dir, res: res}
	up := vec{0, 1, 0}
	if math.Abs(dir[1]) > 0.99 {
		up = vec{1, 0, 0}
	}
	sm.u = up.cross(dir).norm()
	sm.v = dir.cross(sm.u).norm()
	minU, minV, maxU, maxV := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, t := range m.tris {
		for _, v := range t.v {
			u, w := v.p.dot(sm.u), v.p.dot(sm.v)
			minU, maxU = math.Min(minU, u), math.Max(maxU, u)
			minV, maxV = math.Min(minV, w), math.Max(maxV, w)
		}
	}
	sm.minU, sm.minV = minU, minV
	sm.scale = float64(res-1) / math.Max(maxU-minU, maxV-minV)
	sm.depth = make([]float64, res*res)
	for i := range sm.depth {
		sm.depth[i] = math.Inf(-1)
	}
	for _, t := range m.tris {
		var xs, ys, zs [3]float64
		for k, v := range t.v {
			xs[k], ys[k] = sm.texel(v.p)
			zs[k] = v.p.dot(dir)
		}
		raster(xs, ys, res, res, func(x, y int, b [3]float64) {
			if m.clipped(t, b) {
				return
			}
			z := b[0]*zs[0] + b[1]*zs[1] + b[2]*zs[2]
			if i := y*res + x; z > sm.depth[i] {
				sm.depth[i] = z
			}
		})
	}
	return sm
}

func (sm *shadowMap) texel(p vec) (float64, float64) {
	return (p.dot(sm.u) - sm.minU) * sm.scale, (p.dot(sm.v) - sm.minV) * sm.scale
}

// lit is the share of the light from sm.dir reaching p, softened by a
// percentage closer filter about blur cells wide.
func (sm *shadowMap) lit(p, n vec, blur float64) float64 {
	p = p.add(n.mul(0.004))
	x, y := sm.texel(p)
	z := p.dot(sm.dir)
	bias := 0.006
	r := int(math.Max(1, blur*sm.scale/2))
	in, all := 0, 0
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			xi, yi := int(x)+dx, int(y)+dy
			all++
			if xi < 0 || yi < 0 || xi >= sm.res || yi >= sm.res || sm.depth[yi*sm.res+xi] <= z+bias {
				in++
			}
		}
	}
	return float64(in) / float64(all)
}

// skyMaps are shadow maps from skyDirs directions spread over the upper
// hemisphere (a Fibonacci spiral), for the sky's occlusion: the soft
// darkening under eaves and in corners of a radiosity render.
const skyDirs = 32

func skyMaps(m *model) []*shadowMap {
	var out []*shadowMap
	golden := math.Pi * (3 - math.Sqrt(5))
	for i := 0; i < skyDirs; i++ {
		y := 0.1 + 0.9*(float64(i)+0.5)/skyDirs
		r := math.Sqrt(1 - y*y)
		a := golden * float64(i)
		out = append(out, newShadowMap(m, vec{r * math.Cos(a), y, r * math.Sin(a)}, 512))
	}
	return out
}

// skyVisible is the cosine-weighted share of the sky p sees.
func skyVisible(maps []*shadowMap, p, n vec) float64 {
	var vis, all float64
	for _, sm := range maps {
		w := n.dot(sm.dir)
		if w <= 0 {
			continue
		}
		vis += w * sm.lit(p, n, 0.01)
		all += w
	}
	if all == 0 {
		return 1
	}
	return vis / all
}

// raster calls f for every pixel centre inside the triangle, with its
// barycentric weights.
func raster(xs, ys [3]float64, w, h int, f func(x, y int, b [3]float64)) {
	area := (xs[1]-xs[0])*(ys[2]-ys[0]) - (xs[2]-xs[0])*(ys[1]-ys[0])
	if math.Abs(area) < 1e-12 {
		return
	}
	x0 := max(0, int(math.Floor(min(xs[0], xs[1], xs[2]))))
	x1 := min(w-1, int(math.Ceil(max(xs[0], xs[1], xs[2]))))
	y0 := max(0, int(math.Floor(min(ys[0], ys[1], ys[2]))))
	y1 := min(h-1, int(math.Ceil(max(ys[0], ys[1], ys[2]))))
	for y := y0; y <= y1; y++ {
		py := float64(y) + 0.5
		for x := x0; x <= x1; x++ {
			px := float64(x) + 0.5
			b0 := ((xs[1]-px)*(ys[2]-py) - (xs[2]-px)*(ys[1]-py)) / area
			b1 := ((xs[2]-px)*(ys[0]-py) - (xs[0]-px)*(ys[2]-py)) / area
			b2 := 1 - b0 - b1
			if b0 < 0 || b1 < 0 || b2 < 0 {
				continue
			}
			f(x, y, [3]float64{b0, b1, b2})
		}
	}
}

func render(m *model, ss int, sat float64) *image.NRGBA {
	sw, sh := cam.w*ss, cam.h*ss
	depth := make([]float64, sw*sh)
	col := make([]vec, sw*sh)
	hit := make([]bool, sw*sh)
	for i := range depth {
		depth[i] = math.Inf(1)
	}
	sm := newShadowMap(m, toLight, 2048)
	sky := skyMaps(m)
	half := toLight.add(toEye).norm()
	for _, t := range m.tris {
		var xs, ys, zs [3]float64
		for k, v := range t.v {
			x, y, z := project(v.p)
			xs[k], ys[k], zs[k] = x*float64(ss), y*float64(ss), z
		}
		mat := m.mats[min(t.mat, len(m.mats)-1)]
		raster(xs, ys, sw, sh, func(x, y int, b [3]float64) {
			z := b[0]*zs[0] + b[1]*zs[1] + b[2]*zs[2]
			i := y*sw + x
			if z >= depth[i] || m.clipped(t, b) {
				return
			}
			p := t.v[0].p.mul(b[0]).add(t.v[1].p.mul(b[1])).add(t.v[2].p.mul(b[2]))
			n := t.v[0].n.mul(b[0]).add(t.v[1].n.mul(b[1])).add(t.v[2].n.mul(b[2])).norm()
			// A face turned away from the camera is a thin part's back or,
			// in a construction stage, mostly the inside of a wall seen
			// through the cut; there it is drawn dark, tinted towards bare wood.
			inside := n.dot(toEye) < 0
			if inside {
				n = n.mul(-1)
			}
			base := vec{mat.factor[0], mat.factor[1], mat.factor[2]}
			if mat.tex >= 0 && mat.tex < len(m.tex) {
				u := b[0]*t.v[0].uv[0] + b[1]*t.v[1].uv[0] + b[2]*t.v[2].uv[0]
				v := b[0]*t.v[0].uv[1] + b[1]*t.v[1].uv[1] + b[2]*t.v[2].uv[1]
				base = base.times(sample(m.tex[mat.tex], u, v))
			}
			grey := base.dot(vec{0.2126, 0.7152, 0.0722})
			base = vec{grey, grey, grey}.add(base.sub(vec{grey, grey, grey}).mul(sat))
			diff := math.Max(0, n.dot(toLight))
			if diff > 0 {
				diff *= sm.lit(p, n, 0.02)
			}
			amb := skyLight.mul((1 + n[1]) / 2 * skyVisible(sky, p, n)).add(ground.mul((1 - n[1]) / 2))
			spec := math.Pow(math.Max(0, n.dot(half)), 24) * 0.12 * math.Min(1, diff*4)
			c := base.times(amb.add(sun.mul(diff))).add(vec{spec, spec, spec})
			if inside && !math.IsInf(m.clip, 1) {
				c = base.times(amb).mul(0.45 * 0.4).add(vec{0.035, 0.022, 0.013})
			}
			depth[i], col[i], hit[i] = z, c, true
		})
	}
	out := image.NewNRGBA(image.Rect(0, 0, cam.w, cam.h))
	for y := 0; y < cam.h; y++ {
		for x := 0; x < cam.w; x++ {
			var sum vec
			n := 0
			for dy := 0; dy < ss; dy++ {
				for dx := 0; dx < ss; dx++ {
					if i := (y*ss+dy)*sw + x*ss + dx; hit[i] {
						sum = sum.add(col[i])
						n++
					}
				}
			}
			if n == 0 {
				continue
			}
			c := sum.mul(1 / float64(n))
			out.SetNRGBA(x, y, color.NRGBA{toSRGB(c[0]), toSRGB(c[1]), toSRGB(c[2]), uint8(255 * n / (ss * ss))})
		}
	}
	return out
}

// sample reads a texture bilinearly (repeating), in linear light.
func sample(img *image.NRGBA, u, v float64) vec {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	fx, fy := (u-math.Floor(u))*float64(w)-0.5, (v-math.Floor(v))*float64(h)-0.5
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	ax, ay := fx-float64(x0), fy-float64(y0)
	at := func(x, y int) vec {
		x, y = ((x%w)+w)%w, ((y%h)+h)%h
		c := img.NRGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y)
		return vec{lin[c.R], lin[c.G], lin[c.B]}
	}
	top := at(x0, y0).mul(1 - ax).add(at(x0+1, y0).mul(ax))
	bot := at(x0, y0+1).mul(1 - ax).add(at(x0+1, y0+1).mul(ax))
	return top.mul(1 - ay).add(bot.mul(ay))
}

var lin = func() (t [256]float64) {
	for i := range t {
		c := float64(i) / 255
		if c <= 0.04045 {
			t[i] = c / 12.92
		} else {
			t[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return
}()

func toSRGB(c float64) uint8 {
	c = math.Max(0, math.Min(1, c))
	if c <= 0.0031308 {
		c *= 12.92
	} else {
		c = 1.055*math.Pow(c, 1/2.4) - 0.055
	}
	return uint8(math.Round(c * 255))
}

// --- units ---

// unitBake renders a unit's animation sheet: one row per facing, MG0..MG7
// clockwise from north on screen (MG0 walks to the cell above), each with
// frames samples of the animation spread over one loop. The model's front
// is glTF's +Z. The animation's own travel is taken out (the torso stays
// over the ground point), since the game moves the unit itself.
type unitBake struct {
	fw, fh       int
	ax, ay       float64
	height       float64
	frames, anim int
	ss           int
	sat          float64
	t0, t1       float64 // a one-shot window; t0 < 0 for a loop
	bind         bool
	turn         float64 // radians, added to every facing
	times        []float64
}

func (u *unitBake) bake(sc *scene, out, iconPath string) {
	dur := 0.0
	if u.anim >= 0 {
		dur = sc.anims[u.anim].dur
	}
	at := func(i int) float64 { return dur * float64(i) / float64(u.frames) }
	if u.t0 >= 0 {
		at = func(i int) float64 { return u.t0 + (u.t1-u.t0)*float64(i)/float64(u.frames-1) }
	}
	if u.times != nil {
		at = func(i int) float64 { return u.times[i] }
	}
	// Size and centre from the first frame (or with bind the rest pose):
	// its height and the middle of its feet (the lowest tenth).
	rest := sc.pose(u.anim, at(0))
	if u.bind {
		rest = sc.pose(-1, 0)
	}
	lo, hi := bounds(rest)
	cut := lo[1] + (hi[1]-lo[1])*0.1
	var fx, fz []float64
	for _, t := range rest.tris {
		for _, v := range t.v {
			if v.p[1] <= cut {
				fx, fz = append(fx, v.p[0]), append(fz, v.p[2])
			}
		}
	}
	sort.Float64s(fx)
	sort.Float64s(fz)
	cx, cz := (fx[0]+fx[len(fx)-1])/2, (fz[0]+fz[len(fz)-1])/2
	s := u.height / vk / (hi[1] - lo[1])
	torso0x, torso0z := torso(rest, lo[1], hi[1])
	poses := make([]*model, u.frames)
	for i := range poses {
		m := sc.pose(u.anim, at(i))
		tx, tz := torso(m, lo[1], hi[1])
		dx, dz := cx+tx-torso0x, cz+tz-torso0z
		for k := range m.tris {
			for j := range m.tris[k].v {
				v := &m.tris[k].v[j]
				v.p = vec{(v.p[0] - dx) * s, (v.p[1] - lo[1]) * s, (v.p[2] - dz) * s}
			}
		}
		poses[i] = m
	}
	log.Printf("animation %d, %.3f s; height %.3f model units, scale %.4f", u.anim, dur, hi[1]-lo[1], s)
	cam = camera{w: u.fw, h: u.fh, ox: u.ax, oy: u.ay, s: 1}
	sheet := image.NewNRGBA(image.Rect(0, 0, u.fw*u.frames, u.fh*8))
	for f := 0; f < 8; f++ {
		for i, m := range poses {
			img := render(turned(m, facing(f)-u.turn), u.ss, u.sat)
			for y := 0; y < u.fh; y++ {
				for x := 0; x < u.fw; x++ {
					sheet.SetNRGBA(i*u.fw+x, f*u.fh+y, img.NRGBAAt(x, y))
				}
			}
		}
	}
	write(out, sheet)
	log.Printf("%d facings x %d frames of %dx%d -> %s; hotspot (feet + 12) [%g, %g]",
		8, u.frames, u.fw, u.fh, out, u.ax, u.ay+12)
	if iconPath != "" {
		// The icon: the first frame facing the viewer's lower left,
		// scaled to 41 pixels high in a 45 x 45 square.
		cam = camera{w: 45, h: 45, ox: 22.5, oy: 43, s: 41 / u.height}
		write(iconPath, render(turned(poses[0], facing(5)-u.turn), u.ss, u.sat))
		log.Printf("icon -> %s", iconPath)
	}
}

// facing is the rotation about the vertical that turns the model's front
// (+Z) to facing f: f x 45 degrees clockwise from screen north, the world
// direction (-1, 0, -1).
func facing(f int) float64 {
	th := float64(f) * math.Pi / 4
	up, right := vec{-1, 0, -1}.norm(), vec{1, 0, -1}.norm()
	d := up.mul(math.Cos(th)).add(right.mul(math.Sin(th)))
	return math.Atan2(d[0], d[2])
}

// turned is a copy of m rotated by a about the vertical.
func turned(m *model, a float64) *model {
	c, s := math.Cos(a), math.Sin(a)
	rot := func(p vec) vec { return vec{p[0]*c + p[2]*s, p[1], -p[0]*s + p[2]*c} }
	out := &model{mats: m.mats, tex: m.tex, clip: m.clip, tris: make([]tri, len(m.tris))}
	for i, t := range m.tris {
		for j := range t.v {
			t.v[j].p, t.v[j].n = rot(t.v[j].p), rot(t.v[j].n)
		}
		out.tris[i] = t
	}
	return out
}

func bounds(m *model) (lo, hi vec) {
	lo, hi = vec{math.Inf(1), math.Inf(1), math.Inf(1)}, vec{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, t := range m.tris {
		for _, v := range t.v {
			for a := 0; a < 3; a++ {
				lo[a], hi[a] = math.Min(lo[a], v.p[a]), math.Max(hi[a], v.p[a])
			}
		}
	}
	return
}

// torso is the horizontal middle of the vertices between 45 and 75 per
// cent of the height (lo..hi): the body without legs and swinging arms
// below it.
func torso(m *model, lo, hi float64) (x, z float64) {
	n := 0
	for _, t := range m.tris {
		for _, v := range t.v {
			if h := (v.p[1] - lo) / (hi - lo); h >= 0.45 && h <= 0.75 {
				x, z = x+v.p[0], z+v.p[2]
				n++
			}
		}
	}
	if n == 0 {
		return 0, 0
	}
	return x / float64(n), z / float64(n)
}

// --- the bow prop ---

// bowProp is a rigid bow held in the rig's left hand: a curved, tapered
// wooden stave through the fist and a straight string between its tips. A
// model made in a T-pose rarely keeps a hand-held bow, and one skinned to
// the hand would bend with the fingers, so the bow is built here. Each pose
// places it from three bones: the grip is in the fist (hand to finger tip),
// the stave keeps one direction in the hand's own frame (-bowaxis, or from
// -bowaim the direction that is upright at the aim; by default the one
// lying front to back in the rest pose), square to the fingers, and its
// back faces the way the forearm points, so the string is towards the
// archer when the arm is raised to shoot. While the right hand draws (it
// is behind the bow, near the grip) the string runs to it and an arrow
// lies on the bow.
type bowProp struct {
	hand, tip, fore int // node indices
	draw            int // the right hand, -1 none
	axis            vec // the stave's direction in the hand's own frame
	size            float64
	wood, string    int // material indices
}

func newBow(sc *scene) (*bowProp, error) {
	find := func(name string) int {
		for i, n := range sc.names {
			if n == name {
				return i
			}
		}
		return -1
	}
	b := &bowProp{hand: find("mixamorig:LeftHand"), tip: find("mixamorig:LeftHandMiddle4"),
		fore: find("mixamorig:LeftForeArm")}
	b.draw = find("mixamorig:RightHand")
	if b.hand < 0 || b.tip < 0 || b.fore < 0 {
		return nil, fmt.Errorf("-bow: the rig has no mixamorig:LeftHand, LeftHandMiddle4 and LeftForeArm")
	}
	// The rest pose's height sets the bow's size, and its hand the axis.
	rest := sc.bow
	sc.bow = nil
	m := sc.pose(-1, 0)
	sc.bow = rest
	lo, hi := bounds(m)
	b.size = hi[1] - lo[1]
	// By default the stave lies front to back in the rest pose's hand.
	w := sc.world(-1, 0)
	for k := 0; k < 3; k++ {
		b.axis[k] = vec{w[b.hand][4*k], w[b.hand][4*k+1], w[b.hand][4*k+2]}.norm()[2]
	}
	b.axis = b.axis.norm()
	// Linear colours: dark varnished wood, a pale string.
	b.wood = len(sc.mats)
	sc.mats = append(sc.mats, material{factor: [4]float64{0.13, 0.055, 0.018, 1}, tex: -1},
		material{factor: [4]float64{0.75, 0.68, 0.48, 1}, tex: -1})
	b.string = b.wood + 1
	return b, nil
}

// upright sets the stave's direction so that the bow stands upright (along
// the world's vertical, square to the fingers) at time t of animation an,
// and logs it for -bowaxis.
func (b *bowProp) upright(sc *scene, an int, t float64) {
	w := sc.world(an, t)
	for k := 0; k < 3; k++ {
		b.axis[k] = vec{w[b.hand][4*k], w[b.hand][4*k+1], w[b.hand][4*k+2]}.norm()[1]
	}
	b.axis = b.axis.norm()
	log.Printf("bow axis in the hand's frame: -bowaxis %.4f,%.4f,%.4f", b.axis[0], b.axis[1], b.axis[2])
}

// add appends the bow, placed by the bones' world matrices, to m.
func (b *bowProp) add(m *model, world [][16]float64) {
	at := func(n int) vec { return vec{world[n][12], world[n][13], world[n][14]} }
	hand, tip, fore := at(b.hand), at(b.tip), at(b.fore)
	grip := hand.add(tip.sub(hand).mul(0.45))
	var u vec
	for k := 0; k < 3; k++ {
		u = u.add(vec{world[b.hand][4*k], world[b.hand][4*k+1], world[b.hand][4*k+2]}.norm().mul(b.axis[k]))
	}
	finger := tip.sub(hand).norm()
	u = u.sub(finger.mul(u.dot(finger))).norm() // square to the fingers
	f := hand.sub(fore)
	f = f.sub(u.mul(f.dot(u))).norm() // the back of the bow
	length, depth := 0.72*b.size, 0.09*b.size
	// The stave's centre line at s in -1..1: the tips curve towards the
	// string.
	line := func(s float64) vec {
		return grip.add(u.mul(s * length / 2)).sub(f.mul(depth * s * s))
	}
	radius := func(s float64) float64 { return b.size * (0.014 - 0.007*math.Abs(s)) }
	tube(m, b.wood, 24, func(i, n int) (vec, float64) {
		s := -1 + 2*float64(i)/float64(n)
		return line(s), radius(s)
	})
	a, c := line(-1), line(1)
	str := b.size * 0.003
	// Drawn: the right hand is well behind the bow (on the string's side),
	// in its plane and within its span. The string then runs to it, and an arrow lies from it
	// across the grip.
	if b.draw >= 0 {
		nock := at(b.draw)
		back := nock.sub(grip)
		behind, along := -back.dot(f), math.Abs(back.dot(u))
		side := back.add(f.mul(behind)).sub(u.mul(back.dot(u)))
		if behind > 0.12*b.size && behind < 0.45*b.size && along < 0.12*length &&
			math.Sqrt(side.dot(side)) < 0.12*b.size {
			for _, tip := range []vec{a, c} {
				tube(m, b.string, 1, func(i, n int) (vec, float64) {
					return tip.add(nock.sub(tip).mul(float64(i) / float64(n))), str
				})
			}
			dir := grip.sub(nock).norm()
			end := grip.add(dir.mul(0.08 * b.size))
			tube(m, b.string, 1, func(i, n int) (vec, float64) {
				return nock.add(end.sub(nock).mul(float64(i) / float64(n))), b.size * 0.004
			})
			return
		}
	}
	tube(m, b.string, 1, func(i, n int) (vec, float64) {
		return a.add(c.sub(a).mul(float64(i) / float64(n))), str
	})
}

// tube appends a six-sided tube along the n+1 points of path to m.
func tube(m *model, mat, n int, path func(i, n int) (vec, float64)) {
	const sides = 6
	type ring struct{ p, nrm [sides]vec }
	rings := make([]ring, n+1)
	for i := 0; i <= n; i++ {
		c, r := path(i, n)
		var d vec
		switch {
		case i == 0:
			p1, _ := path(1, n)
			d = p1.sub(c)
		default:
			p0, _ := path(i-1, n)
			d = c.sub(p0)
		}
		d = d.norm()
		side := d.cross(vec{0, 1, 0})
		if side.dot(side) < 1e-6 {
			side = d.cross(vec{1, 0, 0})
		}
		side = side.norm()
		up := side.cross(d)
		for k := 0; k < sides; k++ {
			a := 2 * math.Pi * float64(k) / sides
			nv := side.mul(math.Cos(a)).add(up.mul(math.Sin(a)))
			rings[i].p[k], rings[i].nrm[k] = c.add(nv.mul(r)), nv
		}
	}
	for i := 0; i < n; i++ {
		for k := 0; k < sides; k++ {
			k1 := (k + 1) % sides
			v := func(ri, kk int) vertex { return vertex{p: rings[ri].p[kk], n: rings[ri].nrm[kk]} }
			m.tris = append(m.tris,
				tri{v: [3]vertex{v(i, k), v(i+1, k), v(i+1, k1)}, mat: mat},
				tri{v: [3]vertex{v(i, k), v(i+1, k1), v(i, k1)}, mat: mat})
		}
	}
}
