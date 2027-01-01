package tui

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
	"github.com/arinpro/cwdi/internal/timerange"
)

// togglePanel switches the panel under the chart as m did before ADR
// 0021: ↑ until focus is on the top row, → or ← to the other panel, then
// ↓ until it's back on the rows. None of those makes a call but the
// switch's (T27).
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
	if d.m.view.telemetry {
		d.key("left")
	} else {
		d.key("right")
	}
	for range 3 {
		if d.m.view.focus == focusRows {
			return
		}
		d.key("down")
	}
	d.t.Fatalf("↓ never reached the rows; focus %v", d.m.view.focus)
}

// stepTab does what tab and shift+tab did before ADR 0021's amendment:
// focus on the open panel's sub row, as ↑ from the first row puts it,
// then k ("right" or "left") there, then ↓ back to the rows.
func (d *driver) stepTab(k string) {
	d.t.Helper()
	d.m.setFocus(focusSub)
	d.key(k)
	d.key("down")
}

// openTelemetryFresh is telemetryFake's view at 120×40, as it opens: on
// Load analysis, focus on its Top SQL tab.
func openTelemetryFresh(t *testing.T) (*driver, *awstest.Fake) {
	t.Helper()
	f := telemetryFake()
	d := openFresh(t, f, func(*Config) {})
	d.resize(120, 40)
	return d, f
}

// openTabsFresh is openTabs' view as it opens, focus on Top SQL.
func openTabsFresh(t *testing.T, groups ...aws.Group) (*driver, *awstest.Fake) {
	t.Helper()
	f := tabsFake(groups...)
	d := openFresh(t, f, func(*Config) {})
	d.resize(140, 40)
	return d, f
}

// onTopRow is openTabs' view with focus moved to the top row.
func onTopRow(t *testing.T) *driver {
	t.Helper()
	d, _ := openTabsFresh(t, aws.GroupHosts)
	d.key("up")
	if d.m.view.focus != focusTop {
		t.Fatalf("focus %v, want the top row", d.m.view.focus)
	}
	return d
}

// onRows is openTabs' view, focus on its rows.
func onRows(t *testing.T) *driver {
	t.Helper()
	d, _ := openTabs(t)
	return d
}

func TestOpeningFocusesTheTopSQLTab(t *testing.T) {
	d, _ := openTabsFresh(t, aws.GroupHosts)
	if d.m.view.focus != focusSub || d.m.view.tab != aws.GroupSQL {
		t.Fatalf("opened with focus %v on tab %v, want the sub row on Top SQL, as the console (T29)", d.m.view.focus, d.m.view.tab)
	}
	if !strings.Contains(d.view(), d.m.st.focusPill.Render(" Top SQL ")) {
		t.Errorf("Top SQL isn't drawn as the focused tab on opening")
	}
	p := openFresh(t, piOffFake(), func(*Config) {})
	if p.m.view.focus != focusTop {
		t.Errorf("PI off opened with focus %v, want the top row: Load analysis has no sub row (T29)", p.m.view.focus)
	}
}

func TestDownEntersTheRowsAtTheFirst(t *testing.T) {
	d, f := openTabsFresh(t)
	before := calls(f)
	d.key("down")
	if d.m.view.focus != focusRows || d.m.view.cursor != 0 {
		t.Fatalf("↓ from the sub row: focus %v cursor %d, want the rows, first row (T29)", d.m.view.focus, d.m.view.cursor)
	}
	d.key("down")
	if d.m.view.cursor != 1 {
		t.Errorf("↓ on the rows: cursor %d, want 1", d.m.view.cursor)
	}
	wantCalls(t, "↓", made(f, before), map[string]int{})
}

func TestUpOnFirstRowClimbsToSubThenTop(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.key("down")
	d.key("down") // the second row
	before := calls(f)
	for _, want := range []focusLevel{focusRows, focusRows, focusSub, focusTop, focusLegend, focusLegend} {
		if got := d.m.view.focus; got != want {
			t.Fatalf("focus %v, want %v (T29)", got, want)
		}
		d.key("up")
	}
	if d.m.view.cursor != 0 {
		t.Errorf("cursor %d after climbing, want 0", d.m.view.cursor)
	}
	for _, want := range []focusLevel{focusTop, focusSub, focusRows} {
		d.key("down")
		if got := d.m.view.focus; got != want {
			t.Fatalf("↓: focus %v, want %v (T29)", got, want)
		}
	}
	wantCalls(t, "focus moves", made(f, before), map[string]int{})
}

func TestArrowsOnSubRowStepTheTabs(t *testing.T) {
	d, f := openTabsFresh(t, aws.GroupHosts)
	for _, step := range []struct {
		key  string
		want aws.Group
		tops int
	}{{"right", aws.GroupWaits, 1}, {"l", aws.GroupHosts, 1}, {"right", aws.GroupHosts, 0}, {"left", aws.GroupWaits, 1}, {"h", aws.GroupSQL, 1}, {"left", aws.GroupSQL, 0}} {
		before := calls(f)
		d.key(step.key)
		if d.m.view.tab != step.want || d.m.view.focus != focusSub {
			t.Fatalf("%s on the sub row: tab %v focus %v, want %v, focus kept (T29)", step.key, d.m.view.tab, d.m.view.focus, step.want)
		}
		if n := made(f, before)["Top"]; n != step.tops {
			t.Errorf("%s to %v made %d Top calls, want %d (T27; none past the ends)", step.key, step.want, n, step.tops)
		}
	}
}

