package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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
	if d.m.view.widget != 1 {
		t.Errorf("wheel down, down, up on Metrics: widget %d, want 1", d.m.view.widget)
	}
}
