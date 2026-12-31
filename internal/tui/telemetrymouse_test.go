package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// clickAt is a left click at x, y.
func clickAt(x, y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

// widgetX is a screen column inside the grid's column c: past the box's
// border and padding, a few cells into the widget.
func widgetX(d *driver, c int) int {
	g := d.m.gridAt(40, 0)
	return 2 + c*(g.width+1) + 3
}

func TestClickSelectsThenOpensAWidget(t *testing.T) {
	d, _ := openTelemetry(t)
	_, top := metricsBody(t, d)
	d.send(clickAt(widgetX(d, 1), top+3))
	if v := d.m.view; v.widget != 1 || v.full {
		t.Fatalf("click on Free Memory: widget %d, full %v; want it selected, not open (T30)", v.widget, v.full)
	}
	if !strings.Contains(d.view(), d.m.st.accent.Render("Free Memory")) {
		t.Errorf("click on Free Memory: its title isn't in the accent")
	}
	d.send(clickAt(widgetX(d, 1), top+3))
	if !d.m.view.full {
		t.Errorf("click on the selected widget didn't open it full size, as enter does (T30)")
	}
}

func TestClickBetweenWidgetsDoesNothing(t *testing.T) {
	d, _ := openTelemetry(t)
	_, top := metricsBody(t, d)
	g := d.m.gridAt(40, 0)
	d.send(clickAt(2+g.width, top+3)) // the space between the first two
	if v := d.m.view; v.widget != 0 || v.full {
		t.Errorf("click between widgets: widget %d, full %v; want nothing to change", v.widget, v.full)
	}
	// The last row holds one widget of three: the cells beside it.
	for range len(d.m.widgets()) - 1 {
		d.key("down")
	}
	body, top := metricsBody(t, d)
	last := -1
	for i, l := range body {
		if strings.Contains(l, "Deadlocks") {
			last = i
		}
	}
	if last < 0 {
		t.Fatalf("last widget not in view:\n%s", strings.Join(body, "\n"))
	}
	before := d.m.view.widget
	d.send(clickAt(widgetX(d, 2), top+1+last))
	if v := d.m.view; v.widget != before || v.full {
		t.Errorf("click beside the last widget: widget %d, full %v; want %d, not open", v.widget, v.full, before)
	}
}

func TestClickOnCutOffRowScrollsItWhole(t *testing.T) {
	d, _ := openTelemetry(t)
	_, top := metricsBody(t, d)
	d.send(clickAt(widgetX(d, 0), top+1+widgetHeight+1)) // the second row's cut-off lines
	if v := d.m.view; v.widget != 3 || v.full {
		t.Fatalf("click on the cut-off row's first widget: widget %d, full %v; want 3 selected (T30)", v.widget, v.full)
	}
	if body, _ := metricsBody(t, d); !selectedWhole(d, body) {
		t.Errorf("the selected row isn't whole after the click (T4):\n%s", strings.Join(body, "\n"))
	}
}

func TestClickOnFullSizeWidgetDoesNothing(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	_, top := metricsBody(t, d)
	d.send(clickAt(widgetX(d, 1), top+3))
	if v := d.m.view; !v.full || v.widget != 0 {
		t.Errorf("click on the full-size view: widget %d, full %v; want it left open on widget 0", v.widget, v.full)
	}
}

func TestClickSelectsThenGoesToAnEvent(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	y := lineOf(d.view(), "Completed failover")
	if y < 0 {
		t.Fatalf("no failover event on screen:\n%s", plain(d.view()))
	}
	d.send(click(y))
	if v := d.m.view; v.event != 1 || v.cursorOn {
		t.Fatalf("click on the failover: event %d, cursor %v; want it selected, the cursor off (T30)", v.event, v.cursorOn)
	}
	d.send(click(y))
	v := d.m.view
	g := d.m.chartGeometry()
	if !v.cursorOn || g.bar(v.cursorAt) != g.bar(someEvents().List[1].Time) {
		t.Errorf("click on the selected event: cursor %v at %v; want it on the event's bar (T30, T11)", v.cursorOn, v.cursorAt)
	}
	if !v.onEvents || !v.telemetry {
		t.Errorf("click on an event left the Events tab")
	}
}

// TestClickInTelemetryNeverReachesTheHiddenTable guards against a future
// click that could match Telemetry's lines: today's can't (event lines
// start with a date, and Metrics draws no › marker). The routing to
// telemetryClick is what the select-then-open tests above cover.
func TestClickInTelemetryNeverReachesTheHiddenTable(t *testing.T) {
	for _, events := range []bool{false, true} {
		d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
		if !events {
			d.key("8")
		}
		_, top := metricsBody(t, d)
		bottom := top + panelLines(d.view(), "Metrics (") - 1
		for y := top; y <= bottom; y++ {
			d.send(click(y))
			d.send(click(y))
			if d.m.screen != screenInstance || d.m.view.cursor != 0 || !d.m.view.telemetry {
				t.Fatalf("events %v, clicks on line %d: screen %v, table cursor %d, Telemetry %v; want Load analysis's hidden table untouched (T30)",
					events, y, d.m.screen, d.m.view.cursor, d.m.view.telemetry)
			}
			// Close a full-size widget, then the cursor, for the next line.
			for d.m.view.full || d.m.view.cursorOn {
				d.key("esc")
			}
		}
	}
}

func TestWheelMovesWidgetsAndEvents(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	d.send(wheel(tea.MouseWheelDown))
	if d.m.view.event != 1 {
		t.Errorf("wheel down on Events: event %d, want 1", d.m.view.event)
	}
	d.key("8")
	d.send(wheel(tea.MouseWheelDown))
	d.send(wheel(tea.MouseWheelDown))
	d.send(wheel(tea.MouseWheelUp))
	if d.m.view.widget != 3 {
		t.Errorf("wheel down, down, up on Metrics: widget %d, want 3, a row down", d.m.view.widget)
	}
}

// manyEvents are n events a second apart, the last a second before now,
// each note naming its index.
func manyEvents(n int) aws.Events {
	list := make([]aws.Event, 0, n)
	for k := range n {
		list = append(list, aws.Event{Time: testNow.Add(time.Duration(k-n) * time.Second), Message: fmt.Sprintf("event #%02d", k)})
	}
	return aws.Events{List: list}
}

func TestClickOnAWholeRowKeepsTheGridStill(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(240, 60) // two whole rows of six, then a cut-off one
	d.key("down")
	d.key("down") // widget 12: the third row, the grid one row down
	_, top := metricsBody(t, d)
	before := plain(d.view())
	d.send(clickAt(widgetX(d, 0), top+2)) // the upper whole row: widget 6
	if d.m.view.widget != 6 {
		t.Fatalf("click on the upper whole row: widget %d, want 6", d.m.view.widget)
	}
	if lineOf(before, "Vacuum") != lineOf(d.view(), "Vacuum") {
		t.Errorf("selecting a whole row scrolled the grid; want it still, so a second click opens the same widget")
	}
	d.send(clickAt(widgetX(d, 0), top+2))
	if v := d.m.view; !v.full || v.widget != 6 {
		t.Errorf("second click in the same place: widget %d, full %v; want 6 open full size (T30)", v.widget, v.full)
	}
}

func TestUpWithinTheViewKeepsTheGridStill(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(240, 60)
	d.key("down")
	d.key("down") // widget 12
	at := lineOf(d.view(), "Vacuum")
	d.key("up") // widget 6, a row up, still whole in view
	if got := lineOf(d.view(), "Vacuum"); got != at {
		t.Errorf("up within the view moved the grid: Vacuum's title on line %d, was %d", got, at)
	}
}

func TestClickOnAnEarlierEventKeepsTheListStill(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.EventsResult = manyEvents(40) })
	for range 39 {
		d.key("down")
	}
	y := lineOf(d.view(), "event #35")
	if y < 0 {
		t.Fatalf("event #35 not on screen:\n%s", plain(d.view()))
	}
	d.send(click(y))
	if d.m.view.event != 35 || lineOf(d.view(), "event #35") != y {
		t.Fatalf("click on event #35: event %d, now on line %d (was %d); want it selected and the list still", d.m.view.event, lineOf(d.view(), "event #35"), y)
	}
	d.send(click(y))
	if v := d.m.view; !v.cursorOn || v.event != 35 {
		t.Errorf("second click on event #35: event %d, cursor %v; want the cursor moved to it (T30)", v.event, v.cursorOn)
	}
}

