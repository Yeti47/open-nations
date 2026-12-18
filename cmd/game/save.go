package main

import (
	"fmt"
	"math"
	"os"

	"github.com/Yeti47/open-nations/internal/gfx"
)

// saveTo writes the save (writeSave) and its content-pack
// sidecar: every save path goes through here.
func (g *game) saveTo(path string) error {
	if err := g.writeSave(path); err != nil {
		return err
	}
	return g.writePackSidecar(path)
}

// writeSave syncs the live camera cell into the save's session globals
// (+0x10/+0x14) and writes sim.World.Marshal() to path.
func (g *game) writeSave(path string) error {
	if g.sim == nil || g.save == nil {
		return fmt.Errorf("no live simulation to save")
	}
	if n := g.save.N; n > 0 {
		// Inverse of gfx.TileCenter: camX = (ty-tx)*TileStepX, camY = (tx+ty)*TileStepY.
		u := g.camX / gfx.TileStepX
		v := g.camY / gfx.TileStepY
		tx := int(math.Round((v - u) / 2))
		ty := int(math.Round((v + u) / 2))
		g.save.CameraX = ((tx % n) + n) % n
		g.save.CameraY = ((ty % n) + n) % n
	}
	g.syncSelectionToSave()
	b, err := g.sim.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
