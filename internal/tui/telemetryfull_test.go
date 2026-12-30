package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

// statLine is the first line of v that heads a series with its stats in
// the full view, or "".
func statLine(v string) string {
	for _, l := range strings.Split(plain(v), "\n") {
		if strings.Contains(l, "  min ") && strings.Contains(l, "  max ") {
			return strings.Trim(l, "│ ")
		}
	}
	return ""
}

func TestEnterOpensFullSize(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("right") // Free Memory
	d.key("enter")
	if !d.m.view.full {
		t.Fatal("enter on a widget, want it full size (R3 spec T6)")
	}
	v := d.view()
	if got := statLine(v); got != "" || !strings.Contains(plain(v), "■ FreeableMemory") {
		t.Errorf("stat line %q with the cursor hidden, want FreeableMemory named, with no value, min or max (R3 spec T6):\n%s", got, plain(v))
	}
	d.key("c")
	if got := statLine(d.view()); !strings.HasPrefix(got, "■ FreeableMemory  at ") || !strings.Contains(got, "max 2.79GB") {
		t.Errorf("stat line %q after c, want FreeableMemory's value at the cursor, min and max", got)
	}
	if strings.Contains(plain(v), "CPU Utilization") {
		t.Errorf("the grid's other widgets still drawn in the full view:\n%s", plain(v))
	}
}

func TestFullSizeFollowsCursor(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization
	d.key("c")
	first := statLine(d.view())
	d.key("left")
	if second := statLine(d.view()); first == "" || second == first {
		t.Errorf("stat line %q after one more step left, want the cursor's new time and value, not %q", second, first)
	}
}

func TestEscOrderFullThenCursorThenBack(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("c")
	d.key("enter")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc grid") {
		t.Errorf("key bar %q in the full view, want esc grid", bar)
	}
	d.key("esc")
	if v := d.m.view; v.full || !v.cursorOn || !v.telemetry {
		t.Fatalf("first esc: full %v, cursor %v, telemetry %v; want the grid, the cursor kept (R3 spec T1)", v.full, v.cursorOn, v.telemetry)
	}
	d.key("esc")
	if v := d.m.view; v.cursorOn || !v.telemetry {
		t.Fatalf("second esc: cursor %v, telemetry %v; want the cursor hidden", v.cursorOn, v.telemetry)
	}
	d.key("esc")
	if d.m.view.telemetry {
		t.Error("third esc, want Load analysis")
	}
}

func TestFullViewClosedByLeavingTelemetry(t *testing.T) {
	for _, k := range []string{"1", "2"} { // 1 is the open tab, 2 another
		d, _ := openTelemetry(t)
		d.key("enter")
		d.key(k)
		if d.m.view.full || d.m.view.telemetry {
			t.Errorf("%s in the full view: full %v, telemetry %v; want Load analysis", k, d.m.view.full, d.m.view.telemetry)
		}
		d.togglePanel()
		if d.m.view.full {
			t.Errorf("Telemetry reopened after %s, want the grid", k)
		}
	}
}

func TestRefreshKeepsFullView(t *testing.T) {
	d, f := openTelemetry(t)
	d.key("enter")
	before := f.Calls("Metrics")
	d.key("r")
	d.settleAll()
	if f.Calls("Metrics") != before+1 || !d.m.view.full {
		t.Errorf("r in the full view: Metrics calls %d → %d, full %v; want one fetch and the view kept", before, f.Calls("Metrics"), d.m.view.full)
	}
}

func TestFullViewMakesNoCall(t *testing.T) {
	d, f := openTelemetry(t)
	before := calls(f)
	for _, k := range []string{"enter", "down", "up", "esc", "enter"} {
		d.key(k)
	}
	d.settleAll()
	wantCalls(t, "enter, ↑↓ and esc in the full view", made(f, before), map[string]int{})
}

func TestEnterOfferedInTelemetry(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(224, 40)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "enter open") {
		t.Errorf("key bar %q on the grid, want enter open", bar)
	}
	d.key("enter")
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "enter") {
		t.Errorf("key bar %q in the full view, want no enter: it's already open", bar)
	}
}

