package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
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
			d.key("tab")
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
	d.key("tab")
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
