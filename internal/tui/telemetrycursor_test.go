package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
	"github.com/arinpro/cwdi/internal/tui/chart"
)

// openFullFreeMemory opens Free Memory full size on d, from the grid's
// first widget.
func openFullFreeMemory(d *driver) {
	d.key("right") // Free Memory, from CloudWatch
	d.key("enter")
}

// piOffFullSize is the PI-off instance's Free Memory full size, at w×h:
// no load chart for the cursor to follow.
func piOffFullSize(t *testing.T, w, h int) *driver {
	t.Helper()
	d, _ := openPIOff(t, func(*Config) {})
	d.resize(w, h)
	d.togglePanel()
	openFullFreeMemory(d)
	if !d.m.view.full {
		t.Fatalf("want Free Memory full size:\n%s", plain(d.view()))
	}
	return d
}

// noLoad makes f's load all missing points: PI on, nothing to draw.
func noLoad(f *awstest.Fake) {
	nan := pts(math.NaN(), math.NaN(), math.NaN(), math.NaN())
	f.LoadResult = aws.Load{Total: nan, BySlice: []aws.Series{{Name: "CPU", Points: nan}}, Other: nan}
}

// The full view's cursor steps through the chart's own points where
// there's no load chart to follow (R3 spec T6).
func TestFullCursorStepsItsOwnPointsWithoutLoad(t *testing.T) {
	piOff := func(t *testing.T) *driver { return piOffFullSize(t, 120, 40) }
	idle := func(t *testing.T) *driver {
		d, _ := openTelemetryWith(t, noLoad)
		openFullFreeMemory(d)
		return d
	}
	for name, open := range map[string]func(*testing.T) *driver{"PI off": piOff, "no load": idle} {
		t.Run(name, func(t *testing.T) {
			d := open(t)
			if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") {
				t.Errorf("key bar %q, want c cursor offered in the full view", bar)
			}
			d.key("c")
			newest := statLine(d.view())
			if !strings.HasPrefix(newest, "■ FreeableMemory  at ") || !strings.Contains(newest, "max ") {
				t.Fatalf("after c, stat line %q, want the value at the cursor, min and max:\n%s", newest, plain(d.view()))
			}
			if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ cursor") {
				t.Errorf("key bar %q with the cursor on, want ←→ cursor", bar)
			}
			d.key("left")
			if before := statLine(d.view()); before == newest || !strings.Contains(before, "  at ") {
				t.Errorf("after ←, stat line %q, want the point before %q", before, newest)
			}
			d.key("right")
			if got := statLine(d.view()); got != newest {
				t.Errorf("after → back, stat line %q, want %q", got, newest)
			}
			d.key("c")
			if got := statLine(d.view()); got != "" || d.m.view.cursorOn {
				t.Errorf("c again: stat line %q, cursor %v; want the values gone", got, d.m.view.cursorOn)
			}
		})
	}
}

func TestFullCursorWithoutLoadStopsAtTheEnds(t *testing.T) {
	d := piOffFullSize(t, 120, 40)
	d.key("c")
	newest := statLine(d.view())
	d.key("right")
	if got := statLine(d.view()); got != newest {
		t.Errorf("→ at the newest point with data: %q, want it to stay %q", got, newest)
	}
	n := periods(pointAxis(d.m.view.metrics.bounds))
	for range n + 5 {
		d.key("left")
	}
	first := statLine(d.view())
	if want := specFor(t, d, "Free Memory").pointTime(0, d.m.location()); !strings.Contains(first, "at "+want+" ") {
		t.Errorf("← past the start: %q, want the first point, %s", first, want)
	}
	if b := pointAxis(d.m.view.metrics.bounds); !d.m.view.cursorAt.Equal(b.Start) {
		t.Errorf("← past the start: cursor at %v, want the axis's start %v, not off it", d.m.view.cursorAt, b.Start)
	}
}

func TestEscFromFullHidesACursorWithoutLoad(t *testing.T) {
	d := piOffFullSize(t, 120, 40)
	d.key("c")
	d.key("esc")
	if v := d.m.view; v.full || v.cursorOn || !v.telemetry {
		t.Errorf("esc: full %v, cursor %v, telemetry %v; want the grid, the cursor hidden: it can't move there", v.full, v.cursorOn, v.telemetry)
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "cursor") {
		t.Errorf("grid key bar %q without load, want no cursor key", bar)
	}
}

