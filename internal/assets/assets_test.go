package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// dataDir is the gitignored reference data. Tests skip when it is absent so the
// repository stays buildable without the game files.
func dataDir(t *testing.T) string {
	t.Helper()
	dir := testdata.EN("Data")
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("original data not present (%v)", err)
	}
	return dir
}

// TestAnimationFramesAreCumulative guards the delta-frame decode: frame 5 of a
// walk cycle must retain pixels inherited from frame 0. Independent decoding
// (the earlier bug) loses these and leaves transparent holes.
func TestAnimationFramesAreCumulative(t *testing.T) {
	g, err := LoadGD(filepath.Join(dataDir(t), "dv.gd"))
	if err != nil {
		t.Skip(err)
	}
	e, ok := g.Find(`SA\VE\WIRT\MG0`)
	if !ok {
		t.Skip("WIRT MG0 not present")
	}
	frames, err := g.Frames(e, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) < 6 {
		t.Fatalf("frames = %d, want >= 6", len(frames))
	}
	for _, p := range [][2]int{{10, 11}, {10, 12}, {11, 11}, {11, 12}} {
		i := (p[1]*e.Width()+p[0])*4 + 3
		if frames[0].Pix[i] == 0 || frames[5].Pix[i] == 0 {
			t.Fatalf("pixel %v is missing from cumulative frame 5", p)
		}
	}
}

func TestLoadGDMainMenu(t *testing.T) {
	dir := dataDir(t)
	g, err := LoadGD(filepath.Join(dir, "mainmenu.gd"))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Entries) != 27 {
		t.Fatalf("entries = %d, want 27", len(g.Entries))
	}

	e, ok := g.Find("MAINMENU")
	if !ok {
		t.Fatal("MAINMENU not found")
	}
	if e.Width() != 800 || e.Height() != 600 {
		t.Fatalf("MAINMENU is %dx%d, want 800x600", e.Width(), e.Height())
	}
	frames, err := g.Frames(e, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != e.FrameCount() {
		t.Fatalf("decoded %d frames, declared %d", len(frames), e.FrameCount())
	}
	// A main-menu screenshot must be essentially opaque and not uniformly equal.
	f := frames[0]
	if len(f.Pix) != 800*600*4 {
		t.Fatalf("frame is %d bytes, want %d", len(f.Pix), 800*600*4)
	}
	distinct := map[uint32]struct{}{}
	for i := 0; i < len(f.Pix); i += 4 {
		v := uint32(f.Pix[i])<<16 | uint32(f.Pix[i+1])<<8 | uint32(f.Pix[i+2])
		distinct[v] = struct{}{}
		if len(distinct) > 1000 {
			break
		}
	}
	if len(distinct) < 100 {
		t.Fatalf("only %d distinct colours: decode looks wrong", len(distinct))
	}
}

// TestDecodeWholeArchive decodes every frame in dv.gd, the 97 MB archive.
func TestDecodeWholeArchive(t *testing.T) {
	dir := dataDir(t)
	path := filepath.Join(dir, "dv.gd")
	if _, err := os.Stat(path); err != nil {
		t.Skip("dv.gd not present")
	}
	g, err := LoadGD(path)
	if err != nil {
		t.Fatal(err)
	}
	frames := 0
	for i := range g.Entries {
		e := &g.Entries[i]
		if e.Flags != 0 {
			continue
		}
		fs, err := g.Frames(e, false)
		if err != nil {
			t.Fatalf("entry %d (%s): %v", i, e.Name, err)
		}
		if len(fs) != e.FrameCount() {
			t.Fatalf("%s: decoded %d of %d frames", e.Name, len(fs), e.FrameCount())
		}
		frames += len(fs)
	}
	t.Logf("%d entries, %d frames decoded", len(g.Entries), frames)
	if frames < 18000 {
		t.Fatalf("decoded only %d frames, expected ~18,305", frames)
	}
}

