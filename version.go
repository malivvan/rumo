package rumo

import "runtime/debug"

// version is the current rumo release version. Bump it before tagging a
// release; `rumo version` and the host API report this value verbatim.
const version = "1.0.0-rc.1"

// Version returns the version of rumo.
func Version() string {
	return version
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
