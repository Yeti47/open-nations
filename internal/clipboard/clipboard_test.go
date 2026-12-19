package clipboard

import "testing"

func TestFirstLine(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "",
		"  wss://example.org/ws \n": "wss://example.org/ws",
		"secret\r\nsecond line":     "secret",
		"\nleading break":           "",
	} {
		if got := FirstLine(in); got != want {
			t.Errorf("FirstLine(%q) = %q, want %q", in, got, want)
		}
	}
}