func blocksTelemetry(t *testing.T, w, h int) *driver {
	t.Helper()
	d := openConfig(t, telemetryFake(), func(c *Config) { c.BlockCharts = true })
	d.resize(w, h)
	d.togglePanel()
	return d
}

func TestBlocksModeFromConfig(t *testing.T) {
	d := blocksTelemetry(t, 120, 40)
	if v := plain(d.view()); !strings.Contains(v, "1 of 7") || strings.ContainsFunc(v, isBraille) {
		t.Errorf("--charts blocks grid, want CPU Utilization's 1 of 7 and no Braille (R3 spec T7):\n%s", v)
	}
	d.key("enter")
	if v := plain(d.view()); !strings.Contains(v, "■ os.cpuUtilization.user") || strings.Contains(v, "user  at ") || !strings.Contains(v, "■ os.cpuUtilization.steal  no data") {
		t.Errorf("blocks full view with the cursor hidden, want a band per series named, without values:\n%s", v)
	}
	d.key("c")
	if v := plain(d.view()); !strings.Contains(v, "■ os.cpuUtilization.user  at ") {
		t.Errorf("blocks full view after c lacks user's stats heading:\n%s", v)
	}
}

func TestBlocksFullViewScrolls(t *testing.T) {
	d := blocksTelemetry(t, 120, 30)
	d.key("enter") // CPU Utilization, 7 series: not all fit
	v := plain(d.view())
	if !strings.Contains(v, "↑↓ ") || d.m.view.fullRoom == 0 || d.m.view.fullRoom >= 7 {
		t.Fatalf("room %d, want some of the 7 series and ↑↓ N more:\n%s", d.m.view.fullRoom, v)
	}
	for range 10 {
		d.key("down")
	}
	if top, want := d.m.view.fullTop, 7-d.m.view.fullRoom; top != want {
		t.Errorf("down past the end, top %d, want %d: the last series at the bottom", top, want)
	}
	d.key("up")
	if top, want := d.m.view.fullTop, 6-d.m.view.fullRoom; top != want {
		t.Errorf("then up, top %d, want %d: one step back at once", top, want)
	}
}

func TestFullStatsFitAt80x24WithTheCursor(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24) // the smallest cwdi draws
	d.key("right")   // Free Memory: its one series has data
	d.key("enter")
	if got := statLine(d.view()); got != "" {
		t.Errorf("80×24 with the cursor hidden, stat line %q, want none (R3 spec T6)", got)
	}
	d.key("c")
	got := statLine(d.view())
	if !strings.Contains(got, "  at ") {
		t.Fatalf("80×24 after c, stat line %q, want a value at the cursor, min and max:\n%s", got, plain(d.view()))
	}
	for _, l := range strings.Split(d.view(), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line %q is %d wide at 80 columns", plain(l), w)
		}
	}
}

func TestBrailleFullViewArrowsDoNothingWhenAllFit(t *testing.T) {
	d, _ := openTelemetry(t) // 40 lines: CPU Utilization's 7 stat lines fit
	d.key("enter")
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑↓") {
		t.Errorf("key bar %q offers ↑↓ with every stat line shown", bar)
	}
	d.key("down")
	if v := d.m.view; v.widget != 0 || v.fullTop != 0 || !v.full {
		t.Errorf("down in the Braille full view: widget %d, top %d, full %v; want nothing changed", v.widget, v.fullTop, v.full)
	}
}

func TestBrailleFullViewScrollsStats(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24) // the smallest cwdi draws
	d.key("enter")   // CPU Utilization, 7 series
	if v := plain(d.view()); !regexp.MustCompile(`↑↓ \d+ more`).MatchString(v) || !strings.Contains(v, "↑↓ scroll") {
		t.Fatalf("80×24 full view, want some stat lines, ↑↓ N more, and ↑↓ scroll offered:\n%s", v)
	}
	for range 10 {
		d.key("down")
	}
	if v := plain(d.view()); !strings.Contains(v, "■ os.cpuUtilization.nice") && !strings.Contains(v, "□ os.cpuUtilization.nice") {
		t.Errorf("scrolled down, want the last series named (R3 spec T6):\n%s", v)
	}
}

