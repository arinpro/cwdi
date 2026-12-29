package tui

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

// specFor is the drawn spec of the instance's widget titled title.
func specFor(t *testing.T, d *driver, title string) widgetSpec {
	t.Helper()
	for _, s := range d.m.widgetSpecs(d.m.widgets()) {
		if s.Title == title {
			return s
		}
	}
	t.Fatalf("no widget titled %q", title)
	return widgetSpec{}
}

// hasPoint reports whether any of s's series has a value to draw.
func hasPoint(s widgetSpec) bool {
	for _, se := range s.Series {
		for _, v := range se.Values {
			if !math.IsNaN(v) {
				return true
			}
		}
	}
	return false
}

// openTelemetryWith opens Telemetry on telemetryFake after set changes it.
func openTelemetryWith(t *testing.T, set func(*awstest.Fake)) (*driver, *awstest.Fake) {
	t.Helper()
	f := telemetryFake()
	set(f)
	d := open(t, f)
	d.resize(120, 40)
	d.togglePanel()
	return d, f
}

var (
	throttledPI = &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}
	throttledCW = &aws.Error{Kind: aws.KindThrottled, Op: "cloudwatch:GetMetricData"}
	deniedCW    = &aws.Error{Kind: aws.KindDenied, Op: "cloudwatch:GetMetricData", Action: "cloudwatch:GetMetricData"}
)

func TestNoDataInThisRange(t *testing.T) {
	d, _ := openTelemetry(t)
	if got := specFor(t, d, "Deadlocks").Note; got != noDataNote {
		t.Errorf("Deadlocks, with no points, says %q, want %q (T8)", got, noDataNote)
	}
	if got := specFor(t, d, "CPU Utilization").Note; got != "" {
		t.Errorf("CPU Utilization, with points, says %q, want no note", got)
	}
	if !strings.Contains(d.view(), noDataNote) {
		t.Errorf("view lacks %q:\n%s", noDataNote, d.view())
	}
}

func TestPerVolumeWidgetsSayListDenied(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CounterLists = map[string]aws.CounterList{"db-RES1": {ByTable: true, Denied: true}}
	})
	for _, title := range []string{"EBS IO read operations by volume", "EBS IO write operations by volume"} {
		if got := specFor(t, d, title).Note; got != "needs pi:ListAvailableResourceMetrics" {
			t.Errorf("%s says %q, want the list's permission (T9)", title, got)
		}
	}
	if got := specFor(t, d, "CPU Utilization").Note; got != "" {
		t.Errorf("CPU Utilization says %q, want it drawn: only the per-volume widgets need the list", got)
	}
}

func TestListThrottledNamesCause(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CounterLists = map[string]aws.CounterList{"db-RES1": {ByTable: true, Err: throttledPI}}
	})
	if got := specFor(t, d, "EBS IO read operations by volume").Note; got != throttled {
		t.Errorf("a per-volume widget says %q after a throttled list, want %q (T9, T20)", got, throttled)
	}
	if n := len(specFor(t, d, "EBS IO read operations by volume").Series); n != 0 {
		t.Errorf("a per-volume widget has %d series after a throttled list, want none this fetch (T9)", n)
	}
}

func TestCloudWatchDeniedReplacesItsSeriesOnly(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.Errs = map[string]error{"Metrics": deniedCW}
	})
	if got := specFor(t, d, "Free Memory").Note; got != cwDeniedNote {
		t.Errorf("Free Memory says %q, want %q (T16)", got, cwDeniedNote)
	}
	if s := specFor(t, d, "CPU Utilization"); s.Note != "" || !hasPoint(s) {
		t.Errorf("CPU Utilization = note %q, points %v; want Performance Insights' series drawn", s.Note, hasPoint(s))
	}
	// A widget mixing the sources draws its other series, and the denied
	// one's legend says why.
	mixed := []aws.Widget{{Title: "mixed", Unit: aws.UnitPercent, Series: []aws.SeriesSpec{
		{Source: aws.SourcePI, Name: "os.cpuUtilization.user", Stat: "avg"},
		{Source: aws.SourceCloudWatch, Name: "FreeableMemory", Stat: "Average"},
	}}}
	s := d.m.widgetSpecs(mixed)[0]
	if s.Note != "" || !hasPoint(s) || s.Series[1].Note != cwDeniedNote {
		t.Errorf("mixed widget = note %q, points %v, CloudWatch series note %q; want its PI series drawn and %q on the other",
			s.Note, hasPoint(s), s.Series[1].Note, cwDeniedNote)
	}
}