func TestRefreshKeepsACursorWithoutLoad(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *driver{
		// The case that reaches a load result with no points.
		"no load": func(t *testing.T) *driver {
			d, _ := openTelemetryWith(t, noLoad)
			openFullFreeMemory(d)
			return d
		},
		"PI off": func(t *testing.T) *driver { return piOffFullSize(t, 120, 40) },
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t)
			d.key("c")
			d.send(press("r"))
			d.settleAll()
			if !d.m.view.cursorOn || !strings.Contains(statLine(d.view()), "  at ") {
				t.Errorf("after a refresh: cursor %v, stat line %q; want both kept", d.m.view.cursorOn, statLine(d.view()))
			}
		})
	}
}

func TestFullCursorWithoutLoadAt80x24(t *testing.T) {
	d := piOffFullSize(t, 80, 24) // the smallest cwdi draws
	d.key("c")
	if got := statLine(d.view()); !strings.Contains(got, "  at ") {
		t.Fatalf("80×24 after c, stat line %q, want the value at the cursor:\n%s", got, plain(d.view()))
	}
	for _, l := range strings.Split(d.view(), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line %q is %d wide at 80 columns", plain(l), w)
		}
	}
}

// A shown cursor whose time a refresh has left before the widgets'
// window is clamped to their first point, as the load chart clamps it
// to its first bar, so its values don't vanish (T5, T6).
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

// Every way out of the full view hides a cursor that walked its points:
// nothing else can move it without load (R3 spec T6).
func TestLeavingFullHidesACursorWithoutLoad(t *testing.T) {
	exits := map[string]func(d *driver){
		"9 to Events": func(d *driver) { d.key("9") },
		// From the full view the tab rows are reached by a click: ↑↓ scroll
		// its series there.
		"a click on Events":  func(d *driver) { clickText(d, "Events (") },
		"1 to Load analysis": func(d *driver) { d.key("1") }, // its own tab: switchPanel
		// Another tab: backAtTab's own path. Not settled, so its fetch's
		// results can't hide the cursor first.
		"2 to Load analysis":          func(d *driver) { d.send(press("2")) },
		"a click on DB Load Analysis": func(d *driver) { clickText(d, "DB Load Analysis") },
		"esc to the grid":             func(d *driver) { d.key("esc") },
	}
	opens := map[string]func(*testing.T) *driver{
		"PI off": func(t *testing.T) *driver { return piOffFullSize(t, 120, 40) },
		"no load": func(t *testing.T) *driver {
			d, _ := openTelemetryWith(t, noLoad)
			openFullFreeMemory(d)
			return d
		},
	}
	for on, open := range opens {
		for name, leave := range exits {
			if on == "PI off" && strings.HasSuffix(name, "to Load analysis") {
				continue // PI off has no Load analysis tabs for 1 to open
			}
			t.Run(on+", "+name, func(t *testing.T) {
				d := open(t)
				d.key("c")
				leave(d)
				if v := d.m.view; v.full || v.cursorOn {
					t.Fatalf("full %v, cursor %v; want the full view closed and its cursor hidden", v.full, v.cursorOn)
				}
				if bar := plain(lastLine(d.view())); strings.Contains(bar, "hide cursor") {
					t.Errorf("key bar %q, want no cursor to hide", bar)
				}
				d.key("8") // back to Metrics' grid
				before := d.m.view.widget
				d.key("right")
				if d.m.view.widget == before {
					t.Errorf("on the grid, → stayed on widget %d: want it to move between widgets", before)
				}
			})
		}
	}
}

// A refresh that leaves the open widget nothing to read hides its
// cursor, as one that brings no load hides the chart's.
func TestRefreshThatEmptiesTheWidgetHidesItsCursor(t *testing.T) {
	for name, empty := range map[string]func(*awstest.Fake){
		"no points": func(f *awstest.Fake) { f.MetricsResult = aws.Metrics{Period: 5 * time.Minute} },
		"denied":    func(f *awstest.Fake) { f.Errs = map[string]error{"Metrics": deniedCW} },
	} {
		t.Run(name, func(t *testing.T) {
			f := piOffFake()
			d := openConfig(t, f, func(*Config) {})
			d.resize(120, 40)
			d.togglePanel()
			openFullFreeMemory(d)
			d.key("c")
			if !d.m.view.cursorOn {
				t.Fatal("c: want the cursor on")
			}
			empty(f)
			d.send(press("r"))
			d.settleAll()
			if d.m.widgetCursor() {
				t.Fatalf("set-up: the refresh left Free Memory something to read:\n%s", plain(d.view()))
			}
			if d.m.view.cursorOn {
				t.Errorf("cursor still on with nothing to read or move:\n%s", plain(d.view()))
			}
			d.key("esc")
			before := d.m.view.widget
			d.key("right")
			if d.m.view.widget == before {
				t.Errorf("back on the grid, → stayed on widget %d", before)
			}
		})
	}
}

