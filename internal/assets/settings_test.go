package assets

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

func TestSettingsRoundTrip(t *testing.T) {
	path := testdata.EN("Savegames", "an.cfg")
	want, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Skip("original an.cfg not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Sound || s.Effects != 100 || s.Voice != 100 || s.Music != 67 || s.Width != 800 || s.Height != 600 {
		t.Fatalf("unexpected shipped settings: %+v", s)
	}
	if !bytes.Equal(s.Marshal(), want) {
		t.Fatal("shipped an.cfg did not round-trip byte for byte")
	}
	path = filepath.Join(t.TempDir(), "an.cfg")
	if err := s.Write(path); err != nil {
		t.Fatal(err)
	}
	s.Voice, s.Autosave = 37, 0
	if err := s.Write(path); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadSettings(path); err != nil || got != s {
		t.Fatalf("edited settings = %+v, err=%v; want %+v", got, err, s)
	}
}