func TestRejectedBatchSaysNotAvailable(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CountersResult.Rejected = []int{18} // Deadlocks
	})
	if got := specFor(t, d, "Deadlocks").Note; got != rejectedNote {
		t.Errorf("a rejected widget says %q, want %q (T21)", got, rejectedNote)
	}
	if s := specFor(t, d, "CPU Utilization"); s.Note != "" || !hasPoint(s) {
		t.Errorf("CPU Utilization = note %q; want the other batches drawn", s.Note)
	}
}

func TestOneSourceFailsOtherDraws(t *testing.T) {
	for _, tc := range []struct {
		method          string
		err             error
		failed, drawing string
	}{
		{"Counters", throttledPI, "CPU Utilization", "Free Memory"},
		{"Metrics", throttledCW, "Free Memory", "CPU Utilization"},
	} {
		t.Run(tc.method, func(t *testing.T) {
			d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
				f.Errs = map[string]error{tc.method: tc.err}
			})
			if got := specFor(t, d, tc.failed).Note; got != throttled {
				t.Errorf("%s says %q with its source throttled on the first fetch, want %q (T20)", tc.failed, got, throttled)
			}
			if s := specFor(t, d, tc.drawing); s.Note != "" || !hasPoint(s) {
				t.Errorf("%s = note %q; want the other source drawn", tc.drawing, s.Note)
			}
		})
	}
}

func TestThrottledSourceKeepsDataMarkedStale(t *testing.T) {
	for _, tc := range []struct {
		method, widget, name string
		err                  error
	}{
		{"Metrics", "Free Memory", "CloudWatch", throttledCW},
		{"Counters", "CPU Utilization", "Performance Insights", throttledPI},
	} {
		t.Run(tc.method, func(t *testing.T) {
			d, f := openTelemetry(t)
			f.Errs = map[string]error{tc.method: tc.err}
			d.key("r")
			if s := specFor(t, d, tc.widget); s.Note != "" || !hasPoint(s) {
				t.Errorf("%s = note %q after a throttled refresh; want its last data kept (T20)", tc.widget, s.Note)
			}
			v := plain(d.view())
			if !strings.Contains(v, tc.name+": "+throttled) || !strings.Contains(v, "stale") {
				t.Errorf("view lacks %q marked stale:\n%s", tc.name+": "+throttled, v)
			}
		})
	}
}

func TestNoNoteWhileFetching(t *testing.T) {
	d, _ := openTelemetry(t)
	v := &d.m.view
	for _, tc := range []struct {
		state string
		set   func()
	}{
		{"Performance Insights fetching", func() { v.pi.id = 7 }},
		{"CloudWatch fetching", func() { v.cw.id = 7 }},
		{"no fetch asked yet", func() { v.telAsked = false }},
	} {
		v.pi.id, v.cw.id, v.telAsked = noFetch, noFetch, true
		tc.set()
		if got := specFor(t, d, "Deadlocks").Note; got != "" {
			t.Errorf("Deadlocks says %q with %s, want no note yet: its data may yet come", got, tc.state)
		}
	}
}

// piOffFake is telemetryFake's instance with Performance Insights off.
func piOffFake() *awstest.Fake {
	f := telemetryFake()
	i := viewInst()
	i.PIEnabled = false
	f.Pages = [][]aws.Instance{{i}}
	return f
}