func TestClickUnderStatusLinesSelectsTheWidgetClicked(t *testing.T) {
	d := staleTelemetry(t)
	_, top := metricsBody(t, d)
	d.send(clickAt(widgetX(d, 1), top+1)) // the first status line
	if d.m.view.widget != 0 {
		t.Fatalf("click on a status line: widget %d, want 0", d.m.view.widget)
	}
	d.send(clickAt(widgetX(d, 1), top+1+2)) // under both: the first row's titles
	if d.m.view.widget != 1 {
		t.Errorf("click on Free Memory's title under 2 status lines: widget %d, want 1 (T30)", d.m.view.widget)
	}
}

func TestClickOnTheBottomBorderDoesNothing(t *testing.T) {
	d, _ := openTelemetry(t)
	body, top := metricsBody(t, d)
	d.send(clickAt(widgetX(d, 1), top+1+len(body))) // the box's bottom border
	if v := d.m.view; v.widget != 0 || v.full {
		t.Errorf("click on the bottom border: widget %d, full %v; want nothing to change", v.widget, v.full)
	}
}

func TestClickUnderTheEventsDoesNothing(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	y := lineOf(d.view(), "Completed failover")
	d.send(click(y + 1)) // the blank line under the last event
	d.send(click(y + 1))
	if v := d.m.view; v.event != 0 || v.cursorOn {
		t.Errorf("clicks under the last event: event %d, cursor %v; want nothing to change", v.event, v.cursorOn)
	}
}

