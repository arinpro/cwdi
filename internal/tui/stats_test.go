package tui

import (
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// withStats is fakeWith's top SQL with statistics: the first row has all
// three, the second only calls (FB3).
func withStats() *awstest.Fake {
	f := fakeDetail()
	f.TopSQLResult.Rows[0].Calls = aws.Stat{Value: 12.5, Known: true}
	f.TopSQLResult.Rows[0].Rows = aws.Stat{Value: 40, Known: true}
	f.TopSQLResult.Rows[0].LatencyMS = aws.Stat{Value: 0.75, Known: true}
	f.TopSQLResult.Rows[1].Calls = aws.Stat{Value: 3, Known: true}
	return f
}

func TestStatisticsShownAt110Columns(t *testing.T) {
	d := open(t, withStats())
	d.send(tea.WindowSizeMsg{Width: 110, Height: 30})
	v := d.view()
	if h := line(v, "CALLS/S"); !strings.Contains(h, "CALLS/S") || !strings.Contains(h, "ROWS/S") || !strings.Contains(h, "MS/CALL") {
		t.Errorf("heading %q lacks the statistics' labels", h)
	}
	l := line(v, "SELECT * FROM orders")
	if !strings.Contains(l, "   12.50    40.00     0.75 ") {
		t.Errorf("row %q lacks calls 12.50, rows 40.00 and 0.75 ms (B11)", l)
	}
	// Each label ends in the column its cells end in.
	h := line(v, "CALLS/S")
	for label, cell := range map[string]string{"CALLS/S": "12.50", "ROWS/S": "40.00", "MS/CALL": "0.75"} {
		lc := lipgloss.Width(h[:strings.Index(h, label)+len(label)])
		cc := lipgloss.Width(l[:strings.Index(l, cell)+len(cell)])
		if lc != cc {
			t.Errorf("label %q ends at column %d, its cell %q at %d", label, lc, cell, cc)
		}
	}
	if l := line(v, "UPDATE stock"); !strings.Contains(l, "    3.00        -        - ") {
		t.Errorf("row %q: want calls 3.00 and - for the missing two (FB3)", l)
	}
	for _, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w > 110 {
			t.Errorf("line is %d wide, over 110: %q", w, l)
		}
	}
}

func TestStatisticsHiddenBelow110Columns(t *testing.T) {
	for _, width := range []int{109, 80} {
		d := open(t, withStats())
		d.send(tea.WindowSizeMsg{Width: width, Height: 24})
		v := d.view()
		if strings.Contains(v, "CALLS/S") || strings.Contains(v, "12.50") {
			t.Errorf("at %d columns the statistics show (B12, FB11):\n%s", width, v)
		}
		if !strings.Contains(line(v, "SELECT * FROM orders"), "3.00") {
			t.Errorf("at %d columns the row lost its load:\n%s", width, v)
		}
	}
}

func TestStatTextFormatsLargeNumbers(t *testing.T) {
	tests := []struct {
		s    aws.Stat
		want string
	}{
		{aws.Stat{}, "-"},
		{aws.Stat{Value: 0, Known: true}, "0.00"},
		{aws.Stat{Value: 9999.994, Known: true}, "9999.99"},
		{aws.Stat{Value: 12345, Known: true}, "12.3k"},
		{aws.Stat{Value: 4.5e6, Known: true}, "4.5M"},
		{aws.Stat{Value: 7.26e9, Known: true}, "7.3G"},
		{aws.Stat{Value: 999.9e9, Known: true}, "999.9G"},
		{aws.Stat{Value: 2e15, Known: true}, ">999.9G"},
		{aws.Stat{Value: math.NaN(), Known: true}, "-"},
	}
	for _, tc := range tests {
		if got := statText(tc.s); got != tc.want {
			t.Errorf("statText(%+v) = %q, want %q", tc.s, got, tc.want)
		}
	}
}

func TestDetailShowsStatisticsAtAnyWidth(t *testing.T) {
	d := openDetail(t, withStats(), func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := d.view()
	if !strings.HasPrefix(detailTop(t, v)[3], "3.00 AAS") {
		t.Errorf("detail lacks the load in AAS under LOAD (B10):\n%s", plain(v))
	}
	for head, want := range map[string]string{"CALLS/S": "12.50", "ROWS/S": "40.00", "MS/CALL": "0.75"} {
		if got := cellUnder(t, v, head); got != want {
			t.Errorf("at 80 columns, under %s: %q, want %q (B12)", head, got, want)
		}
	}
}

func TestDetailUnknownStatisticShowsDash(t *testing.T) {
	d := open(t, withStats())
	d.send(press("down"))
	d.send(press("enter"))
	d.settleAll()
	v := d.view()
	for head, want := range map[string]string{"CALLS/S": "3.00", "ROWS/S": "-", "MS/CALL": "-"} {
		if got := cellUnder(t, v, head); got != want {
			t.Errorf("under %s: %q, want %q: a dash for a missing statistic (FB3)", head, got, want)
		}
	}
}

func TestLargeLoadKeepsColumnsAligned(t *testing.T) {
	f := withStats()
	f.TopSQLResult.Rows[0].Total = 1234.5
	d := open(t, f)
	d.send(tea.WindowSizeMsg{Width: 110, Height: 30})
	v := d.view()
	h, l := line(v, "CALLS/S"), line(v, "SELECT * FROM orders")
	if !strings.Contains(l, "  1.2k ") {
		t.Errorf("row %q: want the load compacted to 1.2k", l)
	}
	lc := lipgloss.Width(h[:strings.Index(h, "CALLS/S")+len("CALLS/S")])
	cc := lipgloss.Width(l[:strings.Index(l, "12.50")+len("12.50")])
	if lc != cc {
		t.Errorf("label ends at column %d, its cell at %d: a large load shifted the row", lc, cc)
	}
}
