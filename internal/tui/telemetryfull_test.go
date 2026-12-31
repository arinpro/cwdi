package tui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// screenLegend are the screen rows of the Braille full view's legend:
// those under the time axis's labels, inside the panel, and its lines.
func screenLegend(v string) (rows []int, lines []string) {
	all := strings.Split(plain(v), "\n")
	axis := -1
	for y, l := range all {
		if strings.Contains(l, "┬") {
			axis = y
		}
	}
	for y := axis + 2; axis >= 0 && y < len(all); y++ {
		l := strings.TrimRight(strings.TrimLeft(all[y], "│ "), "│┃ ")
		if !strings.HasPrefix(l, "■ ") && !strings.HasPrefix(l, "□ ") && !strings.HasPrefix(l, "at ") {
			break
		}
		rows, lines = append(rows, y), append(lines, l)
	}
	return rows, lines
}

// legendText is the Braille full view's legend in v, its lines joined by
// two spaces, as its items are.
func legendText(v string) string {
	_, lines := screenLegend(v)
	return strings.Join(lines, "  ")
}

func TestEnterOpensFullSize(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("right") // Free Memory
	d.key("enter")
	if !d.m.view.full {
		t.Fatal("enter on a widget, want it full size (R3 spec T6)")
	}
	v := d.view()
	if got := legendText(v); got != "■ FreeableMemory" {
		t.Errorf("legend %q with the cursor hidden, want FreeableMemory named alone (R3 spec T6):\n%s", got, plain(v))
	}
	d.key("c")
	if got := legendText(d.view()); !regexp.MustCompile(`^at \d\d:\d\d  ■ FreeableMemory \d`).MatchString(got) || strings.Contains(got, "min") {
		t.Errorf("legend %q after c, want the cursor's time and FreeableMemory's value there, no min or max, as the console's tooltip", got)
	}
	if strings.Contains(plain(v), "CPU Utilization") {
		t.Errorf("the grid's other widgets still drawn in the full view:\n%s", plain(v))
	}
}

func TestFullSizeFollowsCursor(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("right") // Free Memory: its one series has data
	d.key("enter")
	d.key("c")
	first := legendText(d.view())
	d.key("left")
	if second := legendText(d.view()); !strings.HasPrefix(first, "at ") || second == first {
		t.Errorf("legend %q after one more step left, want the cursor's new time and value, not %q", second, first)
	}
}

func TestEscOrderCursorThenFullThenBack(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("c")
	d.key("enter")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc hide cursor") {
		t.Errorf("key bar %q in the full view with the cursor, want esc hide cursor", bar)
	}
	d.key("esc")
	if v := d.m.view; !v.full || v.cursorOn {
		t.Fatalf("first esc: full %v, cursor %v; want the cursor hidden, the chart kept full size (R3 spec T1)", v.full, v.cursorOn)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc grid") {
		t.Errorf("key bar %q, want esc grid", bar)
	}
	d.key("esc")
	if v := d.m.view; v.full || !v.telemetry {
		t.Fatalf("second esc: full %v, telemetry %v; want the grid", v.full, v.telemetry)
	}
	d.key("esc")
	if d.m.view.telemetry {
		t.Error("third esc, want Load analysis")
	}
}

func TestEscOrderCursorThenSeriesThenGrid(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization
	d.key("down")
	d.key("c")
	d.key("esc")
	if v := d.m.view; !v.full || v.cursorOn || v.fullSel != 0 {
		t.Fatalf("first esc: full %v, cursor %v, selection %d; want only the cursor hidden", v.full, v.cursorOn, v.fullSel)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc clear") {
		t.Errorf("key bar %q with a series chosen, want esc clear", bar)
	}
	d.key("esc")
	if v := d.m.view; !v.full || v.fullSel != -1 {
		t.Fatalf("second esc: full %v, selection %d; want the choice cleared, the chart kept", v.full, v.fullSel)
	}
	d.key("esc")
	if d.m.view.full {
		t.Error("third esc, want the grid")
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
	if thumb := screenThumbRows(d.view()); len(thumb) != 0 {
		t.Errorf("blocks full view, a thumb on rows %v: its bands say how many more, and Braille's list isn't there to mark", thumb)
	}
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
	if d.m.view.fullSel != -1 {
		t.Errorf("blocks: selection %d, want none: ↑↓ scroll its bands", d.m.view.fullSel)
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
	if got := legendText(d.view()); got != "■ FreeableMemory" {
		t.Errorf("80×24 with the cursor hidden, legend %q, want the name alone (R3 spec T6)", got)
	}
	d.key("c")
	if got := legendText(d.view()); !strings.HasPrefix(got, "at ") {
		t.Fatalf("80×24 after c, legend %q, want the cursor's time and value:\n%s", got, plain(d.view()))
	}
	for _, l := range strings.Split(d.view(), "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line %q is %d wide at 80 columns", plain(l), w)
		}
	}
}

