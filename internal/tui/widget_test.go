package tui

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/chart"
)

var (
	widgetStart = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	widgetEnd   = widgetStart.Add(time.Hour)
)

// testWidget is a widget of two series over 12 points.
func testWidget() widgetSpec {
	return widgetSpec{
		Title: "Read and write IOPS", Unit: aws.UnitPerSecond,
		Series: []widgetSeries{
			{Label: "read", Values: []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}},
			{Label: "write", Values: []float64{12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}},
		},
		Start: widgetStart, End: widgetEnd, Cursor: -1,
	}
}

func draw(w widgetSpec, width, height int, mode chartMode) []string {
	return ts.drawWidget(w, width, height, mode, time.UTC)
}

func TestWidgetFitsItsBox(t *testing.T) {
	for _, mode := range []chartMode{modeBraille, modeBlocks} {
		for _, size := range [][2]int{{widgetInner, 10}, {9, 5}, {3, 5}} {
			lines := draw(testWidget(), size[0], size[1], mode)
			if len(lines) != size[1] {
				t.Fatalf("mode %d: %d lines, want %d", mode, len(lines), size[1])
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w > size[0] {
					t.Errorf("mode %d: line %d is %d wide, want at most %d: %q", mode, i, w, size[0], plain(l))
				}
			}
		}
	}
}

func TestWidgetTitleMarksCloudWatch(t *testing.T) {
	w := testWidget()
	if got := plain(draw(w, widgetInner, 10, modeBraille)[0]); strings.Contains(got, "cw") {
		t.Errorf("title %q, want no cw mark with no CloudWatch series", got)
	}
	w.CloudWatch = true
	if got := plain(draw(w, widgetInner, 10, modeBraille)[0]); !strings.HasPrefix(got, "Read and write IOPS cw") {
		t.Errorf("title %q, want the cw mark after the title", got)
	}
}

func TestWidgetTitleCutToFit(t *testing.T) {
	w := testWidget()
	w.Title = "Database load by the waits a session spent most of its time in"
	w.CloudWatch = true
	got := plain(draw(w, 30, 10, modeBraille)[0])
	if lipgloss.Width(got) > 30 || !strings.HasSuffix(got, "… cw") {
		t.Errorf("title %q, want it cut with … to fit 30 columns, keeping the cw mark", got)
	}
}

func TestWidgetYLabelsInUnit(t *testing.T) {
	w := testWidget()
	w.Unit = aws.UnitBytes
	w.Series = []widgetSeries{{Label: "free", Values: []float64{0, 1024, 2048}}}
	lines := draw(w, widgetInner, 9, modeBraille)
	// Title, then 5 plot rows: the top, middle and bottom are labelled.
	for row, want := range map[int]string{1: "2KB", 3: "1KB", 5: "0B"} {
		if got := plain(lines[row]); !strings.HasPrefix(strings.TrimLeft(got, " "), want+" ") {
			t.Errorf("row %d = %q, want it labelled %s", row, got, want)
		}
	}
	if got := strings.TrimLeft(plain(lines[2]), " "); strings.ContainsAny(got[:1], "0123456789") {
		t.Errorf("row 2 = %q, want no label between the top and the middle", got)
	}
}

func TestWidgetDrawsBraille(t *testing.T) {
	lines := draw(testWidget(), widgetInner, 10, modeBraille)
	if !strings.ContainsAny(plain(strings.Join(lines[1:7], "")), "⠁⠂⠄⡀⠈⠐⠠⢀⠉⠒⠤⣀") {
		t.Errorf("plot = %q, want Braille lines", plain(strings.Join(lines[1:7], "\n")))
	}
}

// tinted is the columns of a styled line drawn on the cursor's tint.
func tinted(line string) []int {
	bg := strings.TrimSuffix(strings.TrimPrefix(opening(lipgloss.NewStyle().Background(ts.cursor.GetBackground())), "\x1b["), "m")
	var cols []int
	on, col := false, 0
	for rest := line; rest != ""; {
		if loc := sgr.FindStringIndex(rest); loc != nil && loc[0] == 0 {
			on = strings.Contains(rest[:loc[1]], bg)
			rest = rest[loc[1]:]
			continue
		}
		r := []rune(rest)[0]
		if on {
			cols = append(cols, col)
		}
		col += lipgloss.Width(string(r))
		rest = rest[len(string(r)):]
	}
	return cols
}

