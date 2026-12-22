package tui

import (
	"strings"
	"testing"
	"time"

	_ "time/tzdata" // zone data for the daylight-saving cases, in the test binary only

	"github.com/arinpro/cwdi/internal/timerange"
)

const week7 = 7 * 24 * time.Hour

func TestGridIsTheConsolesSpans(t *testing.T) {
	m, h, d, w := time.Minute, time.Hour, 24*time.Hour, week7
	want := [][]time.Duration{
		{5 * m, 10 * m, 15 * m, 30 * m, 45 * m},
		{1 * h, 2 * h, 3 * h, 6 * h, 8 * h, 12 * h},
		{1 * d, 2 * d, 3 * d, 4 * d, 5 * d, 6 * d},
		{1 * w, 2 * w, 3 * w, 4 * w},
	}
	for r := range want {
		for c := range want[r] {
			p := pickerState{row: r, col: c}
			got, err := pickerRange(p, time.UTC, testNow, 731*d)
			if err != nil || got.IsFixed() || got.Span != want[r][c] {
				t.Errorf("cell %d,%d = %v (%v), want the relative %v (B4)", r, c, got, err, want[r][c])
			}
		}
	}
}

func TestPickerRangeRelative(t *testing.T) {
	tests := []struct {
		name, typed string
		retention   time.Duration
		want        time.Duration
		err         string
	}{
		{"typed minutes", "90m", week7, 90 * time.Minute, ""},
		{"typed weeks", "2w", 731 * 24 * time.Hour, 2 * week7, ""},
		{"zero", "0m", week7, 0, "isn't"},
		{"too many", "10000m", 731 * 24 * time.Hour, 0, "isn't"},
		{"no unit", "5x", week7, 0, "isn't"},
		{"longer than retention", "8d", week7, 0, "retention (7 days)"},
		{"a grid cell longer than retention", "", week7, 0, "retention (7 days)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := pickerState{typed: tc.typed, custom: tc.typed != ""} // a typed window is on the custom row
			if tc.typed == "" {
				p.row, p.col = 3, 1 // 2w
			}
			got, err := pickerRange(p, time.UTC, testNow, tc.retention)
			switch {
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Errorf("error = %v, want one saying %q (FB6)", err, tc.err)
			case tc.err == "" && (err != nil || got.Span != tc.want):
				t.Errorf("pickerRange() = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestPickerRangeAbsolute(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	long := 731 * 24 * time.Hour
	abs := func(f ...string) pickerState { return pickerState{tab: tabAbsolute, fields: [4]string(f)} }
	tests := []struct {
		name     string
		p        pickerState
		loc      *time.Location
		now      time.Time
		ret      time.Duration
		from, to time.Time
		err      string
	}{
		{"a valid range", abs("2026/12/19", "09:00:00", "2026/12/19", "10:00:00"), time.UTC, now, week7,
			time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), ""},
		{"read in the zone given", abs("2026/12/19", "09:00:00", "2026/12/19", "10:00:00"), plus4, now, week7,
			time.Date(2026, 12, 19, 5, 0, 0, 0, time.UTC), time.Date(2026, 12, 19, 6, 0, 0, 0, time.UTC), ""},
		{"a malformed date", abs("2026/12/1", "09:00:00", "2026/12/19", "10:00:00"), time.UTC, now, week7, time.Time{}, time.Time{}, "start date"},
		{"a malformed time", abs("2026/12/19", "09:00:00", "2026/12/19", "10:00"), time.UTC, now, week7, time.Time{}, time.Time{}, "end time"},
		{"an impossible date", abs("2026/02/30", "09:00:00", "2026/12/19", "10:00:00"), time.UTC, now, week7, time.Time{}, time.Time{}, "start date"},
		{"start after end", abs("2026/12/19", "10:00:00", "2026/12/19", "09:00:00"), time.UTC, now, week7, time.Time{}, time.Time{}, "end after it starts"},
		{"start at end", abs("2026/12/19", "10:00:00", "2026/12/19", "10:00:00"), time.UTC, now, week7, time.Time{}, time.Time{}, "end after it starts"},
		{"a future end", abs("2026/12/19", "11:00:00", "2026/12/19", "12:00:01"), time.UTC, now, week7, time.Time{}, time.Time{}, "future"},
		{"before retention", abs("2026/12/10", "09:00:00", "2026/12/19", "10:00:00"), time.UTC, now, week7, time.Time{}, time.Time{}, "retention (7 days)"},
		{"a skipped local time", abs("2026/03/08", "02:30:00", "2026/03/08", "04:00:00"), ny, now, long, time.Time{}, time.Time{}, "daylight-saving"},
		{"longer than 600 days", abs("2025/01/01", "00:00:00", "2026/12/19", "00:00:00"), time.UTC, now, long, time.Time{}, time.Time{}, "at most 600 days"},
		{"a repeated local time is the earlier", abs("2026/11/01", "01:30:00", "2026/11/01", "03:00:00"), ny, now, long,
			time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC), time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pickerRange(tc.p, tc.loc, tc.now, tc.ret)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Errorf("error = %v, want one saying %q (FB6, FB7)", err, tc.err)
				}
				return
			}
			if err != nil || !got.IsFixed() || !got.From.Equal(tc.from) || !got.To.Equal(tc.to) {
				t.Errorf("pickerRange() = %v–%v fixed %v, %v, want %v–%v", got.From, got.To, got.IsFixed(), err, tc.from, tc.to)
			}
		})
	}
}

// FuzzPickerRange checks that whatever is typed into the picker, it never
// panics and what it accepts is a range that can be fetched: a window
// within the retention, or a fixed range that ends after it starts, not
// in the future, and starting inside the retention (B4, FB6).
func FuzzPickerRange(f *testing.F) {
	f.Add(uint8(0), uint8(0), uint8(0), "90m", "2026/12/19", "09:00:00", "2026/12/19", "10:00:00")
	f.Add(uint8(1), uint8(3), uint8(5), "", "2026/03/08", "02:30:00", "2026/03/08", "04:00:00")
	f.Add(uint8(1), uint8(0), uint8(0), "", "9999/12/31", "23:59:59", "0000/01/01", "00:00:00")
	week := 7 * 24 * time.Hour
	f.Fuzz(func(t *testing.T, tab, row, col uint8, typed, d1, t1, d2, t2 string) {
		p := pickerState{tab: int(tab % 2), row: int(row) % len(grid), typed: typed, custom: typed != "", fields: [4]string{d1, t1, d2, t2}}
		p.col = int(col) % len(grid[p.row])
		r, err := pickerRange(p, time.UTC, testNow, week)
		if err != nil {
			return
		}
		if r.IsFixed() {
			if !r.To.After(r.From) || r.To.After(testNow) || r.From.Before(timerange.Earliest(r, testNow, week)) {
				t.Errorf("accepted %v–%v, which can't be fetched", r.From, r.To)
			}
			return
		}
		if r.Span <= 0 || r.Span > week {
			t.Errorf("accepted the window %v, outside (0, 7d]", r.Span)
		}
	})
}
