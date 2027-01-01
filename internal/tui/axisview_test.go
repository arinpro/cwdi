package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

// loadOver is a load of 61 points from start to end, both included,
// steady at 1 with a peak of 3 in the middle.
func loadOver(start, end time.Time) aws.Load {
	n := 61
	total := make([]aws.Point, n)
	for i := range total {
		// The peak lasts 7 minutes, so a narrow chart averaging up to 3
		// neighbouring points into a bar still draws it at 3.
		v := 1.0
		if i >= n/2-3 && i <= n/2+3 {
			v = 3
		}
		total[i] = aws.Point{Time: start.Add(end.Sub(start) * time.Duration(i) / time.Duration(n-1)), Value: v}
	}
	return aws.Load{Total: total, Other: total}
}

// hourFake is fakeWith(viewInst()) with load over the last hour.
func hourFake() *awstest.Fake {
	f := fakeWith(viewInst())
	f.LoadResult = loadOver(testNow.Add(-time.Hour), testNow)
	return f
}

// xLabels is the view's x-axis label line: the line under the ticks.
func xLabels(t *testing.T, view string) string {
	t.Helper()
	lines := strings.Split(view, "\n")
	for i, l := range lines {
		if strings.Contains(l, "┬") && i+1 < len(lines) {
			return lines[i+1]
		}
	}
	t.Fatalf("no x-axis in the view:\n%s", view)
	return ""
}

func TestChartShowsAxesAndZone(t *testing.T) {
	d := open(t, hourFake()) // load peaks at 3, vCPU 2
	v := d.view()
	for _, want := range []string{"3.00", "1.50", "0.00"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks y-label %q (B8):\n%s", want, v)
		}
	}
	if l := xLabels(t, v); !strings.Contains(l, "11:00") || !strings.Contains(l, "12:00") {
		t.Errorf("x-axis %q, want 11:00 to 12:00 for the last hour (B8)", l)
	}
	if c := line(v, "Database load"); !strings.Contains(c, "local") {
		t.Errorf("caption %q, want the zone (B8)", c)
	}
}

func TestZSwitchesZoneWithoutACall(t *testing.T) {
	f := hourFake()
	d := openConfig(t, f, func(c *Config) { c.Location = plus4 })
	if l := xLabels(t, d.view()); !strings.Contains(l, "15:00") || !strings.Contains(l, "16:00") {
		t.Fatalf("x-axis %q, want 15:00 to 16:00 at +04", l)
	}
	loads, sqls := f.Calls("Load"), f.Calls("Top")
	d.send(press("z"))
	v := d.view()
	if l := xLabels(t, v); !strings.Contains(l, "11:00") || !strings.Contains(l, "12:00") {
		t.Errorf("x-axis %q after z, want 11:00 to 12:00 in UTC (B9)", l)
	}
	if c := line(v, "Database load"); !strings.Contains(c, "UTC") {
		t.Errorf("caption %q after z, want UTC", c)
	}
	d.send(press("z"))
	if l := xLabels(t, d.view()); !strings.Contains(l, "15:00") {
		t.Errorf("x-axis %q after z twice, want local again", l)
	}
	if f.Calls("Load") != loads || f.Calls("Top") != sqls {
		t.Errorf("z made calls: Load %d→%d, TopSQL %d→%d, want none (B9)", loads, f.Calls("Load"), sqls, f.Calls("Top"))
	}
}

func TestZKeepsAFixedRangesInstants(t *testing.T) {
	from, to := testNow.Add(-2*time.Hour), testNow.Add(-time.Hour)
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) { c.Location, c.Range = plus4, timerange.Fixed(from, to) })
	if v := d.view(); !strings.Contains(v, "2026/12/19 14:00:00 +04:00 – 2026/12/19 15:00:00 +04:00 local") {
		t.Fatalf("header lacks the local range:\n%s", v)
	}
	q := f.LastLoadQuery()
	d.send(press("z"))
	if v := d.view(); !strings.Contains(v, "2026/12/19 10:00:00 – 2026/12/19 11:00:00 UTC") {
		t.Errorf("after z, header lacks the same range in UTC (B9):\n%s", v)
	}
	if !d.m.rng.From.Equal(from) || !d.m.rng.To.Equal(to) || f.LastLoadQuery() != q {
		t.Errorf("z changed the range: %v–%v, want %v–%v and no new query", d.m.rng.From, d.m.rng.To, from, to)
	}
}

func TestUTCStartsInUTC(t *testing.T) {
	d := openConfig(t, hourFake(), func(c *Config) { c.Location, c.UTC = plus4, true })
	if l := xLabels(t, d.view()); !strings.Contains(l, "11:00") {
		t.Errorf("x-axis %q with --utc, want UTC times (B9)", l)
	}
}

func TestZInFilterIsText(t *testing.T) {
	d := drive(t, fakeWith(viewInst()))
	d.settle()
	d.send(press("/"))
	d.typeText("z")
	if d.m.list.filter != "z" || d.m.utc {
		t.Errorf("filter %q, utc %v after typing z, want z as text (AC2)", d.m.list.filter, d.m.utc)
	}
}

