package tui

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

// telemetryFake is fakeWith's instance with a CloudWatch and a counter
// answer for Telemetry to draw.
func telemetryFake() *awstest.Fake {
	f := fakeWith(viewInst())
	// CloudWatch at 5 minutes, coarser than the chart's period: its last
	// point covers the axis's last 5 minutes.
	f.MetricsResult = aws.Metrics{Period: 5 * time.Minute, Series: []aws.CWSeries{
		{Metric: aws.CWMetric{Name: "FreeableMemory", Stat: "Average"}, Points: []aws.Point{
			{Time: testNow.Add(-10 * time.Minute), Value: 2e9}, {Time: testNow.Add(-5 * time.Minute), Value: 3e9},
		}},
	}}
	f.CountersResult = aws.Counters{Series: map[string][]aws.Point{
		"os.cpuUtilization.user.avg": pts(10, 20, 30),
	}}
	return f
}

// openTelemetry opens the instance at 120×40 with Telemetry on screen.
func openTelemetry(t *testing.T) (*driver, *awstest.Fake) {
	t.Helper()
	f := telemetryFake()
	d := open(t, f)
	d.resize(120, 40)
	d.key("m")
	return d, f
}

// calls are the fake's counts of the methods T27 counts.
func calls(f *awstest.Fake) map[string]int {
	out := map[string]int{}
	for _, m := range []string{"Load", "Top", "Statements", "Dimensions", "Metrics", "CounterList", "Counters", "Events"} {
		out[m] = f.Calls(m)
	}
	return out
}

// made is the calls since before: each method's count that changed.
func made(f *awstest.Fake, before map[string]int) map[string]int {
	out := map[string]int{}
	for m, n := range calls(f) {
		if n != before[m] {
			out[m] = n - before[m]
		}
	}
	return out
}

func wantCalls(t *testing.T, event string, got, want map[string]int) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s made %v, want %v (T27)", event, got, want)
		return
	}
	for m, n := range want {
		if got[m] != n {
			t.Errorf("%s made %v, want %v (T27)", event, got, want)
			return
		}
	}
}

// telemetryOn reports whether the view shows Telemetry's box.
func telemetryOn(d *driver) bool { return strings.Contains(d.view(), "Metrics (19)") }

func TestMOpensTelemetryAndBack(t *testing.T) {
	d, _ := openTelemetry(t)
	if v := d.view(); !telemetryOn(d) || strings.Contains(v, "load in AAS") {
		t.Fatalf("after m, want Telemetry's Metrics (19) in place of Load analysis:\n%s", v)
	}
	if !chartDrawn(d.view()) {
		t.Errorf("the load chart left with Load analysis, want it kept (T1)")
	}
	d.key("m")
	if v := d.view(); telemetryOn(d) || !strings.Contains(v, "load in AAS") {
		t.Errorf("after m again, want Load analysis back:\n%s", v)
	}
}

func Test8OpensMetricsFromLoadAnalysis(t *testing.T) {
	f := telemetryFake()
	d := open(t, f)
	d.resize(120, 40)
	d.key("8")
	if !telemetryOn(d) {
		t.Errorf("8 from Load analysis didn't open Metrics (T1)")
	}
	before := calls(f)
	d.key("8")
	d.key("9")
	if !telemetryOn(d) {
		t.Errorf("8 or 9 within Metrics left it")
	}
	wantCalls(t, "8 and 9 within Telemetry", made(f, before), map[string]int{})
}