func TestWidgetCursorColumnTinted(t *testing.T) {
	for _, mode := range []chartMode{modeBraille, modeBlocks} {
		w := testWidget()
		if lines := draw(w, widgetInner, 10, mode); len(tinted(strings.Join(lines, ""))) != 0 {
			t.Errorf("mode %d: tinted cells with no cursor", mode)
		}
		w.Cursor = 11 // the last point
		lines := draw(w, widgetInner, 10, mode)
		// Braille draws the last point in the plot's last column; blocks
		// spaces its bars out, so the last bar is the bottom row's last
		// cell drawn.
		want := []int{widgetInner - 1}
		if mode == modeBlocks {
			want = []int{len([]rune(strings.TrimRight(plain(lines[6]), " ─"))) - 1} // a grid line isn't a bar
		}
		for row := 1; row <= 6; row++ {
			if got := tinted(lines[row]); !slices.Equal(got, want) {
				t.Errorf("mode %d: row %d tinted at %v, want %v", mode, row, got, want)
			}
		}
	}
	// Mid-plot, Braille's cursor is still a single column.
	w := testWidget()
	w.Cursor = 5
	// The labels are 12, 6 and 0: a gutter of 2 and a space, then the
	// plot's columns.
	if got, want := tinted(draw(w, widgetInner, 10, modeBraille)[3]), 3+chart.LayLine(12, widgetInner-3).Col(5); !slices.Equal(got, []int{want}) {
		t.Errorf("tinted at %v mid-plot, want column %d alone", got, want)
	}
}

func TestWidgetLegendOneColourPerSeries(t *testing.T) {
	legend := draw(testWidget(), widgetInner, 10, modeBraille)[9]
	for k, label := range []string{"read", "write"} {
		if !strings.Contains(legend, ts.waits[k].Render("■")+" "+label) {
			t.Errorf("legend %q, want %s in colour %d", plain(legend), label, k)
		}
	}
}

func TestWidgetBlocksOneOfN(t *testing.T) {
	lines := draw(testWidget(), widgetInner, 10, modeBlocks)
	legend := plain(lines[9])
	if !strings.Contains(legend, "■ read") || !strings.Contains(legend, "1 of 2") || strings.Contains(legend, "write") {
		t.Errorf("legend %q, want the first series with 1 of 2", legend)
	}
	if styled := strings.Join(lines[1:7], ""); strings.Contains(styled, opening(ts.waits[1])) {
		t.Errorf("plot draws the second series' colour, want the first series alone")
	}
	plot := plain(strings.Join(lines[1:6], ""))
	if !strings.ContainsAny(plot, "▁▂▃▄▅▆▇█") || strings.ContainsAny(plot, "⠁⠂⠄⡀⠈⠐⠠⢀") {
		t.Errorf("plot %q, want bars and no Braille", plot)
	}
	one := testWidget()
	one.Series = one.Series[:1]
	if legend := plain(draw(one, widgetInner, 10, modeBlocks)[9]); strings.Contains(legend, "of") {
		t.Errorf("legend %q, want no count for a single series", legend)
	}
}

func TestFullBlocksRowPerSeries(t *testing.T) {
	w := testWidget()
	w.Series = append(w.Series, widgetSeries{Label: "other", Values: []float64{3, 3, 3}})
	lines, _ := ts.drawFull(w, 0, "", 60, 20, time.UTC)
	if len(lines) != 20 {
		t.Fatalf("%d lines, want 20", len(lines))
	}
	var at []int
	for i, l := range lines {
		for _, label := range []string{"read", "write", "other"} {
			if strings.HasPrefix(plain(l), "■ "+label) {
				at = append(at, i)
			}
		}
	}
	if len(at) != 3 || at[1]-at[0] != at[2]-at[1] || at[1]-at[0] < 2 {
		t.Fatalf("series headings at lines %v, want 3 at an equal spacing, each over its bars", at)
	}
	for k := range 3 {
		if bars := plain(lines[at[k]+1]); !strings.ContainsAny(bars, "▁▂▃▄▅▆▇█") {
			t.Errorf("series %d's first row %q, want its bars", k, bars)
		}
	}
	if ticks, times := plain(lines[18]), plain(lines[19]); !strings.Contains(ticks, "┬") || !strings.HasSuffix(strings.TrimRight(times, " "), "10:55") {
		t.Errorf("last lines %q and %q, want the time axis", ticks, times)
	}
}

