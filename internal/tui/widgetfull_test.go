package tui

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

func TestSeriesStatAtCursorMinMax(t *testing.T) {
	w := testWidget()
	w.Cursor = 3 // 10:15, the 4th of 12 five-minute points
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read  at 10:15 4  min 1  max 12"; got != want {
		t.Errorf("seriesStat = %q, want %q (R3 spec T6)", got, want)
	}
	if got, want := plain(ts.seriesStat(w, 1, time.UTC)), "■ write  at 10:15 9  min 1  max 12"; got != want {
		t.Errorf("seriesStat = %q, want %q", got, want)
	}
}

func TestSeriesStatNamesOnlyWhenCursorHidden(t *testing.T) {
	w := testWidget() // the cursor hidden
	w.Series[0].Values = []float64{1, 2, 3, nan, nan}
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read"; got != want {
		t.Errorf("seriesStat with the cursor hidden = %q, want %q: no point is chosen, so no value, min or max, as the console shows none before a hover (R3 spec T6)", got, want)
	}
}

func TestSeriesStatLatestWithoutALoadChart(t *testing.T) {
	w := testWidget() // the cursor hidden
	w.Latest = true   // and none to show: no load chart
	w.Series[0].Values = []float64{1, 2, 3, nan, nan}
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read  at 10:10 3  min 1  max 3"; got != want {
		t.Errorf("seriesStat without a load chart = %q, want %q: its latest point, as no cursor can choose one (R3 spec T6)", got, want)
	}
}

func TestSeriesStatCursorOnAGap(t *testing.T) {
	w := testWidget()
	w.Series[0].Values = []float64{1, nan, 3}
	w.Cursor = 1
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read  at 10:05 –  min 1  max 3"; got != want {
		t.Errorf("seriesStat on a missing point = %q, want %q", got, want)
	}
}

func TestSeriesStatInUnitAndSeconds(t *testing.T) {
	w := testWidget()
	w.Unit = "Bytes"
	w.End = w.Start.Add(6 * time.Minute) // 12 points of 30 s
	w.Series[0].Values = []float64{2048, 4096}
	w.Cursor = 1
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read  at 10:00:30 4KB  min 2KB  max 4KB"; got != want {
		t.Errorf("seriesStat = %q, want %q: the widget's unit, and seconds under a minute's period", got, want)
	}
}

func TestSeriesStatNoteInPlaceOfNumbers(t *testing.T) {
	w := testWidget()
	w.Series[0] = widgetSeries{Label: "read", Note: cwDeniedNote}
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "□ read  "+cwDeniedNote; got != want {
		t.Errorf("seriesStat of a noted series = %q, want %q", got, want)
	}
	w.Series[0] = widgetSeries{Label: "read", Values: []float64{nan, nan}}
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read  no data"; got != want {
		t.Errorf("seriesStat of a series with no point = %q, want %q", got, want)
	}
}

func TestSeriesStatSanitisesVolume(t *testing.T) {
	w := testWidget()
	w.Series[0].Label = "nvme\x1b]0;title\x071" // an OSC, which plain() wouldn't strip
	w.Series[1].Note = "bad\x1b]0;title\x07"
	for k := range 2 {
		if got := ts.seriesStat(w, k, time.UTC); strings.ContainsAny(plain(got), "\x1b\x07") {
			t.Errorf("seriesStat %q carries a control character from AWS (R3 spec T18)", got)
		}
	}
}

func TestFullTitleSanitised(t *testing.T) {
	w := testWidget()
	w.Title = "IOPS\x1b]0;owned\x07 by volume"
	if head := strings.Join(ts.fullHead(w, "", 40), ""); strings.ContainsAny(plain(head), "\x07") || strings.Contains(plain(head), "\x1b]") {
		t.Errorf("full title %q carries a control sequence (R3 spec T18)", head)
	}
}

func TestFullTitleWrapsNotCut(t *testing.T) {
	w := testWidget()
	w.Title = "Database connections and active transactions"
	w.CloudWatch = true
	head := ts.fullHead(w, "", 20)
	text := plain(strings.Join(head, " "))
	if strings.Contains(text, "…") || !strings.Contains(text, "active transactions cw") {
		t.Errorf("full title %q, want it whole with its cw mark, not cut (R3 spec T23)", head)
	}
	for _, l := range head {
		if lipgloss.Width(l) > 20 {
			t.Errorf("title line %q wider than 20", plain(l))
		}
	}
}

func TestFullHeadSaysCoarserPeriod(t *testing.T) {
	note := "CloudWatch: 5-minute points; it keeps 1-minute data for 15 days"
	head := ts.fullHead(testWidget(), note, 120)
	if len(head) != 2 || plain(head[1]) != note {
		t.Errorf("full head %q, want the title then the period note (R3 spec T22)", head)
	}
}

