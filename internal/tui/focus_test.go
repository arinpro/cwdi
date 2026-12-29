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

func TestTableMarkerDimsWithFocusOnATabRow(t *testing.T) {
	d, _ := openTabs(t)
	dim := d.m.st.dim.Render("›")
	if strings.Contains(d.view(), dim) {
		t.Fatalf("the table's › is dim with focus on the rows")
	}
	d.key("up")
	if !strings.Contains(d.view(), dim) {
		t.Errorf("focus on the sub row, want the table's › dim (T29)")
	}
}

func TestEventMarkerDimsWithFocusOnATabRow(t *testing.T) {
	d, _ := openEvents(t, 120, 40, func(*awstest.Fake) {})
	d.key("up")
	if !strings.Contains(d.view(), d.m.st.dim.Render("›")) {
		t.Errorf("focus on the sub row, want the event list's › dim (T29)")
	}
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
	d, _ := openTabs(t, aws.GroupHosts)
	d.m.cfg.CloudWatch = telemetryFake()
	for _, step := range []struct {
		key        string
		want, gone []string
	}{
		{"up", []string{"↑ top tabs", "↓ rows", "tab waits", "esc back", "q quit"}, []string{"enter", "/ filter"}},
		{"up", []string{"↓ sub-tabs", "tab Telemetry", "esc back"}, []string{"↑ "}},
		{"tab", []string{"↓ sub-tabs", "tab Load analysis"}, nil},
		{"down", []string{"↑ top tabs", "↓ rows", "tab Events"}, nil},
		{"esc", []string{"↑↓←→ move"}, []string{"top tabs", "tab Events"}},
		{"resize", []string{"tab tabs"}, []string{"tab Events"}}, // wide enough to show tab
	} {
		if step.key == "resize" {
			d.resize(224, 40)
		} else {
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

func TestTabRowBarDropsTabLast(t *testing.T) {
	d, _ := openTabs(t)
	d.key("up")
	d.key("up")
	for room := 80; room > 10; room-- {
		bar := plain(d.m.shortKeys(room))
		if strings.Contains(bar, "tab Telemetry") {
			continue
		}
		for _, other := range []string{"esc back", "↓ sub-tabs"} {
			if strings.Contains(bar, other) {
				t.Errorf("in %d cells the bar %q dropped tab before %q; want tab last (T29)", room, bar, other)
			}
		}
	}
	if bar := plain(d.m.shortKeys(80)); !strings.Contains(bar, "tab Telemetry") || !strings.Contains(bar, "esc back") {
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
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↓ rows") || !strings.Contains(bar, "tab Telemetry") {
		t.Errorf("PI-off top row bar %q, want ↓ rows and tab Telemetry", bar)
	}
}

func TestHelpSaysHowToReachTheTabRows(t *testing.T) {
	d, _ := openTabs(t)
	d.key("?")
	v := plain(d.view())
	for _, want := range []string{`tab/⇧tab +next / previous tab`, `↑ first +to the tab rows`} {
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
	d, f := openTelemetryFromRows(t)
	d.key("up") // focus anywhere: a click puts it on the rows
	_, chartEnd, top, _, _ := panelRows(t, d)
	x, y := tabAt(t, d, "Telemetry", chartEnd+1)
	if y != top {
		t.Fatalf("Telemetry found on line %d, want the top row's %d", y, top)
	}
	before := calls(f)
	d.send(clickAt(x+len("Database Telemetry")-len("Database "), y)) // the pill's last cell
	d.settleAll()
	if !d.m.view.telemetry || d.m.view.focus != focusRows {
		t.Fatalf("click on Telemetry: telemetry %v focus %v, want Telemetry, focus on the rows (T30)", d.m.view.telemetry, d.m.view.focus)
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
	d, f := openTabs(t, aws.GroupHosts)
	d.key("up")
	d.key("up")
	_, _, _, boxTop, _ := panelRows(t, d)
	x, y := tabAt(t, d, "hosts", boxTop)
	before := calls(f)
	d.send(clickAt(x+len("hosts"), y)) // the pill's last cell
	d.settleAll()
	if d.m.view.tab != aws.GroupHosts || d.m.view.focus != focusRows {
		t.Fatalf("click on hosts: tab %v focus %v, want hosts, focus on the rows (T30)", d.m.view.tab, d.m.view.focus)
	}
	wantCalls(t, "a click on another tab", made(f, before), map[string]int{"Top": 1})

	d.m.cfg.CloudWatch = telemetryFake()
	d.key("8")
	before = calls(f)
	_, _, _, boxTop, _ = panelRows(t, d)
	x, y = tabAt(t, d, "Events", boxTop)
	d.send(clickAt(x+len("Events (0)"), y)) // the pill's last cell
	d.settleAll()
	if !d.m.view.onEvents {
		t.Errorf("click on Events, want the Events tab (T30)")
	}
	wantCalls(t, "a click within Telemetry", made(f, before), map[string]int{})
}

func TestClickOnTheOpenTabOnlyMovesFocus(t *testing.T) {
	d, f := openTabs(t)
	d.key("up")
	d.key("up")
	_, _, top, _, _ := panelRows(t, d)
	x, _ := tabAt(t, d, "DB Load Analysis", top)
	before := calls(f)
	d.send(clickAt(x, top))
	d.settleAll()
	if d.m.view.telemetry || d.m.view.focus != focusRows {
		t.Errorf("click on the open Load analysis: telemetry %v focus %v, want it kept, focus on the rows", d.m.view.telemetry, d.m.view.focus)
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
	if d.m.view.focus != focusRows || d.m.view.cursor != 1 {
		t.Errorf("wheel down on the top row: focus %v cursor %d, want the rows, then the next row (T30)", d.m.view.focus, d.m.view.cursor)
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

func TestClickOnChartKeepsFocus(t *testing.T) {
	d, _ := openTabs(t)
	d.key("up")
	y := lineOf(d.view(), "Database load") + 4
	d.send(clickAt(40, y))
	if !d.m.view.cursorOn || d.m.view.focus != focusSub {
		t.Errorf("click on the chart: cursor %v focus %v, want the cursor shown, focus kept (T30)", d.m.view.cursorOn, d.m.view.focus)
	}
}

func TestMoreRowKeysOnTabRowReturnToRowsAndAct(t *testing.T) {
	d, _ := openDigests(t)
	d.key("up")
	d.key("+")
	if d.m.view.open == nil || d.m.view.focus != focusRows {
		t.Errorf("+ on the sub row: expanded %v focus %v, want the digest open, focus on the rows (T29)", d.m.view.open != nil, d.m.view.focus)
	}

	d = onTopRow(t)
	d.key("S")
	if !d.m.sort().up || d.m.view.focus != focusRows {
		t.Errorf("S on the top row: reversed %v focus %v, want the sort reversed, focus on the rows (T29)", d.m.sort().up, d.m.view.focus)
	}

	d = onTopRow(t)
	d.key("esc")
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
	for _, want := range []string{"↓ sub-tabs", "tab Load analysis", "esc back", "q quit"} {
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

func TestTabClickWaitsForTheDimensions(t *testing.T) {
	d, f := openTelemetryFromRows(t)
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

// onRows is openTabs' view, focus on its rows.
func onRows(t *testing.T) *driver {
	t.Helper()
	d, _ := openTabs(t)
	return d
}
