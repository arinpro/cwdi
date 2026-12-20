package timerange

import (
	"testing"
	"time"
)

// FuzzParseWindow checks ParseWindow never panics, accepts only spans
// from a minute to 9999 weeks, and that a span's name parses back to it.
func FuzzParseWindow(f *testing.F) {
	for _, s := range []string{"3h", "9999w", "0m", "", "1h\x00", "99999999999999999999m", "1.5h"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := ParseWindow(s)
		if err != nil {
			return
		}
		if d < time.Minute || d > 9999*week {
			t.Fatalf("ParseWindow(%q) = %v, outside 1m to 9999w", s, d)
		}
		back, err := ParseWindow(Relative(d).Name())
		if err != nil || back != d {
			t.Errorf("ParseWindow(Name(%v)) = %v, %v; want %v", d, back, err, d)
		}
	})
}

// FuzzParseTime checks ParseTime never panics and that what it accepts
// formats and parses back to the same instant.
func FuzzParseTime(f *testing.F) {
	for _, s := range []string{"2026/12/18 14:00:00", "2026-12-18T14:00:00Z", "2026-12-18T14:00:00+04:00", "2026-12-18T14:00:00", "", "2026/02/30 00:00:00"} {
		f.Add(s)
	}
	loc := time.FixedZone("plus4", 4*3600)
	f.Fuzz(func(t *testing.T, s string) {
		got, err := ParseTime(s, loc)
		if err != nil {
			return
		}
		back, err := ParseTime(got.Format(time.RFC3339Nano), loc)
		if err != nil || !back.Equal(got) {
			t.Errorf("ParseTime(%q) = %v, but its RFC 3339 form gives %v, %v", s, got, back, err)
		}
	})
}