func TestLoadOS(t *testing.T) {
	dir := dataDir(t)
	paths, err := filepath.Glob(filepath.Join(dir, "*.os"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) < 15 {
		t.Fatalf("found %d .os files, expected 15", len(paths))
	}
	for _, path := range paths {
		set, err := LoadOS(path)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(path), err)
		}
		weights := map[uint32]struct{}{}
		for i, tl := range set.Tiles {
			if tl.Width != 64 || tl.Height != 64 {
				t.Fatalf("%s tile %d is %dx%d, want 64x64",
					filepath.Base(path), i, tl.Width, tl.Height)
			}
			if len(tl.Pix) != 64*64*4 {
				t.Fatalf("%s tile %d has %d bytes", filepath.Base(path), i, len(tl.Pix))
			}
			if tl.Weight == 0 || tl.Weight > 255 {
				t.Fatalf("%s tile %d weight %d out of range",
					filepath.Base(path), i, tl.Weight)
			}
			weights[tl.Weight] = struct{}{}
			for k := 3; k < len(tl.Pix); k += 4 {
				if tl.Pix[k] != 0xff {
					t.Fatalf("%s tile %d alpha = %d, want opaque",
						filepath.Base(path), i, tl.Pix[k])
				}
			}
		}
		for i, v := range set.WeightTable {
			if int(v) >= len(set.Tiles) {
				t.Fatalf("%s WeightTable[%d] = %d >= %d tiles", filepath.Base(path), i, v, len(set.Tiles))
			}
		}
		if len(set.Tiles) > 0 && set.Tiles[len(set.Tiles)-1].Weight > 0 {
			want := byte(len(set.Tiles) - 1)
			if set.WeightTable[255] != want {
				t.Fatalf("%s WeightTable[255] = %d, want %d", filepath.Base(path), set.WeightTable[255], want)
			}
		}
		t.Logf("%-14s %2d tiles, weights %v", filepath.Base(path), len(set.Tiles), weights)
	}
}