// screenThumbRows are the screen rows where a scrollbar's thumb marks
// the right border.
func screenThumbRows(v string) []int {
	var rows []int
	for y, l := range strings.Split(plain(v), "\n") {
		if strings.HasSuffix(strings.TrimRight(l, " "), "┃") {
			rows = append(rows, y)
		}
	}
	return rows
}

// cpuNames are the fixture's CPU series, as its legend names them.
var cpuNames = regexp.MustCompile(`[■□] os\.cpuUtilization\.\w+`)

func TestFullLegendFitsAt80x24(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24) // the smallest cwdi draws
	d.key("enter")   // CPU Utilization, 7 series
	v := d.view()
	rows, lines := screenLegend(v)
	all := strings.Split(plain(v), "\n")
	// The load chart above leaves the legend a line: the items that fit,
	// then how many more.
	text := strings.Join(lines, "  ")
	more := regexp.MustCompile(`  \+(\d+)$`).FindStringSubmatch(text)
	if len(rows) == 0 || more == nil || len(cpuNames.FindAllString(text, -1))+atoi(t, more[1]) != 7 {
		t.Fatalf("80×24 legend %q, want the series that fit and how many more, 7 in all (R3 spec T6):\n%s", lines, plain(v))
	}
	title := -1
	for y, l := range all {
		if strings.Contains(l, "│ CPU Utilization") {
			title = y
		}
	}
	if plot := rows[0] - 2 - (title + 1); title < 0 || plot < minFullPlot {
		t.Errorf("%d plot rows between the title and the axis, want at least %d:\n%s", plot, minFullPlot, plain(v))
	}
	if thumb := screenThumbRows(v); len(thumb) != 0 {
		t.Errorf("a thumb on rows %v: the legend doesn't scroll", thumb)
	}
	d.key("down")
	for range 6 {
		d.key("down") // on to the last series, hidden until chosen
	}
	if got := legendText(d.view()); !strings.Contains(got, "os.cpuUtilization.nice") {
		t.Errorf("80×24, the last series selected, legend %q, want it shown", got)
	}
	for _, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line %q is %d wide at 80 columns", plain(l), w)
		}
	}
}

func TestFullLegendSideBySideAt120(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization, at 120×40
	_, lines := screenLegend(d.view())
	if len(lines) == 0 || len(cpuNames.FindAllString(lines[0], -1)) < 3 {
		t.Errorf("legend %q at 120 columns, want several items on its first line", lines)
	}
}

func TestFullArrowsSelectASeries(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization, 7 series
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑↓ series") {
		t.Errorf("key bar %q, want ↑↓ series (R3 spec T6)", bar)
	}
	if d.m.view.fullSel != -1 {
		t.Errorf("on opening, selection %d, want none", d.m.view.fullSel)
	}
	d.key("down")
	if got := d.m.view.fullSel; got != 0 {
		t.Errorf("down, selection %d, want the first series", got)
	}
	if v := d.view(); !strings.Contains(v, lipgloss.NewStyle().Bold(true).Render("os.cpuUtilization.steal.avg")) && !strings.Contains(v, lipgloss.NewStyle().Bold(true).Render("os.cpuUtilization.steal")) {
		t.Errorf("down, want the first series' name bold in the legend:\n%q", v)
	}
	// ↓ goes a legend line at a time, down its first column, not along
	// the line: that's ←→'s.
	places := d.m.view.fullPlaces
	last := places[len(places)-1].line
	if last == 0 {
		t.Fatalf("legend on one line at 120 columns, %v: the test needs two", places)
	}
	for line := 1; line <= last+2; line++ {
		d.key("down")
		p := places[d.m.view.fullSel]
		if want := min(line, last); p.line != want || p.col != 0 {
			t.Fatalf("down %d times from the first series: series %d at %+v, want the first item of line %d", line, d.m.view.fullSel, p, want)
		}
	}
	d.key("up")
	if p := places[d.m.view.fullSel]; p.line != last-1 || p.col != 0 {
		t.Errorf("then up: series %d at %+v, want the first item of line %d", d.m.view.fullSel, p, last-1)
	}
	if !d.m.view.full || d.m.view.widget != 0 {
		t.Errorf("full %v, widget %d; want the view and widget kept", d.m.view.full, d.m.view.widget)
	}
}

