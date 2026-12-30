package tui

import (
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

func TestFullLinesBraille(t *testing.T) {
	w := testWidget()
	w.Cursor = 3
	lines, _ := ts.drawFullLines(w, 0, "", 80, 16, time.UTC)
	if len(lines) != 16 {
		t.Fatalf("%d lines, want 16", len(lines))
	}
	// The title, the plot on lines 1-11, the axis on 12-13, the list on
	// 14-15.
	if !strings.ContainsFunc(plain(strings.Join(lines[1:12], "")), isBraille) {
		t.Errorf("no Braille in the plot:\n%s", plain(strings.Join(lines, "\n")))
	}
	if !strings.Contains(plain(lines[12]), "┬") {
		t.Errorf("line 12 %q, want the axis's ticks", plain(lines[12]))
	}
	if plain(lines[14]) != "■ read  at 10:15 4  min 1  max 12" || plain(lines[15]) != "■ write  at 10:15 9  min 1  max 12" {
		t.Errorf("lines 14-15 %q, %q, want each series' value at the cursor, min and max", plain(lines[14]), plain(lines[15]))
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
	braille, _ := ts.drawFullLines(w, 0, "", 80, 16, time.UTC)
	if plain(braille[14]) != "■ read" || plain(braille[15]) != "■ write" {
		t.Errorf("Braille lines 14-15 %q, %q with the cursor hidden, want the names alone (R3 spec T6)", plain(braille[14]), plain(braille[15]))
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

// As the console's, the full view's series are listed under the plot
// and its time axis (R3 spec T6).
func TestFullLinesListTheSeriesUnderTheAxis(t *testing.T) {
	w := testWidget()
	lines, shown := ts.drawFullLines(w, 0, "", 60, 16, time.UTC)
	axis, first := -1, -1
	for i, l := range lines {
		p := plain(l)
		if axis < 0 && strings.Contains(p, "┬") {
			axis = i
		}
		if first < 0 && strings.HasPrefix(p, "■ ") {
			first = i
		}
	}
	if shown != 2 || axis < 0 || first != axis+2 {
		t.Errorf("shown %d, axis on line %d, first series on line %d; want both series listed right after the axis's 2 lines:\n%s", shown, axis, first, plain(strings.Join(lines, "\n")))
	}
	if !strings.ContainsFunc(plain(strings.Join(lines[1:axis], "")), isBraille) {
		t.Errorf("want the plot between the title and the axis:\n%s", plain(strings.Join(lines, "\n")))
	}
	if last := plain(lines[len(lines)-1]); !strings.HasPrefix(last, "■ write") {
		t.Errorf("last line %q, want the list to end at the bottom, with write", last)
	}
}

func TestFullLinesKeepThePlotWithManySeries(t *testing.T) {
	w := testWidget()
	w.Cursor = 1 // stat lines with their values
	for _, l := range []string{"c", "d", "e", "f"} {
		w.Series = append(w.Series, widgetSeries{Label: l, Values: []float64{1, 2}})
	}
	// 10 lines: the title, the axis's 2, and 7 for the plot and the list,
	// which takes a third, 2 lines; no line says how many more, as the
	// panel's scrollbar does.
	lines, shown := ts.drawFullLines(w, 0, "", 60, 10, time.UTC)
	if shown != 2 || !strings.HasPrefix(plain(lines[8]), "■ read ") || !strings.HasPrefix(plain(lines[9]), "■ write ") {
		t.Errorf("shown %d, lines 8-9 %q, %q; want 2: read's and write's stats", shown, plain(lines[8]), plain(lines[9]))
	}
	if !strings.ContainsFunc(plain(strings.Join(lines[1:6], "")), isBraille) || !strings.Contains(plain(lines[6]), "┬") {
		t.Errorf("want the plot on lines 1-5 and the axis on 6:\n%s", plain(strings.Join(lines, "\n")))
	}
	if v := plain(strings.Join(lines, "\n")); strings.Contains(v, "more") {
		t.Errorf("want no line saying how many more:\n%s", v)
	}
	// Scrolled past the end: the last 2, f at the bottom.
	lines, _ = ts.drawFullLines(w, 9, "", 60, 10, time.UTC)
	if !strings.HasPrefix(plain(lines[8]), "■ e ") || !strings.HasPrefix(plain(lines[9]), "■ f ") {
		t.Errorf("top past the end, stat lines %q, %q, want e and f", plain(lines[8]), plain(lines[9]))
	}
}

func TestFullLinesListAtLeastTwoWhileThePlotKeepsItsRows(t *testing.T) {
	w := testWidget()
	w.Series = append(w.Series, widgetSeries{Label: "c", Values: []float64{1, 2}})
	// 8 lines: the title, the axis's 2, and 5 for the plot and the list:
	// a third would be 1, but 2 fit while the plot keeps minFullPlot.
	if _, shown := ts.drawFullLines(w, 0, "", 60, 8, time.UTC); shown != 2 {
		t.Errorf("shown %d in 5 lines of room, want 2", shown)
	}
}

func TestFullLinesTinyRoomStillNamesSeries(t *testing.T) {
	w := testWidget()
	w.Title = "A title long enough to wrap onto lines"
	// 6 lines at width 60: the title, the period note, the axis's 2,
	// leaving 2: one for the plot and one for a series.
	lines, shown := ts.drawFullLines(w, 0, "a period note", 60, 6, time.UTC)
	if got := plain(lines[5]); shown != 1 || !strings.HasPrefix(got, "■ read") {
		t.Errorf("shown %d, line 5 %q; want read named\n%s", shown, got, plain(strings.Join(lines, "\n")))
	}
	if !strings.Contains(plain(lines[3]), "┬") {
		t.Errorf("line 3 %q, want the axis kept", plain(lines[3]))
	}
}

func TestFullNoteHidesNoSeries(t *testing.T) {
	w := testWidget()
	w.Note = piOffNote
	if _, shown := ts.drawFull(w, 0, "", 60, 20, time.UTC); shown != 2 {
		t.Errorf("blocks: shown %d for a widget its note stands in for, want 2: none hidden, nothing to scroll", shown)
	}
	if _, shown := ts.drawFullLines(w, 0, "", 60, 20, time.UTC); shown != 2 {
		t.Errorf("Braille: shown %d for a widget its note stands in for, want 2", shown)
	}
}