func TestLoadDVM(t *testing.T) {
	dir := dataDir(t)
	d, err := LoadDVM(filepath.Join(dir, "Amazon0.dvm"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Version != 100 {
		t.Fatalf("version = %d, want 100", d.Version)
	}
	if len(d.Records) != 1822 {
		t.Fatalf("records = %d, want 1822", len(d.Records))
	}
	if len(d.Trailer) != 5 {
		t.Fatalf("trailer groups = %d, want 5", len(d.Trailer))
	}
	if d.ViewX != 90 || d.ViewY != 122 || len(d.Tasks) != 6 {
		t.Fatalf("Amazon0 trailer view=(%d,%d) tasks=%d, want (90,122) 6", d.ViewX, d.ViewY, len(d.Tasks))
	}
	dvms, err := filepath.Glob(filepath.Join(dir, "*.dvm"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range dvms {
		all, err := LoadDVM(path)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(path), err)
		}
		if len(all.Trailer) != 5 {
			t.Fatalf("%s: trailer groups = %d, want 5", filepath.Base(path), len(all.Trailer))
		}
	}
	// Type 0 ids are .odb kind-0 slots (9..36) and type 2 are decorations
	// owned by nobody (owner 0xFFFFFFFF).
	var sawOwnerless, sawOwned bool
	for _, p := range d.Records {
		if p.Type == 2 && p.Owner == 0xFFFFFFFF {
			sawOwnerless = true
		}
		if p.Type == 0 && p.Owner < 3 {
			sawOwned = true
		}
		if p.X > 255 || p.Y > 255 {
			t.Fatalf("record outside a 256x256 grid: %+v", p)
		}
	}
	if !sawOwnerless || !sawOwned {
		t.Fatalf("owner semantics not observed (ownerless=%v owned=%v)", sawOwnerless, sawOwned)
	}
	counts := map[[2]uint32]int{}
	for _, p := range d.Records {
		counts[[2]uint32{p.Type, p.Subtype}]++
	}
	t.Logf("%d records, counts %v", len(d.Records), counts)
}

func TestLoadMDB(t *testing.T) {
	dir := dataDir(t)
	m, err := LoadMDB(filepath.Join(dir, "Amazons.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Records) != 10 {
		t.Fatalf("records = %d, want 10", len(m.Records))
	}
	first, ok := m.ByID(0)
	if !ok {
		t.Fatal("mission 0 not found")
	}
	if first.Name != "A new land" {
		t.Fatalf("mission 0 name = %q", first.Name)
	}
	if !strings.HasSuffix(first.MapFile, ".dvm") {
		t.Fatalf("mission 0 map file = %q", first.MapFile)
	}
	if first.Briefing == "" || first.Briefing[0] == ' ' {
		t.Fatalf("briefing not trimmed: %q", first.Briefing)
	}
	if len(first.Players) == 0 {
		t.Fatal("no player setup blocks parsed")
	}
	if first.Players[0].Tech != 7 {
		t.Fatalf("player 0 tech = %d, want 7", first.Players[0].Tech)
	}
	if first.Seed != 16092 || first.MapSize != 8 {
		t.Fatalf("mission 0 seed=%d mapSize=%d, want 16092/8", first.Seed, first.MapSize)
	}
	if !first.Factions[0].Present || first.Factions[0].AI || first.Factions[1].Present || first.Factions[2].Present {
		t.Fatalf("mission 0 factions = %+v", first.Factions)
	}
	if first.Factions[0].Gold != 300 || first.Factions[0].Tech != 7 {
		t.Fatalf("mission 0 faction 0 gold=%d tech=%d, want 300/7", first.Factions[0].Gold, first.Factions[0].Tech)
	}
	if wantStock := [9]int32{0, 12, 12, 0, 12}; first.Factions[0].StartStock[0] != wantStock {
		t.Fatalf("mission 0 faction 0 startStock[0] = %v, want %v", first.Factions[0].StartStock[0], wantStock)
	}
	pm, err := LoadMDB(filepath.Join(dir, "Pimmons.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	if p8, ok := pm.ByID(8); !ok || p8.Factions[0].Relations != [3]int32{0, 3, 1} || p8.Factions[1].Relations != [3]int32{3, 0, 1} {
		t.Fatalf("Pimmons #8 relations = %+v", p8)
	}

	tut, err := LoadMDB(filepath.Join(dir, "Tutorials.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	t3, ok := tut.ByID(3)
	if !ok {
		t.Fatal("Tutorials mission 3 not found")
	}
	if t3.Factions[1].ResearchFlags[5] != 1 || t3.Factions[1].ResearchFlags[10] != 1 || t3.Factions[1].ResearchFlags[0] != 0 {
		t.Fatalf("Tutorials 3 faction 1 research flags = %v", t3.Factions[1].ResearchFlags)
	}
	t4, ok := tut.ByID(4)
	if !ok {
		t.Fatal("Tutorials mission 4 not found")
	}
	if t4.Factions[2].LockedBuildings[0] != 42 || t4.Factions[2].LockedUnits[0] != 10 {
		t.Fatalf("Tutorials 4 faction 2 locks = b:%v u:%v", t4.Factions[2].LockedBuildings, t4.Factions[2].LockedUnits)
	}

	inf, err := LoadMDB(filepath.Join(dir, "Infinite.mdb"))
	if err != nil {
		t.Fatal(err)
	}
	inf0, ok := inf.ByID(0)
	if !ok {
		t.Fatal("Infinite mission 0 not found")
	}
	if inf0.Seed != -1 || inf0.Factions[0].Gold != 250 || inf0.Factions[0].StartStock[0] != [9]int32{0, 20, 20, 0, 20} {
		t.Fatalf("Infinite 0 faction 0 = %+v", inf0.Factions[0])
	}
	t.Logf("mission 0: %q mapfile=%s tech=%d", first.Name, first.MapFile, first.Players[0].Tech)
}

func TestLoadSavegameGrid(t *testing.T) {
	dir := testdata.EN("Savegames")
	if _, err := os.Stat(dir); err != nil {
		t.Skip("savegames not present")
	}
	big, err := LoadSavegame(filepath.Join(dir, "SAVEGAME.000"))
	if err != nil {
		t.Fatal(err)
	}
	if big.N != 256 {
		t.Fatalf("medium world N = %d, want 256", big.N)
	}
	if len(big.Cells) != 256*256 {
		t.Fatalf("cells = %d", len(big.Cells))
	}

	smallPath := filepath.Join(dir, "SAVEGAME.078") // SAJKHI_NEW_1, small world
	small, err := LoadSavegame(smallPath)
	if err != nil {
		t.Fatal(err)
	}
	if small.N != 128 {
		t.Fatalf("small world N = %d, want 128", small.N)
	}
	if len(small.Cells) != 128*128 {
		t.Fatalf("cells = %d", len(small.Cells))
	}

	// On a fresh small world almost every cell has no entity, and the terrain
	// selector must be populated.
	empty := 0
	terrain := map[int]struct{}{}
	for _, c := range small.Cells {
		if c.Entity == EmptyEntity {
			empty++
		}
		terrain[c.TileIndex()] = struct{}{}
		if c.TileIndex() > 200 {
			t.Fatalf("tile index %d outside the 184-tile .os space", c.TileIndex())
		}
	}
	if empty < len(small.Cells)*9/10 {
		t.Fatalf("only %d/%d cells empty on a fresh world", empty, len(small.Cells))
	}
	if len(terrain) < 100 {
		t.Fatalf("only %d terrain selectors", len(terrain))
	}
	t.Logf("small world: %d cells, %d empty, %d terrain selectors, mission %d",
		len(small.Cells), empty, len(terrain), small.Mission)
}
