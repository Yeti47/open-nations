//go:build linux || freebsd || openbsd || netbsd || dragonfly

package clipboard

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// readers are the clipboard tools tried in order: Wayland's first in a
// Wayland session, then the X11 ones (which also reach XWayland).
func readers() [][]string {
	x11 := [][]string{
		{"xclip", "-selection", "clipboard", "-out"},
		{"xsel", "--clipboard", "--output"},
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return x11
	}
	return append([][]string{{"wl-paste", "--no-newline", "--type", "text"}}, x11...)
}

// Read returns the clipboard's text.
func Read() (string, error) {
	var last error
	for _, argv := range readers() {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, path, argv[1:]...).Output()
		cancel()
		if err == nil {
			return string(out), nil
		}
		last = fmt.Errorf("clipboard: %s: %w", argv[0], err)
	}
	if last != nil {
		return "", last
	}
	return "", ErrUnavailable
}