func TestFullBlocksHeadingsCarryStats(t *testing.T) {
	w := testWidget()
	w.Cursor = 11
	lines, _ := ts.drawFull(w, 0, "", 60, 20, time.UTC)
	if !strings.Contains(plain(strings.Join(lines, "\n")), "■ read  at 10:55 12  min 1  max 12") {
		t.Errorf("blocks full view lacks read's stats heading:\n%s", plain(strings.Join(lines, "\n")))
	}
}

func TestFullHeadingsNameSeriesOnlyWithoutCursor(t *testing.T) {
	w := testWidget()
	braille := ts.drawFullLines(w, -1, "", 80, 16, time.UTC)
	if got := plain(braille[15]); got != "■ read  ■ write" {
		t.Errorf("Braille legend %q with the cursor hidden, want the names alone (R3 spec T6)", got)
	}
	blocks, _ := ts.drawFull(w, 0, "", 60, 20, time.UTC)
	if v := plain(strings.Join(blocks, "\n")); !strings.Contains(v, "■ read") || strings.Contains(v, "min ") || strings.Contains(v, "at 10:") {
		t.Errorf("blocks full view with the cursor hidden, want headings without values:\n%s", v)
	}
}

func TestDrawFullScrolls(t *testing.T) {
	w := testWidget()
	for _, l := range []string{"c", "d", "e"} {
		w.Series = append(w.Series, widgetSeries{Label: l, Values: []float64{1, 2}})
	}
	lines, shown := ts.drawFull(w, 2, "", 40, 10, time.UTC)
	if shown != 3 {
		t.Errorf("shown = %d, want 3", shown)
	}
	var heads []string
	for _, l := range lines {
		if p := plain(l); strings.HasPrefix(p, "■ ") {
			heads = append(heads, strings.Fields(p)[1])
		}
	}
	if strings.Join(heads, " ") != "c d e" {
		t.Errorf("headings %v from series 2, want c d e", heads)
	}
	if got := plain(lines[7]); got != "↑↓ 2 more" {
		t.Errorf("line above the axis %q, want ↑↓ 2 more", got)
	}
	// Past the end, the last that fit.
	if lines, _ = ts.drawFull(w, 9, "", 40, 10, time.UTC); !strings.HasPrefix(plain(lines[1]), "■ c") {
		t.Errorf("top past the end, first heading %q, want c: the last 3", plain(lines[1]))
	}
}

func isBraille(r rune) bool { return r > 0x2800 && r <= 0x28ff }

func TestFullNoteHidesNoSeries(t *testing.T) {
	w := testWidget()
	w.Note = piOffNote
	if _, shown := ts.drawFull(w, 0, "", 60, 20, time.UTC); shown != 2 {
		t.Errorf("blocks: shown %d for a widget its note stands in for, want 2: none hidden, nothing to scroll", shown)
	}
	if v := plain(strings.Join(ts.drawFullLines(w, -1, "", 60, 20, time.UTC), "\n")); !strings.Contains(v, "Performance Insights") || strings.Contains(v, "■ ") {
		t.Errorf("Braille: a widget its note stands in for, want the note and no legend:\n%s", v)
	}
}

// fullLines are w's full-size Braille lines, plain.
func fullLines(w widgetSpec, sel, width, height int) []string {
	lines := ts.drawFullLines(w, sel, "", width, height, time.UTC)
	for i, l := range lines {
		lines[i] = plain(l)
	}
	return lines
}

// axisLine is the index of the line with the time axis's ticks, or -1.
func axisLine(lines []string) int {
	for i, l := range lines {
		if strings.Contains(l, "┬") {
			return i
		}
	}
	return -1
}

// manySeries is testWidget with series c to the given letter added.
func manySeries(last rune) widgetSpec {
	w := testWidget()
	for l := 'c'; l <= last; l++ {
		w.Series = append(w.Series, widgetSeries{Label: "series-" + string(l), Values: []float64{1, 2}})
	}
	return w
}

// As the console's, the full view's legend sits under the plot and its
// time axis, its items side by side (R3 spec T6).
func TestFullLegendFlowsUnderTheAxis(t *testing.T) {
	lines := fullLines(testWidget(), -1, 80, 16)
	if len(lines) != 16 {
		t.Fatalf("%d lines, want 16", len(lines))
	}
	axis := axisLine(lines)
	if axis != 13 || lines[15] != "■ read  ■ write" {
		t.Errorf("axis on line %d, last line %q; want the axis on 13-14 and the legend, both names on one line, on 15:\n%s", axis, lines[15], strings.Join(lines, "\n"))
	}
	if !strings.ContainsFunc(strings.Join(lines[1:axis], ""), isBraille) {
		t.Errorf("want the plot between the title and the axis:\n%s", strings.Join(lines, "\n"))
	}
}

