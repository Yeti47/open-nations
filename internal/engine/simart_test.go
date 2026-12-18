package engine

import (
	"os"
	"testing"

	"github.com/Yeti47/open-nations/internal/testdata"
)

// TestSimArtDigestSameForLanguages: the English and German installs ship
// different dv.gd/dv.od files but the same simulation-relevant art, so
// their players can meet in a network game.
func TestSimArtDigestSameForLanguages(t *testing.T) {
	var digests []string
	for _, lang := range []string{"en", "de"} {
		dir := testdata.Original(lang, "Data")
		if _, err := os.Stat(dir); err != nil {
			t.Skipf("%s install not present", lang)
		}
		d, err := SimArtDigest(dir)
		if err != nil {
			t.Fatal(err)
		}
		digests = append(digests, d)
	}
	if digests[0] != digests[1] {
		t.Fatalf("en %s != de %s", digests[0], digests[1])
	}
	t.Logf("sim art digest %s", digests[0])
}
