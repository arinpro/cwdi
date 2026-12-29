package tui

import (
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

// togglePanel switches the panel under the chart as m did before ADR
// 0021: ↑ until focus is on the top row, tab, then esc back to the rows.
// None of those makes a call but tab's (T27).
func (d *driver) togglePanel() {
	d.t.Helper()
	for range 200 {
		if d.m.view.focus == focusTop {
			break
		}
		d.key("up")
	}
	if d.m.view.focus != focusTop {
		d.t.Fatalf("↑ never reached the top row; focus %v", d.m.view.focus)
	}
	d.key("tab")
	d.key("esc")
}

func TestUpOnFirstRowClimbsToSubThenTop(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("down") // the second row
	before := calls(f)
	for _, want := range []focusLevel{focusRows, focusRows, focusSub, focusTop, focusTop} {
		if got := d.m.view.focus; got != want {
			t.Fatalf("focus %v, want %v (T29)", got, want)
		}
		d.key("up")
	}
	if d.m.view.cursor != 0 {
		t.Errorf("cursor %d after climbing, want 0", d.m.view.cursor)
	}
	for _, want := range []focusLevel{focusSub, focusRows, focusRows} {
		d.key("down")
		if got := d.m.view.focus; got != want {
			t.Fatalf("↓: focus %v, want %v (T29)", got, want)
		}
	}
	if d.m.view.cursor != 1 {
		t.Errorf("↓ from the sub row moved the cursor too: %d, want 1", d.m.view.cursor)
	}
	wantCalls(t, "focus moves", made(f, before), map[string]int{})
}

func TestTabOnTopRowSwitchesPanels(t *testing.T) {
	d, f := openTelemetryFromRows(t)
	d.key("up")
	d.key("up")
	before := calls(f)
	d.key("tab")
	if !d.m.view.telemetry || d.m.view.focus != focusTop {
		t.Fatalf("tab on the top row: telemetry %v, focus %v; want Telemetry, focus kept", d.m.view.telemetry, d.m.view.focus)
	}
	wantCalls(t, "tab on the top row, first time", made(f, before), map[string]int{"Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
	before = calls(f)
	d.key("shift+tab")
	if d.m.view.telemetry {
		t.Fatalf("shift+tab on the top row, want Load analysis back")
	}
	d.key("tab")
	wantCalls(t, "back and forth on the top row, up to date", made(f, before), map[string]int{})
}

// openTelemetryFromRows is telemetryFake's view at 120×40 on Load
// analysis, focus on its rows.
func openTelemetryFromRows(t *testing.T) (*driver, *awstest.Fake) {
	t.Helper()
	f := telemetryFake()
	d := open(t, f)
	d.resize(120, 40)
	return d, f
}

func TestTabOnSubRowCyclesTheOpenPanelsTabs(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("up")
	before := calls(f)
	d.key("shift+tab")
	if d.m.view.tab != aws.GroupHosts || d.m.view.focus != focusSub {
		t.Fatalf("shift+tab on the sub row: tab %v focus %v, want hosts, focus kept", d.m.view.tab, d.m.view.focus)
	}
	wantCalls(t, "a tab change", made(f, before), map[string]int{"Top": 1})
}

func TestEscOnTabRowReturnsToRows(t *testing.T) {
	d, _ := openTabs(t)
	d.key("up")
	d.key("up")
	d.key("esc")
	if d.m.screen != screenInstance || d.m.view.focus != focusRows {
		t.Errorf("esc on the top row: screen %v focus %v, want the view, focus on the rows", d.m.screen, d.m.view.focus)
	}
}

func TestUpOnMetricsTopRowClimbsFromAnyColumn(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("right") // the top row's second widget
	d.key("down")  // the second row's
	d.key("up")
	if d.m.view.focus != focusRows || d.m.view.widget != 1 {
		t.Fatalf("↑ from the second row: focus %v widget %d, want the rows, widget 1", d.m.view.focus, d.m.view.widget)
	}
	d.key("up")
	if d.m.view.focus != focusSub || d.m.view.widget != 1 {
		t.Errorf("↑ on the top row's second widget: focus %v widget %d, want the sub row, widget kept (T29)", d.m.view.focus, d.m.view.widget)
	}
}

func TestUpOnFirstEventClimbs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events aws.Events
	}{{"events", someEvents()}, {"none", aws.Events{}}} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := openEvents(t, 120, 40, func(f *awstest.Fake) { f.EventsResult = tc.events })
			if len(tc.events.List) > 0 {
				d.key("down")
				d.key("up")
				if d.m.view.focus != focusRows || d.m.view.event != 0 {
					t.Fatalf("↑ from the second event: focus %v event %d, want the rows, event 0", d.m.view.focus, d.m.view.event)
				}
			}
			d.key("up")
			if d.m.view.focus != focusSub {
				t.Errorf("↑ on the first event: focus %v, want the sub row (T29)", d.m.view.focus)
			}
		})
	}
}