func TestArrowsOnTopRowSwitchPanels(t *testing.T) {
	d, f := openTelemetryFresh(t)
	d.key("up")
	before := calls(f)
	d.key("right")
	if !d.m.view.telemetry || d.m.view.focus != focusTop {
		t.Fatalf("→ on the top row: telemetry %v focus %v; want Telemetry, focus kept", d.m.view.telemetry, d.m.view.focus)
	}
	wantCalls(t, "→ on the top row, first time", made(f, before), map[string]int{"Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
	before = calls(f)
	d.key("right") // the last tab: nothing
	if !d.m.view.telemetry {
		t.Fatalf("→ on the top row's last tab, want it kept: no wrap")
	}
	d.key("left")
	d.key("left") // the first tab: nothing
	if d.m.view.telemetry {
		t.Fatalf("← ← on the top row, want Load analysis kept")
	}
	d.key("right")
	wantCalls(t, "back and forth on the top row, up to date", made(f, before), map[string]int{})
}

func TestArrowsOnTelemetrySubRowSwitchItsTabs(t *testing.T) {
	d, f := openTelemetry(t)
	d.key("up") // the grid's top row: up to Metrics · Events
	before := calls(f)
	for _, step := range []struct {
		key    string
		events bool
	}{{"right", true}, {"right", true}, {"left", false}, {"left", false}} {
		d.key(step.key)
		if d.m.view.onEvents != step.events || d.m.view.focus != focusSub {
			t.Fatalf("%s on Telemetry's sub row: Events %v focus %v, want Events %v, focus kept; no wrap past an end", step.key, d.m.view.onEvents, d.m.view.focus, step.events)
		}
	}
	wantCalls(t, "←→ within Telemetry", made(f, before), map[string]int{})
}

func TestTabKeyIsGone(t *testing.T) {
	d, f := openTabsFresh(t, aws.GroupHosts)
	d.resize(224, 40)
	before := calls(f)
	for _, k := range []string{"tab", "shift+tab", "down", "tab", "shift+tab"} {
		d.key(k)
	}
	if d.m.view.tab != aws.GroupSQL {
		t.Errorf("tab and shift+tab moved to %v; they do nothing now (ADR 0021, amended)", d.m.view.tab)
	}
	wantCalls(t, "tab and shift+tab", made(f, before), map[string]int{})
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "tab ") {
		t.Errorf("key bar %q still offers tab", bar)
	}
	d.key("?")
	if v := plain(d.view()); regexp.MustCompile(`(│ |\s{2})tab(/⇧tab)?\s{2,}[a-z]`).MatchString(v) {
		t.Errorf("? help still offers tab:\n%s", v)
	}
}

func TestEscOnTabRowUnwindsAsOnRows(t *testing.T) {
	d, _ := openTabsFresh(t)
	d.key("c")
	d.key("up") // c took focus to the rows; back to the sub row
	d.key("esc")
	if d.m.view.cursorOn || d.m.screen != screenInstance || d.m.view.focus != focusSub {
		t.Fatalf("esc on the sub row with the cursor: cursor %v screen %v focus %v; want it hidden, nothing else (T29)", d.m.view.cursorOn, d.m.screen, d.m.view.focus)
	}
	d.key("esc")
	if d.m.screen != screenList {
		t.Errorf("second esc on the sub row: screen %v, want the list, as shipped", d.m.screen)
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
	before := calls(f)
	d.key("right")
	if !d.m.view.telemetry {
		t.Fatalf("→ on the top row with PI off, want Telemetry")
	}
	if made(f, before)["Metrics"] != 1 {
		t.Errorf("Telemetry with PI off made %v, want its Metrics call", made(f, before))
	}
	d.key("down")
	if d.m.view.focus != focusSub {
		t.Errorf("↓ from the top in PI-off Telemetry: focus %v, want its sub row", d.m.view.focus)
	}
	d.key("up")
	d.key("left")
	d.key("down")
	if d.m.view.telemetry || d.m.view.focus != focusRows {
		t.Errorf("back on PI-off Load analysis, ↓ from the top: telemetry %v focus %v, want the rows", d.m.view.telemetry, d.m.view.focus)
	}
	d.key("up")
	if d.m.view.focus != focusTop {
		t.Errorf("↑ on PI-off Load analysis's rows: focus %v, want the top row, skipping the missing sub row", d.m.view.focus)
	}
}

func TestFullSizeWidgetKeepsFocus(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("down")
	d.key("down")
	d.key("up")
	if !d.m.view.full || d.m.view.focus != focusRows || d.m.view.fullSel != 0 {
		t.Errorf("↑ from a full-size widget's second series: full %v focus %v selection %d, want the first chosen, focus kept (T29)", d.m.view.full, d.m.view.focus, d.m.view.fullSel)
	}
}

func TestRowKeysOnTabRowReturnToRowsAndAct(t *testing.T) {
	for _, tc := range []struct {
		key  string
		acts func(*driver) bool
	}{
		{"/", func(d *driver) bool { return d.m.view.filtering }},
		{"s", func(d *driver) bool { return d.m.sort().by == sortCalls }},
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

// A shown cursor has ←→ first, even from a tab row: they return focus
// to the rows and move it, as other row keys act there; with the cursor
// hidden they move the tabs (ADR 0021 amended).
func TestArrowsOnTabRowMoveAShownCursor(t *testing.T) {
	d, _ := openTabsFresh(t, aws.GroupHosts)
	d.key("c")
	d.key("up") // c took focus to the rows; back to the sub row
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ cursor") || strings.Contains(bar, "←→ tabs") {
		t.Errorf("key bar %q on the sub row with the cursor, want ←→ cursor", bar)
	}
	at, tab := d.m.view.cursorAt, d.m.view.tab
	d.key("left")
	if v := d.m.view; v.tab != tab || !v.cursorAt.Before(at) || d.m.focus() != focusRows {
		t.Errorf("← on the sub row with the cursor: tab %v (was %v), cursor moved back %v, focus %v; want the tab kept, the cursor moved, focus on the rows", v.tab, tab, v.cursorAt.Before(at), d.m.focus())
	}
	d.key("esc") // hide it
	d.key("up")
	d.key("right")
	if d.m.view.tab == tab {
		t.Errorf("→ on the sub row with the cursor hidden: tab %v, want the next", d.m.view.tab)
	}
}

func TestArrowsOnRowsNeedTheCursor(t *testing.T) {
	d := onRows(t)
	d.key("right")
	d.key("left")
	if d.m.view.cursorOn {
		t.Fatalf("←→ on the rows showed the cursor; only c does now (ADR 0020, amended)")
	}
	d.key("c")
	at := d.m.view.cursorAt
	d.key("left")
	if !d.m.view.cursorOn || !d.m.view.cursorAt.Before(at) {
		t.Errorf("← with the cursor shown: on %v at %v, want it a bar earlier than %v", d.m.view.cursorOn, d.m.view.cursorAt, at)
	}
}

func TestFullSizeArrowsNeedTheCursor(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("left")
	if d.m.view.cursorOn {
		t.Fatalf("← in a full-size widget showed the cursor; only c does now")
	}
	d.key("c")
	at := d.m.view.cursorAt
	d.key("left")
	if !d.m.view.cursorAt.Before(at) {
		t.Errorf("← in a full-size widget with the cursor: at %v, want a bar earlier than %v", d.m.view.cursorAt, at)
	}
}

func TestRangeChangeKeepsFocus(t *testing.T) {
	d := onTopRow(t)
	d.key("right")
	d.run(d.m.applyRange(timerange.Relative(15 * time.Minute)))
	d.settleAll()
	if !d.m.view.telemetry || d.m.view.focus != focusTop {
		t.Errorf("range change: telemetry %v focus %v, want Telemetry and focus kept (T29)", d.m.view.telemetry, d.m.view.focus)
	}
}

func TestAnotherInstanceStartsOnTheSubRow(t *testing.T) {
	f := telemetryFake()
	second := viewInst()
	second.ID, second.ResourceID = "db-2", "db-RES2"
	f.Pages = [][]aws.Instance{{viewInst(), second}}
	d := open(t, f)
	d.key("up")
	d.key("right")
	d.key("down")
	d.key("down")
	openSecond(d)
	if v := d.m.view; v.telemetry || v.focus != focusSub {
		t.Errorf("another instance: telemetry %v focus %v, want Load analysis, focus on Top SQL (T27, T29)", v.telemetry, v.focus)
	}
}

// panelRows are the plain view's lines and the indexes of the load
// chart's bottom border, the top row and the panel's top and bottom
// borders: the last box on screen.
func panelRows(t *testing.T, d *driver) (lines []string, chartEnd, topRow, boxTop, boxEnd int) {
	t.Helper()
	lines = strings.Split(plain(d.view()), "\n")
	chartEnd, boxTop, boxEnd = -1, -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "╭"):
			boxTop = i
		case strings.HasPrefix(l, "╰"):
			if boxTop < 0 || chartEnd < 0 {
				chartEnd = i
			}
			boxEnd = i
		}
	}
	if boxTop < 1 || boxEnd <= boxTop {
		t.Fatalf("no panel box on screen:\n%s", strings.Join(lines, "\n"))
	}
	return lines, chartEnd, boxTop - 1, boxTop, boxEnd
}

