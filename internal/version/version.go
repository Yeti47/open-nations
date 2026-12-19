// Package version reports the program's version.
package version

import "runtime/debug"

// Version is set by release builds:
//
//	-ldflags "-X github.com/Yeti47/open-nations/internal/version.Version=v1.2.3"
var Version string

// String returns Version, else the module version Go stamped into the
// binary from the repository (a tag or a pseudo-version), else "dev".
func String() string {
	if Version != "" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}
