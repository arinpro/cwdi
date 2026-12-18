// Package version exposes build metadata injected at link time.
//
// GoReleaser and `make build` set these with:
//
//	-ldflags "-X github.com/arinpro/cwdi/internal/version.version=v1.2.3 ..."
package version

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
	return Info{Version: version, Commit: commit, Date: date}
}