func TestTopRowSitsBetweenChartAndPanel(t *testing.T) {
	d, _ := openTabs(t)
	lines, chartEnd, top, _, _ := panelRows(t, d)
	if top != chartEnd+1 {
		t.Fatalf("top row at line %d, want right under the chart's box (line %d)", top, chartEnd+1)
	}
	if got := strings.TrimSpace(lines[top]); got != "DB Load Analysis   Database Telemetry" {
		t.Errorf("top row %q, want DB Load Analysis   Database Telemetry (T1)", lines[top])
	}
	d.key("8")
	if lines, _, top, _, _ := panelRows(t, d); !strings.Contains(lines[top], "Telemetry") || !strings.Contains(lines[top+1], "Metrics (19)") {
		t.Errorf("Telemetry's rows %q / %q, want the top row over Metrics · Events", lines[top], lines[top+1])
	}
}

func TestTopRowCostsThePanelALine(t *testing.T) {
	d, _ := openTabs(t)
	d.resize(80, 24)
	lines, chartEnd, _, boxTop, boxEnd := panelRows(t, d)
	if got, want := chartEnd+1-1, chartLines(24-2); got != want { // under the header
		t.Errorf("chart box %d lines, want %d, as before the top row", got, want)
	}
	if boxEnd != len(lines)-2 {
		t.Errorf("panel ends at line %d, want %d, right over the key bar", boxEnd, len(lines)-2)
	}
	if got, want := boxEnd-boxTop+1, 24-2-chartLines(22)-1; got != want {
		t.Errorf("panel %d lines, want %d: one fewer for the top row (T29)", got, want)
	}
}

func TestFocusMarksTheFocusedRow(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ups       int
		top, sub  string
		telemetry bool
	}{
		{"rows", 0, "  DB Load Analysis", "╭─  Top SQL", false},
		{"sub", 1, "  DB Load Analysis", "╭›  Top SQL", false},
		{"top", 2, "› DB Load Analysis", "╭─  Top SQL", false},
		{"telemetry sub", 1, "  DB Load Analysis", "╭›  Metrics", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := openTabs(t)
			if tc.telemetry {
				d.key("8")
			}
			for range tc.ups {
				d.key("up")
			}
			lines, _, top, boxTop, _ := panelRows(t, d)
			if !strings.HasPrefix(lines[top], tc.top) {
				t.Errorf("top row %q, want it to start %q (T29)", lines[top], tc.top)
			}
			if !strings.HasPrefix(lines[boxTop], tc.sub) {
				t.Errorf("sub row %q, want it to start %q (T29)", lines[boxTop], tc.sub)
			}
		})
	}
}

