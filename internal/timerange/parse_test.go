package timerange

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // zone data for the daylight-saving cases, in the test binary only
)

func TestParseWindowAcceptsNUnit(t *testing.T) {
	cases := map[string]time.Duration{
		"15m":   15 * time.Minute,
		"1h":    time.Hour,
		"6h":    6 * time.Hour,
		"24h":   24 * time.Hour,
		"7d":    week,
		"1m":    time.Minute,
		"2w":    2 * week,
		"9999w": 9999 * week,
	}
	for s, want := range cases {
		got, err := ParseWindow(s)
		if err != nil || got != want {
			t.Errorf("ParseWindow(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
}

func TestParseWindowRefusesOthers(t *testing.T) {
	for _, s := range []string{"", "0m", "10000m", "1s", "1.5h", "h", "-1h", "+1h", " 1h", "1h ", "1H", "1hh", "1y", "1h30m"} {
		_, err := ParseWindow(s)
		if err == nil {
			t.Errorf("ParseWindow(%q) accepted it", s)
			continue
		}
		if !strings.Contains(err.Error(), "<1-9999><m|h|d|w>") {
			t.Errorf("ParseWindow(%q) error = %q, want it to name the accepted form", s, err)
		}
	}
}

func TestParseTimeFormats(t *testing.T) {
	plus4 := time.FixedZone("plus4", 4*3600)
	cases := []struct {
		s    string
		loc  *time.Location
		want time.Time
	}{
		{"2026/12/18 14:00:00", time.UTC, time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)},
		{"2026/12/18 14:00:00", plus4, time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)},
		{"2026-12-18T14:00:00", plus4, time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)},
		{"2026-12-18T14:00:00Z", plus4, time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)},
		{"2026-12-18T14:00:00+04:00", time.UTC, time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, err := ParseTime(tc.s, tc.loc)
		if err != nil || !got.Equal(tc.want) {
			t.Errorf("ParseTime(%q, %v) = %v, %v; want %v", tc.s, tc.loc, got, err, tc.want)
		}
	}
}

func TestParseTimeRefusesOtherForms(t *testing.T) {
	for _, s := range []string{"", "2026/12/18", "14:00:00", "2026/12/18 14:00", "2026/13/18 14:00:00", "2026/02/30 14:00:00", "2026-W51-5", "20261218T140000", "2026/12/18T14:00:00Z", "yesterday"} {
		if _, err := ParseTime(s, time.UTC); err == nil {
			t.Errorf("ParseTime(%q) accepted it", s)
		}
	}
}

func newYork(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestParseTimeRefusesNonexistentLocalTime(t *testing.T) {
	// Clocks in New York jumped from 02:00 to 03:00 on 2026-03-08.
	_, err := ParseTime("2026/03/08 02:30:00", newYork(t))
	if err == nil || !strings.Contains(err.Error(), "daylight-saving") {
		t.Errorf("ParseTime() error = %v, want one naming the daylight-saving gap", err)
	}
	// An offset makes it an instant, which always exists.
	if _, err := ParseTime("2026-03-08T02:30:00-05:00", newYork(t)); err != nil {
		t.Errorf("ParseTime() with an offset error = %v", err)
	}
}

func TestParseTimeTakesEarlierOfRepeatedLocalTime(t *testing.T) {
	// Clocks in New York went back from 02:00 to 01:00 on 2026-11-01, so
	// 01:30 happened twice: first at -04:00 (05:30Z), then at -05:00.
	got, err := ParseTime("2026/11/01 01:30:00", newYork(t))
	want := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	if err != nil || !got.Equal(want) {
		t.Errorf("ParseTime() = %v, %v; want %v", got, err, want)
	}
}

func TestParseTimeRefusesYearsOutsideRange(t *testing.T) {
	for _, s := range []string{"0000/01/01 00:00:00", "0001-01-01T00:00:00Z", "1969/12/31 23:59:59", "9999/01/01 00:00:00", "9998-12-31T23:00:00-02:00"} {
		_, err := ParseTime(s, time.UTC)
		if err == nil || !strings.Contains(err.Error(), "1970") {
			t.Errorf("ParseTime(%q) error = %v, want one naming the allowed years", s, err)
		}
	}
	// Refused by its wall-clock year before zone arithmetic, though in UTC
	// it's 1970-01-01 04:00.
	if _, err := ParseTime("1969/12/31 23:00:00", time.FixedZone("minus5", -5*3600)); err == nil {
		t.Error("ParseTime(1969 wall time west of UTC) accepted it")
	}
	for _, s := range []string{"1970/01/01 00:00:00", "9998/12/31 23:59:59"} {
		if _, err := ParseTime(s, time.UTC); err != nil {
			t.Errorf("ParseTime(%q) error = %v", s, err)
		}
	}
}

func TestParseWindowRefusesLeadingZerosAndLongNumbers(t *testing.T) {
	for _, s := range []string{"01h", "0030m", "00001h"} {
		if _, err := ParseWindow(s); err == nil {
			t.Errorf("ParseWindow(%q) accepted it", s)
		}
	}
}
