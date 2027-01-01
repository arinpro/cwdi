package tui

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

// testNow is the injected clock's time: stale marks show it.
var testNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

var nan = math.NaN()

// driveConfig is drive with a changed configuration.
func driveConfig(t *testing.T, f *awstest.Fake, change func(*Config)) *driver {
	t.Helper()
	c := testConfig(f)
	change(&c)
	d := &driver{t: t, m: sized(t, c), msgs: make(chan tea.Msg, 64)}
	d.run(d.m.Init())
	return d
}

// settleAll hands the model messages until no call is in flight.
func (d *driver) settleAll() {
	d.t.Helper()
	// A listing's call can end, leaving fetches, before the UI has taken
	// its last message, which may start the roles call: wait for both.
	for len(d.m.fetches) > 0 || d.m.list.loading {
		d.next()
	}
}

// quiet hands the model what commands produce for a short while, failing
// on an auto-refresh tick: an idle view must not schedule any.
func (d *driver) quiet() {
	d.t.Helper()
	deadline := time.After(100 * time.Millisecond)
	for {
		select {
		case msg := <-d.msgs:
			if _, ok := msg.(refreshTickMsg); ok {
				d.t.Fatal("an idle view ticked")
			}
			d.send(msg)
		case <-deadline:
			return
		}
	}
}

// viewInst is an instance whose vCPU count it states itself, so a test
// needs no vCPU call unless it's about them.
func viewInst() aws.Instance {
	i := inst("db-1", "postgres")
	i.ResourceID = "db-RES1"
	i.ProcessorVCPUs = 2
	return i
}

// pts builds points a minute apart; NaN is a missing point.
func pts(vals ...float64) []aws.Point {
	out := make([]aws.Point, len(vals))
	for i, v := range vals {
		out[i] = aws.Point{Time: testNow.Add(time.Duration(i-len(vals)) * time.Minute), Value: v, Missing: math.IsNaN(v)}
		if out[i].Missing {
			out[i].Value = 0
		}
	}
	return out
}

func someLoad() aws.Load {
	return aws.Load{
		Total: pts(1, 2, 3, 2),
		BySlice: []aws.Series{
			{Name: "CPU", Points: pts(0.5, 1, 2, 1)},
			{Name: "IO:DataFileRead", Points: pts(0.5, 0.5, 0.5, 0.5)},
		},
		Other: pts(0, 0.5, 0.5, 0.5),
	}
}

func someSQL() aws.Top {
	return aws.Top{
		Partitions: []string{"CPU", "IO:DataFileRead"},
		Rows: []aws.Row{
			{ID: "s1", Text: "SELECT * FROM orders WHERE id = ?", Total: 3, BySlice: []float64{2, 1}},
			{ID: "s2", Text: "UPDATE stock SET n = n - ?", Total: 1, BySlice: []float64{0, 1}},
		},
	}
}

// chartDrawn reports whether v holds the load chart: its legend's swatch,
// which nothing else draws (the top-SQL bars use █ too).
func chartDrawn(v string) bool { return strings.Contains(v, "■") }

// fakeWith is a fake listing i, with load and top SQL to show.
func fakeWith(i aws.Instance) *awstest.Fake {
	return &awstest.Fake{Pages: [][]aws.Instance{{i}}, LoadResult: someLoad(), TopResult: someSQL()}
}

// open lists f's instances, opens the first and waits for its view.
func open(t *testing.T, f *awstest.Fake) *driver {
	t.Helper()
	return openConfig(t, f, func(*Config) {})
}

// openConfig is openFresh, then ↓ until focus is on the panel's rows,
// where tests written before ADR 0021's amendment start: the view opens
// on its Top SQL tab (T29), and the focus tests use openFresh to see it.
func openConfig(t *testing.T, f *awstest.Fake, change func(*Config)) *driver {
	t.Helper()
	d := openFresh(t, f, change)
	for range 2 {
		if d.m.screen != screenInstance || d.m.view.focus == focusRows || !d.m.tabRowsLive() {
			break
		}
		d.key("down")
	}
	return d
}

// openFresh lists f's instances, opens the first and waits for its view,
// focus where a view starts.
func openFresh(t *testing.T, f *awstest.Fake, change func(*Config)) *driver {
	t.Helper()
	d := driveConfig(t, f, change)
	d.settle()
	d.send(press("enter"))
	d.settleAll()
	return d
}

func TestOpenMakesOneLoadAndOneTopSQLCall(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	for method, want := range map[string]int{"Load": 1, "Top": 1, "ForClass": 0, "Describe": 0} {
		if n := f.Calls(method); n != want {
			t.Errorf("Calls(%s) = %d, want %d (AC9)", method, n, want)
		}
	}
	if q := f.LastLoadQuery(); q.ResourceID != "db-RES1" || q.WithVCPUs {
		t.Errorf("Load query = %+v, want db-RES1 without vCPUs", q)
	}
	if q := f.LastTopQuery(); q.ResourceID != "db-RES1" || q.Engine != "postgres" {
		t.Errorf("TopSQL query = %+v, want db-RES1 on postgres", q)
	}
	v := d.view()
	for _, want := range []string{"db-1", "CPU", "SELECT * FROM orders"} {
		if !strings.Contains(plain(v), want) {
			t.Errorf("view lacks %q (AC5):\n%s", want, v)
		}
	}
}