func Test9OpensEventsFromLoadAnalysis(t *testing.T) {
	f := telemetryFake()
	d := open(t, f)
	d.resize(120, 40)
	before := calls(f)
	d.key("9")
	if !telemetryOn(d) || !d.m.view.onEvents {
		t.Fatalf("9 from Load analysis didn't open Events (T1):\n%s", plain(d.view()))
	}
	wantCalls(t, "9, the first time", made(f, before), map[string]int{"Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
}

func TestTabCyclesTelemetrysTabsWithoutCalls(t *testing.T) {
	d, f := openTelemetry(t)
	before := calls(f)
	for _, step := range []struct {
		key    string
		events bool
	}{{"tab", true}, {"tab", false}, {"shift+tab", true}, {"8", false}, {"9", true}} {
		d.key(step.key)
		if !telemetryOn(d) || d.m.view.onEvents != step.events {
			t.Fatalf("after %s, Events open = %v, want %v (T1)", step.key, d.m.view.onEvents, step.events)
		}
	}
	wantCalls(t, "tab, shift+tab, 8 and 9 within Telemetry", made(f, before), map[string]int{})
}

func TestNumberFromTelemetryReturnsToThatTab(t *testing.T) {
	d, f := openTabs(t, aws.GroupUsers)
	f.MetricsResult = telemetryFake().MetricsResult
	d.key("m")
	before := calls(f)
	d.key("1") // the open tab: back as m
	if telemetryOn(d) || d.m.view.tab != aws.GroupSQL {
		t.Fatalf("1 from Telemetry, want Load analysis at SQL")
	}
	wantCalls(t, "1 to the open tab, up to date", made(f, before), map[string]int{})
	d.key("m")
	before = calls(f)
	d.key("4") // users
	if telemetryOn(d) || d.m.view.tab != aws.GroupUsers {
		t.Fatalf("4 from Telemetry, want Load analysis at users; tab %v", d.m.view.tab)
	}
	wantCalls(t, "4 to another tab", made(f, before), map[string]int{"Top": 1})
}

func TestHiddenTabNumberDoesNothingInTelemetry(t *testing.T) {
	d, f := openTabs(t) // SQL and waits only
	d.key("m")
	before := calls(f)
	d.key("4")
	if !d.m.view.telemetry {
		t.Errorf("4, a hidden tab's number, left Telemetry; want nothing (D5)")
	}
	wantCalls(t, "a hidden tab's number", made(f, before), map[string]int{})
}

func TestTableKeysDoNothingInTelemetry(t *testing.T) {
	d, f := openTelemetry(t)
	before, sort := calls(f), d.m.sort()
	for _, k := range []string{"/", "s", "S", "space", "+", "-", "g", "G", "enter", "tab", "shift+tab", "y"} {
		d.key(k)
		v := d.m.view
		if !v.telemetry || v.filtering || v.scope != nil || v.open != nil || d.m.screen != screenInstance || d.m.sort() != sort {
			t.Errorf("%s in Telemetry changed the view, want nothing (T1)", k)
		}
	}
	wantCalls(t, "the table's keys", made(f, before), map[string]int{})
}

func TestWaitKeysStillActOnChart(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("w")
	if d.m.view.only == "" {
		t.Errorf("w in Telemetry, want the chart showing one wait (T1)")
	}
}

func TestEscOrderInTelemetry(t *testing.T) {
	d := open(t, telemetryFake())
	d.resize(120, 40)
	d.send(press("/"))
	d.typeText("SEL")
	d.send(press("enter"))
	d.key("m")
	d.key("c")
	d.key("esc")
	if v := d.m.view; v.cursorOn || !v.telemetry {
		t.Fatalf("first esc, want the cursor hidden and Telemetry kept; cursor %v, telemetry %v", v.cursorOn, v.telemetry)
	}
	d.key("esc")
	if v := d.m.view; v.telemetry || v.filter != "SEL" || d.m.screen != screenInstance {
		t.Errorf("second esc, want Load analysis with its filter SEL; telemetry %v, filter %q", v.telemetry, v.filter)
	}
}

func TestEscOffersBackInTelemetry(t *testing.T) {
	d := open(t, telemetryFake())
	d.resize(224, 40)
	d.send(press("/"))
	d.typeText("SEL")
	d.send(press("enter"))
	d.key("m")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc back") {
		t.Errorf("key bar %q in Telemetry with a filter kept, want esc back: esc doesn't clear it there", bar)
	}
}

func TestUpDownMoveWidgetARow(t *testing.T) {
	d, _ := openTelemetry(t) // 120 columns: 3 across
	d.key("up")
	if w := d.m.view.widget; w != 0 || d.m.view.focus != focusSub {
		t.Errorf("up on the first row, widget %d focus %v, want 0, focus on the sub row (T29)", w, d.m.view.focus)
	}
	d.key("down")
	d.key("right")
	d.key("down")
	d.key("j")
	if w := d.m.view.widget; w != 7 {
		t.Errorf("right, then down twice, widget %d, want 7: the same column two rows down (T4)", w)
	}
	d.key("k")
	if w := d.m.view.widget; w != 4 {
		t.Errorf("then up, widget %d, want 4", w)
	}
	for range 30 {
		d.key("down")
	}
	// 19 widgets: the last row holds only widget 18, in the first
	// column, so down from column 1 lands on it.
	if w := d.m.view.widget; w != 18 {
		t.Errorf("down past the last row, widget %d, want 18", w)
	}
	d.key("up")
	if w := d.m.view.widget; w != 15 {
		t.Errorf("up from the last widget, widget %d, want 15", w)
	}
}

func TestLeftRightMoveWidgetInReadingOrder(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("left")
	if w := d.m.view.widget; w != 0 {
		t.Errorf("left on the first widget, widget %d, want 0", w)
	}
	d.key("right")
	d.key("right")
	d.key("right")
	if w := d.m.view.widget; w != 3 {
		t.Errorf("right three times, widget %d, want 3: across the row's end (T4)", w)
	}
	d.key("left")
	if w := d.m.view.widget; w != 2 {
		t.Errorf("then left, widget %d, want 2", w)
	}
	for range 30 {
		d.key("right")
	}
	if w := d.m.view.widget; w != 18 {
		t.Errorf("right past the last, widget %d, want 18", w)
	}
	d.resize(224, 40) // room for every key in the bar
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑↓←→ move") || !strings.Contains(bar, "c cursor") {
		t.Errorf("grid's key bar %q lacks ↑↓←→ move and c cursor", bar)
	}
}