func TestOpenTabsGreyUnlessTheirRowHasFocus(t *testing.T) {
	d, _ := openTabs(t)
	st := d.m.st
	for _, step := range []struct {
		key      string
		top, sub lipgloss.Style
	}{{"", st.tabPill, st.tabPill}, {"up", st.tabPill, st.focusPill}, {"up", st.focusPill, st.tabPill}} {
		if step.key != "" {
			d.key(step.key)
		}
		v := d.view()
		if !strings.Contains(v, step.top.Render(" DB Load Analysis ")) || !strings.Contains(v, step.sub.Render(" Top SQL ")) {
			t.Errorf("focus %v: open tabs drawn wrong; want the focused row's bright, the other's grey (T29)", d.m.view.focus)
		}
	}
}

// selShown reports whether v draws a selection: a row on the selection's
// background.
func selShown(d *driver, v string) bool {
	open, _, _ := strings.Cut(d.m.st.sel.Render("x"), "x")
	return strings.Contains(v, open)
}

// With focus on a tab row the table draws no selection, neither › nor
// its row lit, so only the tab stands out; ↓ brings it back (T29,
// amended).
func TestTableShowsNoSelectionWithFocusOnATabRow(t *testing.T) {
	d, _ := openTabs(t)
	if v := d.view(); !rowMarked(v) || !selShown(d, v) {
		t.Fatalf("focus on the rows, want the selected row marked and lit")
	}
	d.key("up")
	if v := d.view(); rowMarked(v) || selShown(d, v) {
		t.Errorf("focus on the sub row, want no row marked or lit (T29)")
	}
	d.key("down")
	if v := d.view(); !rowMarked(v) || !selShown(d, v) {
		t.Errorf("↓ back to the rows, want the selected row marked and lit again")
	}
}

func TestEventListShowsNoSelectionWithFocusOnATabRow(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	if v := d.view(); !rowMarked(v) || !selShown(d, v) {
		t.Fatalf("focus on the events, want the selected one marked and lit")
	}
	d.key("up")
	if v := d.view(); rowMarked(v) || selShown(d, v) {
		t.Errorf("focus on the sub row, want no event marked or lit (T29)")
	}
	d.key("down")
	if v := d.view(); !rowMarked(v) || !selShown(d, v) || d.m.view.event != 0 {
		t.Errorf("↓ back to the events: marked %v lit %v event %d; want the first event selected again", rowMarked(v), selShown(d, v), d.m.view.event)
	}
}

// rowMarked reports whether a line inside a box starts with the
// selection's ›: "│ ›", not a tab row's "╭›" or "›".
func rowMarked(v string) bool {
	for _, l := range strings.Split(plain(v), "\n") {
		if strings.HasPrefix(l, "│ ›") {
			return true
		}
	}
	return false
}

func TestPIOffDrawsTheTopRowUnderItsNote(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	lines := strings.Split(plain(d.view()), "\n")
	for i, l := range lines {
		if strings.Contains(l, piOffText) {
			if i+1 >= len(lines) || strings.TrimSpace(lines[i+1]) != "DB Load Analysis   Database Telemetry" {
				t.Errorf("under the PI-off note %q, want the top row", lines[i+1])
			}
			return
		}
	}
	t.Fatalf("no PI-off note:\n%s", plain(d.view()))
}

func TestNoAccentBorderWithFocusOnATabRow(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("up")
	accent, _, _ := strings.Cut(d.m.st.edgeOn.Render("x"), "x")
	if strings.Contains(d.view(), accent) {
		t.Errorf("focus on the sub row, but a border (the panel's or the selected widget's) still takes the accent (T29)")
	}
}

func TestKeyBarOnTabRowsSaysWhereKeysGo(t *testing.T) {
	d, _ := openTabsFresh(t, aws.GroupHosts)
	d.m.cfg.CloudWatch = telemetryFake()
	for _, step := range []struct {
		key        string
		want, gone []string
	}{
		{"", []string{"←→ tabs", "↑ top tabs", "↓ rows", "c cursor", "esc back", "q quit"}, []string{"enter", "/ filter", "tab "}},
		{"up", []string{"←→ tabs", "↑ waits", "↓ sub-tabs", "c cursor", "esc back"}, nil},
		{"right", []string{"←→ tabs", "↓ sub-tabs"}, nil},
		{"down", []string{"←→ tabs", "↑ top tabs", "↓ rows"}, nil},
		{"down", []string{"↑↓←→ move", "c cursor"}, []string{"top tabs", "←→ tabs"}},
		{"c", []string{"←→ cursor", "esc hide cursor"}, []string{"←→ tabs", "c cursor"}},
		{"up", []string{"←→ cursor", "esc hide cursor"}, []string{"←→ tabs"}}, // a shown cursor has ←→ first
	} {
		if step.key != "" {
			d.key(step.key)
		}
		bar := plain(lastLine(d.view()))
		for _, w := range step.want {
			if !strings.Contains(bar, w) {
				t.Errorf("after %s (focus %v), bar %q lacks %q (T29)", step.key, d.m.view.focus, bar, w)
			}
		}
		for _, g := range step.gone {
			if strings.Contains(bar, g) {
				t.Errorf("after %s (focus %v), bar %q offers %q", step.key, d.m.view.focus, bar, g)
			}
		}
	}
}

func TestTabRowBarDropsArrowsLast(t *testing.T) {
	d, _ := openTabsFresh(t)
	d.key("up")
	tabRowDropsArrowsLast(t, d)
}

