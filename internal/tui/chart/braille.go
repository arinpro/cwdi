package chart

import "math"

// LineSpec is what Lines draws: a line per series, overlaid, on the time
// axis the series share (as Spec's do).
type LineSpec struct {
	// Width and Height are the plot area in cells.
	Width, Height int
	// Series are drawn in order, so a later one owns a cell they share.
	Series []Series
	// Min is the lowest the top of the scale goes; one that isn't finite
	// or positive is none.
	Min float64
}

// LineLayout is how Lines places n points across a chart's dot columns:
// two a cell, the first point at the left edge, the last at the right.
type LineLayout struct {
	points, dots int
}

// LayLine lays points out across width cells.
func LayLine(points, width int) LineLayout {
	return LineLayout{points: max(points, 0), dots: 2 * max(width, 0)}
}

// dot is the dot column point p is drawn in.
func (l LineLayout) dot(p int) int {
	if l.points == 1 {
		return 0
	}
	// Integer rounding of p·(dots−1)/(points−1), exact for any size.
	return (2*p*(l.dots-1) + l.points - 1) / (2 * (l.points - 1))
}

// Col is the cell column point p is drawn in, for the cursor (T5); a
// point outside the axis, or a chart with no width, gives -1.
func (l LineLayout) Col(p int) int {
	if p < 0 || p >= l.points || l.dots == 0 {
		return -1
	}
	return l.dot(p) / 2
}

// brailleBase is the blank Braille cell; a dot adds its bit.
const brailleBase = 0x2800

// dotBits is the bit of each dot in a cell, by its column and its row
// from the top (Unicode's Braille patterns: dots 1-3 and 7 on the left,
// 4-6 and 8 on the right).
var dotBits = [2][4]rune{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

// Lines draws s with Braille characters, each cell a 2×4 grid of dots
// (spec T4): Height lines of Width cells, top line first, each cell's
// owner (a series index, or Empty), and the scale's bottom and top.
//
// Each series' consecutive points are joined dot by dot, so its line
// is continuous; a missing point (NaN or an infinity) breaks it, and a
// point with no neighbour is one dot. The scale runs from the lower of 0
// and the lowest value to the highest value, or Min if that's higher; a
// range of nothing, such as a flat zero line or no data, becomes 0 to 1
// above its bottom. A cell's owner is the last series with a dot in it
// (T4). Blank cells are spaces. Time and memory grow with the area and
// the points, whatever the values (T25).
func Lines(s LineSpec) (lines []string, owners [][]int, lo, hi float64) {
	if s.Width <= 0 || s.Height <= 0 {
		return nil, nil, 0, 0
	}
	lo, hi = lineScale(s)
	n := 0
	for _, se := range s.Series {
		n = max(n, len(se.Values))
	}
	l := LayLine(n, s.Width)
	rows := 4 * s.Height
	// Halves keep the arithmetic finite for values near the float limit.
	span := hi/2 - lo/2
	dotY := func(v float64) int {
		y := int(math.Round((v/2 - lo/2) / span * float64(rows-1)))
		return min(max(y, 0), rows-1)
	}

	cells := make([][]rune, s.Height) // cells[0] is the top row
	owners = make([][]int, s.Height)
	for r := range cells {
		cells[r] = make([]rune, s.Width)
		owners[r] = make([]int, s.Width)
		for x := range cells[r] {
			cells[r][x] = brailleBase
			owners[r][x] = Empty
		}
	}
	set := func(k, x, y int) {
		r := s.Height - 1 - y/4 // y counts from the bottom dot
		c := x / 2
		cells[r][c] |= dotBits[x%2][3-y%4]
		owners[r][c] = k
	}
	for k, se := range s.Series {
		prev := -1 // the last point drawn, if it's the one before
		for i, v := range se.Values {
			if !present(v) {
				prev = -1
				continue
			}
			x, y := l.dot(i), dotY(v)
			if prev < 0 {
				set(k, x, y)
			} else {
				segment(l.dot(prev), dotY(se.Values[prev]), x, y, func(x, y int) { set(k, x, y) })
			}
			prev = i
		}
	}

	lines = make([]string, s.Height)
	for r, row := range cells {
		for x, c := range row {
			if c == brailleBase {
				row[x] = ' '
			}
		}
		lines[r] = string(row)
	}
	return lines, owners, lo, hi
}

// lineScale is the bottom and top of s's scale, as Lines says.
func lineScale(s LineSpec) (lo, hi float64) {
	lo, hi = 0, math.Inf(-1)
	for _, se := range s.Series {
		for _, v := range se.Values {
			if present(v) {
				lo, hi = min(lo, v), max(hi, v)
			}
		}
	}
	if present(s.Min) && s.Min > 0 {
		hi = max(hi, s.Min)
	}
	if !(hi > lo) {
		hi = lo + 1
	}
	return lo, hi
}

// segment calls dot for each dot of the line from (x0, y0) to (x1, y1),
// both ends included (Bresenham's algorithm).
func segment(x0, y0, x1, y1 int, dot func(x, y int)) {
	dx, dy := abs(x1-x0), -abs(y1-y0)
	sx, sy := sign(x1-x0), sign(y1-y0)
	e := dx + dy
	for {
		dot(x0, y0)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * e
		if e2 >= dy {
			e += dy
			x0 += sx
		}
		if e2 <= dx {
			e += dx
			y0 += sy
		}
	}
}

func abs(v int) int { return max(v, -v) }

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}