// clickText clicks the first cell of text's first appearance on screen,
// and settles what that starts.
func clickText(d *driver, text string) {
	d.t.Helper()
	for y, l := range strings.Split(plain(d.view()), "\n") {
		if before, _, ok := strings.Cut(l, text); ok {
			d.send(clickAt(lipgloss.Width(before), y))
			d.settleAll()
			return
		}
	}
	d.t.Fatalf("no %q on screen:\n%s", text, plain(d.view()))
}

// A failed load call is no load chart to follow: the full view's c
// walks the widget, so its values can still be read (T6).
func TestFailedLoadLetsCWalkTheWidget(t *testing.T) {
	d, _ := openTelemetryWith(t, func(f *awstest.Fake) { f.Errs = map[string]error{"Load": throttledPI} })
	openFullFreeMemory(d)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") {
		t.Errorf("full view after a failed load, key bar %q, want c cursor", bar)
	}
	d.key("c")
	if got := statLine(d.view()); !strings.HasPrefix(got, "■ FreeableMemory  at ") {
		t.Errorf("after c, stat line %q, want FreeableMemory's value, min and max", got)
	}
}

// A slice change whose load call fails leaves the chart's cursor
// nothing to stand on: it goes, as a load with no points hides it, and
// the grid keeps ←→ between widgets.
func TestFailedSliceLoadHidesTheCursor(t *testing.T) {
	d, f := openSlices(t, aws.GroupUsers)
	d.key("c")
	if !d.m.view.cursorOn {
		t.Fatal("c: want the cursor on")
	}
	f.Errs = map[string]error{"Load": throttledPI}
	d.key("b")
	if d.m.view.cursorOn {
		t.Errorf("the slice's load failed, cursor still on:\n%s", plain(d.view()))
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "hide cursor") {
		t.Errorf("key bar %q, want no cursor to hide", bar)
	}
	d.key("8")
	before := d.m.view.widget
	d.key("right")
	if d.m.view.widget == before {
		t.Errorf("on Metrics' grid, → stayed on widget %d", before)
	}
}

// A full view opened before its widget's data offers c once the data
// comes: Update brings the keys up to date after every message (T6).
func TestFullViewOffersCOnceItsDataComes(t *testing.T) {
	f := piOffFake()
	d := openConfig(t, f, func(*Config) {})
	d.resize(120, 40)
	f.Block, f.BlockOnly = make(chan struct{}), map[string]bool{"Metrics": true}
	for d.m.view.focus != focusTop {
		d.send(press("up"))
	}
	d.send(press("right")) // Telemetry, its CloudWatch call held
	waitFor(t, func() bool { return f.Calls("Metrics") == 1 })
	for d.m.view.focus != focusRows {
		d.send(press("down"))
	}
	d.send(press("right")) // Free Memory, its data held
	d.send(press("enter"))
	if !d.m.view.full || d.m.keys.Cursor.Enabled() {
		t.Fatalf("set-up: full %v, c offered %v; want the full view open before its data, without c", d.m.view.full, d.m.keys.Cursor.Enabled())
	}
	close(f.Block)
	d.settleAll()
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "c cursor") {
		t.Errorf("Free Memory's data came, key bar %q, want c cursor", bar)
	}
}

// A refresh over an answer with no points is still no load: while its
// load call is in flight, the widget's cursor keeps c and ←→, and esc
// hides it (T6).
func TestRefreshInFlightKeepsTheWidgetCursor(t *testing.T) {
	d, f := openTelemetryWith(t, noLoad)
	openFullFreeMemory(d)
	d.key("c")
	before := f.Calls("Load")
	f.Block, f.BlockOnly = make(chan struct{}), map[string]bool{"Load": true}
	d.send(press("r"))
	waitFor(t, func() bool { return f.Calls("Load") == before+1 })
	if !d.m.keys.Cursor.Enabled() || !d.m.keys.Left.Enabled() {
		t.Errorf("refresh in flight: c offered %v, ← offered %v; want both", d.m.keys.Cursor.Enabled(), d.m.keys.Left.Enabled())
	}
	at := statLine(d.view())
	d.send(press("left"))
	if got := statLine(d.view()); got == at {
		t.Errorf("refresh in flight, ← left the stat line at %q", got)
	}
	d.send(press("esc"))
	if d.m.view.full || d.m.view.cursorOn {
		t.Errorf("refresh in flight, esc: full %v, cursor %v; want the grid, the cursor hidden", d.m.view.full, d.m.view.cursorOn)
	}
	close(f.Block)
	d.settleAll()
}

