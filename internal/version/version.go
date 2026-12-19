// Package version exposes the running binary's build metadata.
//
// GoReleaser and `make build` set it at link time with:
//
//	-ldflags "-X github.com/arinpro/cwdi/internal/version.version=v1.2.3 ..."
//
// Without those flags, as with `go install`, it comes from the build
// information the Go toolchain embeds.
package version

import "runtime/debug"

// Values replaced at link time. They stay at their defaults in `go run` and tests.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// Info describes the running build.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Get returns the build metadata of the running binary.
func Get() Info {
	return get(debug.ReadBuildInfo)
}

// get is Get with the build-info source injected, for tests. Link-time
// values win; otherwise `go install module@v1.2.3` gives the module
// version, and a build from a checkout gives its VCS revision and time.
func get(read func() (*debug.BuildInfo, bool)) Info {
	info := Info{Version: version, Commit: commit, Date: date}
	if version != "dev" {
		return info
	}
	bi, ok := read()
	if !ok || bi == nil {
		return info
	}
	if v := bi.Main.Version; v != "" && v != "(devel)" {
		info.Version = v
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			info.Commit = s.Value
		case "vcs.time":
			info.Date = s.Value
		}
	}
	return info
}
