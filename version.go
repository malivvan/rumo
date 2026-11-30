package rumo

import (
	_ "embed"
	"runtime/debug"
	"strings"
)

//go:embed VERSION
var versionFile string

// Version returns the version of rumo.
func Version() string {
	return strings.TrimSpace(versionFile)
}

// Commit returns the VCS revision the binary was built from, or "unknown"
// when the build carries no VCS metadata.
func Commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			return setting.Value
		}
	}
	return "unknown"
}
