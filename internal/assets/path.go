package assets

import (
	"os"
	"path/filepath"
	"strings"
)

// ResolvePath maps a data path to the file that exists on disk, matching
// every missing path component case-insensitively. The original opens its
// files through the Windows API, which ignores case, and the installs
// disagree on it: the English GOG tree has `Data/Amazons` and `Data/Sound`,
// the German one `Data/AMAZONS` and `Data/SOUND`. If no case-insensitive
// match exists, the path is returned unchanged so the caller's error names
// the requested file.
func ResolvePath(path string) string {
	if path == "" {
		return path
	}
	if _, err := os.Lstat(path); err == nil {
		return path
	}
	clean := filepath.Clean(path)
	vol := filepath.VolumeName(clean)
	rest := clean[len(vol):]
	var base string
	if strings.HasPrefix(rest, string(filepath.Separator)) {
		base = vol + string(filepath.Separator)
		rest = strings.TrimLeft(rest, string(filepath.Separator))
	} else {
		base = vol + "."
	}
	cur := base
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		next := filepath.Join(cur, part)
		if part == "." || part == ".." {
			cur = next
			continue
		}
		if _, err := os.Lstat(next); err == nil {
			cur = next
			continue
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return path
		}
		found := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), part) {
				found = e.Name()
				break
			}
		}
		if found == "" {
			return path
		}
		cur = filepath.Join(cur, found)
	}
	return cur
}