// As from the grid's top row, ↑ from a full-size widget's first series,
// or with none chosen, moves focus to the tab row, clearing the choice;
// ↓ comes back (T29).
func TestFullUpFromTheFirstSeriesFocusesTheTabRow(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization
	d.key("up")
	if v := d.m.view; d.m.focus() != focusSub || !v.full || v.fullSel != -1 {
		t.Fatalf("up with none chosen: focus %v, full %v, selection %d; want the tab row, the chart kept", d.m.focus(), v.full, v.fullSel)
	}
	d.key("down")
	if d.m.focus() != focusRows || d.m.view.fullSel != -1 {
		t.Fatalf("then down: focus %v, selection %d; want the chart's rows back, none chosen", d.m.focus(), d.m.view.fullSel)
	}
	d.key("down")
	d.key("down")
	d.key("up")
	if got := d.m.view.fullSel; got != 0 || d.m.focus() != focusRows {
		t.Fatalf("down twice, up: selection %d, focus %v; want the first series, focus kept", got, d.m.focus())
	}
	d.key("up")
	if v := d.m.view; d.m.focus() != focusSub || v.fullSel != -1 || !v.full {
		t.Errorf("up from the first series: focus %v, selection %d, full %v; want the tab row, the choice cleared as the console's hover ends, the chart kept", d.m.focus(), v.fullSel, v.full)
	}
	d.key("right") // Events, from the tab row
	if v := d.m.view; v.full || !v.onEvents {
		t.Errorf("right on the tab row: full %v, events %v; want Events, the chart closed", v.full, v.onEvents)
	}
}

func TestBlocksFullUpFromTheTopFocusesTheTabRow(t *testing.T) {
	d := blocksTelemetry(t, 120, 30)
	d.key("enter")
	d.key("down")
	d.key("up")
	if d.m.focus() != focusRows || d.m.view.fullTop != 0 {
		t.Fatalf("blocks: down, up: focus %v, top %d; want the bands scrolled back, focus kept", d.m.focus(), d.m.view.fullTop)
	}
	d.key("up")
	if d.m.focus() != focusSub || !d.m.view.full {
		t.Errorf("blocks: up with the first band at the top: focus %v, full %v; want the tab row", d.m.focus(), d.m.view.full)
	}
}

func TestFullEscClearsTheSelectionFirst(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("down")
	d.key("esc")
	if !d.m.view.full || d.m.view.fullSel != -1 {
		t.Errorf("esc with a series selected: full %v, selection %d; want the selection cleared, the view kept", d.m.view.full, d.m.view.fullSel)
	}
	d.key("esc")
	if d.m.view.full {
		t.Error("a second esc, want the grid")
	}
	d.key("enter")
	if d.m.view.fullSel != -1 {
		t.Errorf("opened again, selection %d, want none", d.m.view.fullSel)
	}
}

func TestWheelStepsTheSelection(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization, 7 series
	d.view()
	d.send(wheel(tea.MouseWheelDown))
	d.settleAll()
	if d.m.view.fullSel != 0 || !d.m.view.full {
		t.Errorf("wheel down: selection %d, full %v; want the first series selected, the view kept", d.m.view.fullSel, d.m.view.full)
	}
}

func TestFullSelectionKeptInRange(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.m.view.fullSel = 99 // as if a refresh brought fewer series
	d.view()
	if got := d.m.view.fullSel; got != 6 {
		t.Errorf("selection %d past CPU's 7 series, want it clamped to 6", got)
	}
}

