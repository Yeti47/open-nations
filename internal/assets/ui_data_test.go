package assets

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadShippedFonts(t *testing.T) {
	dir := dataDir(t)
	paths, err := filepath.Glob(filepath.Join(dir, "*.dvf"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no .dvf files found")
	}
	for _, path := range paths {
		f, err := LoadFont(path)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
			continue
		}
		if f.LineHeight <= 0 || len(f.Glyphs) == 0 {
			t.Errorf("%s: empty font: %+v", filepath.Base(path), f)
		}
		for code, g := range f.Glyphs {
			if len(g.Alpha) != g.Width*f.LineHeight {
				t.Errorf("%s glyph %d: %d alpha bytes, want %d", filepath.Base(path), code, len(g.Alpha), g.Width*f.LineHeight)
			}
		}
	}
}

func TestLoadShippedTextTables(t *testing.T) {
	dir := dataDir(t)
	for _, name := range []string{"DV.tdb", "Mentor.tdb"} {
		table, err := LoadTextTable(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if table.Len() == 0 {
			t.Errorf("%s: no strings", name)
		}
	}
	table, err := LoadTextTable(filepath.Join(dir, "DV.tdb"))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := table.Text(0); !ok || got != "Training" {
		t.Fatalf("DV.tdb[0] = %q, %v; want Training, true", got, ok)
	}
}

func TestLoadInterfaceArchives(t *testing.T) {
	dir := dataDir(t)
	for _, faction := range []string{"Amazons", "Pimons", "Sajiki"} {
		base := filepath.Join(dir, faction)
		g, err := LoadGD(filepath.Join(base, "interface.gd"))
		if err != nil {
			t.Errorf("%s interface.gd: %v", faction, err)
			continue
		}
		od, err := LoadDVOD(filepath.Join(base, "interface.OD"))
		if err != nil {
			t.Errorf("%s interface.OD: %v", faction, err)
			continue
		}
		if len(g.Entries) == 0 || len(od.order) == 0 {
			t.Errorf("%s: empty interface archive", faction)
		}
		for _, key := range od.order {
			name := od.names[key]
			if _, ok := g.Find(name); !ok {
				t.Errorf("%s interface.OD %v: sprite %q not in interface.gd", faction, key, name)
			}
		}
		for i := range g.Entries {
			e := &g.Entries[i]
			if e.Flags != 0 {
				continue
			}
			opaque := e.Name == "INTERFACE1024" || e.Name == "INTERFACE800"
			frames, err := g.Frames(e, opaque)
			if err != nil {
				t.Errorf("%s %s: %v", faction, e.Name, err)
			} else if len(frames) != e.FrameCount() {
				t.Errorf("%s %s: decoded %d of %d frames", faction, e.Name, len(frames), e.FrameCount())
			}
			if e.Name == "GEBAEUDEBAUEN" && len(frames) != 0 {
				transparent, solid := false, false
				for i := 3; i < len(frames[0].Pix); i += 4 {
					transparent = transparent || frames[0].Pix[i] == 0
					solid = solid || frames[0].Pix[i] > 192
				}
				if !transparent || !solid {
					t.Errorf("%s: icon alpha damaged (transparent=%v solid=%v)", faction, transparent, solid)
				}
			}
		}
	}
}

func TestLoadTextTableRejectsTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.tdb")
	b := make([]byte, 12)
	binary.LittleEndian.PutUint32(b[4:], 20)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadTextTable(path); err == nil {
		t.Fatal("truncated string was accepted")
	}
}

func TestLoadFontRejectsBadMagic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.dvf")
	if err := os.WriteFile(path, make([]byte, 16), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFont(path); err == nil {
		t.Fatal("bad font magic was accepted")
	}
}