// The cursor's values are the console's tooltip: its time, then each
// series' value there; no minimum or maximum, as the console shows none.
func TestFullLegendValuesAtTheCursor(t *testing.T) {
	w := testWidget()
	w.Cursor = 3
	lines := fullLines(w, -1, 80, 16)
	if got, want := lines[15], "at 10:15  ■ read 4  ■ write 9"; got != want {
		t.Errorf("legend %q with the cursor, want %q", got, want)
	}
	w.Cursor = 1
	w.Series[0].Values[1] = math.NaN()
	if got := fullLines(w, -1, 80, 16)[15]; !strings.Contains(got, "■ read –") {
		t.Errorf("legend %q with the cursor on read's missing point, want –", got)
	}
}

func TestFullLegendLatestWithoutALoadChart(t *testing.T) {
	w := testWidget()
	w.Latest = true
	w.Series[0].Values[11] = math.NaN()
	if got, want := fullLines(w, -1, 80, 16)[15], "■ read 11  ■ write 1"; got != want {
		t.Errorf("legend %q without a load chart, want %q: each series' latest point with data", got, want)
	}
}

func TestFullLegendNotesAndNoData(t *testing.T) {
	w := testWidget()
	w.Series[0].Note = cwDeniedNote
	w.Series[1].Values = []float64{math.NaN()}
	if got := fullLines(w, -1, 200, 16)[15]; !strings.HasPrefix(got, "□ read "+cwDeniedNote) || !strings.HasSuffix(got, "■ write no data") {
		t.Errorf("legend %q, want read's note and write's no data", got)
	}
}

func TestFullLegendWrapsAtTheWidth(t *testing.T) {
	w := manySeries('g')
	lines := fullLines(w, -1, widgetInner, 24)
	axis := axisLine(lines)
	legend := lines[axis+2:]
	if axis-1 < minFullPlot || len(legend) < 2 {
		t.Fatalf("axis on line %d, legend %q; want the plot's %d rows and the legend wrapped:\n%s", axis, legend, minFullPlot, strings.Join(lines, "\n"))
	}
	var names []string
	for _, l := range legend {
		if lipgloss.Width(l) > widgetInner {
			t.Errorf("legend line %q is wider than %d", l, widgetInner)
		}
		for _, item := range strings.Split(l, "  ") {
			names = append(names, strings.TrimPrefix(item, "■ "))
		}
	}
	if got, want := strings.Join(names, " "), "read write series-c series-d series-e series-f series-g"; got != want {
		t.Errorf("legend items %q, want every series whole, in order: %q", got, want)
	}
}

func TestFullLegendTakesAThirdAndSaysHowManyMore(t *testing.T) {
	w := manySeries('z')
	lines := fullLines(w, -1, 30, 16) // room 13: the legend gets 4 lines
	axis := axisLine(lines)
	if got := len(lines) - axis - 2; got != 4 {
		t.Errorf("%d legend lines in 13 of room, want a third, 4:\n%s", got, strings.Join(lines, "\n"))
	}
	if last := lines[len(lines)-1]; !regexp.MustCompile(`  \+\d+$`).MatchString(last) || lipgloss.Width(last) > 30 {
		t.Errorf("last line %q, want it to end with how many more, within 30", last)
	}
	if v := strings.Join(lines, "\n"); strings.Contains(v, "series-z") {
		t.Errorf("with no series selected, want the legend from its start:\n%s", v)
	}
	// Selecting the last brings it into view.
	if v := strings.Join(fullLines(w, len(w.Series)-1, 30, 16), "\n"); !strings.Contains(v, "series-z") {
		t.Errorf("series-z selected, want its item shown:\n%s", v)
	}
}

func TestFullLegendTinyRoomKeepsALine(t *testing.T) {
	w := testWidget()
	w.Title = "A title long enough to wrap onto lines"
	// 6 lines at width 60: the title, the period note, the axis's 2,
	// leaving 2: one for the plot and one for the legend.
	lines := ts.drawFullLines(w, -1, "a period note", 60, 6, time.UTC)
	if got := plain(lines[5]); got != "■ read  ■ write" || !strings.Contains(plain(lines[3]), "┬") {
		t.Errorf("line 5 %q, line 3 %q; want the legend and the axis kept", got, plain(lines[3]))
	}
}

// openSeq is the escape sequence st opens a run of text with.
func openSeq(st lipgloss.Style) string {
	seq, _ := strings.CutSuffix(st.Render("x"), "x\x1b[m")
	return seq
}

