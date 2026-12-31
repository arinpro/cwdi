package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// metricsBody is the Metrics box's lines between its borders, plain, and
// the screen line of its top border.
func metricsBody(t *testing.T, d *driver) (body []string, top int) {
	t.Helper()
	lines := strings.Split(plain(d.view()), "\n")
	top = -1
	for i, l := range lines {
		if strings.HasPrefix(l, "╭") && strings.Contains(l, "Metrics (") {
			top = i
			break
		}
	}
	if top < 0 {
		t.Fatalf("no Metrics box on screen:\n%s", plain(d.view()))
	}
	for _, l := range lines[top+1:] {
		if strings.HasPrefix(l, "╰") {
			break
		}
		body = append(body, l)
	}
	return body, top
}

// selectedWhole reports whether the selected widget's title and its axis,
// and the lines under it to its full height, are all in body. (A widget
// with no data draws no legend, so the axis stands for its bottom.)
func selectedWhole(d *driver, body []string) bool {
	specs := d.m.widgetSpecs(d.m.widgets())
	title := []rune(specs[d.m.view.widget].Title)
	title = title[:min(len(title), 20)] // a long title is cut with …
	at := -1
	for i, l := range body {
		if strings.Contains(l, string(title)) {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	g := d.m.gridAt(len(body)+2, len(d.m.telemetryStatus()))
	if at+g.height > len(body) {
		return false
	}
	rest := strings.Join(body[at:at+g.height], "\n")
	return strings.Contains(rest, "┬")
}

func TestGridFillsThePanelWithACutOffRow(t *testing.T) {
	d, _ := openTelemetry(t)
	body, _ := metricsBody(t, d)
	// 120×40: one whole row, then the next row's top lines to the border.
	if strings.TrimSpace(strings.Trim(body[widgetHeight], "│┃")) == "" {
		t.Fatalf("the line under the first row is blank, want the next row's titles (T4):\n%s", strings.Join(body, "\n"))
	}
	// The second row is cut off: no room for its axis.
	if cut := strings.Join(body[widgetHeight:], "\n"); strings.Contains(cut, "┬") || len(body) >= 2*widgetHeight {
		t.Errorf("want the second row cut off at the border, its axis out of view (T4):\n%s", strings.Join(body, "\n"))
	}
}

func TestGridSelectedRowAlwaysWhole(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {240, 60}} {
		d, _ := openTelemetry(t)
		d.resize(size[0], size[1])
		for k := range len(d.m.widgets()) {
			body, _ := metricsBody(t, d)
			if !selectedWhole(d, body) {
				t.Fatalf("%d×%d, widget %d selected: its row isn't whole (T4):\n%s", size[0], size[1], k, strings.Join(body, "\n"))
			}
			d.key("down")
		}
	}
}

func TestGridScrollbarShowsWhenRowsDontFit(t *testing.T) {
	d, _ := openTelemetry(t)
	r := thumbRows(t, d.view(), "Metrics (")
	if len(r) == 0 || r[0] != 1 {
		t.Fatalf("19 widgets at 120×40, first selected: thumb on rows %v, want it at the top (T4)", r)
	}
	for range len(d.m.widgets()) {
		d.key("down")
	}
	body, _ := metricsBody(t, d)
	if r := thumbRows(t, d.view(), "Metrics ("); len(r) == 0 || r[len(r)-1] != len(body) {
		t.Errorf("last widget selected: thumb on rows %v, want it at the bottom, row %d (T4)", r, len(body))
	}
	// Tall enough for every row: no scrollbar.
	d.resize(240, 200)
	if r := thumbRows(t, d.view(), "Metrics ("); len(r) != 0 {
		t.Errorf("every row in view: thumb on rows %v, want none", r)
	}
}

func TestGridScrollbarAtEightyByTwentyFour(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(80, 24)
	if r := thumbRows(t, d.view(), "Metrics ("); len(r) == 0 {
		t.Errorf("80×24, one row of 2 of 19 widgets in view: no scrollbar (T4)")
	}
}

func TestGridScrollbarKeepsWidgetCells(t *testing.T) {
	d, _ := openTelemetry(t)
	body, _ := metricsBody(t, d)
	for i, l := range body {
		// Every line ends in the border or the thumb, one cell, after the
		// box's padding: the bar never takes a widget's cell.
		r := []rune(l)
		if len(r) != 120 || (r[len(r)-1] != '│' && r[len(r)-1] != '┃') || r[len(r)-2] != ' ' {
			t.Errorf("line %d %q: want 120 cells ending in a padding space and the border", i, l)
		}
	}
}

func TestGridKeepsLoadChartSize(t *testing.T) {
	d, _ := openTelemetry(t)
	with := panelLines(d.view(), "Database load")
	d.key("esc")
	if without := panelLines(d.view(), "Database load"); with != without {
		t.Errorf("load chart %d lines with Telemetry, %d without: want the same (T4)", with, without)
	}
}

// staleTelemetry is openTelemetry's view after a refresh both sources
// failed over the data they keep: two status lines above the grid (T20).
func staleTelemetry(t *testing.T) *driver {
	t.Helper()
	d, f := openTelemetry(t)
	f.Errs = map[string]error{"Metrics": throttledCW, "Counters": throttledPI}
	d.key("r")
	if n := len(d.m.telemetryStatus()); n != 2 {
		t.Fatalf("%d status lines after both sources failed, want 2", n)
	}
	return d
}

func TestGridUnderStatusLines(t *testing.T) {
	// Heights where the status lines change how many rows fit whole.
	for h := 40; h <= 60; h += 2 {
		d := staleTelemetry(t)
		d.resize(120, h)
		for k := range len(d.m.widgets()) {
			body, _ := metricsBody(t, d)
			if !selectedWhole(d, body) {
				t.Fatalf("120×%d, status lines shown, widget %d selected: its row isn't whole (T4, T20):\n%s", h, k, strings.Join(body, "\n"))
			}
			if !strings.Contains(body[0], "CloudWatch: ") {
				t.Fatalf("120×%d: the grid drew over the status lines:\n%s", h, strings.Join(body, "\n"))
			}
			d.key("down")
		}
	}
}

func TestGridWideTerminal(t *testing.T) {
	d, _ := openTelemetry(t)
	d.resize(240, 60)
	body, _ := metricsBody(t, d)
	g := d.m.gridAt(len(body)+2, 0)
	if g.cols <= 2 || len(body)/g.height < 2 {
		t.Fatalf("240×60: %d across, %d whole rows; want more than 2 across and 2 rows (T4)", g.cols, len(body)/g.height)
	}
	if under := 2 * g.height; under >= len(body) || strings.TrimSpace(strings.Trim(body[under], "│┃")) == "" {
		t.Errorf("240×60: the line under the whole rows is blank or missing, want the next row cut off (T4):\n%s", strings.Join(body, "\n"))
	}
}

func TestUpPastTheTopScrollsTheGridUp(t *testing.T) {
	d, _ := openTelemetry(t)
	n := len(d.m.widgets())
	for range n - 1 {
		d.key("down")
	}
	for k := n - 2; k >= 0; k-- {
		d.key("up")
		if body, _ := metricsBody(t, d); !selectedWhole(d, body) {
			t.Fatalf("up to widget %d: its row isn't whole (T4):\n%s", k, strings.Join(body, "\n"))
		}
	}
	if r := thumbRows(t, d.view(), "Metrics ("); len(r) == 0 || r[0] != 1 {
		t.Errorf("back at the first widget: thumb on rows %v, want it at the top", r)
	}
}

func TestUpPastTheTopScrollsTheEventsUp(t *testing.T) {
	d, _ := openEvents(t, 80, 24, func(f *awstest.Fake) { f.EventsResult = manyEvents(40) })
	for range 39 {
		d.key("down")
	}
	for k := 38; k >= 0; k-- {
		d.key("up")
		if want := fmt.Sprintf("event #%02d", k); !strings.Contains(eventsBox(t, d), want) {
			t.Fatalf("up to %s: it isn't on screen:\n%s", want, eventsBox(t, d))
		}
	}
}

func TestWidgetsDrawInBoxesTitledInTheBorder(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}} {
		d, _ := openTelemetry(t)
		d.resize(size[0], size[1])
		body, _ := metricsBody(t, d)
		if !strings.Contains(body[0], "╭─ CPU Utilization ─") || !strings.Contains(body[0], "╭─ Free Memory cw ─") {
			t.Errorf("%d×%d: the first row's top line %q, want each widget's box with its title in the border", size[0], size[1], body[0])
		}
		g := d.m.gridAt(len(body)+2, 0)
		if bottom := body[g.height-1]; strings.Count(bottom, "╰") != g.cols {
			t.Errorf("%d×%d: line %d %q, want %d boxes' bottom borders", size[0], size[1], g.height-1, bottom, g.cols)
		}
		if !selectedWhole(d, body) {
			t.Errorf("%d×%d: the first widget isn't whole in its box:\n%s", size[0], size[1], strings.Join(body, "\n"))
		}
		if size[1] >= 40 {
			// Full height: 6 plot rows between the top border and the axis.
			rows := 0
			for _, l := range body[1:] {
				if strings.Contains(l, "┬") {
					break
				}
				rows++
			}
			if rows != 6 {
				t.Errorf("%d×%d: %d plot rows in a box, want 6 (T4)", size[0], size[1], rows)
			}
		}
	}
}

