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
	return placedAxis(start, end, width, loc, layout, nil)
}

// placedAxis is xAxis, with place, when not nil, moving each label's
// tick: given the label's instant and the column xAxis would use, it
// returns the column to use.
func placedAxis(start, end time.Time, width int, loc *time.Location, layout string, place func(at time.Time, x int) int) (ticks, labels string) {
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
		// The label's instant is evenly spaced, so labels a unit apart stay
		// distinct; its tick is the nearest column.
		at := start
		if n > 1 {
			at = start.Add(end.Sub(start) * time.Duration(i) / time.Duration(n-1))
		}
		if place != nil {
			x = min(width-1, max(0, place(at, x)))
		}
		tickRow[x] = '┬'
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

// xAxis is the load chart's x-axis, as wide as its plot, in the zone
// shown. Its labels are laid out for the range asked for (B8). With
// points, it runs from the first bar's instant at its column to the
// last bar's at its column, and the cells after the last bar continue
// the line. The AWS layer pads the points with missing ones across the
// window, so those bars are its ends, not the data's, and a window with
// data for only part of it draws the rest empty. As on the console, a
// label sits where its time falls, so with points grouped into bars its
// tick can fall between two of them;
// the cursor's readout gives a bar's own time. One bar is labelled with
// its time alone. With no points, there are no bars, so it spans the
// range.
func (m *Model) xAxis(c *chartState, g chartGeom) (ticks, labels string) {
	b := c.loadBounds
	width := g.spec.Width
	layout := timeLayout(b.Start, b.End, m.location())
	last := g.layout.Count() - 1
	switch {
	case last < 0:
		return xAxis(b.Start, b.End, width, m.location(), layout)
	case last == 0:
		// One bar, drawn at the left: its own time, or it would read as
		// the range's start.
		lw := min(width, len(layout)) // one label's width: just the one
		ticks, labels = xAxis(g.barTime(0), g.barTime(0), lw, m.location(), layout)
		return ticks + strings.Repeat("─", width-lw), labels + strings.Repeat(" ", width-lw)
	}
	at, _ := g.layout.Cols(last)
	ticks, labels = xAxis(g.barTime(0), g.barTime(last), at+1, m.location(), layout)
	return ticks + strings.Repeat("─", width-at-1), labels + strings.Repeat(" ", width-at-1)
}
