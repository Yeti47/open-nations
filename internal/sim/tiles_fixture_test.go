package sim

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

// testTiles returns the global tile space (the .os sets), as cmd/game does.
// Replay tests used to pass nil, which left RoadTiles() empty, so applyRoadWear
// returned before drawing and road wear was never exercised in a replay.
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