// On a tab row over the rows of a tab that scopes, the bar is a tab
// row's still, not the scoping rows' (T29; D9, amended).
func TestTabRowBarOverAScopingTabDropsArrowsLast(t *testing.T) {
	d := onTopRow(t)
	d.key("down") // the Load analysis tab row
	d.key("3")    // hosts
	d.key("up")
	if !d.m.keys.scopes || !d.m.keys.tabRow {
		t.Fatalf("scopes %v, tab row %v; want a tab row over a scoping tab", d.m.keys.scopes, d.m.keys.tabRow)
	}
	tabRowDropsArrowsLast(t, d)
	for room := 80; room > 10; room-- { // and c goes first, as on any tab row
		if bar := plain(d.m.shortKeys(room)); !strings.Contains(bar, "esc back") && strings.Contains(bar, "c cursor") {
			t.Errorf("in %d cells the bar %q dropped esc before c; want c first (T29)", room, bar)
		}
	}
}

func tabRowDropsArrowsLast(t *testing.T, d *driver) {
	t.Helper()
	for room := 80; room > 10; room-- {
		bar := plain(d.m.shortKeys(room))
		if strings.Contains(bar, "←→ tabs") {
			continue
		}
		for _, other := range []string{"esc back", "↓ sub-tabs"} {
			if strings.Contains(bar, other) {
				t.Errorf("in %d cells the bar %q dropped ←→ before %q; want them last (T29)", room, bar, other)
			}
		}
	}
	if bar := plain(d.m.shortKeys(80)); !strings.Contains(bar, "←→ tabs") || !strings.Contains(bar, "esc back") {
		t.Errorf("at 80 cells the top row's bar %q, want all its keys", bar)
	}
}

// mItem finds an m key in a key bar or the ? help.
var mItem = regexp.MustCompile(`(^|\s)m +(telemetry|load analysis|hide telemetry)`)

func TestThereIsNoMKey(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts)
	d.resize(224, 40)
	before := calls(f)
	d.key("m")
	if d.m.view.telemetry {
		t.Errorf("m opened Telemetry; there is no m key (ADR 0021)")
	}
	wantCalls(t, "m", made(f, before), map[string]int{})
	if bar := plain(lastLine(d.view())); mItem.MatchString(bar) {
		t.Errorf("key bar %q offers m", bar)
	}
	d.key("?")
	if v := plain(d.view()); mItem.MatchString(v) {
		t.Errorf("? help offers m:\n%s", v)
	}
}

func TestPIOffBarOffersTheTabRows(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑ tabs") || strings.Contains(bar, "↓") {
		t.Errorf("PI-off Load analysis bar %q, want ↑ tabs and no ↓ (T29, AC21)", bar)
	}
	d.key("up")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↓ rows") || !strings.Contains(bar, "←→ tabs") {
		t.Errorf("PI-off top row bar %q, want ↓ rows and ←→ tabs", bar)
	}
}

func TestHelpSaysHowToReachTheTabRows(t *testing.T) {
	d, _ := openTabs(t)
	d.key("?")
	v := plain(d.view())
	for _, want := range []string{`←→ +tabs, on a tab row`, `↑ first +to the tab rows`, `1–7 +a tab`, `c +cursor; then ←→ move it`} {
		if !regexp.MustCompile(want).MatchString(v) {
			t.Errorf("? help lacks %q (T29):\n%s", want, v)
		}
	}
	d.key("?")
	d.key("esc")
	d.key("?")
	if v := plain(d.view()); strings.Contains(v, "tab rows") {
		t.Errorf("the list's ? help names the tab rows, which it has none of")
	}
}

// tabAt is where name is drawn on the first plain line holding it from
// line from on: its line and the screen column of its first cell.
func tabAt(t *testing.T, d *driver, name string, from int) (x, y int) {
	t.Helper()
	lines := strings.Split(plain(d.view()), "\n")
	for i := from; i < len(lines); i++ {
		if k := strings.Index(lines[i], name); k >= 0 {
			return len([]rune(lines[i][:k])), i
		}
	}
	t.Fatalf("no %q on screen:\n%s", name, strings.Join(lines, "\n"))
	return 0, 0
}

func TestClickOnTopRowTabSwitchesPanels(t *testing.T) {
	d, f := openTelemetryFresh(t)
	d.key("down") // focus on the rows: a click puts it on the top row
	_, chartEnd, top, _, _ := panelRows(t, d)
	x, y := tabAt(t, d, "Telemetry", chartEnd+1)
	if y != top {
		t.Fatalf("Telemetry found on line %d, want the top row's %d", y, top)
	}
	before := calls(f)
	d.send(clickAt(x+len("Database Telemetry")-len("Database "), y)) // the pill's last cell
	d.settleAll()
	if !d.m.view.telemetry || d.m.view.focus != focusTop {
		t.Fatalf("click on Telemetry: telemetry %v focus %v, want Telemetry, focus on the top row (T30)", d.m.view.telemetry, d.m.view.focus)
	}
	wantCalls(t, "a click on Telemetry, first time", made(f, before), map[string]int{"Metrics": 1, "CounterList": 1, "Counters": 1, "Events": 1})
	before = calls(f)
	x, y = tabAt(t, d, "DB Load Analysis", chartEnd+1)
	d.send(clickAt(x+len("DB Load Analysis"), y))
	d.settleAll()
	if d.m.view.telemetry {
		t.Errorf("click on Load analysis, want it back (T30)")
	}
	wantCalls(t, "a click back to Load analysis, up to date", made(f, before), map[string]int{})
}

