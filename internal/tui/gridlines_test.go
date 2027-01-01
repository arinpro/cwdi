package tui

import (
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/tui/chart"
)

// plotCells is a plot row without its gutter of y labels: what the
// chart drew.
func plotCells(row string, gutter int) []rune {
	return []rune(plain(row))[gutter+1:]
}

// Telemetry's plots draw a dim line at each y label, as the console's
// charts do, in the cells no data covers (R3 spec T5).
func TestPlotRowsDrawGridLinesAtTheLabels(t *testing.T) {
	w := testWidget()
	w.Series = w.Series[:1] // 1 to 12: the top row has data only at its end
	rows, gutter := ts.plotRows(w.Series, 0, -1, w, w.axis(), 40, 6, modeBraille, 0)
	labelled := map[int]bool{0: true, (len(rows) - 1) / 2: true, len(rows) - 1: true}
	// The line is dim: in the border's colour, so it doesn't compete with
	// the data. A run of it opens with that colour's sequence.
	dim, _ := strings.CutSuffix(ts.edge.Render("─"), "─\x1b[m")
	for r, row := range rows {
		cells := string(plotCells(row, gutter))
		if got := strings.Contains(cells, "─"); got != labelled[r] {
			t.Errorf("row %d (labelled %v) has a grid line %v: %q", r, labelled[r], got, cells)
		}
		if labelled[r] && !strings.Contains(row, dim+"─") {
			t.Errorf("row %d's grid line isn't in the border's dim colour: %q", r, row)
		}
	}
	top := plotCells(rows[0], gutter)
	if !strings.ContainsFunc(string(top), isBraille) {
		t.Errorf("top row %q lost its data to the grid line", string(top))
	}
}

func TestBlockRowsDrawGridLinesAroundTheBars(t *testing.T) {
	w := testWidget()
	w.Series = []widgetSeries{{Label: "read", Values: []float64{1, 1, nan, 1, 12, 1}}}
	rows, gutter := ts.plotRows(w.Series, 0, -1, w, w.axis(), 30, 4, modeBlocks, 0)
	top, bottom := plotCells(rows[0], gutter), plotCells(rows[len(rows)-1], gutter)
	if !strings.ContainsRune(string(top), '─') || !strings.ContainsRune(string(top), '█') {
		t.Errorf("top row %q: want the tall bar's block and a grid line beside it", string(top))
	}
	if strings.ContainsRune(string(bottom), '·') {
		t.Errorf("bottom row %q: a missing period is marked; want it blank, as on the console", string(bottom))
	}
}

func TestGridWidgetHasGridLines(t *testing.T) {
	isBlock := func(r rune) bool { return r >= '▁' && r <= '█' }
	for mode, isData := range map[chartMode]func(rune) bool{modeBraille: isBraille, modeBlocks: isBlock} {
		lines := draw(testWidget(), widgetInner, 10, mode)
		found := false
		for _, l := range lines {
			// A plot row, not the time axis's line: it has data too.
			p := plain(l)
			found = found || (strings.Contains(p, "─") && strings.ContainsFunc(p, isData))
		}
		if !found {
			t.Errorf("mode %d: no plot row of a grid widget at %d cells has a grid line:\n%s", mode, widgetInner, plain(strings.Join(lines, "\n")))
		}
	}
}

// The cursor's column tints a grid cell as it tints any other, under
// the line's own dim colour.
func TestCursorTintsAGridCell(t *testing.T) {
	got := ts.colourCells("─", []int{chart.Grid}, nil, 0, 1)
	if want := ts.edge.Background(ts.cursor.GetBackground()).Render("─"); got != want {
		t.Errorf("a grid cell in the cursor's column = %q, want %q", got, want)
	}
	if got, want := ts.colourCells("─", []int{chart.Grid}, nil, -1, -1), ts.edge.Render("─"); got != want {
		t.Errorf("a grid cell = %q, want %q, the border's dim colour", got, want)
	}
}