func TestChartStacksTopWaitsAndOther(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	v := d.view()
	if !chartDrawn(v) {
		t.Errorf("view has no chart:\n%s", v)
	}
	for _, want := range []string{"CPU", "IO:DataFileRead", "other", "█"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q (AC6):\n%s", want, v)
		}
	}
	if strings.Contains(v, "no load data") {
		t.Errorf("view says there's no load data:\n%s", v)
	}
}

func TestNoLoadDataMessage(t *testing.T) {
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{Total: pts(nan, nan), Other: pts(nan, nan)}
	d := open(t, f)
	if v := d.view(); !strings.Contains(v, "no load data in this window") {
		t.Errorf("view lacks the no-data message (F5):\n%s", v)
	}
}

func TestPickingAWindowRefetchesWithItsPeriod(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	// The test config starts at 1h, a custom window between presets.
	// Each window is picked with t, the arrows and Enter (B16).
	steps := []struct {
		window string
		span   time.Duration
		period time.Duration
	}{
		{"3h", 3 * time.Hour, time.Minute},
		{"12h", 12 * time.Hour, 5 * time.Minute},
		{"5m", 5 * time.Minute, time.Second},
		{"30m", 30 * time.Minute, time.Minute},
		{"5m", 5 * time.Minute, time.Second},
		{"12h", 12 * time.Hour, 5 * time.Minute},
	}
	for n, s := range steps {
		pick(d, s.span)
		d.settleAll()
		if got := f.Calls("Load"); got != n+2 {
			t.Fatalf("after %s: Calls(Load) = %d, want %d", s.window, got, n+2)
		}
		q, top := f.LastLoadQuery(), f.LastTopQuery()
		if q.Period != s.period || q.End.Sub(q.Start) != s.span || !q.End.Equal(testNow) {
			t.Errorf("after picking %s: load %v to %v at %v, want the last %v at %v (B5, B16)", s.window, q.Start, q.End, q.Period, s.span, s.period)
		}
		if !top.Start.Equal(q.Start) || !top.End.Equal(q.End) || top.Period != q.Period {
			t.Errorf("after %s: top SQL %+v doesn't ask for the load's bounds", s.window, top)
		}
		if h := line(d.view(), "cwdi"); !strings.Contains(h, "last "+s.window) {
			t.Errorf("after %s: header %q, want last %s", s.window, h, s.window)
		}
	}
}

func TestWindowKeysOnlyActInTheView(t *testing.T) {
	f := fakeWith(viewInst())
	d := drive(t, f)
	d.settle()
	d.send(press("t"))
	if h := line(d.view(), "cwdi"); !strings.Contains(h, "last 1h") {
		t.Errorf("t on the list changed the window: %q", h)
	}
}

func TestVCPULineFromEachSource(t *testing.T) {
	cases := []struct {
		name        string
		change      func(*aws.Instance)
		loadVCPUs   []aws.Point
		byClass     map[string]int
		want        string
		askLoad     bool
		classLookup int
	}{
		{name: "processor features (customised Oracle class)", change: func(i *aws.Instance) {
			i.Engine, i.ProcessorVCPUs = "oracle-ee", 4
		}, want: "vCPU: 4"},
		{name: "metric of 0 falls back to the class", change: func(i *aws.Instance) {
			i.ProcessorVCPUs = 0
		}, loadVCPUs: pts(0), byClass: map[string]int{"db.r6g.large": 2}, want: "vCPU: 2", askLoad: true, classLookup: 1},
		{name: "the load call's counter, with or without enhanced monitoring (ADR 0019)", change: func(i *aws.Instance) {
			i.ProcessorVCPUs = 0
		}, loadVCPUs: pts(nan, 8), want: "vCPU: 8", askLoad: true},
		{name: "no counter in the load falls back to the class", change: func(i *aws.Instance) {
			i.ProcessorVCPUs = 0
		}, byClass: map[string]int{"db.r6g.large": 2}, want: "vCPU: 2", askLoad: true, classLookup: 1},
		{name: "a class EC2 doesn't know", change: func(i *aws.Instance) {
			i.ProcessorVCPUs = 0
		}, want: "vCPU: unknown", askLoad: true, classLookup: 1},
		{name: "serverless is always unknown", change: func(i *aws.Instance) {
			i.ProcessorVCPUs, i.Class = 0, "db.serverless"
		}, want: "vCPU: unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i := viewInst()
			tc.change(&i)
			f := fakeWith(i)
			f.LoadResult.VCPUs = tc.loadVCPUs
			f.VCPUsByClass = tc.byClass
			d := open(t, f)
			if v := d.view(); !strings.Contains(v, tc.want) {
				t.Errorf("view lacks %q (AC8):\n%s", tc.want, v)
			}
			if got := f.LastLoadQuery().WithVCPUs; got != tc.askLoad {
				t.Errorf("load asked for vCPUs = %v, want %v", got, tc.askLoad)
			}
			if n := f.Calls("ForClass"); n != tc.classLookup {
				t.Errorf("Calls(ForClass) = %d, want %d", n, tc.classLookup)
			}
		})
	}
}