func TestClickOnSubRowTabOpensIt(t *testing.T) {
	d, f := openTabs(t, aws.GroupHosts) // focus on the rows
	_, _, _, boxTop, _ := panelRows(t, d)
	x, y := tabAt(t, d, "hosts", boxTop)
	before := calls(f)
	d.send(clickAt(x+len("hosts"), y)) // the pill's last cell
	d.settleAll()
	if d.m.view.tab != aws.GroupHosts || d.m.view.focus != focusSub {
		t.Fatalf("click on hosts: tab %v focus %v, want hosts, focus on its tab row (T30)", d.m.view.tab, d.m.view.focus)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ tabs") || !strings.Contains(bar, "↓ rows") {
		t.Errorf("after a click on hosts the key bar is %q, want the tab row's", bar)
	}
	wantCalls(t, "a click on another tab", made(f, before), map[string]int{"Top": 1})

	d.m.cfg.CloudWatch = telemetryFake()
	d.key("8")
	before = calls(f)
	_, _, _, boxTop, _ = panelRows(t, d)
	x, y = tabAt(t, d, "Events", boxTop)
	d.send(clickAt(x+len("Events (0)"), y)) // the pill's last cell
	d.settleAll()
	if !d.m.view.onEvents || d.m.view.focus != focusSub {
		t.Errorf("click on Events: events %v focus %v, want the Events tab, focus on its tab row (T30)", d.m.view.onEvents, d.m.view.focus)
	}
	wantCalls(t, "a click within Telemetry", made(f, before), map[string]int{})
}

func TestClickOnTheOpenTabOnlyMovesFocus(t *testing.T) {
	d, f := openTabs(t) // focus on the rows
	_, _, top, _, _ := panelRows(t, d)
	x, _ := tabAt(t, d, "DB Load Analysis", top)
	before := calls(f)
	d.send(clickAt(x, top))
	d.settleAll()
	if d.m.view.telemetry || d.m.view.focus != focusTop {
		t.Errorf("click on the open Load analysis: telemetry %v focus %v, want it kept, focus on the top row", d.m.view.telemetry, d.m.view.focus)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ tabs") || !strings.Contains(bar, "↓ sub-tabs") {
		t.Errorf("after a click on the open tab the key bar is %q, want the top row's", bar)
	}
	wantCalls(t, "a click on the open tab", made(f, before), map[string]int{})
}

func TestWheelNeverMovesFocusToTabRows(t *testing.T) {
	d, _ := openTabs(t)
	d.send(wheel(tea.MouseWheelUp))
	if d.m.view.focus != focusRows {
		t.Errorf("wheel up on the first row: focus %v, want it kept on the rows (T30)", d.m.view.focus)
	}
	d.key("up")
	d.key("up")
	d.send(wheel(tea.MouseWheelDown))
	if d.m.view.focus != focusRows || d.m.view.cursor != 0 {
		t.Errorf("wheel down on the top row: focus %v cursor %d, want the rows, the selection where it was (T30, amended)", d.m.view.focus, d.m.view.cursor)
	}
	d.send(wheel(tea.MouseWheelDown))
	if d.m.view.cursor != 1 {
		t.Errorf("a second tick: cursor %d, want the next row", d.m.view.cursor)
	}
	d.key("up")
	d.key("up")
	d.key("up")
	d.send(wheel(tea.MouseWheelUp))
	if d.m.view.focus != focusRows || d.m.view.cursor != 0 {
		t.Errorf("wheel up on the sub row: focus %v cursor %d, want the rows, nothing more", d.m.view.focus, d.m.view.cursor)
	}
}

func TestClickOnRowWithFocusOnTopRowSelectsIt(t *testing.T) {
	d := open(t, fakeDetail())
	y := lineOf(d.view(), "UPDATE stock")
	d.key("up")
	d.key("up")
	if d.m.view.focus != focusTop {
		t.Fatalf("focus %v, want the top row", d.m.view.focus)
	}
	d.send(click(y))
	if l, _ := d.m.lineAt(); !strings.Contains(l.row.Text, "stock") || d.m.view.focus != focusRows {
		t.Errorf("click on a row with focus on the top row: cursor on %q focus %v, want UPDATE stock, focus on the rows (T30)", l.row.Text, d.m.view.focus)
	}
}

func TestClickOnWidgetOrEventPutsFocusOnRows(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("up")
	_, top := metricsBody(t, d)
	d.send(clickAt(widgetX(d, 1), top+3))
	if d.m.view.widget != 1 || d.m.view.focus != focusRows {
		t.Errorf("click on a widget with focus on the sub row: widget %d focus %v, want 1, focus on the rows (T30)", d.m.view.widget, d.m.view.focus)
	}
	e, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	e.key("up")
	_, y := tabAt(t, e, "failover", 0)
	e.send(clickAt(30, y))
	if e.m.view.event != 1 || e.m.view.focus != focusRows {
		t.Errorf("click on an event with focus on the sub row: event %d focus %v, want 1, focus on the rows (T30)", e.m.view.event, e.m.view.focus)
	}
}

func TestMoreRowKeysOnTabRowReturnToRowsAndAct(t *testing.T) {
	d, _ := openDigests(t)
	d.key("up")
	d.key("+")
	if d.m.view.open != nil || d.m.view.focus != focusRows || !selShown(d, d.view()) {
		t.Errorf("+ on the sub row: expanded %v focus %v selection shown %v; want nothing expanded, focus on the rows, the selection shown (T29, amended)", d.m.view.open != nil, d.m.view.focus, selShown(d, d.view()))
	}
	d.key("+")
	if d.m.view.open == nil {
		t.Errorf("+ again, on the rows: the digest isn't expanded")
	}

	d = onTopRow(t)
	d.key("S")
	if !d.m.sort().up || d.m.view.focus != focusRows {
		t.Errorf("S on the top row: reversed %v focus %v, want the sort reversed, focus on the rows (T29)", d.m.sort().up, d.m.view.focus)
	}

	d = onTopRow(t)
	d.key("down")
	d.key("down")
	d.key("G")
	d.m.setFocus(focusTop) // ↑ can't climb from the last row; a click on a tab could leave it there
	d.key("g")
	if d.m.view.cursor != 0 || d.m.view.focus != focusRows {
		t.Errorf("g on the top row: cursor %d focus %v, want the first row, focus on the rows (T29)", d.m.view.cursor, d.m.view.focus)
	}
}