func TestFullViewScrollKeptInRangeOnResize(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24)
	d.key("enter") // CPU Utilization, 7 series
	d.view()
	for range 10 {
		d.key("down")
	}
	d.resize(80, 30) // more stats fit, not all
	d.view()
	if top, want := d.m.view.fullTop, 7-d.m.view.fullRoom; d.m.view.fullRoom >= 7 || top != want {
		t.Fatalf("after growing, top %d (room %d), want %d: the last series at the bottom", top, d.m.view.fullRoom, want)
	}
	d.key("up")
	if top, want := d.m.view.fullTop, 6-d.m.view.fullRoom; top != want {
		t.Errorf("then up, top %d, want %d: the first press moves", top, want)
	}
}

func TestCoarserPeriodNoteInFullView(t *testing.T) {
	d, _ := openTelemetry(t) // the fake's CloudWatch answers at 5 minutes
	d.key("right")           // Free Memory, from CloudWatch
	d.key("enter")
	if v := plain(d.view()); !strings.Contains(v, "CloudWatch: 5-minute points; it keeps 1-minute data for 15 days") {
		t.Errorf("Free Memory full size, want the period note (R3 spec T22):\n%s", v)
	}
	d.key("esc")
	d.key("left") // CPU Utilization, Performance Insights alone
	d.key("enter")
	if v := plain(d.view()); strings.Contains(v, "CloudWatch:") {
		t.Errorf("a widget with no CloudWatch series says CloudWatch's period:\n%s", v)
	}
}

func TestCWPeriodNote(t *testing.T) {
	for _, tc := range []struct {
		chart, cw time.Duration
		want      string
	}{
		{time.Minute, time.Minute, ""},
		{10 * time.Second, time.Minute, ""}, // CloudWatch's finest, not an old window
		{6 * time.Minute, 6 * time.Minute, ""},
		{time.Hour, time.Hour, ""},
		{time.Minute, 5 * time.Minute, "CloudWatch: 5-minute points; it keeps 1-minute data for 15 days"},
		{6 * time.Minute, 10 * time.Minute, "CloudWatch: 10-minute points; it keeps 1-minute data for 15 days"},
		{time.Minute, time.Hour, "CloudWatch: hourly points; it keeps 5-minute data for 63 days"},
		{61 * time.Minute, 65 * time.Minute, "CloudWatch: 65-minute points; it keeps 1-minute data for 15 days"},
		{90 * time.Minute, 2 * time.Hour, "CloudWatch: 2-hour points; it keeps 5-minute data for 63 days"},
	} {
		if got := cwPeriodNote(tc.chart, tc.cw); got != tc.want {
			t.Errorf("cwPeriodNote(%v, %v) = %q, want %q", tc.chart, tc.cw, got, tc.want)
		}
	}
}

func TestNarrowTerminalGrid(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24) // the smallest cwdi draws
	for _, l := range strings.Split(d.view(), "\n") {
		if lipgloss.Width(l) > 80 {
			t.Errorf("line %q wider than the terminal's 80", plain(l))
		}
	}
	if g := d.m.gridAt(10, 0); g.cols != 2 || g.width < widgetWidth {
		t.Errorf("grid at 80 columns: %d across, %d wide; want 2 of at least %d (R3 spec T4, T23)", g.cols, g.width, widgetWidth)
	}
}

func TestPIOffFullSize(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.togglePanel()
	d.key("right") // Free Memory, from CloudWatch
	d.key("enter")
	if !d.m.view.full || !strings.Contains(plain(d.view()), "■ FreeableMemory") {
		t.Errorf("enter on a PI-off instance's widget, want it full size:\n%s", plain(d.view()))
	}
	d.key("c") // no load chart: the cursor walks the widget's own points (T6)
	if got := statLine(d.view()); !strings.HasPrefix(got, "■ FreeableMemory  at ") {
		t.Errorf("PI off, after c, stat line %q, want FreeableMemory's value, min and max", got)
	}
	d.key("c")
	d.key("esc")
	if d.m.view.full || !d.m.view.telemetry {
		t.Error("esc, want the grid")
	}
	d.key("up") // CPU Utilization: Performance Insights is off, a note alone
	d.key("enter")
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑↓") {
		t.Errorf("key bar %q offers ↑↓ on a widget that shows only its note: nothing scrolls", bar)
	}
}