func TestWidgetSanitisesLabels(t *testing.T) {
	w := testWidget()
	w.Title = "IO\x07 by volume"
	w.Series[0].Label = "nvme1n1\x1b]0;owned\x07"
	for _, l := range draw(w, widgetInner, 10, modeBraille) {
		if strings.ContainsAny(plain(l), "\x07\x1b") {
			t.Errorf("line %q, want no control characters", l)
		}
	}
}

func TestFormatUnit(t *testing.T) {
	for _, tc := range []struct {
		v    float64
		u    aws.Unit
		want string
	}{
		{42, aws.UnitPercent, "42%"},
		{99.5, aws.UnitPercent, "99.5%"},
		{0, aws.UnitBytes, "0B"},
		{512, aws.UnitBytes, "512B"},
		{1536, aws.UnitBytes, "1.5KB"},
		{1000 * 1024, aws.UnitBytes, "0.98MB"},
		{3 << 30, aws.UnitBytes, "3GB"},
		{2.5 * (1 << 20), aws.UnitBytesPerSecond, "2.5MB/s"},
		{12.34, aws.UnitMilliseconds, "12.3ms"},
		{0.0042, aws.UnitSeconds, "0.0042s"},
		{950, aws.UnitPerSecond, "950"},
		{1500, aws.UnitPerSecond, "1.5k"},
		{2e6, aws.UnitPerMinute, "2M"},
		{7, aws.UnitCount, "7"},
		{-3, aws.UnitCount, "-3"},
		{0.123, aws.UnitCount, "0.12"},
	} {
		if got := formatUnit(tc.v, tc.u); got != tc.want {
			t.Errorf("formatUnit(%v, %s) = %q, want %q", tc.v, tc.u, got, tc.want)
		}
	}
	for _, v := range []float64{math.MaxFloat64, -math.MaxFloat64, 1e-300} {
		if got := formatUnit(v, aws.UnitBytesPerSecond); lipgloss.Width(got) > 14 {
			t.Errorf("formatUnit(%v) = %q, want a short label", v, got)
		}
	}
}

// FuzzWidget checks T25 for the whole widget: any values, any size,
// either mode, and the cursor anywhere, without panicking and inside its
// box.
func FuzzWidget(f *testing.F) {
	f.Add([]byte{1, 2, 250, 3, 251, 252, 253}, uint8(36), uint8(10), int8(2), false, uint8(12))
	f.Add([]byte{}, uint8(0), uint8(0), int8(-1), true, uint8(0))
	f.Fuzz(func(t *testing.T, raw []byte, w, h uint8, cursor int8, blocks bool, points uint8) {
		spec := testWidget()
		spec.Cursor = int(cursor)
		spec.Points = int(points)
		spec.Series = []widgetSeries{{Label: "a"}, {Label: "b"}}
		for i, b := range raw {
			v := float64(int8(b))
			switch b {
			case 250:
				v = math.NaN()
			case 251:
				v = math.Inf(1)
			case 252:
				v = math.Inf(-1)
			case 253:
				v = math.MaxFloat64
			}
			spec.Series[i%2].Values = append(spec.Series[i%2].Values, v)
		}
		mode := modeBraille
		if blocks {
			mode = modeBlocks
		}
		width, height := int(w%160), int(h%40)
		full, _ := ts.drawFull(spec, int(h), "a note", width, height, time.UTC)
		fullLines := ts.drawFullLines(spec, int(w)%9-1, "a note", width, height, time.UTC)
		for _, lines := range [][]string{draw(spec, width, height, mode), full, fullLines} {
			if width == 0 || height == 0 {
				if len(lines) != 0 {
					t.Fatalf("%d lines with no area, want none", len(lines))
				}
				continue
			}
			if len(lines) != height {
				t.Fatalf("%d lines, want %d", len(lines), height)
			}
			for _, l := range lines {
				if lw := lipgloss.Width(l); lw > width {
					t.Fatalf("line %q is %d wide, want at most %d", plain(l), lw, width)
				}
			}
		}
	})
}