func TestPIOffSkipsTheMissingSubRow(t *testing.T) {
	d, f := openPIOff(t, func(*Config) {})
	d.key("up")
	if d.m.view.focus != focusTop {
		t.Fatalf("↑ on PI-off Load analysis: focus %v, want the top row (no sub row, T29)", d.m.view.focus)
	}
	before := calls(f)
	d.key("tab")
	if !d.m.view.telemetry {
		t.Fatalf("tab on the top row with PI off, want Telemetry")
	}
	if made(f, before)["Metrics"] != 1 {
		t.Errorf("Telemetry with PI off made %v, want its Metrics call", made(f, before))
	}
	d.key("down")
	if d.m.view.focus != focusSub {
		t.Errorf("↓ from the top in PI-off Telemetry: focus %v, want its sub row", d.m.view.focus)
	}
	d.key("up")
	d.key("tab")
	d.key("down")
	if d.m.view.telemetry || d.m.view.focus != focusRows {
		t.Errorf("back on PI-off Load analysis, ↓ from the top: telemetry %v focus %v, want the rows", d.m.view.telemetry, d.m.view.focus)
	}
}

func TestFullSizeWidgetKeepsFocus(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("up")
	if !d.m.view.full || d.m.view.focus != focusRows {
		t.Errorf("↑ in a full-size widget: full %v focus %v, want it scrolling, focus kept (T29)", d.m.view.full, d.m.view.focus)
	}
}

// onTopRow is openTabs' view with focus moved to the top row.
func onTopRow(t *testing.T) *driver {
	t.Helper()
	d, _ := openTabs(t, aws.GroupHosts)
	d.key("up")
	d.key("up")
	if d.m.view.focus != focusTop {
		t.Fatalf("focus %v, want the top row", d.m.view.focus)
	}
	return d
}

func TestRowKeysOnTabRowReturnToRowsAndAct(t *testing.T) {
	for _, tc := range []struct {
		key  string
		acts func(*driver) bool
	}{
		{"/", func(d *driver) bool { return d.m.view.filtering }},
		{"s", func(d *driver) bool { return d.m.sort().by == sortCalls }},
		{"space", func(d *driver) bool { return d.m.view.scope != nil }},
		{"enter", func(d *driver) bool { return d.m.screen == screenSQL }},
		{"G", func(d *driver) bool { return d.m.view.cursor == len(d.m.lines())-1 }},
		{"2", func(d *driver) bool { return d.m.view.tab == aws.GroupWaits }},
		{"8", func(d *driver) bool { return d.m.view.telemetry && !d.m.view.onEvents }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			d := onTopRow(t)
			d.key(tc.key)
			if d.m.view.focus != focusRows {
				t.Errorf("%s on the top row: focus %v, want the rows (T29)", tc.key, d.m.view.focus)
			}
			if !tc.acts(d) {
				t.Errorf("%s on the top row didn't act as on the rows (T29)", tc.key)
			}
		})
	}
}

func TestOtherKeysOnTabRowKeepFocus(t *testing.T) {
	d := onTopRow(t)
	d.key("left")
	if !d.m.view.cursorOn || d.m.view.focus != focusTop {
		t.Errorf("← on the top row: cursor %v focus %v, want the cursor shown, focus kept (T29)", d.m.view.cursorOn, d.m.view.focus)
	}
	d.key("esc") // focus back first, the cursor stays
	if !d.m.view.cursorOn || d.m.view.focus != focusRows {
		t.Errorf("esc on the top row: cursor %v focus %v, want focus on the rows, cursor kept", d.m.view.cursorOn, d.m.view.focus)
	}
}

func TestRangeChangePutsFocusOnRows(t *testing.T) {
	d := onTopRow(t)
	d.key("tab")
	d.run(d.m.applyRange(timerange.Relative(15 * time.Minute)))
	d.settleAll()
	if !d.m.view.telemetry || d.m.view.focus != focusRows {
		t.Errorf("range change: telemetry %v focus %v, want Telemetry kept, focus on the rows (T29)", d.m.view.telemetry, d.m.view.focus)
	}
}

func TestAnotherInstancePutsFocusOnRows(t *testing.T) {
	f := telemetryFake()
	second := viewInst()
	second.ID, second.ResourceID = "db-2", "db-RES2"
	f.Pages = [][]aws.Instance{{viewInst(), second}}
	d := open(t, f)
	d.key("up")
	d.key("up")
	d.key("tab")
	openSecond(d)
	if v := d.m.view; v.telemetry || v.focus != focusRows {
		t.Errorf("another instance: telemetry %v focus %v, want Load analysis, focus on the rows (T27, T29)", v.telemetry, v.focus)
	}
}