// openPIOff opens the PI-off instance at 120×40, Telemetry not yet open.
func openPIOff(t *testing.T, change func(*Config)) (*driver, *awstest.Fake) {
	t.Helper()
	f := piOffFake()
	d := openConfig(t, f, change)
	d.resize(120, 40)
	return d, f
}

func TestPIOffOffersTelemetry(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	if v := plain(d.view()); !strings.Contains(v, "↑ tabs") || telemetryOn(d) {
		t.Fatalf("PI-off view, want ↑ to the tab rows offered and Telemetry not yet open (T17, T29):\n%s", v)
	}
	d.togglePanel()
	if v := d.view(); !telemetryOn(d) || !strings.Contains(v, piOffText) {
		t.Errorf("after tab on the top row, want Telemetry under the PI-off note:\n%s", v)
	}
	for _, offer := range []string{"r/a refresh/auto", "t range", "0s ago"} {
		if v := plain(d.view()); !strings.Contains(v, offer) {
			t.Errorf("PI-off Telemetry's key bar lacks %q:\n%s", offer, v)
		}
	}
	d.key("down")
	if d.m.view.widget != 3 {
		t.Errorf("↓ selected widget %d, want 3, a row down: Telemetry's arrows move between widgets", d.m.view.widget)
	}
	d.key("a")
	if v := plain(d.view()); !strings.Contains(v, "auto refresh every") {
		t.Errorf("a on PI-off Telemetry didn't turn auto refresh on:\n%s", v)
	}
	d.togglePanel()
	d.key("8")
	if !telemetryOn(d) {
		t.Error("8 didn't open Telemetry on a PI-off view")
	}
}

func TestPIOffTelemetryFetchesCloudWatchAndEvents(t *testing.T) {
	d, f := openPIOff(t, func(c *Config) { c.Refresh = time.Minute })
	before := calls(f)
	d.togglePanel()
	wantCalls(t, "m on a PI-off view", made(f, before), map[string]int{"Metrics": 1, "Events": 1})
	if d.m.view.nextAt.IsZero() {
		t.Error("no auto-refresh scheduled with --refresh, want Telemetry's ticks (T14)")
	}
	for _, tc := range []struct {
		event string
		do    func()
	}{
		{"r", func() { d.key("r") }},
		{"a range change", func() { d.run(d.m.applyRange(timerange.Relative(15 * time.Minute))); d.settleAll() }},
		{"a relative tick", func() { tickDue(d); d.settleAll() }},
	} {
		before := calls(f)
		tc.do()
		wantCalls(t, tc.event+" on PI-off Telemetry", made(f, before), map[string]int{"Metrics": 1, "Events": 1})
	}
	before = calls(f)
	d.togglePanel()
	d.togglePanel()
	wantCalls(t, "hiding and reopening up to date", made(f, before), map[string]int{})
	before = calls(f)
	d.togglePanel()
	tickDue(d)
	d.settleAll()
	d.key("r")
	wantCalls(t, "a tick and r with Telemetry hidden", made(f, before), map[string]int{})
	before = calls(f)
	d.togglePanel()
	wantCalls(t, "reopening after a hidden tick", made(f, before), map[string]int{"Metrics": 1, "Events": 1})
	// Each reopening starts a chain of ticks and voids the last: a tick
	// of an older chain makes no call.
	old := d.m.view.gen
	d.togglePanel()
	d.togglePanel()
	before = calls(f)
	d.send(refreshTickMsg{gen: old})
	d.settleAll()
	wantCalls(t, "a tick of a chain since replaced", made(f, before), map[string]int{})
}

