package version

import "testing"

func TestGetReturnsLinkTimeValues(t *testing.T) {
	old := [3]string{version, commit, date}
	t.Cleanup(func() { version, commit, date = old[0], old[1], old[2] })
	version, commit, date = "v1.0.0", "abc", "2026-01-01"

	want := Info{Version: "v1.0.0", Commit: "abc", Date: "2026-01-01"}
	if got := Get(); got != want {
		t.Errorf("Get() = %+v, want %+v", got, want)
	}
}