func TestFullLegendMarksTheSelected(t *testing.T) {
	w := testWidget()
	legend := ts.drawFullLines(w, 1, "", 80, 16, time.UTC)[15]
	if !strings.Contains(legend, ts.dim.Render("■")+" read") {
		t.Errorf("legend %q with write selected, want read's mark dim", legend)
	}
	if !strings.Contains(legend, ts.waits[1].Render("■")+" "+lipgloss.NewStyle().Bold(true).Render("write")) {
		t.Errorf("legend %q with write selected, want its mark in its colour and its name bold", legend)
	}
}

// Selecting a series draws it on top in its colour and every other
// line dim, as the console's hover over a legend item does (T6).
func TestPlotRowsSelectionDrawsItOnTopAndDimsTheRest(t *testing.T) {
	w := testWidget()
	w.Series[1].Values = w.Series[0].Values // the lines are one: every cell shared
	plot := func(sel int) string {
		rows, _ := ts.plotRows(w.Series, 0, sel, w, w.axis(), 40, 6, modeBraille, 0)
		return strings.Join(rows, "\n")
	}
	read, write, dim := openSeq(ts.waits[0]), openSeq(ts.waits[1]), openSeq(ts.dim)
	if all := plot(-1); strings.Contains(all, read) || !strings.Contains(all, write) {
		t.Fatalf("no selection: want write's colour alone, as the last drawn owns a shared cell:\n%q", all)
	}
	if sel := plot(0); !strings.Contains(sel, read) || strings.Contains(sel, write) {
		t.Errorf("read selected: want it drawn over write, in its colour:\n%q", sel)
	}
	w.Series[1].Values = []float64{12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}
	dimLine := regexp.MustCompile(regexp.QuoteMeta(dim) + `[\x{2801}-\x{28ff}]`)
	if all := plot(-1); dimLine.MatchString(all) {
		t.Errorf("no selection: want no line dim:\n%q", all)
	}
	if sel := plot(0); !strings.Contains(sel, read) || strings.Contains(sel, write) || !dimLine.MatchString(sel) {
		t.Errorf("read selected: want write's line dim, read's in its colour:\n%q", sel)
	}
}

// lettered is a widget of series a to the given letter, each item
// "■ series-a" 10 cells wide, so 3 fill a line of 34.
func lettered(last rune) widgetSpec {
	w := testWidget()
	w.Series = nil
	for l := 'a'; l <= last; l++ {
		w.Series = append(w.Series, widgetSeries{Label: "series-" + string(l), Values: []float64{1, 2}})
	}
	return w
}

func TestFullLegendLeavesRoomToSayHowManyMore(t *testing.T) {
	w := lettered('z')
	w.Series[25].Label = strings.Repeat("long", 20) // wider than a line
	for _, sel := range []int{-1, 25} {
		lines := fullLines(w, sel, 34, 16)
		last := lines[len(lines)-1]
		if !regexp.MustCompile(`  \+\d+$`).MatchString(last) {
			t.Errorf("selection %d: last line %q, want it to end with how many more, the lines wrapped short of 34 to leave it room:\n%s", sel, last, strings.Join(lines, "\n"))
		}
	}
}

func TestPickableNoneUnderAWidgetNote(t *testing.T) {
	w := testWidget()
	if got := pickable(w); got != 2 {
		t.Errorf("pickable = %d, want its 2 series", got)
	}
	w.Note = piOffNote
	if got := pickable(w); got != 0 {
		t.Errorf("pickable under a widget note = %d, want 0: the note stands in for every series", got)
	}
}

func TestFullLayoutPlacesSeriesAfterTheCursorsTime(t *testing.T) {
	w := testWidget()
	w.Cursor = 3 // the legend opens "at 10:15  "
	_, places := ts.fullLayout(w, -1, "", 80, 16, time.UTC)
	if len(places) != 2 || places[0] != (legendPlace{0, 10}) {
		t.Errorf("places %v with the cursor's time first, want read's item at line 0, cell 10", places)
	}
}

func TestFullLegendCountsOnlyHiddenSeries(t *testing.T) {
	w := lettered('z')
	w.Cursor = 1 // its time opens the legend, on a line scrolled past
	lines := fullLines(w, len(w.Series)-1, 34, 16)
	legend := strings.Join(lines[axisLine(lines)+2:], "  ")
	m := regexp.MustCompile(`\+(\d+)$`).FindStringSubmatch(legend)
	shown := strings.Count(legend, "series-")
	if m == nil || m[1] != fmt.Sprint(len(w.Series)-shown) {
		t.Errorf("legend %q: %d series shown, want +%d, the series hidden, not the cursor's time", legend, shown, len(w.Series)-shown)
	}
}

// drawFullLines is fullLayout's lines.
func (s styles) drawFullLines(w widgetSpec, sel int, note string, width, height int, loc *time.Location) []string {
	lines, _ := s.fullLayout(w, sel, note, width, height, loc)
	return lines
}
