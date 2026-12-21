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
// to end: a line of ticks, and under it the times at those ticks in loc,
// in layout (B8). There are as many labels as fit, and no more than the
// range has distinct ones: the first at start,
// the last at end, and the others evenly between. That is at least 3
// from 2 slots wide, which every chart is at 80 columns; a narrower one
// drops labels rather than overlap them. Column x stands for
// start + (end-start)·x/(width-1); a tick is the column nearest its
// label's instant.
func xAxis(start, end time.Time, width int, loc *time.Location, layout string) (ticks, labels string) {
	if width <= 0 {
		return "", ""
	}
	lw := len(layout) // every layout is ASCII, and as wide as its labels
	// A label is centred on its tick, except at the edges, where it's
	// clamped inside; a slot of 1.5 labels and 2 cells keeps a clamped
	// label 2 cells from its neighbour.
	slot := lw + (lw+1)/2 + 2
	n := (width-1)/slot + 1
	// Neighbouring labels are at least a unit of the layout apart, a
	// minute or a day, so no label repeats on a short range.
	unit := time.Minute
	if !strings.Contains(layout, "15:04") {
		unit = 24 * time.Hour
	}
	n = min(n, max(1, int(end.Sub(start)/unit)+1))
	if n < 3 {
		n = 1 // just the start
		if width >= 2*lw+2 {
			n = 2 // start and end, each against its edge
		}
	}
	tickRow := []rune(strings.Repeat("─", width))
	labelRow := []rune(strings.Repeat(" ", width))
	for i := range n {
		x := 0
		if n > 1 {
			x = (i*(width-1) + (n-1)/2) / (n - 1) // rounded
		}
		tickRow[x] = '┬'
		// The label's instant is evenly spaced, so labels a unit apart stay
		// distinct; its tick is the nearest column.
		at := start
		if n > 1 {
			at = start.Add(end.Sub(start) * time.Duration(i) / time.Duration(n-1))
		}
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

// xAxis is the load chart's x-axis, width cells wide, in the zone shown.
// Its labels are laid out for the range asked for (B8), and placed at
// the times the columns hold: from the first point drawn to the last.
// With no points, there are no columns to place, so it spans the range.
func (m *Model) xAxis(width int) (ticks, labels string) {
	b := m.view.loadBounds
	start, end := b.Start, b.End
	if t := m.view.load.data.Total; len(t) > 1 {
		start, end = t[0].Time, t[len(t)-1].Time
	}
	return xAxis(start, end, width, m.location(), timeLayout(b.Start, b.End, m.location()))
}