func TestLoadQueryCarriesRetention(t *testing.T) {
	i := viewInst()
	i.Retention = 7 * 24 * time.Hour
	f := fakeWith(i)
	open(t, f)
	if got, want := f.LastLoadQuery().RetainedFrom, testNow.Add(-7*24*time.Hour); !got.Equal(want) {
		t.Errorf("load query RetainedFrom = %v, want %v: now less the instance's retention (R3 spec T26)", got, want)
	}
}

func TestVCPULineDrawnOnlyWhenKnown(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	// The x-axis's tick line and the boxes' borders are drawn with ─ too;
	// only chart rows count.
	chartRows := func(v string) string {
		var keep []string
		for l := range strings.SplitSeq(v, "\n") {
			if p := plain(l); !strings.Contains(p, "┬") && !strings.HasPrefix(p, "╭") && !strings.HasPrefix(p, "╰") {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	}
	d := open(t, fakeWith(i)) // EC2 doesn't know the class
	if strings.Contains(chartRows(d.view()), "─") {
		t.Errorf("an unknown count drew a line (AC8):\n%s", d.view())
	}
	d = open(t, fakeWith(viewInst()))
	if !strings.Contains(chartRows(d.view()), "─") {
		t.Errorf("a known count drew no line (AC8):\n%s", d.view())
	}
}

func TestAtMostOneVCPUCallPerRefresh(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	f := fakeWith(i) // a miss, so every refresh may ask again
	d := open(t, f)
	for n := 2; n <= 3; n++ {
		d.send(press("r"))
		d.settleAll()
		if got := f.Calls("ForClass"); got != n {
			t.Errorf("after %d refreshes: Calls(ForClass) = %d, want %d: one per refresh (AC9)", n-1, got, n)
		}
	}
	f.VCPUsByClass = map[string]int{"db.r6g.large": 2}
	d.send(press("r"))
	d.settleAll()
	before := f.Calls("ForClass")
	d.send(press("r"))
	d.settleAll()
	if got := f.Calls("ForClass"); got != before {
		t.Errorf("a known count was asked for again: Calls(ForClass) %d → %d", before, got)
	}
}

func TestVCPUDenialShowsOnTheChartOnly(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	f := fakeWith(i)
	f.Errs = map[string]error{"ForClass": &aws.Error{Kind: aws.KindDenied, Op: "ec2:DescribeInstanceTypes", Action: "ec2:DescribeInstanceTypes"}}
	d := open(t, f)
	v := d.view()
	if l := line(v, "vCPU"); !strings.Contains(l, "vCPU: unknown") || !strings.Contains(l, "missing permission ec2:DescribeInstanceTypes") {
		t.Errorf("vCPU label = %q, want it unknown and naming the action (AC22)", l)
	}
	if !strings.Contains(plain(v), "SELECT * FROM orders") || !chartDrawn(v) {
		t.Errorf("a vCPU denial blanked a panel (F4):\n%s", v)
	}
}

func TestTopSQLRowsShowAASAndWaitSplit(t *testing.T) {
	d := open(t, fakeWith(viewInst()))
	v := d.view()
	first, second := line(v, "SELECT * FROM orders"), line(v, "UPDATE stock")
	if !strings.Contains(first, "  3.00 ") || !strings.Contains(second, "  1.00 ") || strings.Contains(v, "%") {
		t.Errorf("rows %q and %q, want loads 3.00 and 1.00 AAS and no share (R1b B10)", first, second)
	}
	if h := aboutLine(v); !strings.Contains(h, "load in AAS") {
		t.Errorf("view lacks the AAS heading:\n%s", v)
	}
	if strings.Index(plain(v), "SELECT * FROM orders") > strings.Index(plain(v), "UPDATE stock") {
		t.Errorf("rows aren't sorted by load:\n%s", v)
	}
	// The bar of a row split between two waits holds both waits' cells.
	if !strings.Contains(first, "▄") {
		t.Errorf("row %q has no bar", first)
	}
	// Half a line high, so bars on neighbouring rows don't touch.
	for _, row := range []string{first, second} {
		if strings.ContainsAny(row, "█▏▎▍▌▋▊▉") {
			t.Errorf("row %q has a full-height bar cell, which would merge with the next row's", row)
		}
	}
}

func TestTopSQLCapsAt25Rows(t *testing.T) {
	f := fakeWith(viewInst())
	f.TopResult = aws.Top{}
	for n := range 30 {
		f.TopResult.Rows = append(f.TopResult.Rows, aws.Row{Text: "SELECT q" + string(rune('A'+n)), Total: float64(30 - n)})
	}
	d := openConfig(t, f, func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 120, Height: 80})
	if n := strings.Count(plain(d.view()), "SELECT q"); n != 25 {
		t.Errorf("view shows %d statements, want 25 (AC10)", n)
	}
}

func TestEmptyTopSQLSaysSo(t *testing.T) {
	f := fakeWith(viewInst())
	f.TopResult = aws.Top{}
	d := open(t, f)
	if v := d.view(); !strings.Contains(v, "no SQL load in this window") {
		t.Errorf("view lacks the empty top-SQL message:\n%s", v)
	}
}

func TestRefreshKeyRefetchesView(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.send(press("r"))
	d.settleAll()
	if l, s := f.Calls("Load"), f.Calls("Top"); l != 2 || s != 2 {
		t.Errorf("after r: Load %d, TopSQL %d calls; want 2 each (AC15)", l, s)
	}
}

func TestRefreshCancelsTheFetchInFlight(t *testing.T) {
	f := fakeWith(viewInst())
	d := drive(t, f)
	d.settle()
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Calls("Load") == 1 && f.Calls("Top") == 1 })
	d.send(press("r"))
	waitFor(t, func() bool { return f.Cancelled() == 2 })
	if n := len(d.m.fetches); n != 3 || f.Calls("Dimensions") != 1 {
		t.Errorf("%d calls in flight after r, %d dimensions calls; want 3, one per panel and the dimensions call r doesn't repeat (F6, D18)", n, f.Calls("Dimensions"))
	}
	// The cancelled calls end now, the new ones stay blocked; the old
	// results must not reach the view.
	d.quiet()
	if v := d.view(); strings.Contains(v, "context canceled") || d.m.view.load.id == noFetch || d.m.view.top.id == noFetch {
		t.Errorf("a cancelled call's result was taken for the new one's:\n%s", v)
	}
	close(f.Block)
	d.settleAll()
	if l := f.Calls("Load"); l != 2 {
		t.Errorf("Calls(Load) = %d, want 2", l)
	}
}