func TestClickOnAnEventUnderANote(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) {
		f.EventsResult = someEvents()
		f.EventsResult.ClusterErr = throttledCW
	})
	if lineOf(d.view(), "cluster events: ") < 0 {
		t.Fatalf("no cluster note on screen:\n%s", plain(d.view()))
	}
	d.send(click(lineOf(d.view(), "Completed failover")))
	if d.m.view.event != 1 {
		t.Errorf("click on the failover under a note: event %d, want 1 (T30)", d.m.view.event)
	}
}

// legendItemAt is the screen column and row of name's item in the full
// view's legend, or -1, -1.
func legendItemAt(v, name string) (x, y int) {
	rows, _ := screenLegend(v)
	all := strings.Split(plain(v), "\n")
	for _, r := range rows {
		line := []rune(all[r])
		for i := range line {
			if strings.HasPrefix(string(line[i:]), "■ "+name+" ") || strings.HasPrefix(string(line[i:]), "■ "+name+"  ") || string(line[i:]) == "■ "+name {
				return i, r
			}
		}
	}
	return -1, -1
}

// A click on a legend item chooses its series, as ↓ to it would, and a
// click on the chosen one clears it, as the console's legend toggles
// (R3 spec T6, T30).
func TestClickALegendItemChoosesItsSeries(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization, at 120×40
	labels := specFor(t, d, "CPU Utilization").Series
	want := len(labels) - 2
	name := labels[want].Label
	x, y := legendItemAt(d.view(), name)
	if x < 0 {
		t.Fatalf("no legend item %q:\n%s", name, plain(d.view()))
	}
	for _, at := range []int{x, x + 2, x + 1 + len([]rune(name))} { // its mark, its name, its last cell
		d.m.view.fullSel = -1
		d.send(clickAt(at, y))
		d.settleAll()
		if got := d.m.view.fullSel; got != want || !d.m.view.full {
			t.Errorf("click at column %d on %q: selection %d, full %v; want %d, the view kept", at, name, got, d.m.view.full, want)
		}
	}
	d.send(clickAt(x+2, y))
	d.settleAll()
	if got := d.m.view.fullSel; got != -1 {
		t.Errorf("click on the chosen item: selection %d, want it cleared", got)
	}
	d.send(clickAt(x-1, y)) // the gap before it
	d.settleAll()
	if got := d.m.view.fullSel; got != -1 {
		t.Errorf("click between items: selection %d, want nothing chosen", got)
	}
	d.send(clickAt(x+2, y-3)) // the plot
	d.settleAll()
	if got := d.m.view.fullSel; got != -1 || !d.m.view.full {
		t.Errorf("click on the plot: selection %d, full %v; want nothing chosen, the view kept", got, d.m.view.full)
	}
}

func TestItemSeries(t *testing.T) {
	series := []widgetSeries{{Label: "Read"}, {Label: "Read IOPS"}, {Label: "write\x1b[31m"}}
	for item, want := range map[string]int{
		"Read":           0,
		"Read 3":         0,
		"Read IOPS 3":    1,
		"Read IO…":       1,
		"Readers":        -1,
		"something else": -1,
	} {
		if got := itemSeries(item, series); got != want {
			t.Errorf("itemSeries(%q) = %d, want %d", item, got, want)
		}
	}
	// Matched as the legend draws it: sanitised.
	if item := sanitize.String(series[2].Label) + " 4"; itemSeries(item, series) != 2 {
		t.Errorf("itemSeries(%q) = %d, want 2", item, itemSeries(item, series))
	}
}

func TestFullChoiceUpdatesTheKeyBar(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization
	d.key("down")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc clear") {
		t.Errorf("key bar %q after ↓, want esc clear", bar)
	}
	d.key("esc")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc grid") {
		t.Errorf("key bar %q after esc, want esc grid", bar)
	}
	x, y := legendItemAt(d.view(), specFor(t, d, "CPU Utilization").Series[0].Label)
	d.send(clickAt(x+2, y))
	d.settleAll()
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc clear") {
		t.Errorf("key bar %q after a click on a legend item, want esc clear", bar)
	}
}