func TestPIOffTelemetryRangePickerAndRefusal(t *testing.T) {
	d, f := openPIOff(t, func(*Config) {})
	d.togglePanel()
	d.key("t")
	if d.m.view.picker == nil || !strings.Contains(plain(d.view()), "Relative") {
		t.Fatalf("t on PI-off Telemetry, want the range picker drawn:\n%s", plain(d.view()))
	}
	d.key("esc")
	before := calls(f)
	// Wholly before the 7 days kept: refused before any call (B6).
	d.run(d.m.applyRange(timerange.Fixed(testNow.Add(-9*day), testNow.Add(-8*day))))
	d.settleAll()
	if v := d.view(); !strings.Contains(v, retentionMsg) {
		t.Errorf("view lacks the refused range's message:\n%s", v)
	}
	wantCalls(t, "a range past retention on PI-off Telemetry", made(f, before), map[string]int{})
}

func TestPIOffSeriesSayPIOff(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.togglePanel()
	for _, title := range []string{"CPU Utilization", "EBS IO read operations by volume"} {
		if got := specFor(t, d, title).Note; got != piOffNote {
			t.Errorf("%s says %q, want %q (T17)", title, got, piOffNote)
		}
	}
	if s := specFor(t, d, "Free Memory"); s.Note != "" || !hasPoint(s) {
		t.Errorf("Free Memory = note %q; want CloudWatch drawn with PI off", s.Note)
	}
}

func TestPIOffTelemetryKeysOff(t *testing.T) {
	d, f := openPIOff(t, func(*Config) {})
	d.togglePanel()
	before, view := calls(f), d.view()
	for _, k := range []string{"w", "W", "1", "2", "space", "s", "/", "+", "y", "g", "G"} {
		d.key(k)
		if v := d.view(); v != view {
			t.Errorf("%s changed the PI-off Telemetry view, want it to do nothing:\n%s", k, v)
			view = v
		}
	}
	wantCalls(t, "chart and table keys on PI-off Telemetry", made(f, before), map[string]int{})
	// No chart, no cursor: ←→ only move between widgets (T4), and c
	// isn't offered.
	d.key("right")
	if v := d.m.view; v.widget != 1 || v.cursorOn {
		t.Errorf("right on PI-off Telemetry: widget %d, cursor %v; want widget 1, no cursor", v.widget, v.cursorOn)
	}
	d.key("c")
	if d.m.view.cursorOn {
		t.Errorf("c on PI-off Telemetry showed a cursor on no chart")
	}
	wantCalls(t, "←→ and c on PI-off Telemetry", made(f, before), map[string]int{})
	d.stepTab("right")
	if !d.m.view.onEvents {
		t.Errorf("→ on PI-off Telemetry's sub row, want its Events tab (T1, T17)")
	}
	wantCalls(t, "→ on PI-off Telemetry's sub row", made(f, before), map[string]int{})
}

func TestPIOffBackToNote(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.togglePanel()
	d.key("esc")
	if v := d.view(); telemetryOn(d) || !strings.Contains(v, piOffText) {
		t.Fatalf("esc from PI-off Telemetry, want the note alone:\n%s", v)
	}
	d.key("esc")
	if d.m.screen != screenList {
		t.Errorf("second esc left screen %v, want the list", d.m.screen)
	}
}