// minutes is FreeableMemory at 1-minute points over the five minutes
// before testNow, a different value each: CloudWatch's finest.
func minutes(f *awstest.Fake) {
	var points []aws.Point
	for k := 5; k >= 1; k-- {
		points = append(points, aws.Point{Time: testNow.Add(-time.Duration(k) * time.Minute), Value: float64(10-k) * 1e9})
	}
	f.MetricsResult = aws.Metrics{Period: time.Minute, Series: []aws.CWSeries{
		{Metric: aws.CWMetric{Name: "FreeableMemory", Stat: "Average"}, Points: points},
	}}
}

// On a window short enough for an axis of seconds, ←→ step one of
// CloudWatch's minutes, from its start, not one second of it (T6).
func TestWidgetCursorStepsCloudWatchsOwnPoints(t *testing.T) {
	f := piOffFake()
	minutes(f)
	d := openConfig(t, f, func(c *Config) { c.Range = timerange.Relative(5 * time.Minute) })
	d.resize(120, 40)
	d.togglePanel()
	openFullFreeMemory(d)
	if p := pointAxis(d.m.view.metrics.bounds).Period; p >= time.Minute {
		t.Fatalf("set-up: the axis's period is %v, want under a minute", p)
	}
	d.key("c")
	if want := testNow.Add(-time.Minute); !d.m.view.cursorAt.Equal(want) {
		t.Errorf("c: cursor at %v, want %v, the newest minute's start", d.m.view.cursorAt, want)
	}
	newest := statLine(d.view())
	d.key("left")
	if want := testNow.Add(-2 * time.Minute); !d.m.view.cursorAt.Equal(want) {
		t.Errorf("←: cursor at %v, want %v, the minute before", d.m.view.cursorAt, want)
	}
	if got := statLine(d.view()); got == newest || !strings.Contains(got, "at 11:58:00 7.45GB") {
		t.Errorf("←: stat line %q, want the minute before's 8e9 bytes, 7.45GB", got)
	}
	d.key("right")
	if want := testNow.Add(-time.Minute); !d.m.view.cursorAt.Equal(want) {
		t.Errorf("→: cursor at %v, want %v, the newest minute again", d.m.view.cursorAt, want)
	}
}

// On a long window, with more points than cells, ←→ step a drawn
// column, a cell of Braille or a bar of blocks, so every press moves
// the highlight (T6).
func TestWidgetCursorStepsADrawnColumn(t *testing.T) {
	for _, blocks := range []bool{false, true} {
		t.Run(map[bool]string{false: "Braille", true: "blocks"}[blocks], func(t *testing.T) {
			d, _ := openPIOff(t, func(c *Config) {
				c.Range = timerange.Relative(24 * time.Hour)
				c.BlockCharts = blocks
			})
			d.togglePanel()
			openFullFreeMemory(d)
			d.key("c")
			d.view() // as every frame: ←→ step what it drew
			n, cols := specFor(t, d, "Free Memory").Points, d.m.view.fullCols
			if cols <= 0 || n <= cols {
				t.Fatalf("set-up: %d points across %d cells, want more points than cells", n, cols)
			}
			// Which column, or bar, a point is drawn in.
			drawnIn := chart.LayLine(n, cols).Col
			if blocks {
				drawnIn = chart.Lay(n, cols).BarOf
			}
			for range 3 {
				before := specFor(t, d, "Free Memory").Cursor
				d.key("left")
				d.view()
				after := specFor(t, d, "Free Memory").Cursor
				if drawnIn(after) == drawnIn(before) {
					t.Errorf("← from point %d to %d stayed in column %d", before, after, drawnIn(before))
				}
			}
		})
	}
}

func TestWholePointsCoversAColumnInSourcePoints(t *testing.T) {
	for _, tc := range []struct{ col, per, want int }{
		{1, 1, 1},     // an axis point a column, no coarser source
		{4, 1, 4},     // a column of 4 axis points
		{3, 60, 60},   // a column inside a source point: the whole point
		{60, 60, 60},  // a column exactly one
		{90, 60, 120}, // a column and a half: two, not 90, so → undoes ←
	} {
		if got := wholePoints(tc.col, tc.per); got != tc.want {
			t.Errorf("wholePoints(%d, %d) = %d, want %d", tc.col, tc.per, got, tc.want)
		}
	}
}