func TestWidgetPlotColoursCellsByOwner(t *testing.T) {
	// The same values twice: every cell is shared, so all of them take
	// the later series' colour (T4).
	w := testWidget()
	w.Series[1].Values = w.Series[0].Values
	plot := strings.Join(draw(w, widgetInner, 10, modeBraille)[1:7], "")
	if !strings.Contains(plot, opening(ts.waits[1])) || strings.Contains(plot, opening(ts.waits[0])) {
		t.Errorf("plot colours, want every shared cell in the second series' colour")
	}
	// Crossing lines: each keeps its own colour where it's alone.
	plot = strings.Join(draw(testWidget(), widgetInner, 10, modeBraille)[1:7], "")
	if !strings.Contains(plot, opening(ts.waits[0])) || !strings.Contains(plot, opening(ts.waits[1])) {
		t.Errorf("plot colours, want both series' colours")
	}
}

func TestWidgetAxisSpansThePoints(t *testing.T) {
	// 12 points, one each 5 minutes from 10:00: the last is 10:55's.
	for _, tc := range []struct {
		mode chartMode
	}{
		{modeBraille},
		{modeBlocks},
	} {
		lines := draw(testWidget(), widgetInner, 10, tc.mode)
		ticks, times := plain(lines[7]), plain(lines[8])
		if first := strings.IndexRune(ticks, '┬'); first != 3 {
			t.Errorf("mode %d: first tick at %d, want the plot's first column, 3", tc.mode, first)
		}
		if !strings.HasSuffix(strings.TrimRight(times, " "), "10:55") {
			t.Errorf("mode %d: times %q, want them to end at the last point, 10:55", tc.mode, times)
		}
		if tc.mode == modeBraille && !strings.HasSuffix(times, "10:55") {
			t.Errorf("times %q, want 10:55 at the right edge, where Braille draws the last point", times)
		}
		if tc.mode == modeBlocks {
			// The last tick sits under the last bar.
			bar := len([]rune(strings.TrimRight(plain(lines[6]), " ─"))) - 1 // a grid line isn't a bar
			if last := len([]rune(ticks[:strings.LastIndex(ticks, "┬")])); last != bar {
				t.Errorf("last tick at %d, want it under the last bar, %d", last, bar)
			}
		}
	}
}