func TestNoCallsWhenIdleWithoutRefreshFlag(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	d.quiet()
	if l, s := f.Calls("Load"), f.Calls("Top"); l != 1 || s != 1 {
		t.Errorf("idle view made Load %d, TopSQL %d calls; want 1 each (AC15)", l, s)
	}
}

func TestAutoRefreshTicksRefetch(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) { c.Refresh = 10 * time.Millisecond })
	waitFor(t, func() bool {
		select {
		case msg := <-d.msgs:
			d.send(msg)
		default:
		}
		return f.Calls("Load") >= 3
	})
}

func TestAutoRefreshSkipsTickWhileInFlight(t *testing.T) {
	f := fakeWith(viewInst())
	d := driveConfig(t, f, func(c *Config) { c.Refresh = time.Hour })
	d.settle()
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Calls("Load") == 1 })
	d.send(refreshTickMsg{gen: d.m.view.gen})
	if l := f.Calls("Load"); l != 1 || f.Cancelled() != 0 {
		t.Errorf("a tick during a fetch made %d Load calls and cancelled %d; want 1 and 0 (F6)", l, f.Cancelled())
	}
	close(f.Block)
	d.settleAll()
	d.send(refreshTickMsg{gen: d.m.view.gen})
	d.settleAll()
	if l := f.Calls("Load"); l != 2 {
		t.Errorf("a tick on an idle view made %d Load calls in all, want 2", l)
	}
}

func TestTickFromALeftViewIsIgnored(t *testing.T) {
	f := fakeWith(viewInst())
	d := openConfig(t, f, func(c *Config) { c.Refresh = time.Hour })
	old := d.m.view.gen
	d.send(press("esc"))
	d.send(refreshTickMsg{gen: old})
	d.send(press("enter"))
	d.settleAll()
	d.send(refreshTickMsg{gen: old})
	d.settleAll()
	if l := f.Calls("Load"); l != 2 {
		t.Errorf("Calls(Load) = %d, want 2: stale ticks must do nothing", l)
	}
}

func TestEscLeavesViewAndCancelsItsCalls(t *testing.T) {
	f := fakeWith(viewInst())
	d := drive(t, f)
	d.settle()
	f.Block = make(chan struct{})
	d.send(press("enter"))
	waitFor(t, func() bool { return f.Calls("Load") == 1 && f.Calls("Top") == 1 })
	d.send(press("esc"))
	waitFor(t, func() bool { return f.Cancelled() == 3 }) // load, top SQL and dimensions
	if d.m.screen != screenList || len(d.m.fetches) != 0 {
		t.Errorf("after Esc: screen %v with %d calls in flight; want the list and none (AC17)", d.m.screen, len(d.m.fetches))
	}
}