func TestSelectedWidgetBorderLit(t *testing.T) {
	d, _ := openTelemetry(t)
	lit, dim := d.m.st.edgeOn.Render("╭─ "), d.m.st.edge.Render("╭─ ")
	first := strings.Split(d.view(), "\n")
	_, top := metricsBody(t, d)
	row := first[top+1]
	if strings.Count(row, lit) != 1 || strings.Index(row, lit) > strings.Index(row, dim) {
		t.Errorf("first row %q: want one lit border, the first widget's", plain(row))
	}
	d.key("right")
	row = strings.Split(d.view(), "\n")[top+1]
	if strings.Count(row, lit) != 1 || strings.Index(row, lit) < strings.Index(row, dim) {
		t.Errorf("after right, row %q: want the second widget's border lit, not the first's", plain(row))
	}
}

func TestTinyPanelDrawsWidgetsBare(t *testing.T) {
	d, _ := openTelemetry(t)
	s := d.m.widgetSpecs(d.m.widgets())[0]
	if got := d.m.boxedWidget(s, 36, 2); len(got) != 2 || strings.Contains(plain(strings.Join(got, "")), "╭") {
		t.Errorf("a 2-line widget %q, want it bare in 2 lines: no room for a box", got)
	}
}

func TestShortWidgetsKeepAxisAndLegend(t *testing.T) {
	d, _ := openTelemetry(t)
	s := d.m.widgetSpecs(d.m.widgets())[0] // CPU Utilization: points, so a legend
	for h := 5; h <= widgetHeight; h++ {
		got := plain(strings.Join(d.m.boxedWidget(s, widgetWidth, h), "\n"))
		if len(d.m.boxedWidget(s, widgetWidth, h)) != h || !strings.Contains(got, "┬") || !strings.Contains(got, "■ ") {
			t.Errorf("a %d-line widget, want %d lines with its axis and legend (T4):\n%s", h, h, got)
		}
	}
	// At 80×24 under two status lines, the grid's widgets shrink most.
	d = staleTelemetry(t)
	d.resize(80, 24)
	body, _ := metricsBody(t, d)
	if v := strings.Join(body, "\n"); !strings.Contains(v, "┬") || !strings.Contains(v, "■ ") {
		t.Errorf("80×24 with status lines: want each widget's axis and legend:\n%s", v)
	}
}

// At 80×24 under a role note and two status lines, the top row's line
// would leave the grid too short for a widget's axis and legend: the
// load chart gives up the line instead, never below its minimum, and
// only then (T4, T29).
func TestGridKeepsItsLegendUnderARoleNoteAndStatusLines(t *testing.T) {
	d := staleTelemetry(t)
	d.m.view.inst.Cluster = "c1"
	d.m.roles.err = errors.New("denied") // "role unknown: denied" takes a line
	d.resize(80, 24)
	body, _ := metricsBody(t, d)
	if v := strings.Join(body, "\n"); !strings.Contains(v, "┬") || !strings.Contains(v, "■ ") {
		t.Errorf("80×24 under a role note and status lines: want each widget's axis and legend:\n%s", v)
	}
	lines, chartEnd, _, _, _ := panelRows(t, d)
	if chart := chartEnd - lineOf(strings.Join(lines, "\n"), "Database load") + 1; chart < minChartLines {
		t.Errorf("the load chart has %d lines, under its minimum %d", chart, minChartLines)
	}
}
