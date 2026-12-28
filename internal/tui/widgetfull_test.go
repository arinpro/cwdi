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

func TestSeriesStatLatestWhenCursorHidden(t *testing.T) {
	w := testWidget()
	w.Series[0].Values = []float64{1, 2, 3, nan, nan}
	if got, want := plain(ts.seriesStat(w, 0, time.UTC)), "■ read  at 10:10 3  min 1  max 3"; got != want {
		t.Errorf("seriesStat with the cursor hidden = %q, want %q: the latest point with data, at its own time", got, want)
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
	lines := ts.drawFullLines(w, "", 80, 16, time.UTC)
	if len(lines) != 16 {
		t.Fatalf("%d lines, want 16", len(lines))
	}
	if plain(lines[1]) != "■ read  at 10:15 4  min 1  max 12" || plain(lines[2]) != "■ write  at 10:15 9  min 1  max 12" {
		t.Errorf("lines 1-2 %q, %q, want each series' value at the cursor, min and max", plain(lines[1]), plain(lines[2]))
	}
	if !strings.ContainsFunc(plain(strings.Join(lines[3:14], "")), isBraille) {
		t.Errorf("no Braille in the plot:\n%s", plain(strings.Join(lines, "\n")))
	}
	if !strings.Contains(plain(lines[14]), "┬") {
		t.Errorf("line 14 %q, want the axis's ticks", plain(lines[14]))
	}
}

func TestFullBlocksHeadingsCarryStats(t *testing.T) {
	w := testWidget()
	lines, _ := ts.drawFull(w, 0, "", 60, 20, time.UTC)
	if !strings.Contains(plain(strings.Join(lines, "\n")), "■ read  at 10:55 12  min 1  max 12") {
		t.Errorf("blocks full view lacks read's stats heading:\n%s", plain(strings.Join(lines, "\n")))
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

func TestFullLinesKeepThePlotWithManySeries(t *testing.T) {
	w := testWidget()
	for _, l := range []string{"c", "d", "e", "f"} {
		w.Series = append(w.Series, widgetSeries{Label: l, Values: []float64{1, 2}})
	}
	// 10 lines: the title, the axis's 2, and 7 for stat lines and a plot
	// of at least 3 rows: 3 stat lines and one saying 3 more.
	lines := ts.drawFullLines(w, "", 60, 10, time.UTC)
	if got := plain(lines[4]); !strings.HasPrefix(plain(lines[3]), "■ c ") || got != "+3 more" {
		t.Errorf("lines 3-4 %q, %q; want c's stats, then +3 more", plain(lines[3]), got)
	}
	if !strings.ContainsFunc(plain(strings.Join(lines[5:8], "")), isBraille) || !strings.Contains(plain(lines[8]), "┬") {
		t.Errorf("want the plot on lines 5-7 and the axis on 8:\n%s", plain(strings.Join(lines, "\n")))
	}
}