func TestAnotherInstanceOpensOnLoadAnalysis(t *testing.T) {
	f := telemetryFake()
	second := viewInst()
	second.ID, second.ResourceID = "db-2", "db-RES2"
	f.Pages = [][]aws.Instance{{viewInst(), second}}
	d := open(t, f)
	d.key("m")
	d.key("down")
	before := calls(f)
	openSecond(d)
	if v := d.m.view; v.telemetry || v.widget != 0 {
		t.Errorf("another instance opened with telemetry %v, widget %d; want Load analysis", v.telemetry, v.widget)
	}
	if n := made(f, before)["Metrics"]; n != 0 {
		t.Errorf("another instance made %d Metrics calls, want none (T27)", n)
	}
}

func TestKeyBarOffersTelemetryKeys(t *testing.T) {
	d := open(t, telemetryFake())
	d.resize(224, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "m telemetry") {
		t.Errorf("Load analysis key bar %q, want m telemetry", bar)
	}
	d.key("m")
	bar := plain(lastLine(d.view()))
	if !strings.Contains(bar, "m load analysis") {
		t.Errorf("Telemetry key bar %q, want m load analysis", bar)
	}
	for _, gone := range []string{"/ filter", "s/S sort", "space scope"} {
		if strings.Contains(bar, gone) {
			t.Errorf("Telemetry key bar %q offers %q, which does nothing there", bar, gone)
		}
	}
	// enter opens a widget full size (T6); tab cycles Metrics and Events (T1).
	for _, kept := range []string{"↑↓←→ move", "c cursor", "w/W wait", "enter open", "tab tabs"} {
		if !strings.Contains(bar, kept) {
			t.Errorf("Telemetry key bar %q lacks %q", bar, kept)
		}
	}
}

func TestNarrowKeyBarDropsMAfterScope(t *testing.T) {
	d, _ := openSlices(t, aws.GroupUsers)
	for w := 224; w > 150; w-- {
		d.resize(w, 40)
		bar := plain(lastLine(d.view()))
		if strings.Contains(bar, "m telemetry") {
			continue
		}
		if strings.Contains(bar, "space scope") || !strings.Contains(bar, "tab tabs") {
			t.Errorf("at %d columns the bar %q lost m before space, or with tab (ADR 0020)", w, bar)
		}
		return
	}
	t.Errorf("m telemetry never dropped")
}

func TestHelpNamesTelemetryKeys(t *testing.T) {
	d := open(t, telemetryFake())
	d.key("?")
	if v := plain(d.view()); !regexp.MustCompile(`m +telemetry`).MatchString(v) || !regexp.MustCompile(`8/9 +metrics/events`).MatchString(v) {
		t.Errorf("? help, want m, and 8 and 9 (ADR 0020):\n%s", v)
	}
}

func TestNoTelemetryCallUntilOpened(t *testing.T) {
	f := telemetryFake()
	d := open(t, f)
	d.key("r")
	d.key("left")
	d.key("2")
	for _, m := range []string{"Metrics", "CounterList", "Counters", "Events"} {
		if n := f.Calls(m); n != 0 {
			t.Errorf("%d %s calls before Telemetry opened, want none (T2)", n, m)
		}
	}
}

