package tui

import (
	"strings"
	"testing"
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
	g := d.m.gridAt(len(body)+2, 0)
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
