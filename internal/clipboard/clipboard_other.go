//go:build !linux && !freebsd && !openbsd && !netbsd && !dragonfly && !darwin && !windows

package clipboard

// Read returns the clipboard's text; this platform has no reader.
func Read() (string, error) { return "", ErrUnavailable }
