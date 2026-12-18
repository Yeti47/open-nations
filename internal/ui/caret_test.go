package ui

import (
	"testing"
	"time"
)

// TestCaretBlink pins the original's caret: " " up to 200 ms, "_" up to
// 400 ms, and the clock restarts at the first draw past 400 ms.
func TestCaretBlink(t *testing.T) {
	t0 := time.Unix(100, 0)
	at := t0
	c := caretClock{now: func() time.Time { return at }}
	for _, s := range []struct {
		ms   int
		want string
	}{{0, " "}, {200, " "}, {201, "_"}, {400, "_"}, {416, "_"}, {500, " "}, {617, "_"}} {
		at = t0.Add(time.Duration(s.ms) * time.Millisecond)
		if got := c.caret(); got != s.want {
			t.Errorf("at %d ms caret %q, want %q", s.ms, got, s.want)
		}
	}
}