func TestFullNoteWidgetHasNoThumb(t *testing.T) {
	d, _ := openPIOff(t, func(*Config) {})
	d.resize(80, 24)
	d.togglePanel()
	d.key("enter") // CPU Utilization: PI is off, a note stands in for its series
	if thumb := screenThumbRows(d.view()); len(thumb) != 0 {
		t.Errorf("a note widget full size, a thumb on rows %v: there's no list to scroll", thumb)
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
	d.key("esc")
	if d.m.view.full || !d.m.view.telemetry {
		t.Error("esc, want the grid")
	}
	d.key("left") // CPU Utilization: Performance Insights is off, a note alone
	d.key("enter")
	if !d.m.view.full || d.m.view.widget != 0 {
		t.Fatalf("enter on CPU Utilization: full %v widget %d, want it full size", d.m.view.full, d.m.view.widget)
	}
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑↓") {
		t.Errorf("key bar %q offers ↑↓ on a widget that shows only its note: nothing scrolls", bar)
	}
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Once a series is chosen and while the cursor is hidden, ←→ step the
// choice along the legend, whose items sit side by side; otherwise they
// keep their meaning: the cursor's, once c shows it (R3 spec T6).
func TestFullSideArrowsStepAChosenSeries(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization, 7 series
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "←→") {
		t.Errorf("key bar %q with none chosen and the cursor hidden, want no ←→", bar)
	}
	d.key("right")
	if got := d.m.view.fullSel; got != -1 {
		t.Errorf("right with none chosen, selection %d, want none", got)
	}
	d.key("down")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ series") || !strings.Contains(bar, "c cursor") {
		t.Errorf("key bar %q with a series chosen, want ←→ series and c cursor", bar)
	}
	d.key("right")
	d.key("right")
	if got := d.m.view.fullSel; got != 2 {
		t.Errorf("down then right twice, selection %d, want 2", got)
	}
	d.key("left")
	if got := d.m.view.fullSel; got != 1 {
		t.Errorf("then left, selection %d, want 1", got)
	}
	for range 10 {
		d.key("right")
	}
	if got := d.m.view.fullSel; got != 6 {
		t.Errorf("right past the end, selection %d, want the last, 6", got)
	}
}

func TestFullSideArrowsMoveAShownCursorFirst(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("down") // a series chosen
	d.key("c")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "←→ cursor") || strings.Contains(bar, "←→ series") {
		t.Errorf("key bar %q with a series chosen and the cursor shown, want ←→ cursor", bar)
	}
	at := d.m.view.cursorAt
	d.key("left")
	if v := d.m.view; v.fullSel != 0 || !v.cursorAt.Before(at) {
		t.Errorf("left with the cursor shown: selection %d, cursor moved back %v; want the cursor moved, the choice kept", v.fullSel, v.cursorAt.Before(at))
	}
	d.key("esc") // the cursor
	d.key("right")
	if v := d.m.view; v.fullSel != 1 {
		t.Errorf("right once the cursor is hidden: selection %d, want the choice stepped to 1", v.fullSel)
	}
}

// The wheel never climbs to the tab rows (T30): up from the first series
// leaves the choice and focus where they are.
func TestWheelUpStopsAtTheFirstSeries(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("down") // the first series
	d.send(wheel(tea.MouseWheelUp))
	d.settleAll()
	if v := d.m.view; v.fullSel != 0 || d.m.focus() != focusRows || !v.full {
		t.Errorf("wheel up from the first series: selection %d, focus %v, full %v; want nothing changed", v.fullSel, d.m.focus(), v.full)
	}
}

func TestLineMoveGoesToTheNearestItemALineAway(t *testing.T) {
	// Two lines: a b c at 0, 10, 20; d e at 0, 14.
	places := []legendPlace{{0, 0}, {0, 10}, {0, 20}, {1, 0}, {1, 14}}
	for _, tc := range []struct{ sel, by, want int }{
		{-1, 1, 0},   // none chosen: ↓ the first
		{-1, -1, -1}, // ↑ climbs instead (atFirst)
		{0, 1, 3},
		{1, 1, 4}, // 10 is nearer 14 than 0
		{2, 1, 4},
		{4, -1, 1}, // 14 is nearer 10 than 20
		{3, -1, 0},
		{3, 1, 3},  // no line below: kept
		{0, -1, 0}, // no line above: kept
	} {
		if got := lineMove(places, tc.sel, tc.by); got != tc.want {
			t.Errorf("lineMove(%d, %d) = %d, want %d", tc.sel, tc.by, got, tc.want)
		}
	}
}