func TestTabRowBarFitsAt80(t *testing.T) {
	d, _ := openEvents(t, 80, 24, func(*awstest.Fake) {})
	d.key("up")
	d.key("up")
	bar := plain(lastLine(d.view()))
	for _, want := range []string{"←→ tabs", "↓ sub-tabs", "c cursor", "esc back", "q quit"} {
		if !strings.Contains(bar, want) {
			t.Errorf("80-column top-row bar %q lacks %q (T29)", bar, want)
		}
	}
}

func TestOpenTabReadsWithoutColour(t *testing.T) {
	// NO_COLOR drops colours but keeps attributes: the open tab, of a
	// row with focus or not, must differ from the others by one.
	st := newStyles(newTheme(true))
	for name, s := range map[string]lipgloss.Style{"tabPill": st.tabPill, "focusPill": st.focusPill} {
		if !s.GetBold() || st.dim.GetBold() {
			t.Errorf("%s bold %v, dim bold %v: without colour the open tab looks like the rest", name, s.GetBold(), st.dim.GetBold())
		}
	}
}

func TestFocusedTabIsNotUnderlined(t *testing.T) {
	// The author's call on trying it (ADR 0021, amended): the fill marks
	// the focused row's open tab, and the row's › marks it without colour.
	if st := newStyles(newTheme(false)); st.focusPill.GetUnderline() {
		t.Error("the focused row's open tab is underlined")
	}
}

func TestTabClickWaitsForTheDimensions(t *testing.T) {
	d, f := openTelemetryFresh(t)
	d.m.view.keep = &kept{tab: aws.GroupHosts} // as while the dimensions are asked for (D21)
	d.m.syncKeys()
	_, chartEnd, _, _, _ := panelRows(t, d)
	x, y := tabAt(t, d, "Telemetry", chartEnd+1)
	before := calls(f)
	d.send(clickAt(x+1, y))
	d.settleAll()
	if d.m.view.telemetry {
		t.Errorf("a click on Telemetry before the dimensions answer opened it; the keys wait, so should clicks (D21)")
	}
	wantCalls(t, "a tab click before the dimensions answer", made(f, before), map[string]int{})
}

func TestUpDoesNotClimbToHiddenTabRows(t *testing.T) {
	for name, d := range map[string]*driver{"PI on": onRows(t), "PI off": func() *driver { d, _ := openPIOff(t, func(*Config) {}); return d }()} {
		d.m.view.rangeErr = errors.New("range refused") // B6: only the error is drawn
		d.m.syncKeys()
		d.key("up")
		if d.m.view.focus != focusRows {
			t.Errorf("%s: ↑ with the range refused moved focus to %v, onto tab rows not on screen", name, d.m.view.focus)
		}
		if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑ tabs") {
			t.Errorf("%s: with the range refused the bar %q offers ↑ to tab rows not on screen", name, bar)
		}
	}
}

// A view opens on a tab row, and keeps focus there across a range
// change, but while the tab rows aren't live (the dimensions asked for,
// or the range refused) focus acts as on the rows: no tab changes and
// the rows' bar, not the tab rows' (D21, B6).
func TestTabRowKeysWaitUntilTheRowsAreLive(t *testing.T) {
	for name, set := range map[string]func(*driver){
		"dimensions asked for": func(d *driver) { d.m.view.keep = &kept{tab: aws.GroupHosts} },
		"range refused":        func(d *driver) { d.m.view.rangeErr = errors.New("range refused") },
	} {
		t.Run(name, func(t *testing.T) {
			d, f := openTabsFresh(t, aws.GroupHosts)
			set(d)
			d.m.syncKeys()
			before := calls(f)
			bar := plain(lastLine(d.view()))
			if strings.Contains(bar, "←→ tabs") || strings.Contains(bar, "top tabs") || !strings.Contains(bar, "esc back") {
				t.Errorf("key bar %q, want the rows' bar, not tab rows that take no keys", bar)
			}
			if strings.Contains(d.view(), d.m.st.focusPill.Render(" Top SQL ")) {
				t.Errorf("Top SQL drawn focused while its row takes no keys")
			}
			for _, k := range []string{"right", "left", "up"} {
				d.key(k)
			}
			if d.m.view.tab != aws.GroupSQL {
				t.Errorf("←→ moved to tab %v while the tab rows aren't live", d.m.view.tab)
			}
			wantCalls(t, "←→ while the tab rows aren't live", made(f, before), map[string]int{})
			d.m.view.keep, d.m.view.rangeErr = nil, nil // the dimensions answer, or a range that works
			d.m.syncKeys()
			if bar := plain(lastLine(d.view())); d.m.focus() != focusSub || !strings.Contains(bar, "←→ tabs") {
				t.Errorf("once the tab rows are live: focus %v, bar %q; want Top SQL focused again", d.m.focus(), bar)
			}
		})
	}
}

// Leaving PI-off Telemetry from its sub row with esc lands on Load
// analysis, which has no sub row: focus goes to the top row, where it
// is drawn, and ←→ switch the panels, not hidden tabs.
func TestPIOffEscFromTelemetrysSubRowLandsOnTheTopRow(t *testing.T) {
	d := openFresh(t, piOffFake(), func(*Config) {})
	d.resize(120, 40)
	d.key("right") // Telemetry
	d.key("down")  // its sub row
	if d.m.focus() != focusSub {
		t.Fatalf("focus %v, want Telemetry's sub row", d.m.focus())
	}
	d.key("esc")
	if d.m.view.telemetry || d.m.focus() != focusTop {
		t.Fatalf("esc from PI-off Telemetry's sub row: telemetry %v focus %v, want Load analysis, focus on the top row", d.m.view.telemetry, d.m.focus())
	}
	if !strings.Contains(plain(d.view()), "› DB Load Analysis") {
		t.Errorf("the top row isn't marked as focused:\n%s", plain(d.view()))
	}
	tab := d.m.view.tab
	d.key("right")
	if !d.m.view.telemetry || d.m.view.tab != tab {
		t.Errorf("→ then: telemetry %v tab %v; want Telemetry, the hidden tab unchanged", d.m.view.telemetry, d.m.view.tab)
	}
}