func TestPIOffExplainsAndMakesNoCalls(t *testing.T) {
	i := viewInst()
	i.PIEnabled = false
	f := fakeWith(i)
	// With auto-refresh on too: a view with nothing to fetch never ticks.
	d := openConfig(t, f, func(c *Config) { c.Refresh = time.Millisecond })
	d.send(press("r"))
	d.send(press("t"))
	d.quiet()
	v := d.view()
	if !strings.Contains(v, "Performance Insights is off for this instance") {
		t.Errorf("view lacks the PI-off message (AC21):\n%s", v)
	}
	if n := f.Calls("Load") + f.Calls("Top") + f.Calls("ForClass"); n != 0 {
		t.Errorf("a PI-off view made %d calls, want 0", n)
	}
	for _, offer := range []string{"enable", "turn on", "modify"} {
		if strings.Contains(strings.ToLower(v), offer) {
			t.Errorf("view offers a fix (%q), which AC21 rules out:\n%s", offer, v)
		}
	}
}

func TestThrottleKeepsDataMarkedStale(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
	d.send(press("r"))
	d.settleAll()
	v := d.view()
	for _, want := range []string{"throttled by AWS; press r to retry", "stale · fetched 12:00:00", "CPU"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q (F1):\n%s", want, v)
		}
	}
	if !chartDrawn(v) {
		t.Errorf("a throttled refresh dropped the chart (F1):\n%s", v)
	}
}

func TestNetworkErrorKeepsDataMarkedStale(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	f.Errs = map[string]error{"Top": &aws.Error{Kind: aws.KindTimeout, Op: "pi:DescribeDimensionKeys"}}
	d.send(press("r"))
	d.settleAll()
	v := d.view()
	for _, want := range []string{"timed out", "stale · fetched 12:00:00", "SELECT * FROM orders"} {
		if !strings.Contains(plain(v), want) {
			t.Errorf("view lacks %q (F2):\n%s", want, v)
		}
	}
}

func TestRetryAfterAFailureShowsFreshData(t *testing.T) {
	f := fakeWith(viewInst())
	f.Errs = map[string]error{"Load": errors.New("operation error: token has expired; run aws sso login")}
	d := open(t, f)
	if v := d.view(); !strings.Contains(v, "run aws sso login") {
		t.Errorf("view lacks the SDK's own hint (F3):\n%s", v)
	}
	f.Errs = nil
	d.send(press("r"))
	d.settleAll()
	if v := d.view(); strings.Contains(v, "sso") || strings.Contains(v, "stale") || !chartDrawn(v) {
		t.Errorf("after r the error or stale mark stayed (F3):\n%s", v)
	}
}

func TestOnePanelFailingLeavesTheOther(t *testing.T) {
	for _, failing := range []string{"Load", "Top"} {
		t.Run(failing, func(t *testing.T) {
			f := fakeWith(viewInst())
			f.Errs = map[string]error{failing: &aws.Error{Kind: aws.KindOther, Op: "pi:x", Code: "InternalFailure"}}
			d := open(t, f)
			v := d.view()
			if !strings.Contains(v, "InternalFailure") {
				t.Errorf("view lacks the %s error:\n%s", failing, v)
			}
			chart, sql := chartDrawn(v), strings.Contains(plain(v), "SELECT * FROM orders")
			if (failing == "Load") == chart || (failing == "Top") == sql {
				t.Errorf("with %s failing: chart drawn %v, SQL drawn %v (F4):\n%s", failing, chart, sql, v)
			}
		})
	}
}

func TestGoneInstanceHint(t *testing.T) {
	f := fakeWith(viewInst())
	gone := &aws.Error{Kind: aws.KindOther, Op: "pi:GetResourceMetrics", Code: "InvalidArgumentException"}
	f.Errs = map[string]error{"Load": gone, "Top": gone}
	d := open(t, f)
	v := d.view()
	if !strings.Contains(v, "instance may be gone; Esc and r to re-list") {
		t.Errorf("view lacks the gone hint (F7):\n%s", v)
	}
	if strings.Contains(v, "doesn't report top SQL") {
		t.Errorf("a gone instance reads as an engine without top SQL:\n%s", v)
	}
}

func TestEngineWithoutTopSQLDimension(t *testing.T) {
	f := fakeWith(viewInst())
	f.Errs = map[string]error{"Top": &aws.Error{Kind: aws.KindOther, Op: "pi:DescribeDimensionKeys", Code: "InvalidArgumentException"}}
	d := open(t, f)
	v := d.view()
	if !strings.Contains(v, "postgres doesn't report top SQL") {
		t.Errorf("view lacks the engine message (F12):\n%s", v)
	}
	if !chartDrawn(v) {
		t.Errorf("the chart went with top SQL:\n%s", v)
	}
}

func TestDenialsNameTheAction(t *testing.T) {
	f := fakeWith(viewInst())
	f.Errs = map[string]error{
		"Load": &aws.Error{Kind: aws.KindDenied, Op: "pi:GetResourceMetrics", Action: "pi:GetResourceMetrics"},
		"Top":  &aws.Error{Kind: aws.KindDenied, Op: "pi:DescribeDimensionKeys", Code: "NotAuthorizedException"},
	}
	d := open(t, f)
	v := d.view()
	for _, want := range []string{"missing permission pi:GetResourceMetrics", "access denied (NotAuthorizedException)"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q (AC22):\n%s", want, v)
		}
	}
}

