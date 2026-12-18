package assets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestSavegameRoundTrip(t *testing.T) {
	dir := saveDir(t)
	odb, err := LoadODB(testdata.EN("Data", "dv.odb"))
	if err != nil {
		t.Skipf("dv.odb not present: %v", err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "SAVEGAME.*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			s, err := LoadSavegameODB(path, odb)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Marshal()
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if !bytes.Equal(got, want) {
				n := len(got)
				if len(want) < n {
					n = len(want)
				}
				diff := -1
				for i := 0; i < n; i++ {
					if got[i] != want[i] {
						diff = i
						break
					}
				}
				t.Fatalf("round-trip mismatch: got %d bytes, want %d bytes, first diff at 0x%x (got 0x%02x, want 0x%02x)",
					len(got), len(want), diff, got[diff], want[diff])
			}

			// Verify TaskRecord reconstruction matches TaskRaw byte-for-byte too.
			s.Raw.TaskRaw = nil
			gotRec, err := s.Marshal()
			if err != nil {
				t.Fatalf("Marshal without TaskRaw: %v", err)
			}
			if !bytes.Equal(gotRec, want) {
				t.Fatalf("TaskRecord round-trip mismatch")
			}

			// Verify Write -> LoadSavegameODB round-trip.
			tmp := filepath.Join(t.TempDir(), filepath.Base(path))
			if err := s.Write(tmp); err != nil {
				t.Fatalf("Write: %v", err)
			}
			if _, err := LoadSavegameODB(tmp, odb); err != nil {
				t.Fatalf("reload written save: %v", err)
			}
		})
	}
}
