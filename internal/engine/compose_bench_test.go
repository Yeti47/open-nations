package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

func BenchmarkComposeSavegameShadedFog(b *testing.B) {
	dir := testdata.EN("Data")
	if _, err := os.Stat(dir); err != nil {
		b.Skip("original data not present")
	}
	saveDir := testdata.EN("Savegames")
	odb, err := assets.LoadODB(filepath.Join(dir, "dv.odb"))
	if err != nil {
		b.Skip(err)
	}
	s, err := assets.LoadSavegameODB(filepath.Join(saveDir, "SAVEGAME.000"), odb)
	if err != nil {
		b.Skip(err)
	}
	glob, err := assets.LoadGlobalTiles(dir)
	if err != nil {
		b.Skip(err)
	}
	props, err := LoadSavePropsFog(dir, s, true)
	if err != nil {
		b.Skip(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// The documented mapview window: 56x56 at 62,96.
		ComposeSavegameShadedFog(s, glob, props, 62, 96, 56, 56, DefaultStep, 16, 174, true)
	}
}
