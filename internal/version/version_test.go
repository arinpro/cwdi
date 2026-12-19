package version

import (
	"runtime/debug"
	"testing"
)

func TestGetReturnsLinkTimeValues(t *testing.T) {
	old := [3]string{version, commit, date}
	t.Cleanup(func() { version, commit, date = old[0], old[1], old[2] })
	version, commit, date = "v1.0.0", "abc", "2026-01-01"

	want := Info{Version: "v1.0.0", Commit: "abc", Date: "2026-01-01"}
	if got := Get(); got != want {
		t.Errorf("Get() = %+v, want %+v", got, want)
	}
}

func TestGetFallsBackToBuildInfo(t *testing.T) {
	stamp := []debug.BuildSetting{
		{Key: "vcs.revision", Value: "0123abcd"},
		{Key: "vcs.time", Value: "2026-12-19T10:00:00Z"},
	}
	tests := []struct {
		name  string
		flags [3]string // version, commit, date set at link time
		bi    *debug.BuildInfo
		ok    bool
		want  Info
	}{
		{
			name:  "release flags win over build info",
			flags: [3]string{"v1.2.3", "fff", "2026-01-01"},
			bi:    &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: stamp},
			ok:    true,
			want:  Info{Version: "v1.2.3", Commit: "fff", Date: "2026-01-01"},
		},
		{
			name:  "go install reports the module version",
			flags: [3]string{"dev", "none", "unknown"},
			bi:    &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			ok:    true,
			want:  Info{Version: "v0.1.0", Commit: "none", Date: "unknown"},
		},
		{
			name:  "a local build reports its VCS stamp",
			flags: [3]string{"dev", "none", "unknown"},
			bi:    &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: stamp},
			ok:    true,
			want:  Info{Version: "dev", Commit: "0123abcd", Date: "2026-12-19T10:00:00Z"},
		},
		{
			name:  "a build without a module version keeps the default",
			flags: [3]string{"dev", "none", "unknown"},
			bi:    &debug.BuildInfo{},
			ok:    true,
			want:  Info{Version: "dev", Commit: "none", Date: "unknown"},
		},
		{
			name:  "no build info keeps the defaults",
			flags: [3]string{"dev", "none", "unknown"},
			ok:    false,
			want:  Info{Version: "dev", Commit: "none", Date: "unknown"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			old := [3]string{version, commit, date}
			t.Cleanup(func() { version, commit, date = old[0], old[1], old[2] })
			version, commit, date = tc.flags[0], tc.flags[1], tc.flags[2]

			read := func() (*debug.BuildInfo, bool) { return tc.bi, tc.ok }
			if got := get(read); got != tc.want {
				t.Errorf("get() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
