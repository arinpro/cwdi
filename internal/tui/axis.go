package tui

import (
	"fmt"
	"strings"
	"time"
)

// timeLayout is how the x-axis labels a range from start to end in loc
// (R1b B8): the time of day for a range within one date; the date and
// time for any other range of up to 7 days; for longer ones the date,
// with the year when the range crosses one or spans more than 6 months.
func timeLayout(start, end time.Time, loc *time.Location) string {
	s, e := start.In(loc), end.In(loc)
	sy, sm, sd := s.Date()
	ey, em, ed := e.Date()
	switch {
	case sy == ey && sm == em && sd == ed:
		return "15:04"
	case e.Sub(s) <= 7*24*time.Hour:
		return "01/02 15:04"
	case sy != ey || e.After(s.AddDate(0, 6, 0)):
		return "2006/01/02"
	}
	return "01/02"
}

// yLabels are the y-axis's labels for a chart scaled 0 to scale, in AAS
// with 2 decimals (B8).
func yLabels(scale float64) (top, mid, zero string) {
	return fmt.Sprintf("%.2f", scale), fmt.Sprintf("%.2f", scale/2), "0.00"
}

// xAxis draws the x-axis under a chart width cells wide covering start
// to end: a line of ticks, and under it the times at those ticks, in loc
// (B8). There are as many labels as fit, at least 3: the first at start,
// the last at end, and the others evenly between. Column x stands for
// start + (end-start)·x/(width-1).
func xAxis(start, end time.Time, width int, loc *time.Location) (ticks, labels string) {
	if width <= 0 {
		return "", ""
	}
	layout := timeLayout(start, end, loc)
	lw := len(layout) // every layout is ASCII, and as wide as its labels
	// A label is centred on its tick, except at the edges, where it's
	// clamped inside; a slot of 1.5 labels and 2 cells keeps a clamped
	// label 2 cells from its neighbour.
	slot := lw + (lw+1)/2 + 2
	n := max(3, (width-1)/slot+1)
	tickRow := []rune(strings.Repeat("─", width))
	labelRow := []rune(strings.Repeat(" ", width))
	for i := range n {
		x := (i*(width-1) + (n-1)/2) / (n - 1) // rounded
		tickRow[x] = '┬'
		at := start.Add(time.Duration(float64(end.Sub(start)) * float64(x) / float64(max(1, width-1))))
		text := at.In(loc).Format(layout)
		from := min(max(0, x-lw/2), max(0, width-lw))
		for j, r := range text {
			if from+j < width {
				labelRow[from+j] = r
			}
		}
	}
	return string(tickRow), string(labelRow)
}
