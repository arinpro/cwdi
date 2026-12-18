package cli

import (
	"strings"
	"testing"
)

// FuzzParseWindow checks ParseWindow never panics and accepts only the
// presets.
func FuzzParseWindow(f *testing.F) {
	for _, s := range []string{"1h", "7d", "", "2h", "1h\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		w, err := ParseWindow(s)
		if err != nil {
			return
		}
		if w.Name != s || w.Span <= 0 || w.Period <= 0 {
			t.Errorf("ParseWindow(%q) = %+v, want the preset named %q", s, w, s)
		}
	})
}

// FuzzParse checks Parse never panics, and that whatever it accepts is
// valid: a known window and a refresh of zero or at least MinRefresh.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"", "--window 7d", "--refresh 30s", "--refresh 1s", "--nope", "x", "--instance a --profile b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		o, err := Parse(strings.Fields(line))
		if err != nil {
			return
		}
		if _, werr := ParseWindow(o.Window.Name); werr != nil {
			t.Errorf("Parse(%q) accepted window %q", line, o.Window.Name)
		}
		if o.Refresh != 0 && o.Refresh < MinRefresh {
			t.Errorf("Parse(%q) accepted refresh %v", line, o.Refresh)
		}
	})
}
