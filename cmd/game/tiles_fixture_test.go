package main

import (
	"sync"
	"testing"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/testdata"
)

var (
	tilesOnce sync.Once
	tilesVal  *assets.GlobalTiles
	tilesErr  error
)

// testTiles returns the global tile space, as cmd/game does at startup.
func testTiles(t *testing.T) *assets.GlobalTiles {
	t.Helper()
	tilesOnce.Do(func() {
		tilesVal, tilesErr = assets.LoadGlobalTiles(testdata.EN("Data"))
	})
	if tilesErr != nil {
		t.Skipf("tile sets not present (%v)", tilesErr)
	}
	return tilesVal
}
