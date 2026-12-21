package tui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// plus4 is a fixed local zone four hours ahead of UTC.
var plus4 = time.FixedZone("+04", 4*3600)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestTimeLayoutFollowsTheRange(t *testing.T) {
	tests := []struct {
		name       string
		start, end string
		loc        *time.Location
		want       string
	}{
		{"within one date", "2026-12-18T10:00:00Z", "2026-12-18T13:00:00Z", time.UTC, "15:04"},
		{"across midnight", "2026-12-18T22:00:00Z", "2026-12-19T01:00:00Z", time.UTC, "01/02 15:04"},
		{"across a year within 7 days", "2026-12-30T00:00:00Z", "2027-01-02T00:00:00Z", time.UTC, "01/02 15:04"},
		{"exactly 7 days", "2026-12-01T00:00:00Z", "2026-12-08T00:00:00Z", time.UTC, "01/02 15:04"},
		{"8 days in one month", "2026-12-01T00:00:00Z", "2026-12-09T00:00:00Z", time.UTC, "01/02"},
		{"30 days crossing a year", "2026-12-15T00:00:00Z", "2027-01-14T00:00:00Z", time.UTC, "2006/01/02"},
		{"exactly 6 months", "2026-01-01T00:00:00Z", "2026-07-01T00:00:00Z", time.UTC, "01/02"},
		{"7 months in one year", "2026-01-01T00:00:00Z", "2026-08-01T00:00:00Z", time.UTC, "2006/01/02"},
		// 21:00–23:00 UTC is one date in UTC, but 01:00–03:00 the next
		// day at +04: still one date. 19:00–21:00 UTC is 23:00–01:00.
		{"one date in UTC, two at +04", "2026-12-18T19:00:00Z", "2026-12-18T21:00:00Z", plus4, "01/02 15:04"},
		{"the same instants in UTC", "2026-12-18T19:00:00Z", "2026-12-18T21:00:00Z", time.UTC, "15:04"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := timeLayout(at(tc.start), at(tc.end), tc.loc); got != tc.want {
				t.Errorf("timeLayout() = %q, want %q (B8)", got, tc.want)
			}
		})
	}
}

func TestYLabelsShowZeroMiddleTop(t *testing.T) {
	tests := []struct {
		scale          float64
		top, mid, zero string
	}{
		{1, "1.00", "0.50", "0.00"},
		{4, "4.00", "2.00", "0.00"},
		{2.5, "2.50", "1.25", "0.00"},
		{123.456, "123.46", "61.73", "0.00"},
	}
	for _, tc := range tests {
		top, mid, zero := yLabels(tc.scale)
		if top != tc.top || mid != tc.mid || zero != tc.zero {
			t.Errorf("yLabels(%v) = %q %q %q, want %q %q %q (B8)", tc.scale, top, mid, zero, tc.top, tc.mid, tc.zero)
		}
	}
}

// labelsUnderTicks returns each label of an x-axis with the column of its
// tick, failing when a label isn't centred on one.
func labelsUnderTicks(t *testing.T, ticks, labels string) []string {
	t.Helper()
	tr, lr := []rune(ticks), []rune(labels)
	if len(tr) != len(lr) {
		t.Fatalf("ticks are %d cells, labels %d", len(tr), len(lr))
	}
	// A label ends at two spaces, or a space ending the line: one space
	// is inside "01/02 15:04".
	gap := func(i int) bool { return lr[i] == ' ' && (i+1 >= len(lr) || lr[i+1] == ' ') }
	var out []string
	for x := 0; x < len(lr); {
		if lr[x] == ' ' {
			x++
			continue
		}
		end := x
		for end < len(lr) && !gap(end) {
			end++
		}
		label := strings.TrimSpace(string(lr[x:end]))
		under := false
		for c := x; c < end; c++ {
			under = under || tr[c] == '┬'
		}
		if !under {
			t.Errorf("label %q has no tick above it:\n%s\n%s", label, ticks, labels)
		}
		out = append(out, label)
		x = end
	}
	return out
}

