package tui

import (
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// noLoad makes f's load all missing points: PI on, nothing to draw.
func noLoad(f *awstest.Fake) {
	nan := pts(math.NaN(), math.NaN(), math.NaN(), math.NaN())
	f.LoadResult = aws.Load{Total: nan, BySlice: []aws.Series{{Name: "CPU", Points: nan}}, Other: nan}
}

// latestValue is Free Memory's legend with its latest value.
var latestValue = regexp.MustCompile(`^■ FreeableMemory \d`)

// Where there's no load chart for a cursor, PI off, no load in the
// window or a failed load call, the full view's legend reads each
// series' latest point, as c isn't offered to choose one (T6).
func TestFullViewWithoutLoadShowsTheLatest(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *driver{
		"PI off": func(t *testing.T) *driver {
			d, _ := openPIOff(t, func(*Config) {})
			d.togglePanel()
			return d
		},
		"no load": func(t *testing.T) *driver {
			d, _ := openTelemetryWith(t, noLoad)
			return d
		},
		"failed load": func(t *testing.T) *driver {
			d, _ := openTelemetryWith(t, func(f *awstest.Fake) { f.Errs = map[string]error{"Load": throttledPI} })
			return d
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t)
			d.key("right") // Free Memory, from CloudWatch
			d.key("enter")
			if got := legendText(d.view()); !latestValue.MatchString(got) {
				t.Errorf("full view, legend %q, want FreeableMemory's latest value", got)
			}
			if bar := plain(lastLine(d.view())); strings.Contains(bar, "cursor") {
				t.Errorf("key bar %q offers a cursor without a load chart", bar)
			}
		})
	}
}

func TestFullViewWithoutLoadFitsAt80x24(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.resize(80, 24) // the smallest cwdi draws
	d.togglePanel()
	d.key("right")
	d.key("enter")
	if got := legendText(d.view()); !latestValue.MatchString(got) {
		t.Fatalf("80×24, legend %q, want the latest value:\n%s", got, plain(d.view()))
	}
	for _, l := range strings.Split(d.view(), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line %q is %d wide at 80 columns", plain(l), w)
		}
	}
}

// A shown cursor whose time a refresh has left off the widgets' window
// is clamped to its nearer end, as the load chart clamps it to a bar,
// so its values don't vanish (T5, T6).
func TestShownCursorClampsToTheWidgetsAxis(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("c")
	d.m.view.cursorAt = d.m.view.metrics.bounds.Start.Add(-time.Hour)
	if got := specFor(t, d, "Free Memory").Cursor; got != 0 {
		t.Errorf("cursor before the window: widget cursor %d, want 0, its first point", got)
	}
	d.m.view.cursorAt = d.m.view.metrics.bounds.End.Add(time.Hour)
	if got, n := specFor(t, d, "Free Memory").Cursor, periods(pointAxis(d.m.view.metrics.bounds)); got != n-1 {
		t.Errorf("cursor after the window: widget cursor %d, want %d, its last point", got, n-1)
	}
	d.m.view.cursorOn = false
	if got := specFor(t, d, "Free Memory").Cursor; got != -1 {
		t.Errorf("cursor hidden: widget cursor %d, want -1", got)
	}
}

// A slice change starts the load afresh: until it answers there's no
// load chart for a cursor, so with the cursor hidden the latest values
// show, and names alone again once it's drawn (T6).
func TestSliceChangeShowsTheLatestUntilTheLoadComes(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("right") // Free Memory, from CloudWatch
	d.key("enter")
	if got := legendText(d.view()); got != "■ FreeableMemory" {
		t.Fatalf("set-up: with load, legend %q, want the name alone", got)
	}
	d.send(press("b")) // the next slice; its load call not yet answered
	if got := legendText(d.view()); !latestValue.MatchString(got) || d.m.keys.Cursor.Enabled() {
		t.Errorf("load on its way: legend %q, c offered %v; want the latest value and no c", got, d.m.keys.Cursor.Enabled())
	}
	d.settleAll()
	if got := legendText(d.view()); got != "■ FreeableMemory" || !d.m.keys.Cursor.Enabled() {
		t.Errorf("load drawn: legend %q, c offered %v; want names only and c", got, d.m.keys.Cursor.Enabled())
	}
}