func TestBlocksFullViewClickChoosesNothing(t *testing.T) {
	d := blocksTelemetry(t, 120, 30)
	d.key("enter") // CPU Utilization: a heading per band
	lines := strings.Split(plain(d.view()), "\n")
	for y, l := range lines {
		if i := strings.Index(l, "■ os.cpuUtilization"); i >= 0 {
			d.send(clickAt(len([]rune(l[:i]))+2, y))
			d.settleAll()
			break
		}
	}
	if got := d.m.view.fullSel; got != -1 || !d.m.view.full {
		t.Errorf("blocks: click on a band's heading, selection %d, full %v; want nothing chosen", got, d.m.view.full)
	}
}

// A click on a legend item puts focus on the rows, as any click on a
// widget does (T30): from a tab row, the next → steps the choice, not
// the tabs.
func TestClickALegendItemFromATabRowFocusesTheRows(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization
	d.key("up")    // the sub-tab row
	x, y := legendItemAt(d.view(), specFor(t, d, "CPU Utilization").Series[0].Label)
	d.send(clickAt(x+2, y))
	d.settleAll()
	if d.m.focus() != focusRows || d.m.view.fullSel != 0 {
		t.Fatalf("click on a legend item from the tab row: focus %v, selection %d; want the rows, the first series", d.m.focus(), d.m.view.fullSel)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ series") || strings.Contains(bar, "←→ tabs") {
		t.Errorf("key bar %q, want ←→ series and no ←→ tabs", bar)
	}
	d.key("right")
	if v := d.m.view; v.fullSel != 1 || !v.full || v.onEvents {
		t.Errorf("right after the click: selection %d, full %v, events %v; want the choice stepped, the chart kept", v.fullSel, v.full, v.onEvents)
	}
}

// A click on a full chart's legend item never acts on the load chart's
// legend above it, even when a wait shares the item's name: only the
// line two under the load chart's time axis is its legend.
func TestClickAWidgetLegendItemLeavesTheLoadAlone(t *testing.T) {
	f := telemetryFake()
	f.LoadResult.BySlice[0].Name = "os.cpuUtilization.user" // a wait named as a series
	d := open(t, f)
	d.resize(120, 40)
	d.togglePanel()
	d.key("enter") // CPU Utilization
	x, y := legendItemAt(d.view(), "os.cpuUtilization.user")
	if x < 0 {
		t.Fatalf("no legend item for user:\n%s", plain(d.view()))
	}
	d.send(clickAt(x+2, y))
	d.settleAll()
	if d.m.view.only != "" || d.m.view.fullSel < 0 {
		t.Errorf("click on the widget's user: load alone %q, selection %d; want none, user chosen", d.m.view.only, d.m.view.fullSel)
	}
	x, y = loadLegendAt(t, d, "os.cpuUtilization.user")
	d.send(clickAt(x+2, y))
	if d.m.view.only != "os.cpuUtilization.user" {
		t.Errorf("click on the load legend's wait: alone %q, want it", d.m.view.only)
	}
}

// From a tab row neither the selected widget nor the selected event is
// drawn selected, so a click on it only selects it; the next opens it
// (T30, amended).
func TestClickFromATabRowOnTheSelectedWidgetOrEventOnlySelectsIt(t *testing.T) {
	d, _ := openTelemetry(t)
	_, top := metricsBody(t, d)
	d.key("up")
	if d.m.view.focus == focusRows || d.m.view.widget != 0 {
		t.Fatalf("focus %v widget %d, want a tab row, the first widget", d.m.view.focus, d.m.view.widget)
	}
	d.send(clickAt(widgetX(d, 0), top+3))
	if v := d.m.view; v.full || v.focus != focusRows || v.widget != 0 {
		t.Errorf("first click on the selected widget: full %v focus %v widget %d; want it selected, not open", v.full, v.focus, v.widget)
	}
	d.send(clickAt(widgetX(d, 0), top+3))
	if !d.m.view.full {
		t.Errorf("second click: the widget isn't full size")
	}

	e, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	y := lineOf(e.view(), "Backing up")
	e.key("up") // from the first event, selected as the list opens
	if e.m.view.focus == focusRows || e.m.view.event != 0 {
		t.Fatalf("focus %v event %d, want a tab row, the backup selected", e.m.view.focus, e.m.view.event)
	}
	e.send(click(y))
	if v := e.m.view; v.cursorOn || v.focus != focusRows || v.event != 0 {
		t.Errorf("first click on the selected event: cursor %v focus %v event %d; want it selected, the cursor off", v.cursorOn, v.focus, v.event)
	}
	e.send(click(y))
	if !e.m.view.cursorOn {
		t.Errorf("second click: the chart's cursor isn't on the event")
	}
}
