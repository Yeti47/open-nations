package engine

import "github.com/Yeti47/open-nations/internal/assets"

// Building layers: a finished building's dv.od animation (set 1) is MS0
// plus further layers on the same object canvas, every one drawn at its own
// frame (composites them in record order). The door (flag 0x10) is driven
// by the doors' events, the work layers (0x20) by the display events
// 0x2D/0x40/0x2E/0x2F, the ambience (0x40) by the original.

// LayerKind is the list the original files a layer in by its flags.
type LayerKind uint8

const (
	LayerPlain   LayerKind = iota // in no list: always its frame 0
	LayerDoor                     // 0x10, display +0x1C0
	LayerWork                     // 0x20, display +0x1C4
	LayerAmbient                  // 0x40, display +0x1D4
)

// layerKind: 0x10, then 0x20, then 0x40.
func layerKind(flags uint32) LayerKind {
	switch {
	case flags&0x10 != 0:
		return LayerDoor
	case flags&0x20 != 0:
		return LayerWork
	case flags&0x40 != 0:
		return LayerAmbient
	}
	return LayerPlain
}

// SpriteLayer is one layer drawn over a SpriteAt's base image. DX/DY place
// its cropped art relative to the base art's top-left (both on the object
// canvas). The caller picks Frame; FPS and Mode are the layer record's
// +0x18 rate and +0x1C flags (mode bits are the low four).
type SpriteLayer struct {
	Kind   LayerKind
	Name   string
	W, H   int
	DX, DY int
	Frames [][]byte
	FPS    int
	Mode   int
	Frame  int
}

// Pix returns the layer's current frame.
func (l SpriteLayer) Pix() []byte {
	if len(l.Frames) == 0 {
		return nil
	}
	f := l.Frame
	if f < 0 || f >= len(l.Frames) {
		f = 0
	}
	return l.Frames[f]
}

// buildingLayers returns set 1's layers after MS0 relative to base (the
// finished building's MS0 sprite), a fresh slice per call so callers can
// set the frames.
func (b *spriteBank) buildingLayers(od *assets.DVOD, layer, slot int, base *bankSprite) []SpriteLayer {
	ls := od.Layers(layer, slot, 1)
	if len(ls) < 2 || base == nil {
		return nil
	}
	out := make([]SpriteLayer, 0, len(ls)-1)
	for _, l := range ls[1:] {
		d := b.animFrame(l.Name, 0)
		if d == nil || len(d.frames) == 0 {
			continue
		}
		out = append(out, SpriteLayer{Kind: layerKind(l.Flags), Name: l.Name, W: d.w, H: d.h,
			DX: d.artX - base.artX, DY: d.artY - base.artY, Frames: d.frames,
			FPS: l.FPS, Mode: int(l.Flags & 0x0F)})
	}
	return out
}
