// Package clipboard reads the system clipboard's text without cgo (the
// release builds use CGO_ENABLED=0): the Win32 clipboard on Windows,
// pbpaste on macOS, and wl-paste, xclip or xsel on Linux and the BSDs.
package clipboard

import (
	"errors"
	"strings"
)

// ErrUnavailable: no way to read the clipboard was found (on Linux, none
// of wl-paste, xclip and xsel is installed).
var ErrUnavailable = errors.New("clipboard: no clipboard reader available")

// FirstLine is s up to its first line break, without surrounding spaces:
// what a one-line text field takes from a paste.
func FirstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