func TestFullAtFirstOnlyOnTheLegendsFirstLine(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.view()
	d.key("down")
	d.key("right") // along the first line
	if p := d.m.view.fullPlaces[d.m.view.fullSel]; p.line != 0 || !d.m.atFirst() {
		t.Fatalf("a series on the first line (%+v): atFirst %v, want true", p, d.m.atFirst())
	}
	d.key("down")
	if d.m.atFirst() {
		t.Errorf("a series on the second line: atFirst true, want false: ↑ goes up a line first")
	}
	d.key("up")
	d.key("up")
	if d.m.focus() != focusSub {
		t.Errorf("up from the second line, then again: focus %v, want the tab row", d.m.focus())
	}
}

func TestWrapItemsSaysWhereEachStarts(t *testing.T) {
	lines, lineOf, colOf := wrapItems([]string{"aaaa", "bb", "cccccc", "d"}, 10)
	if strings.Join(lines, "|") != "aaaa  bb|cccccc  d" || fmt.Sprint(lineOf) != "[0 0 1 1]" || fmt.Sprint(colOf) != "[0 6 0 8]" {
		t.Errorf("wrapItems = %q, lines %v, cols %v; want aaaa  bb|cccccc  d, [0 0 1 1], [0 6 0 8]", lines, lineOf, colOf)
	}
}

// Before a frame draws the legend there are no places: ↑↓ step a series
// at a time.
func TestFullArrowsBeforeTheFirstFrameStepASeries(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter")
	d.key("down")
	d.key("down")
	if got := d.m.view.fullSel; got != 1 {
		t.Errorf("down twice before a frame: selection %d, want 1", got)
	}
}

// The cursor's time can fill the legend's first line alone, with a long
// label after it: ↑ from the series' first line still climbs (T29).
func TestFullUpClimbsWhenTheTimeFillsTheFirstLine(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("enter") // CPU Utilization
	d.key("c")
	d.key("down")
	d.view()
	n := len(d.m.view.fullPlaces)
	if n < 3 || d.m.view.fullSel != 0 {
		t.Fatalf("setup: %d places, selection %d; want 3+ series, the first chosen", n, d.m.view.fullSel)
	}
	// As fullLayout places them when the time takes line 0 alone; keys
	// don't redraw, so ↑ reads these.
	places := []legendPlace{{1, 0}}
	for i := 1; i < n; i++ {
		places = append(places, legendPlace{2, 0})
	}
	d.m.view.fullPlaces = places
	d.key("up")
	if d.m.focus() != focusSub || d.m.view.fullSel != -1 {
		t.Errorf("up from the first series on line 1: focus %v, selection %d; want the sub-tab row, none chosen", d.m.focus(), d.m.view.fullSel)
	}
}

// ↑ climbs from a full-size widget with nothing to choose or scroll:
// one series, or blocks whose bands all fit (T29).
func TestFullUpClimbsWithNothingToMove(t *testing.T) {
	d, _ := openTelemetry(t)
	d.key("right") // Free Memory: one series
	d.key("enter")
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑ tabs") || strings.Contains(bar, "series") {
		t.Errorf("one series, full size: bar %q, want ↑ tabs and no series keys", bar)
	}
	d.key("up")
	if d.m.focus() != focusSub || !d.m.view.full {
		t.Errorf("one series: up: focus %v, full %v; want the sub-tab row, the chart kept", d.m.focus(), d.m.view.full)
	}

	b := blocksTelemetry(t, 224, 60) // room for every band
	b.key("right")
	b.key("enter")
	b.view()
	b.key("up")
	if b.m.focus() != focusSub || !b.m.view.full {
		t.Errorf("blocks, every band shown: up: focus %v, full %v; want the sub-tab row", b.m.focus(), b.m.view.full)
	}
}