func TestEmptyRangeDrawsGapsWithAxesAndMessage(t *testing.T) {
	f := fakeWith(viewInst())
	nan := math.NaN()
	f.LoadResult = aws.Load{Total: pts(nan, nan, nan), Other: pts(nan, nan, nan)}
	v := open(t, f).view()
	for _, want := range []string{noLoadText, "┬", "2.00", "0.00"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q: want axes on the vCPU scale and the F5 message (FB5):\n%s", want, v)
		}
	}
	// Gaps are blank, as on the console: nothing marks a missing point.
	if row := zeroRow(t, ansi.Strip(v)); strings.TrimSpace(row) != "" {
		t.Errorf("the bottom row %q of an empty range, want it blank (FB5)", row)
	}
	if strings.Contains(v, "error") {
		t.Errorf("an empty range shows an error (FB5):\n%s", v)
	}
}

func TestZeroLoadKeepsMinimumScale(t *testing.T) {
	tests := []struct {
		name     string
		vcpus    int
		top, mid string
	}{
		{"vCPU count unknown", 0, "1.00", "0.50"},
		{"vCPU count known", 4, "4.00", "2.00"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			i := viewInst()
			i.ProcessorVCPUs = tc.vcpus
			f := fakeWith(i)
			f.LoadResult = aws.Load{Total: pts(0, 0, 0), Other: pts(0, 0, 0)}
			v := open(t, f).view()
			if !strings.Contains(v, tc.top) || !strings.Contains(v, tc.mid) || !strings.Contains(v, "0.00") {
				t.Errorf("view lacks y-labels %s, %s, 0.00 (FB8):\n%s", tc.top, tc.mid, v)
			}
		})
	}
}

func TestAxisLabelsFollowTheDataDrawnNotAPendingRange(t *testing.T) {
	now := testNow
	f := hourFake()
	d := openConfig(t, f, func(c *Config) { c.Now = func() time.Time { return now } })
	now = now.Add(30 * time.Minute)
	f.Block = make(chan struct{})
	defer close(f.Block)
	d.send(press("r")) // refetches 11:30–12:30, keeping the old bars meanwhile
	if l := xLabels(t, d.view()); !strings.Contains(l, "11:00") || strings.Contains(l, "12:30") {
		t.Errorf("x-axis %q while the refresh runs, want the drawn data's 11:00–12:00", l)
	}
}

func TestAxesFitAt80x24(t *testing.T) {
	long := func(i *aws.Instance) { i.Retention = 731 * 24 * time.Hour }
	tests := []struct {
		name   string
		rng    timerange.Range
		layout string
	}{
		{"one hour", timerange.Relative(time.Hour), "11:00"},
		{"two days", timerange.Relative(48 * time.Hour), "12/17 12:00"},
		{"thirty days", timerange.Relative(30 * 24 * time.Hour), "11/19"},
		{"seven months", timerange.Fixed(testNow.AddDate(0, -7, 0), testNow), "2026/05/19"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			i := viewInst()
			long(&i)
			f := fakeWith(i)
			b, err := timerange.Resolve(tc.rng, testNow, i.Retention)
			if err != nil {
				t.Fatal(err)
			}
			f.LoadResult = loadOver(b.Start, b.End)
			d := openConfig(t, f, func(c *Config) { c.Range = tc.rng })
			d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
			v := d.view()
			if n := strings.Count(v, "\n") + 1; n > 24 {
				t.Errorf("view is %d lines, over 24", n)
			}
			for _, l := range strings.Split(v, "\n") {
				if w := lipgloss.Width(l); w > 80 {
					t.Errorf("line is %d wide, over 80: %q", w, l)
				}
			}
			if l := xLabels(t, v); !strings.Contains(l, tc.layout) {
				t.Errorf("x-axis %q, want labels like %q (B8)", l, tc.layout)
			}
			if !strings.Contains(v, "0.00") || !strings.Contains(plain(v), "UPDATE stock") {
				t.Errorf("at 80×24 the y-axis or a top-SQL row is missing (FB11):\n%s", v)
			}
		})
	}
}

// loadFromHalfway is the last hour's load as the AWS layer returns it
// for an instance with data for only its second half: missing points
// from 11:00, then a point a minute from 11:30.
func loadFromHalfway() aws.Load {
	total := make([]aws.Point, 0, 60)
	for i := range 60 {
		at := testNow.Add(-time.Hour + time.Duration(i)*time.Minute)
		total = append(total, aws.Point{Time: at, Value: 1, Missing: i < 30})
	}
	return aws.Load{Total: total, Other: total}
}