func TestFullDrawsTheSeriesThatFit(t *testing.T) {
	w := testWidget()
	for _, l := range []string{"c", "d", "e"} {
		w.Series = append(w.Series, widgetSeries{Label: l, Values: []float64{1, 2}})
	}
	// 10 lines: the title, the axis's 2, a line saying how many more,
	// and 6 for bands of at least 2.
	lines, _ := ts.drawFull(w, 0, "", 40, 10, time.UTC)
	n := 0
	for _, l := range lines {
		if strings.HasPrefix(plain(l), "■ ") {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d series drawn, want the 3 that fit", n)
	}
	if got := plain(lines[7]); got != "↑↓ 2 more" {
		t.Errorf("line above the axis %q, want ↑↓ 2 more for the series left out", got)
	}
	if !strings.Contains(plain(lines[8]), "┬") {
		t.Errorf("line 8 %q, want the axis under the note", plain(lines[8]))
	}
	// At 11 lines four bands would fill the room, leaving the note no line:
	// it takes one, so three are drawn and the axis stays at the bottom.
	lines, _ = ts.drawFull(w, 0, "", 40, 11, time.UTC)
	if got, ticks := plain(lines[8]), plain(lines[9]); got != "↑↓ 2 more" || !strings.Contains(ticks, "┬") {
		t.Errorf("lines 8 and 9 = %q and %q, want ↑↓ 2 more over the axis", got, ticks)
	}
	// When every series fits, there's no note.
	all, _ := ts.drawFull(testWidget(), 0, "", 40, 10, time.UTC)
	for _, l := range all {
		if strings.Contains(plain(l), "more") {
			t.Errorf("line %q, want no note when every series is drawn", plain(l))
		}
	}
}

func TestFullBandsShareTheAxis(t *testing.T) {
	w := testWidget()
	w.Series[0].Values = []float64{1500, 1200, 900} // labelled 1.5k: 4 wide
	w.Series[1].Values = []float64{12, 6, 3}        // labelled 12: 2 wide
	lines, _ := ts.drawFull(w, 0, "", 40, 12, time.UTC)
	tick := strings.IndexRune(plain(lines[10]), '┬')
	for i, l := range lines[1:10] {
		p := plain(l)
		if strings.HasPrefix(p, "■") || p == "" {
			continue
		}
		if start := strings.Index(p, "0 ") + 2; strings.HasSuffix(strings.TrimRight(p[:start], " "), "0") && start != tick {
			t.Errorf("line %d's plot starts at %d, want %d, under the axis's first tick", i+1, start, tick)
		}
	}
}

// A blocks plot's scale changes with its width, so its labels' width
// does too; the gutter must end up holding them, at every width.
func TestWidgetGutterHoldsItsLabels(t *testing.T) {
	w := testWidget()
	w.Unit = aws.UnitCount
	// At 8 columns these swing between labels 3 and 5 wide as the gutter
	// changes the plot's width (found by search).
	w.Series = []widgetSeries{{Label: "q", Values: []float64{979.02, 999, 1018.98}}}
	for width := 8; width <= 60; width++ {
		for _, l := range draw(w, width, 9, modeBlocks)[1:6] {
			if p := plain(l); strings.Contains(p, "…") {
				t.Fatalf("width %d: row %q cut short, want its label inside the gutter", width, p)
			}
		}
	}
}

func TestWidgetAxisLongWindow(t *testing.T) {
	// 600 days a day a point: the window times an index overflows.
	w := testWidget()
	w.End = w.Start.Add(600 * 24 * time.Hour)
	w.Series = []widgetSeries{{Label: "a", Values: make([]float64, 600)}}
	times := strings.TrimRight(plain(draw(w, 60, 10, modeBraille)[8]), " ")
	if want := w.Start.Add(599 * 24 * time.Hour).Format("2006/01/02"); !strings.HasSuffix(times, want) {
		t.Errorf("times %q, want them to end at the last point, %s", times, want)
	}
}

func TestWidgetShortSeriesEndsWhereItsDataDoes(t *testing.T) {
	// A 12-point window whose series has only its first 6 points.
	w := testWidget()
	w.Points = 12
	w.Series = []widgetSeries{{Label: "a", Values: []float64{1, 2, 3, 4, 5, 6}}}
	for _, mode := range []chartMode{modeBraille, modeBlocks} {
		lines := draw(w, widgetInner, 10, mode)
		right := 0
		for _, l := range lines[1:7] {
			// Blocks marks a missing bar · (F5), and a label row's empty
			// cells carry a grid line: neither is data.
			right = max(right, len([]rune(strings.TrimRight(plain(l), " ·─"))))
		}
		// The plot is columns 2 to 35; its data ends half way.
		if right > 2+34/2+2 {
			t.Errorf("mode %d: data drawn to column %d, want it to end half way across", mode, right)
		}
		if times := strings.TrimRight(plain(lines[8]), " "); !strings.HasSuffix(times, "10:55") {
			t.Errorf("mode %d: times %q, want the window's axis, to 10:55", mode, times)
		}
	}
}

func TestWidgetBlocksAllZeroHasAScale(t *testing.T) {
	w := testWidget()
	w.Series = []widgetSeries{{Label: "a", Values: []float64{0, 0, 0, 0}}}
	lines := draw(w, widgetInner, 9, modeBlocks)
	if top, bot := strings.TrimLeft(plain(lines[1]), " "), strings.TrimLeft(plain(lines[5]), " "); !strings.HasPrefix(top, "1 ") || !strings.HasPrefix(bot, "0 ") {
		t.Errorf("labels %q and %q, want a scale of 0 to 1", top, bot)
	}
}

func TestWidgetAxisWithNoneOrOnePoint(t *testing.T) {
	w := testWidget()
	w.Series = []widgetSeries{{Label: "a"}}
	if times := strings.TrimSpace(plain(draw(w, widgetInner, 10, modeBraille)[8])); !strings.HasPrefix(times, "10:00") || !strings.HasSuffix(times, "11:00") {
		t.Errorf("times %q with no points, want the window, 10:00 to 11:00", times)
	}
	w.Series[0].Values = []float64{3}
	if times := strings.TrimSpace(plain(draw(w, widgetInner, 10, modeBraille)[8])); times != "10:00" {
		t.Errorf("times %q with one point, want its time alone", times)
	}
}

// labelEnds is where each labelled plot row's label ends, in plain lines.
func labelEnds(lines []string) []int {
	var ends []int
	for _, l := range lines {
		p := []rune(plain(l))
		if len(p) == 0 || p[0] == '■' {
			continue
		}
		for i := 0; i+1 < len(p); i++ {
			if p[i] != ' ' && p[i+1] == ' ' && strings.ContainsRune("0123456789%BsKMGTk", p[i]) {
				ends = append(ends, i)
				break
			}
			if p[i] != ' ' && !strings.ContainsRune("0123456789.%BsKMGTk/-e+", p[i]) {
				break // a plot cell first: no label on this row
			}
		}
	}
	return ends
}

func TestFullBandsSettleOneGutter(t *testing.T) {
	// At 8 columns, drawing the first band with the second's wider
	// gutter narrows its plot, which changes its scale and widens its
	// labels again (found by search): one pass isn't enough.
	w := testWidget()
	w.Series = []widgetSeries{
		{Label: "a", Values: []float64{9500, 9900, 10500, 9500}},
		{Label: "b", Values: []float64{10.7, 9.6, 10.3}},
	}
	for width := 8; width <= 40; width++ {
		lines, _ := ts.drawFull(w, 0, "", width, 14, time.UTC)
		ends := labelEnds(lines[1 : len(lines)-2])
		for _, e := range ends {
			if e != ends[0] {
				t.Fatalf("width %d: labels end at %v, want one gutter for every band", width, ends)
			}
		}
	}
}

func TestFullShortSeriesOnTheSharedAxis(t *testing.T) {
	w := testWidget()
	w.Series[1].Values = w.Series[1].Values[:3] // the rest is missing
	lines, _ := ts.drawFull(w, 0, "", 40, 14, time.UTC)
	var rights []int
	for i, l := range lines {
		if strings.HasPrefix(plain(l), "■") {
			rights = append(rights, len([]rune(strings.TrimRight(plain(lines[i+2]), " "))))
		}
	}
	if len(rights) != 2 || rights[1] > rights[0]/2 {
		t.Errorf("bands end at columns %v, want the 3-point series to end in the first quarter", rights)
	}
}

func TestFullBandsInTheirHeadingsColours(t *testing.T) {
	lines, _ := ts.drawFull(testWidget(), 0, "", 40, 14, time.UTC)
	k := -1
	for _, l := range lines[1 : len(lines)-2] {
		if strings.HasPrefix(plain(l), "■") {
			k++
			continue
		}
		if k >= 0 && strings.ContainsAny(plain(l), "▁▂▃▄▅▆▇█") && !strings.Contains(l, opening(ts.waits[k])) {
			t.Errorf("band %d's bars %q, want them in its heading's colour", k, plain(l))
		}
	}
	if k != 1 {
		t.Fatalf("%d bands, want 2", k+1)
	}
}

func TestWidgetNoteCentredWhenNoPoints(t *testing.T) {
	w := testWidget()
	w.Note = "No data in this range"
	w.Series = []widgetSeries{{Label: "read", Values: []float64{math.NaN(), math.NaN()}, Note: w.Note}}
	lines := draw(w, widgetInner, 10, modeBraille)
	mid := plain(lines[3]) // the plot's middle row of 6 (lines 1–6)
	if got := strings.TrimSpace(mid); got != w.Note {
		t.Fatalf("plot's middle row = %q, want the note alone (T8)", mid)
	}
	if lead := len(mid) - len(strings.TrimLeft(mid, " ")); lead != (widgetInner-len(w.Note))/2 {
		t.Errorf("note starts at %d, want %d: centred", lead, (widgetInner-len(w.Note))/2)
	}
	for _, l := range lines[1:7] {
		if strings.ContainsAny(plain(l), "%0123456789") && !strings.Contains(plain(l), w.Note) {
			t.Errorf("plot row %q, want no y labels without points", plain(l))
		}
	}
	if !strings.Contains(plain(lines[7]), "─") {
		t.Errorf("axis %q, want it kept under a note", plain(lines[7]))
	}
	if legend := strings.TrimSpace(plain(lines[9])); legend != "□ read" {
		t.Errorf("legend %q, want it kept under a note, hollow and without the note again", legend)
	}
}

func TestSeriesNoteOnItsOwnLine(t *testing.T) {
	// The reviewer's case: a mixed widget at its narrowest, one series
	// denied. The note gets its own line, and the legend keeps the names
	// of the series that draw rather than giving way to the note.
	w := testWidget()
	w.Series = append(w.Series, widgetSeries{Label: "CommitLatency", Note: "needs cloudwatch:GetMetricData"})
	lines := draw(w, widgetInner, 10, modeBraille)
	if got := strings.TrimSpace(plain(lines[1])); got != "needs cloudwatch:GetMetricData" {
		t.Errorf("line under the title = %q, want the series' note (T16)", got)
	}
	legend := plain(lines[9])
	for _, want := range []string{"■ read", "■ write", "□ CommitLatency"} {
		if !strings.Contains(legend, want) {
			t.Errorf("legend %q lacks %q: drawn series keep their names, a noted one is hollow", legend, want)
		}
	}
	if strings.Contains(legend, "needs") {
		t.Errorf("legend %q repeats the note, which has its own line", legend)
	}
	if !strings.ContainsAny(plain(strings.Join(lines[2:7], "")), "⠁⠂⠄⡀⠈⠐⠠⢀⠉⠒⠤⣀") {
		t.Error("plot has no lines, want the series without a note still drawn")
	}
	for i, l := range lines {
		if n := lipgloss.Width(l); n > widgetInner {
			t.Errorf("line %d is %d wide, want at most %d", i, n, widgetInner)
		}
	}
}

func TestNoteSanitisedAndCut(t *testing.T) {
	const hostile = "throttled\x1b]0;owned\x07 by AWS, a note far wider than its widget"
	whole := testWidget()
	whole.Series, whole.Note = nil, hostile
	series := testWidget()
	series.Series[1] = widgetSeries{Label: "write", Note: hostile}
	for name, w := range map[string]widgetSpec{"widget note": whole, "series note": series} {
		for i, l := range draw(w, 20, 10, modeBraille) {
			if strings.ContainsAny(plain(l), "\x07\x1b") {
				t.Errorf("%s: line %d %q, want no control characters", name, i, l)
			}
			if n := lipgloss.Width(l); n > 20 {
				t.Errorf("%s: line %d is %d wide, want at most 20", name, i, n)
			}
		}
	}
}

// When even the first name and the count don't fit, the first name is
// cut to make room, so the legend still says what's drawn; a bare "+N"
// named nothing (T4).
func TestWidgetLegendCutsTheFirstNameBeforeDroppingIt(t *testing.T) {
	w := testWidget()
	for k, l := range []string{"db.Transactions.active_transactions", "db.Transactions.blocked_transactions", "db.Transactions.xact_commit"} {
		w.Series = append(w.Series[:k], widgetSeries{Label: l, Values: w.Series[0].Values})
	}
	w.Series = w.Series[:3]
	legend := plain(draw(w, widgetInner, 10, modeBraille)[9])
	if !regexp.MustCompile(`^■ db\.Transactions\.\S*…  \+2$`).MatchString(strings.TrimSpace(legend)) {
		t.Errorf("legend %q at %d, want the first name cut with … then +2", legend, widgetInner)
	}
	if n := lipgloss.Width(legend); n > widgetInner {
		t.Errorf("legend %q is %d wide, want at most %d", legend, n, widgetInner)
	}
	if all := plain(ts.widgetLegend(w, 0, modeBraille)); strings.Count(all, "■") != 3 || strings.Contains(all, "…") {
		t.Errorf("legend at width 0 (no limit) %q, want every name whole", all)
	}
	w.Series = w.Series[:1] // one long name: cut, with no count
	w.Series[0].Label += "_and_more_words"
	if legend := strings.TrimSpace(plain(draw(w, widgetInner, 10, modeBraille)[9])); !regexp.MustCompile(`^■ db\.Transactions\.\S*…$`).MatchString(legend) || lipgloss.Width(legend) != widgetInner {
		t.Errorf("one series: legend %q, want its name cut with …, filling all %d cells: no room kept for a count", legend, widgetInner)
	}
}