func TestOpenByInstanceFlagDescribesOnceNotPerRefresh(t *testing.T) {
	f := fakeWith(viewInst())
	f.Pages = nil
	f.Described = map[string]aws.Instance{"db-1": viewInst()}
	d := driveConfig(t, f, func(c *Config) { c.Instance = "db-1" })
	d.settleAll()
	d.send(press("r"))
	d.settleAll()
	for method, want := range map[string]int{"Describe": 1, "List": 0, "Load": 2, "Top": 2} {
		if n := f.Calls(method); n != want {
			t.Errorf("Calls(%s) = %d, want %d (AC9)", method, n, want)
		}
	}
	if v := d.view(); !strings.Contains(plain(v), "SELECT * FROM orders") {
		t.Errorf("--instance didn't open the view:\n%s", v)
	}
	d.send(press("esc"))
	d.settleAll()
	if n := f.Calls("List"); n != 1 {
		t.Errorf("Esc from a view opened by --instance listed %d times, want 1", n)
	}
}

func TestOpenByInstanceFlagUsesTheWindowFlag(t *testing.T) {
	f := fakeWith(viewInst())
	f.Described = map[string]aws.Instance{"db-1": viewInst()}
	d := driveConfig(t, f, func(c *Config) {
		c.Instance = "db-1"
		c.Range = timerange.Relative(15 * time.Minute)
	})
	d.settleAll()
	if q := f.LastLoadQuery(); q.End.Sub(q.Start) != 15*time.Minute || q.Period != time.Minute {
		t.Errorf("load query %+v, want the 15m window at 1m", q)
	}
}

func TestUnknownInstanceFlagShowsMessageOnList(t *testing.T) {
	f := fakeWith(viewInst())
	d := driveConfig(t, f, func(c *Config) { c.Instance = "db-nope" })
	d.settleAll()
	v := d.view()
	if d.m.screen != screenList || !strings.Contains(v, "db-nope") || !strings.Contains(v, "DBInstanceNotFound") {
		t.Errorf("unknown --instance: screen %v, want the list naming the ID and DBInstanceNotFound (F7):\n%s", d.m.screen, v)
	}
	if n := f.Calls("List"); n != 1 {
		t.Errorf("Calls(List) = %d, want 1", n)
	}
	if d.quit {
		t.Error("an unknown --instance quit cwdi")
	}
}

func TestViewFitsAt80x24(t *testing.T) {
	f := fakeWith(viewInst())
	f.TopResult.Rows = append(f.TopResult.Rows, aws.Row{Text: strings.Repeat("SELECT very_long_column_name, ", 20), Total: 0.5})
	for range 30 {
		f.TopResult.Rows = append(f.TopResult.Rows, aws.Row{Text: "SELECT 1", Total: 0.1})
	}
	d := open(t, f)
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	assertFits(t, d.view(), 80, 24)
	d.send(press("?"))
	assertFits(t, d.view(), 80, 24)
}

func assertFits(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Errorf("view is %d lines, want at most %d:\n%s", len(lines), h, v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("line %q is %d wide, want at most %d", l, lipgloss.Width(l), w)
		}
	}
}

func TestSQLTextAndWaitNamesSanitised(t *testing.T) {
	f := fakeWith(viewInst())
	f.LoadResult.BySlice[0].Name = "CPU\x1b]0;pwned\x07"
	f.TopResult.Rows[0].Text = "SELECT \x1b[2J\x9b1m 1"
	d := open(t, f)
	v := d.view()
	if strings.ContainsRune(v, '\a') || strings.ContainsRune(v, '\u009b') || strings.Contains(v, "\x9b") ||
		strings.Contains(v, "\x1b]") || strings.Contains(v, "\x1b[2J") {
		t.Errorf("view passed AWS control bytes through (AC23): %q", v)
	}
}

func TestTopSQLBarSplitsByWait(t *testing.T) {
	tag := func(s string) lipgloss.Style {
		return lipgloss.NewStyle().Transform(func(in string) string { return strings.Repeat(s, len([]rune(in))) })
	}
	colours := map[string]lipgloss.Style{"CPU": tag("C"), "IO": tag("I")}
	s := newStyles(newTheme(true))
	s.other = tag("o")
	waits := []string{"CPU", "IO"}
	cases := []struct {
		name string
		row  aws.Row
		want string
	}{
		{"two waits", aws.Row{Total: 3, BySlice: []float64{2, 1}}, "CCCCCCCCCCCIIIII"},
		{"load beyond the listed waits is grey", aws.Row{Total: 3, BySlice: []float64{1.5, 0}}, "CCCCCCCCoooooooo"},
		{"a lighter row is shorter", aws.Row{Total: 1.5, BySlice: []float64{0, 1.5}}, "IIIIIIII        "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.bar(tc.row, waits, 3, colours); got != tc.want {
				t.Errorf("bar() = %q, want %q (AC10)", got, tc.want)
			}
		})
	}
}