func TestAxisSpansTheWindowWhenDataCoversPartOfIt(t *testing.T) {
	// As on the console: the axis runs across the window asked for, and
	// the bars sit at their times, here in the right half, not stretched
	// across the width.
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 120, Height: 40}} {
		f := fakeWith(viewInst())
		f.LoadResult = loadFromHalfway()
		d := open(t, f)
		d.send(size)
		v := ansi.Strip(d.view())
		labels := strings.Fields(strings.Trim(xLabels(t, v), "│ "))
		if first, last := labels[0], labels[len(labels)-1]; first != "11:00" || last < "11:58" {
			t.Errorf("at %d×%d x-axis %v, want it from 11:00 to the window's end", size.Width, size.Height, labels)
		}
		cells := []rune(zeroRow(t, v))
		half := len(cells) / 2
		// Before 11:30 the row is blank, as on the console: no bars, and
		// no mark for the missing points.
		if left := strings.TrimSpace(string(cells[:half-2])); left != "" {
			t.Errorf("at %d×%d the bottom row's left half is %q, want it blank: no data before 11:30", size.Width, size.Height, left)
		}
		if strings.TrimSpace(string(cells[half:])) == "" {
			t.Errorf("at %d×%d no bars in the right half:\n%s", size.Width, size.Height, v)
		}
	}
}

// zeroRow is the plot's bottom row in a view without styling: the cells
// after the "0.00" label, up to the box's edge.
func zeroRow(t *testing.T, view string) string {
	t.Helper()
	for l := range strings.SplitSeq(view, "\n") {
		if _, plot, ok := strings.Cut(l, "0.00 "); ok {
			return strings.TrimRight(plot, "│ ")
		}
	}
	t.Fatalf("no 0.00 row in the view:\n%s", view)
	return ""
}

func TestAxisKeepsItsBoundsWhenARefreshFails(t *testing.T) {
	now := testNow
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{} // no points: the axis labels the range asked for
	d := openConfig(t, f, func(c *Config) { c.Now = func() time.Time { return now } })
	now = now.Add(30 * time.Minute)
	f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
	d.send(press("r"))
	d.settleAll()
	if l := xLabels(t, d.view()); !strings.Contains(l, "11:00") || strings.Contains(l, "12:30") {
		t.Errorf("x-axis %q after a failed refresh, want the shown data's 11:00–12:00", l)
	}
}

func TestChartKeepsThreeYLabelsWithAStatusLine(t *testing.T) {
	f := hourFake()
	d := open(t, f)
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
	d.send(press("r"))
	d.settleAll()
	v := d.view()
	for _, want := range []string{"3.00", "1.50", "0.00", "stale"} {
		if !strings.Contains(v, want) {
			t.Errorf("at 80×24 with a status line, view lacks %q (B8):\n%s", want, v)
		}
	}
}

func TestMiddleLabelSitsOnItsValuesRow(t *testing.T) {
	// Peak 4 with 2 vCPUs: the vCPU line is drawn at 2.00, the middle of
	// the scale, so it's on the row the middle label names.
	f := fakeWith(viewInst())
	l := loadOver(testNow.Add(-time.Hour), testNow)
	for i := range l.Total {
		l.Total[i].Value = 0.1
		if i >= 27 && i <= 33 {
			l.Total[i].Value = 4 // wide enough to survive averaging into bars
		}
	}
	l.Other = l.Total
	f.LoadResult = l
	for _, height := range []int{24, 30, 31} {
		d := open(t, f)
		d.send(tea.WindowSizeMsg{Width: 80, Height: height})
		if row := line(d.view(), "2.00"); !strings.Contains(row, "─") {
			t.Errorf("height %d: the 2.00 label's row %q lacks the vCPU line drawn at 2.00", height, row)
		}
	}
}

func TestAxisLayoutFollowsTheRangeNotThePoints(t *testing.T) {
	// A 25-hour range spans two dates, so its labels carry the date, even
	// when the points drawn fall within one (B8: chosen by the range).
	f := fakeWith(viewInst())
	f.LoadResult = loadOver(testNow.Add(-30*time.Minute), testNow)
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Relative(25 * time.Hour) })
	if l := xLabels(t, d.view()); !strings.Contains(l, "12/19 11:30") {
		t.Errorf("x-axis %q, want MM/DD hh:mm labels for a range across midnight", l)
	}
}

func TestCOpensOnTheWindowsNewestBarEvenWithoutData(t *testing.T) {
	// Decided: c opens on the newest bar, as the console's chart ends
	// at now, even when Performance Insights hasn't sent its last minutes
	// yet and that bar is padding; ←→ step from there to the data.
	f := fakeWith(viewInst())
	l := loadFromHalfway()
	for i := len(l.Total) - 3; i < len(l.Total); i++ {
		l.Total[i].Missing = true // the last 3 minutes not sent yet
	}
	f.LoadResult = l
	d := open(t, f)
	d.send(press("c"))
	r := legendLine(d)
	if !strings.Contains(r, "11:5") || !strings.Contains(r, "no data") {
		t.Errorf("readout after c %q, want the window's last bar, with no data", r)
	}
	d.send(press("right"))
	if after := legendLine(d); after != r {
		t.Errorf("→ after c moved the readout from %q to %q: c didn't open on the last bar", r, after)
	}
}