func TestFirstOpenOfTelemetryCalls(t *testing.T) {
	f := telemetryFake()
	d := open(t, f)
	before := calls(f)
	d.key("m")
	wantCalls(t, "the first m", made(f, before), map[string]int{"Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
	q := f.LastMetricsQuery()
	if q.InstanceID != "db-1" || !q.Start.Equal(d.m.view.asked.Start) || !q.End.Equal(d.m.view.asked.End) {
		t.Errorf("Metrics query %+v, want db-1 over the chart's range %+v", q, d.m.view.asked)
	}
	want := []aws.CWMetric{
		{Name: "FreeableMemory", Stat: "Average"}, {Name: "ReadLatency", Stat: "Average"}, {Name: "WriteLatency", Stat: "Average"},
		{Name: "ReadIOPS", Stat: "Average"}, {Name: "WriteIOPS", Stat: "Average"},
		{Name: "ReadThroughput", Stat: "Average"}, {Name: "WriteThroughput", Stat: "Average"}, {Name: "FreeStorageSpace", Stat: "Minimum"},
	}
	if !slices.Equal(q.Metrics, want) {
		t.Errorf("Metrics asked for %v, want every CloudWatch series of the table: %v (T13)", q.Metrics, want)
	}
	if c := f.LastCountersQuery(); c.ResourceID != "db-RES1" || !c.Start.Equal(q.Start) || c.Period != d.m.view.asked.Period {
		t.Errorf("Counters query %+v, want db-RES1 over the chart's range and period", c)
	}
}

func TestReopenUpToDateMakesNoCalls(t *testing.T) {
	d, f := openTelemetry(t)
	before := calls(f)
	d.key("m")
	wantCalls(t, "back, up to date", made(f, before), map[string]int{})
	d.key("8")
	wantCalls(t, "8 to Telemetry, up to date", made(f, before), map[string]int{})
}

func TestRefreshOnTelemetryLeavesTopForLater(t *testing.T) {
	d, f := openTelemetry(t)
	before := calls(f)
	d.key("r")
	wantCalls(t, "r on Telemetry", made(f, before), map[string]int{"Load": 1, "Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
	before = calls(f)
	d.key("m")
	wantCalls(t, "back, out of date", made(f, before), map[string]int{"Top": 1})
	before = calls(f)
	d.key("m")
	wantCalls(t, "m again, up to date", made(f, before), map[string]int{})
}

func TestRefreshHiddenMarksTelemetryOutOfDate(t *testing.T) {
	d, f := openTelemetry(t)
	d.key("m")
	before := calls(f)
	d.key("r")
	wantCalls(t, "r on Load analysis", made(f, before), map[string]int{"Load": 1, "Top": 1})
	before = calls(f)
	d.key("m")
	wantCalls(t, "m, out of date", made(f, before), map[string]int{"Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
}

func TestBackOutOfDateRefetchesAnExpandedDigest(t *testing.T) {
	d, f := openDigests(t)
	d.key("+")
	if d.m.view.open == nil {
		t.Fatal("+ didn't expand the digest")
	}
	d.key("m")
	d.key("r")
	before := calls(f)
	d.key("m")
	wantCalls(t, "back, out of date, a digest expanded", made(f, before), map[string]int{"Top": 1, "Statements": 1})
}

func TestNumberToAnotherTabAfterRefreshMakesOneCall(t *testing.T) {
	d, f := openTabs(t, aws.GroupUsers)
	d.key("m")
	d.key("r")
	before := calls(f)
	d.key("4")
	wantCalls(t, "4 after r on Telemetry", made(f, before), map[string]int{"Top": 1})
	before = calls(f)
	d.key("m")
	d.key("m")
	wantCalls(t, "m twice after the tab change", made(f, before), map[string]int{})
}

func TestRangeChangeOnTelemetry(t *testing.T) {
	d, f := openTelemetry(t)
	before := calls(f)
	d.run(d.m.applyRange(timerange.Relative(15 * time.Minute)))
	d.settleAll()
	wantCalls(t, "a range change on Telemetry", made(f, before), map[string]int{"Load": 1, "Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
	if q := f.LastMetricsQuery(); q.End.Sub(q.Start) != 15*time.Minute {
		t.Errorf("Metrics over %v, want the new range", q.End.Sub(q.Start))
	}
}

func TestAutoTickOnTelemetry(t *testing.T) {
	f := telemetryFake()
	d := openConfig(t, f, func(c *Config) { c.Refresh = time.Minute })
	d.key("m")
	before := calls(f)
	tickDue(d)
	d.settleAll()
	wantCalls(t, "a tick on Telemetry", made(f, before), map[string]int{"Load": 1, "Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
}

func TestAutoTickOnAbsoluteRangeMakesNoTelemetryCall(t *testing.T) {
	f := telemetryFake()
	d := openConfig(t, f, func(c *Config) {
		c.Range = timerange.Fixed(testNow.Add(-2*time.Hour), testNow.Add(-time.Hour))
		c.Refresh = time.Minute
	})
	d.key("m")
	before := calls(f)
	tickDue(d)
	wantCalls(t, "a tick on an absolute range", made(f, before), map[string]int{})
}

func TestCursorMoveMakesNoTelemetryCall(t *testing.T) {
	d, f := openTelemetry(t)
	before := calls(f)
	d.key("left")
	d.key("left")
	d.key("down")
	d.key("esc")
	wantCalls(t, "cursor moves", made(f, before), map[string]int{})
}

func TestGridWidgetsPerRow(t *testing.T) {
	for _, tc := range []struct{ width, across int }{{80, 2}, {120, 3}, {160, 4}, {200, 5}} {
		d, _ := openTelemetry(t)
		d.resize(tc.width, 40)
		titles := []string{"CPU Utilization", "Free Memory", "IO latency", "EBS I/O operations", "EBS IO read operations"}
		l := line(plain(d.view()), "CPU Utilization")
		for k, title := range titles {
			if got, want := strings.Contains(l, title), k < tc.across; got != want {
				t.Errorf("%d columns: first row %q holds %q %v, want %d across (T4)", tc.width, l, title, got, tc.across)
			}
		}
	}
}

func TestGridInTableOrder(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 60)
	v := plain(d.view())
	last := -1
	for _, w := range aws.WidgetsFor("postgres")[:4] { // the rows 80×60 shows
		at := strings.Index(v, w.Title)
		if at < last {
			t.Errorf("%q drawn before the widget it follows (T3)", w.Title)
		}
		last = at
	}
}

func TestGridUsesExpandedVolumes(t *testing.T) {
	f := telemetryFake()
	f.CounterLists = map[string]aws.CounterList{"db-RES1": {Names: map[string]bool{
		"os.diskIO.nvme1n1.readIOsPS": true, "os.diskIO.nvme1n1.writeIOsPS": true,
	}}}
	f.CountersResult.Series["os.diskIO.nvme1n1.readIOsPS.avg"] = pts(5, 6, 7)
	d := open(t, f)
	d.resize(120, 40)
	d.key("m")
	var got []string
	for _, w := range f.LastCountersQuery().Widgets {
		for _, s := range w.Series {
			got = append(got, s.Name)
		}
	}
	if !slices.Contains(got, "os.diskIO.nvme1n1.readIOsPS") || slices.ContainsFunc(got, func(n string) bool { return strings.Contains(n, "<") }) {
		t.Errorf("Counters asked for %v, want the listed volume in place of the pattern (T9)", got)
	}
	specs := d.m.widgetSpecs(d.m.widgets())
	if s := specs[4].Series; len(s) != 1 || s[0].Label != "nvme1n1" || s[0].Values[len(s[0].Values)-1] != 7 {
		t.Errorf("by-volume widget series %+v, want nvme1n1's points, labelled by its volume", s)
	}
}

func TestCursorSameColumnInEveryWidget(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("c")
	d.key("left")
	at := d.m.view.cursorAt // the load chart's cursor bar
	b := d.m.view.metrics.bounds
	for _, s := range d.m.widgetSpecs(d.m.widgets()) {
		// The widget's cursor point covers the chart's cursor time.
		from := s.Start.Add(time.Duration(s.Cursor) * b.Period)
		if s.Cursor < 0 || s.Cursor >= s.Points || at.Before(from) || !at.Before(from.Add(b.Period)) {
			t.Errorf("%s: cursor at point %d of %d, from %v; want the point holding the chart's cursor, %v (T5)",
				s.Title, s.Cursor, s.Points, from, at)
		}
	}
}

func TestCloudWatchPointsOnTheChartAxis(t *testing.T) {
	start := testNow.Add(-5 * time.Minute)
	b := timerange.Bounds{Start: start, End: testNow, Period: 30 * time.Second}
	points := []aws.Point{{Time: start, Value: 1}, {Time: start.Add(time.Minute), Missing: true}, {Time: start.Add(2 * time.Minute), Value: 3}}
	got := onAxis(points, b, time.Minute)
	if len(got) != 10 {
		t.Fatalf("onAxis gave %d points, want the axis's 10", len(got))
	}
	want := []float64{1, 1, nan, nan, 3, 3, nan, nan, nan, nan}
	for i := range want {
		if math.IsNaN(want[i]) != math.IsNaN(got[i]) || !math.IsNaN(want[i]) && got[i] != want[i] {
			t.Errorf("onAxis = %v, want %v: each CloudWatch minute over the two periods it covers, a gap NaN (T5)", got, want)
			break
		}
	}
	mid := []aws.Point{{Time: start.Add(45 * time.Second), Value: 5}}
	if got := onAxis(mid, b, time.Minute); !math.IsNaN(got[1]) || got[2] != 5 || got[3] != 5 || !math.IsNaN(got[4]) {
		t.Errorf("onAxis of a minute from 45 s = %v, want it on the points starting at 60 s and 90 s, not the one at 30 s", got)
	}
	late := []aws.Point{{Time: start.Add(90 * time.Second), Value: 4}}
	if got := onAxis(late, b, 30*time.Second); !math.IsNaN(got[2]) || got[3] != 4 || !math.IsNaN(got[4]) {
		t.Errorf("onAxis of a point 90 s in at the axis's period = %v, want it at point 3 alone, by its time", got)
	}
}

func TestGridScrollsToSelection(t *testing.T) {
	d, _ := openTelemetry(t)
	if !strings.Contains(d.view(), "CPU Utilization") {
		t.Fatal("first row not drawn")
	}
	for range 12 {
		d.key("right")
	}
	v := plain(d.view())
	if !strings.Contains(v, "Sessions") || strings.Contains(v, "CPU Utilization") {
		t.Errorf("selection on widget 12, want its row in view and the first scrolled off:\n%s", v)
	}
}

func TestSelectedWidgetTitleInAccent(t *testing.T) {
	d, _ := openTelemetry(t)
	if !strings.Contains(d.view(), d.m.st.accent.Render("CPU Utilization")) {
		t.Errorf("the selected widget's title isn't in the accent")
	}
	d.key("right")
	v := d.view()
	if strings.Contains(v, d.m.st.accent.Render("CPU Utilization")) || !strings.Contains(v, d.m.st.accent.Render("Free Memory")) {
		t.Errorf("after right, want Free Memory's title in the accent and CPU's not")
	}
}

func TestGridDrawsBothSources(t *testing.T) {
	d, _ := openTelemetry(t)
	specs := d.m.widgetSpecs(d.m.widgets())
	cpu, mem := specs[0], specs[1]
	if mem.Title != "Free Memory" || !mem.CloudWatch || mem.Series[0].Values[len(mem.Series[0].Values)-1] != 3e9 {
		t.Errorf("Free Memory %+v, want CloudWatch's last point at the axis's end", mem)
	}
	k := slices.IndexFunc(cpu.Series, func(s widgetSeries) bool { return s.Label == "os.cpuUtilization.user" })
	if cpu.CloudWatch || k < 0 || cpu.Series[k].Values[len(cpu.Series[k].Values)-1] != 30 {
		t.Errorf("CPU Utilization %+v, want Performance Insights' user series", cpu)
	}
}

// heldTelemetry opens the instance, then holds every later call, and
// opens Telemetry: its two fetches stay in flight until release runs.
func heldTelemetry(t *testing.T) (d *driver, f *awstest.Fake, release func()) {
	t.Helper()
	f = telemetryFake()
	d = open(t, f)
	f.Block = make(chan struct{})
	release = sync.OnceFunc(func() { close(f.Block) })
	t.Cleanup(release)
	d.send(press("m"))
	waitFor(t, func() bool { return f.Calls("Metrics") == 1 && f.Calls("CounterList") == 1 })
	return d, f, release
}

func TestNewerTelemetryFetchDropsTheOlder(t *testing.T) {
	d, f, release := heldTelemetry(t)
	d.send(press("r"))
	// The cancelled fetches answer with their context's error: dropped.
	waitFor(t, func() bool { return f.Cancelled() >= 2 })
	d.quiet()
	if v := d.m.view; v.cw.id == noFetch || v.cw.err != nil || v.pi.id == noFetch || v.pi.err != nil {
		t.Errorf("after r, the cancelled fetches settled Telemetry: cw id %d err %v, pi id %d err %v; want the new ones in flight",
			v.cw.id, v.cw.err, v.pi.id, v.pi.err)
	}
	release()
	d.settleAll()
	if v := d.m.view; !v.cw.have || !v.pi.have {
		t.Errorf("the newer fetch's answers weren't kept")
	}
}

func TestLeavingTheViewCancelsTelemetryCalls(t *testing.T) {
	d, _, _ := heldTelemetry(t)
	d.send(press("esc")) // back to Load analysis: Telemetry's fetch goes on
	d.send(press("esc")) // the list: every call of the view ends (AC17)
	if d.m.screen != screenList || len(d.m.fetches) != 0 {
		t.Errorf("left the view on screen %v with %d calls in flight, want none (AC17)", d.m.screen, len(d.m.fetches))
	}
}

func TestTickWhileTelemetryFetchesOnlyTicks(t *testing.T) {
	// Each of Telemetry's fetches alone keeps the tick from refetching.
	for _, held := range []string{"Metrics", "Counters"} {
		f := telemetryFake()
		d := openConfig(t, f, func(c *Config) { c.Refresh = time.Minute })
		f.Block, f.BlockOnly = make(chan struct{}), map[string]bool{held: true}
		d.send(press("m"))
		waitFor(t, func() bool { return f.Calls(held) == 1 })
		d.quiet() // the other fetch answers
		loads := f.Calls("Load")
		d.send(refreshTickMsg{gen: d.m.view.gen})
		d.quiet() // the commands it returned run
		if n := f.Calls("Load") - loads; n != 0 {
			t.Errorf("a tick while %s is held made %d Load calls, want only the tick", held, n)
		}
		close(f.Block)
	}
}

func TestRangeChangeDropsTheOldRangesMetrics(t *testing.T) {
	d, f := openTelemetry(t)
	f.Block = make(chan struct{})
	defer close(f.Block)
	d.run(d.m.applyRange(timerange.Relative(15 * time.Minute)))
	if v := d.m.view; v.cw.have || v.pi.have {
		t.Errorf("after a range change, the old range's metrics are still drawn: cw %v, pi %v (F12)", v.cw.have, v.pi.have)
	}
}

func TestSliceInTelemetryLeavesTopForLater(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("m")
	before := calls(f)
	d.key("b")
	wantCalls(t, "b on Telemetry", made(f, before), map[string]int{"Load": 1})
	before = calls(f)
	d.key("m")
	wantCalls(t, "back after b", made(f, before), map[string]int{"Top": 1})
}

func TestShortTerminalKeepsWidgetAxisAndLegend(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24)
	v := plain(d.view())
	_, box, ok := strings.Cut(v, "Metrics (19)")
	if !ok {
		t.Fatalf("80×24, no Telemetry box:\n%s", v)
	}
	if !strings.Contains(box, "┬") || !strings.Contains(box, "■ ") {
		t.Errorf("80×24 Telemetry, want each widget's axis and legend in the box:\n%s", v)
	}
}

func TestFreshnessDatesWhatTelemetryShows(t *testing.T) {
	d, _ := openTelemetry(t)
	d.clockAt(20 * time.Second)
	d.key("r") // the chart and Telemetry now; the hidden table stays 20s old
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "● 0s ago") {
		t.Errorf("key bar %q after r on Telemetry, want ● 0s ago: the hidden table's age isn't on screen", bar)
	}
	d.clockAt(50 * time.Second)
	d.key("m") // back: the table catches up, so the oldest is the chart's
	d.send(clockMsg{})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "● 30s ago") {
		t.Errorf("key bar %q back on Load analysis, want ● 30s ago", bar)
	}
}

func TestWidgetAxisOnThePeriodBoundaries(t *testing.T) {
	// AWS puts points on period boundaries; a clock 7s past one leaves
	// the range's start off them.
	f := telemetryFake()
	newest := testNow // the bucket holding the range's end
	f.CountersResult.Series["os.cpuUtilization.user.avg"] = append(pts(10, 20), aws.Point{Time: newest, Value: 42})
	d := openConfig(t, f, func(c *Config) { c.Now = func() time.Time { return testNow.Add(7 * time.Second) } })
	d.resize(120, 40)
	d.key("m")
	d.key("c") // the chart's cursor on its newest bar
	cpu := d.m.widgetSpecs(d.m.widgets())[0]
	k := slices.IndexFunc(cpu.Series, func(s widgetSeries) bool { return s.Label == "os.cpuUtilization.user" })
	if k < 0 || len(cpu.Series[k].Values) == 0 {
		t.Fatalf("%s has no os.cpuUtilization.user points: %+v", cpu.Title, cpu.Series)
	}
	if v := cpu.Series[k].Values; v[len(v)-1] != 42 {
		t.Errorf("the widget's last point is %v, want the newest bucket's 42", v[len(v)-1])
	}
	p := d.m.view.metrics.bounds.Period
	if at := cpu.Start.Add(time.Duration(cpu.Cursor) * p); !at.Equal(d.m.view.cursorAt) {
		t.Errorf("widget cursor at %v, want the chart's bar at %v (T5)", at, d.m.view.cursorAt)
	}
}

func TestPointAxis(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 12, 19, h, m, s, 0, time.UTC) }
	for _, tc := range []struct {
		name     string
		in, want timerange.Bounds
	}{
		{"off the boundaries", timerange.Bounds{Start: at(11, 0, 7), End: at(12, 0, 7), Period: time.Minute},
			timerange.Bounds{Start: at(11, 0, 0), End: at(12, 1, 0), Period: time.Minute}},
		{"on them", timerange.Bounds{Start: at(11, 0, 0), End: at(12, 0, 0), Period: time.Minute},
			timerange.Bounds{Start: at(11, 0, 0), End: at(12, 0, 0), Period: time.Minute}},
		{"a day", timerange.Bounds{Start: at(9, 30, 0), End: at(9, 30, 0).Add(72 * time.Hour), Period: 24 * time.Hour},
			timerange.Bounds{Start: at(0, 0, 0), End: at(0, 0, 0).Add(96 * time.Hour), Period: 24 * time.Hour}},
		{"no period", timerange.Bounds{Start: at(11, 0, 7), End: at(12, 0, 7)},
			timerange.Bounds{Start: at(11, 0, 7), End: at(12, 0, 7)}},
	} {
		if got := pointAxis(tc.in); got != tc.want {
			t.Errorf("%s: pointAxis = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestPointAxisAtMostOnePointMore(t *testing.T) {
	// One point past the range's own count at most, for every range
	// the picker offers, from a clock off every boundary.
	now := testNow.Add(7*time.Second + 300*time.Millisecond)
	for _, span := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour} {
		b, err := timerange.Resolve(timerange.Relative(span), now, 7*24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if n, own := periods(pointAxis(b)), periods(b); n > own+1 {
			t.Errorf("%v: the axis holds %d points, the range %d; want at most one more", span, n, own)
		}
	}
}

func TestCursorOutsideTheWidgetAxisIsHidden(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("left")
	b := pointAxis(d.m.view.metrics.bounds)
	for _, at := range []time.Time{b.Start.Add(-time.Second), b.End} {
		d.m.view.cursorAt = at // as while the chart's answer is a refresh behind
		for _, s := range d.m.widgetSpecs(d.m.widgets()) {
			if s.Cursor != -1 {
				t.Errorf("chart cursor at %v, off the widget axis %v–%v; %s shows it at point %d, want none", at, b.Start, b.End, s.Title, s.Cursor)
				break
			}
		}
	}
}

func TestCTogglesTheCursorOnTheGrid(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(224, 40) // room for every key in the bar
	d.key("right")
	if v := d.m.view; v.widget != 1 || v.cursorOn {
		t.Fatalf("right on the grid: widget %d, cursor %v; want widget 1, no cursor (T4)", v.widget, v.cursorOn)
	}
	d.key("c")
	if !d.m.view.cursorOn {
		t.Fatal("c on the grid didn't show the chart's cursor")
	}
	at := d.m.view.cursorAt
	d.key("left")
	if v := d.m.view; v.widget != 1 || !v.cursorAt.Before(at) {
		t.Errorf("left with the cursor on: widget %d, cursor at %v (was %v); want the cursor a bar back, widget 1 kept", v.widget, v.cursorAt, at)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") || !strings.Contains(bar, "↑↓←→ move") {
		t.Errorf("key bar %q with the cursor on, want ↑↓←→ move and c cursor", bar)
	}
	d.key("c")
	if d.m.view.cursorOn {
		t.Fatal("c again didn't hide the cursor")
	}
	d.key("right")
	if v := d.m.view; v.widget != 2 || v.cursorOn {
		t.Errorf("right after c hid the cursor: widget %d, cursor %v; want widget 2", v.widget, v.cursorOn)
	}
}

func TestCTogglesTheCursorEverywhere(t *testing.T) {
	d := open(t, telemetryFake())
	d.resize(224, 40)
	for _, where := range []string{"Load analysis", "Events", "full size"} {
		switch where {
		case "Events":
			d.key("9")
		case "full size":
			d.key("8")
			d.key("enter")
		}
		want := "c cursor" // where ↑↓ move, ←→ share their item
		if where == "full size" {
			want = "←→ cursor" // ↑↓ scroll there
		}
		if bar := plain(lastLine(d.view())); !strings.Contains(bar, want) {
			t.Errorf("%s: key bar %q lacks %q", where, bar, want)
		}
		d.key("c")
		if !d.m.view.cursorOn {
			t.Fatalf("%s: c didn't show the cursor", where)
		}
		at := d.m.view.cursorAt
		d.key("left") // as since v0.1.0: nothing sideways to move to here
		if !d.m.view.cursorAt.Before(at) {
			t.Errorf("%s: left with the cursor on didn't move it a bar back", where)
		}
		d.key("c")
		if d.m.view.cursorOn {
			t.Errorf("%s: c again didn't hide the cursor", where)
		}
		d.key("right") // ←→ still show it here, unlike on the grid
		if !d.m.view.cursorOn {
			t.Errorf("%s: right didn't show the cursor, as it has since v0.1.0", where)
		}
		d.key("c")
	}
}

func TestFullSizeBarKeepsTheCursorKey(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		d, _ := openTelemetry(t)
		d.resize(size[0], size[1])
		d.key("enter")
		// As on v0.1.0's screens: ↑↓ scroll here, so ←→ keep their own
		// item, and c needs none.
		if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ cursor") || strings.Contains(bar, "c cursor") {
			t.Errorf("%d×%d full-size key bar %q, want ←→ cursor and no c", size[0], size[1], bar)
		}
	}
}

func TestNarrowTelemetryBarDropsMBeforeC(t *testing.T) {
	d, _ := openTelemetry(t)
	sawC := false
	for w := 224; w >= 80; w-- {
		d.resize(w, 40)
		bar := plain(lastLine(d.view()))
		hasC, hasM := strings.Contains(bar, "c cursor"), strings.Contains(bar, "m load analysis")
		sawC = sawC || hasC
		if hasM && !hasC {
			t.Fatalf("at %d columns the grid's bar %q keeps m but dropped c, want m dropped first", w, bar)
		}
	}
	if !sawC {
		t.Error("the grid's bar never showed c cursor")
	}
	d.resize(120, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") {
		t.Errorf("120-column grid bar %q lacks c cursor: nothing else there says how to show the cursor", bar)
	}
}

func TestGridBarWithoutLoad(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.key("m")
	d.resize(224, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑↓←→ move") || strings.Contains(bar, "c cursor") || strings.Contains(bar, "←→ cursor") {
		t.Errorf("PI-off grid bar %q, want ↑↓←→ move (they move charts) and no cursor key", bar)
	}
}

func TestHelpSaysWhatArrowsAndCDo(t *testing.T) {
	// The grid's bar folds ←→ into ↑↓'s item, and full size's has no c:
	// the help names both either way.
	for _, full := range []bool{false, true} {
		d, _ := openTelemetry(t)
		if full {
			d.key("enter")
		}
		d.key("?")
		v := plain(d.view())
		for _, want := range []*regexp.Regexp{
			regexp.MustCompile(`←→\s+cursor`),
			regexp.MustCompile(`(?m)(^|\s)c\s+cursor(\s|$)`),
		} {
			if !want.MatchString(v) {
				t.Errorf("full size %v: ? help lacks a line matching %v:\n%s", full, want, v)
			}
		}
	}
}