func TestTopSQLSortedByLoad(t *testing.T) {
	f := fakeWith(viewInst())
	slices.Reverse(f.TopResult.Rows) // lightest first
	d := open(t, f)
	v := d.view()
	if strings.Index(plain(v), "SELECT * FROM orders") > strings.Index(plain(v), "UPDATE stock") {
		t.Errorf("rows aren't sorted by load (AC10):\n%s", v)
	}
}

func TestMissingPointsInASeriesAreGaps(t *testing.T) {
	f := fakeWith(viewInst())
	f.LoadResult = aws.Load{
		Total:   pts(1, nan, 2),
		BySlice: []aws.Series{{Name: "CPU", Points: pts(1, nan, 2)}},
		Other:   pts(0, nan, 0),
	}
	d := open(t, f)
	v := d.view()
	// The missing point's bar is blank, as on the console: two bars with
	// nothing between, not a zero and not a mark.
	row := zeroRow(t, ansi.Strip(v))
	if bars := strings.Fields(row); len(bars) != 2 || strings.ContainsRune(row, '·') || strings.Contains(v, noLoadText) {
		t.Errorf("bottom row %q, want two bars and a blank gap between (F5):\n%s", row, v)
	}
}

func TestVCPUMissOrDenialIsAskedAgainOnRefresh(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	f := fakeWith(i) // a miss
	d := open(t, f)
	for n := 2; n <= 3; n++ {
		d.send(press("r"))
		d.settleAll()
		if got := f.Calls("ForClass"); got != n {
			t.Errorf("after %d refreshes: Calls(ForClass) = %d, want %d (ADR 0010)", n-1, got, n)
		}
		// The load asks Performance Insights again too: a call that
		// couldn't carry the counter (R3 spec T26) is followed by one
		// that may.
		if !f.LastLoadQuery().WithVCPUs {
			t.Errorf("after %d refreshes the load didn't ask for the count again", n-1)
		}
	}
	f.Errs = map[string]error{"ForClass": &aws.Error{Kind: aws.KindDenied, Op: "ec2:DescribeInstanceTypes", Action: "ec2:DescribeInstanceTypes"}}
	d.send(press("r"))
	d.settleAll()
	f.Errs, f.VCPUsByClass = nil, map[string]int{"db.r6g.large": 2}
	d.send(press("r"))
	d.settleAll()
	if l := line(d.view(), "vCPU"); !strings.Contains(l, "vCPU: 2") || strings.Contains(l, "missing permission") {
		t.Errorf("after the permission was granted, label %q; want vCPU: 2 (ADR 0010: denials aren't cached)", l)
	}
}