// TestMetricValuesNeverInErrorsOrNotices is T28's unit half for metrics,
// as AC20's is for SQL: cwdi has no logger and writes no file, so the
// text it makes besides the plot (notes, status lines, the notice and
// the key bar's failure) must never hold a metric's value, whichever
// source fails.
func TestMetricValuesNeverInErrorsOrNotices(t *testing.T) {
	const value = 7713.5 // in the widgets' data, drawn on their axes; nowhere else
	for _, method := range []string{"Metrics", "Counters"} {
		t.Run(method, func(t *testing.T) {
			d, f := openTelemetryWith(t, func(f *awstest.Fake) {
				f.CountersResult.Series["os.cpuUtilization.user.avg"] = pts(value, value)
				f.MetricsResult.Series[0].Points[0].Value = value
			})
			if !slices.Contains(specFor(t, d, "CPU Utilization").Series[4].Values, value) ||
				!slices.Contains(specFor(t, d, "Free Memory").Series[0].Values, value) {
				t.Fatal("the sentinel isn't in the widgets' data, so the test can't see it leak")
			}
			f.Errs = map[string]error{method: throttledPI}
			if method == "Metrics" {
				f.Errs[method] = throttledCW
			}
			d.key("r")
			v := &d.m.view
			texts := []string{d.m.flash.text, errorText(v.cw.err), errorText(v.pi.err), d.m.freshness(false, ago)}
			for _, s := range d.m.widgetSpecs(d.m.widgets()) {
				texts = append(texts, s.Note)
				for _, se := range s.Series {
					texts = append(texts, se.Note)
				}
			}
			for _, l := range strings.Split(plain(d.view()), "\n") {
				if strings.Contains(l, "stale") {
					texts = append(texts, l)
				}
			}
			for _, s := range texts {
				if strings.Contains(s, "7713") || strings.Contains(s, "7.71k") || strings.Contains(s, "7.53KB") {
					t.Errorf("%q holds a metric value (T28)", s)
				}
			}
		})
	}
}

func TestRejectedBatchKeepsSeriesThatAnswered(t *testing.T) {
	// A widget split over two batches, only one refused: the series the
	// other batch answered still draw (T21 names the refused batch's).
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CountersResult.Rejected = []int{0} // CPU Utilization
	})
	s := specFor(t, d, "CPU Utilization")
	for _, se := range s.Series {
		answered := se.Label == "os.cpuUtilization.user"
		switch {
		case answered && (se.Note != "" || !slices.ContainsFunc(se.Values, func(v float64) bool { return !math.IsNaN(v) })):
			t.Errorf("%s = note %q; want the series AWS answered drawn", se.Label, se.Note)
		case !answered && se.Note != rejectedNote:
			t.Errorf("%s says %q, want %q", se.Label, se.Note, rejectedNote)
		}
	}
	if s.Note != "" {
		t.Errorf("widget note %q, want none: one series draws", s.Note)
	}
}

func TestCloudWatchDeniedOnRefreshClaimsNoStaleData(t *testing.T) {
	d, f := openTelemetry(t)
	f.Errs = map[string]error{"Metrics": deniedCW}
	d.key("r")
	if got := specFor(t, d, "Free Memory").Note; got != cwDeniedNote {
		t.Errorf("Free Memory says %q after a denied refresh, want %q (T16)", got, cwDeniedNote)
	}
	if v := plain(d.view()); strings.Contains(v, "CloudWatch: ") {
		t.Errorf("view says CloudWatch's data is kept while its widgets show the denial:\n%s", v)
	}
}

func TestRejectedBatchKeepsIdleAnsweredSeries(t *testing.T) {
	// A series the answered batch returned with no points (idle all
	// window) is answered, not rejected: it draws nothing, unnamed.
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) {
		f.CountersResult.Rejected = []int{0} // CPU Utilization
		f.CountersResult.Series["os.cpuUtilization.nice.avg"] = []aws.Point{{Time: testNow.Add(-time.Minute), Missing: true}}
	})
	for _, se := range specFor(t, d, "CPU Utilization").Series {
		if se.Label == "os.cpuUtilization.nice" && se.Note != "" {
			t.Errorf("an idle series AWS answered says %q, want no note (T21 names only the refused batch's)", se.Note)
		}
	}
}

func TestCloudWatchDeniedKeyBarClaimsNoKeptData(t *testing.T) {
	d, f := openPIOff(t, func(*Config) {})
	d.togglePanel()
	f.Errs = map[string]error{"Metrics": deniedCW}
	d.key("r")
	if bar := line(d.view(), "quit"); strings.Contains(plain(bar), "old") {
		t.Errorf("key bar %q claims CloudWatch's data is kept, but its widgets show the denial (T16)", plain(bar))
	}
}
