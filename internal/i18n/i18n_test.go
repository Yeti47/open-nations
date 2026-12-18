package i18n

import "testing"

// TestCatalogComplete: every key has an entry in every catalog language,
// and the text is single-byte (no UTF-8 multi-byte sequences).
func TestCatalogComplete(t *testing.T) {
	for lang, m := range catalog {
		for key := range catalog[Fallback] {
			if m[key] == "" {
				t.Errorf("%s: no %q", lang, key)
			}
		}
		for key, s := range m {
			for i := 0; i < len(s); i++ {
				if s[i] >= 0xC2 && s[i] <= 0xF4 && i+1 < len(s) && s[i+1]&0xC0 == 0x80 {
					t.Errorf("%s %q: %q looks like UTF-8; write Windows-1252 bytes", lang, key, s)
				}
			}
		}
	}
	if Text("fr", Language) != "Language" || Name("fr") != "fr" || Name("de") != "Deutsch" {
		t.Error("fallbacks")
	}
}