func TestLoadFailureStillAsksEC2ForTheCount(t *testing.T) {
	i := viewInst()
	i.ProcessorVCPUs = 0
	f := fakeWith(i)
	f.VCPUsByClass = map[string]int{"db.r6g.large": 2}
	f.Errs = map[string]error{"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}}
	d := open(t, f)
	if n := f.Calls("ForClass"); n != 1 || d.m.view.vcpus != 2 {
		t.Errorf("after a failed load: Calls(ForClass) = %d, count %d; want 1 and 2 (ADR 0010)", n, d.m.view.vcpus)
	}
}

func TestWindowChangeDropsTheOldWindowsData(t *testing.T) {
	f := fakeWith(viewInst())
	d := open(t, f)
	f.Errs = map[string]error{
		"Load": &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"},
		"Top":  &aws.Error{Kind: aws.KindThrottled, Op: "pi:DescribeDimensionKeys"},
	}
	pick(d, 3*time.Hour)
	d.settleAll()
	v := d.view()
	if chartDrawn(v) || strings.Contains(plain(v), "SELECT * FROM orders") || strings.Contains(v, "stale") {
		t.Errorf("the 1h window's data shows under window 3h:\n%s", v)
	}
	if !strings.Contains(v, throttled) {
		t.Errorf("view lacks why the 3h window has no data:\n%s", v)
	}
}

func TestEngineWithoutTopSQLOnlyOnceLoadAnswered(t *testing.T) {
	invalid := &aws.Error{Kind: aws.KindOther, Op: "pi:DescribeDimensionKeys", Code: "InvalidArgumentException"}
	throttle := &aws.Error{Kind: aws.KindThrottled, Op: "pi:GetResourceMetrics"}
	blamesEngine := func(d *driver) bool { return strings.Contains(d.view(), "doesn't report top SQL") }

	t.Run("load failing on open", func(t *testing.T) {
		f := fakeWith(viewInst())
		f.Errs = map[string]error{"Load": throttle, "Top": invalid}
		d := open(t, f)
		if blamesEngine(d) || !strings.Contains(d.view(), goneHint) {
			t.Errorf("want the gone hint, not the engine (F7, F12):\n%s", d.view())
		}
	})
	t.Run("load failing after it once answered", func(t *testing.T) {
		f := fakeWith(viewInst())
		f.Errs = map[string]error{"Top": invalid}
		d := open(t, f) // load data, so only load.err can tell
		f.Errs["Load"] = throttle
		d.send(press("r"))
		d.settleAll()
		if blamesEngine(d) || !strings.Contains(d.view(), goneHint) {
			t.Errorf("an earlier good load must not stand for this refresh's (F7, F12):\n%s", d.view())
		}
	})
	t.Run("top SQL that once had rows", func(t *testing.T) {
		f := fakeWith(viewInst())
		d := open(t, f)
		f.Errs = map[string]error{"Top": invalid}
		d.send(press("r"))
		d.settleAll()
		if blamesEngine(d) {
			t.Errorf("an engine that just reported top SQL is said not to (F12):\n%s", d.view())
		}
	})
	t.Run("load still in flight", func(t *testing.T) {
		f := fakeWith(viewInst())
		f.Errs = map[string]error{"Top": invalid}
		d := open(t, f) // the engine message, once the load answers
		if !blamesEngine(d) {
			t.Fatalf("want the engine message after a good load (F12):\n%s", d.view())
		}
		d.send(press("r"))
		// Hand over top SQL's answer and hold the load's back.
		var held []tea.Msg
		for {
			var msg tea.Msg
			select {
			case msg = <-d.msgs:
			case <-time.After(5 * time.Second):
				t.Fatal("no top SQL answer within 5s")
			}
			if done, ok := msg.(fetchDoneMsg); ok {
				if _, isSQL := done.result.(topResult); isSQL {
					d.send(msg)
					break
				}
			}
			held = append(held, msg)
		}
		if blamesEngine(d) {
			t.Errorf("top SQL blamed the engine before this refresh's load answered:\n%s", d.view())
		}
		for _, msg := range held {
			d.send(msg)
		}
		d.settleAll()
		if !blamesEngine(d) {
			t.Errorf("want the engine message once the load answered well (F12):\n%s", d.view())
		}
	})
}

func TestViewBeforeAnySizeDoesNotPanic(t *testing.T) {
	f := fakeWith(viewInst())
	m := New(testConfig(f))
	m.listed = true
	m.openView(viewInst())
	m.view.top.settle(someSQL(), nil, testNow)
	m.view.load.settle(someLoad(), nil, testNow)
	_ = m.render() // no WindowSizeMsg yet: height 0
}

func TestCaptionShowsTheChartsOwnScale(t *testing.T) {
	f := fakeWith(viewInst())
	vals := make([]float64, 300)
	for k := range vals {
		vals[k] = 2
	}
	vals[150] = 12 // a one-second spike among 300 points
	f.LoadResult = aws.Load{Total: pts(vals...), Other: pts(vals...)}
	d := open(t, f)
	if l := line(d.view(), "AAS"); strings.Contains(l, "12.00") {
		t.Errorf("caption %q states the raw spike, not the resampled chart's top", l)
	}
}

func TestPIOffViewOffersNoFetchKeys(t *testing.T) {
	i := viewInst()
	i.PIEnabled = false
	d := open(t, fakeWith(i))
	for name, k := range map[string]key.Binding{
		"r": d.m.keys.Refresh, "t": d.m.keys.Window,
		"enter": d.m.keys.Open, "↓": d.m.keys.Down,
	} {
		if k.Enabled() {
			t.Errorf("a PI-off view offers %s, which can't fetch anything (AC21)", name)
		}
	}
	foot := line(d.view(), "quit")
	if foot == "" {
		t.Fatalf("no footer:\n%s", d.view())
	}
	if strings.Contains(foot, "refresh") || strings.Contains(foot, "range") {
		t.Errorf("footer %q offers fetch keys", foot)
	}
	d.send(press("esc"))
	if !d.m.keys.Refresh.Enabled() {
		t.Error("back on the list, r is still off")
	}
}

func TestRelistingClearsTheInstanceFlagsNotice(t *testing.T) {
	f := fakeWith(viewInst())
	d := driveConfig(t, f, func(c *Config) { c.Instance = "db-nope" })
	d.settleAll()
	d.send(press("r"))
	d.settleAll()
	if v := d.view(); strings.Contains(v, "can't open") {
		t.Errorf("r re-listed but the old --instance notice stayed:\n%s", v)
	}
}

func TestChartLinesLeavingGivesThePanelWhatItNeeds(t *testing.T) {
	for _, tc := range []struct{ avail, need, want int }{
		{20, 8, 11},  // room enough: the share as before
		{20, 9, 10},  // a line short: the chart gives it up
		{20, 12, 10}, // more short than the chart can spare: its minimum
		{40, 9, 22},  // wide room: unchanged
	} {
		if got := chartLinesLeaving(tc.avail, tc.need); got != tc.want {
			t.Errorf("chartLinesLeaving(%d, %d) = %d, want %d", tc.avail, tc.need, got, tc.want)
		}
	}
}