func TestXAxisHasAtLeastThreeLabelsUnderTicks(t *testing.T) {
	start, end := at("2026-12-18T10:00:00Z"), at("2026-12-18T13:00:00Z")
	for _, width := range []int{36, 74, 120} {
		ticks, labels := xAxis(start, end, width, time.UTC, timeLayout(start, end, time.UTC))
		if utf8.RuneCountInString(ticks) != width || utf8.RuneCountInString(labels) != width {
			t.Fatalf("width %d: axis lines are %d and %d cells", width, utf8.RuneCountInString(ticks), utf8.RuneCountInString(labels))
		}
		got := labelsUnderTicks(t, ticks, labels)
		if len(got) < 3 || got[0] != "10:00" || got[len(got)-1] != "13:00" {
			t.Errorf("width %d: labels %q, want at least 3, from 10:00 to 13:00 (B8)", width, got)
		}
		if n := strings.Count(ticks, "┬"); n != len(got) {
			t.Errorf("width %d: %d ticks for %d labels", width, n, len(got))
		}
	}
}

func TestXAxisLabelsInTheZone(t *testing.T) {
	start, end := at("2026-12-18T10:00:00Z"), at("2026-12-18T13:00:00Z")
	_, labels := xAxis(start, end, 74, plus4, timeLayout(start, end, plus4))
	if !strings.HasPrefix(labels, "14:00") || !strings.HasSuffix(labels, "17:00") {
		t.Errorf("labels %q, want 14:00 to 17:00 at +04", labels)
	}
}

func TestXAxisLabelsNeverOverlap(t *testing.T) {
	start, end := at("2026-01-01T00:00:00Z"), at("2026-08-01T00:00:00Z") // 2006/01/02 labels
	for _, width := range []int{40, 73, 74, 200} {
		ticks, labels := xAxis(start, end, width, time.UTC, timeLayout(start, end, time.UTC))
		got := labelsUnderTicks(t, ticks, labels)
		for _, l := range got {
			if len(l) != len("2026/01/01") {
				t.Errorf("width %d: label %q is cut or joined to another:\n%s", width, l, labels)
			}
		}
		if len(got) < 3 {
			t.Errorf("width %d: %d labels, want at least 3", width, len(got))
		}
	}
}

func TestXAxisDropsLabelsRatherThanOverlap(t *testing.T) {
	start, end := at("2026-01-01T00:00:00Z"), at("2026-08-01T00:00:00Z") // 10-cell labels
	for _, tc := range []struct{ width, want int }{{35, 3}, {34, 2}, {22, 2}, {21, 1}, {10, 1}} {
		ticks, labels := xAxis(start, end, tc.width, time.UTC, "2006/01/02")
		got := labelsUnderTicks(t, ticks, labels)
		if len(got) != tc.want {
			t.Errorf("width %d: labels %q, want %d (3 at least once they fit, B8)", tc.width, got, tc.want)
		}
		for _, l := range got {
			if len(l) != len("2026/01/01") {
				t.Errorf("width %d: label %q is cut or joined to another", tc.width, l)
			}
		}
	}
}

func TestXAxisLabelsAreDistinct(t *testing.T) {
	tests := []struct {
		name       string
		start, end string
	}{
		{"five minutes", "2026-12-18T10:02:00Z", "2026-12-18T10:07:00Z"},
		{"three days of dates", "2026-12-01T00:00:00Z", "2026-12-12T00:00:00Z"},
	}
	for _, tc := range tests {
		for _, width := range []int{74, 120, 200} {
			s, e := at(tc.start), at(tc.end)
			ticks, labels := xAxis(s, e, width, time.UTC, timeLayout(s, e, time.UTC))
			got := labelsUnderTicks(t, ticks, labels)
			seen := map[string]bool{}
			for _, l := range got {
				if seen[l] {
					t.Errorf("%s at width %d: label %q repeats in %q", tc.name, width, l, got)
				}
				seen[l] = true
			}
			if len(got) < 3 {
				t.Errorf("%s at width %d: %d labels, want at least 3 (B8)", tc.name, width, len(got))
			}
		}
	}
}