// With the range refused, PI-off Load analysis draws no top row and
// offers no ↑: its tab rows take no keys then, as the PI-on view's
// aren't drawn (B6).
func TestPIOffRefusedRangeDrawsNoDeadTopRow(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.m.view.rangeErr = errors.New("range refused")
	d.m.syncKeys()
	v := plain(d.view())
	if strings.Contains(v, "DB Load Analysis") {
		t.Errorf("a top row drawn that takes no keys:\n%s", v)
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑") {
		t.Errorf("key bar %q offers ↑, which does nothing here", bar)
	}
}

// While the tab rows aren't live, nothing is drawn as if a tab row had
// focus, wherever focus is stored: no › on either row, the table's ›
// not dim, and the panel's (or the selected widget's) border in the
// accent, as with focus on the rows (T29, D21).
func TestNoTabRowLooksFocusedUntilTheRowsAreLive(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ups       int
		telemetry bool
	}{{"sub", 0, false}, {"top", 1, false}, {"telemetry sub", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := openTabsFresh(t, aws.GroupHosts)
			d.m.cfg.CloudWatch = telemetryFake()
			if tc.telemetry {
				d.key("8")
				d.key("up")
			}
			for range tc.ups {
				d.key("up")
			}
			d.m.view.keep = &kept{tab: aws.GroupHosts} // as while the dimensions are asked for (D21)
			d.m.syncKeys()
			v := d.view()
			lines, _, top, boxTop, _ := panelRows(t, d)
			if strings.HasPrefix(lines[top], "›") || strings.HasPrefix(lines[boxTop], "╭›") {
				t.Errorf("a tab row marked as focused while it takes no keys: %q, %q", lines[top], lines[boxTop])
			}
			if !tc.telemetry && !rowMarked(v) {
				t.Errorf("the table's › hidden while the tab rows take no keys: the rows have focus")
			}
			accent, _, _ := strings.Cut(d.m.st.edgeOn.Render("x"), "x")
			got := strings.Count(v, accent)
			d.m.view.keep = nil
			d.m.setFocus(focusRows)
			if want := strings.Count(d.view(), accent); got != want {
				t.Errorf("%d accented border lines, want %d as with focus on the rows: the panel's, and the selected widget's", got, want)
			}
		})
	}
}

// A tab row's focus draws no selection, so enter there acts on no row:
// it enters the rows and shows the selection, and the next enter scopes
// (T29, amended). On Top SQL it opens no detail.
func TestEnterOnATabRowOnlyEntersTheRows(t *testing.T) {
	d := onTopRow(t)
	d.key("down") // the Load analysis tab row
	d.key("3")    // hosts
	d.key("up")   // back to the tab row
	if d.m.view.focus == focusRows {
		t.Fatalf("focus stayed on the rows")
	}
	d.key("enter")
	if d.m.view.focus != focusRows || d.m.view.scope != nil || !selShown(d, d.view()) {
		t.Errorf("enter on the hosts tab row: focus %v, scope %v, selection shown %v; want the rows, unscoped, the selection shown", d.m.view.focus, d.m.view.scope, selShown(d, d.view()))
	}
	d.key("enter")
	if d.m.view.scope == nil {
		t.Errorf("enter again, on the rows: no scope")
	}

	d = onTopRow(t)
	d.key("enter")
	if d.m.screen != screenInstance || d.m.view.focus != focusRows {
		t.Errorf("enter on the top row over Top SQL: screen %v focus %v, want the rows, no detail", d.m.screen, d.m.view.focus)
	}
}

// From a tab row a click on the row it would act on, which isn't drawn
// selected, only selects it; the next click acts (T30, amended).
func TestClickFromATabRowOnTheSelectedRowOnlySelectsIt(t *testing.T) {
	d := open(t, fakeDetail())
	d.key("up")
	y := lineOf(d.view(), "SELECT")
	if d.m.view.focus != focusSub || y < 0 || d.m.view.cursor != 0 {
		t.Fatalf("focus %v, first row at %d, cursor %d; want the sub row, a row on screen, the first", d.m.view.focus, y, d.m.view.cursor)
	}
	d.send(click(y))
	if d.m.screen != screenInstance || d.m.view.focus != focusRows || d.m.view.cursor != 0 {
		t.Errorf("first click: screen %v focus %v cursor %d; want the first row selected, no detail", d.m.screen, d.m.view.focus, d.m.view.cursor)
	}
	d.send(click(y))
	if d.m.screen != screenSQL {
		t.Errorf("second click on the selected row: screen %v, want its detail", d.m.screen)
	}
}

// A click on the panel that lands on no row, such as the table's
// header, leaves focus on the tab row: finding the rows moves nothing.
func TestClickOffTheRowsLeavesFocusOnTheTabRow(t *testing.T) {
	d := open(t, fakeDetail())
	d.key("up")
	if d.m.view.focus != focusSub {
		t.Fatalf("focus %v, want the sub row", d.m.view.focus)
	}
	d.send(click(lineOf(d.view(), "CALLS/S")))
	if d.m.view.focus != focusSub {
		t.Errorf("a click on the table's header moved focus to %v, want it left on the sub row", d.m.view.focus)
	}
}
