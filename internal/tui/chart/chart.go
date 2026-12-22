package chart

import "math"

// Cell owners besides a series index.
const (
	// Empty is a cell no band or line covers.
	Empty = -1
	// LineCell is a cell the horizontal line is drawn in.
	LineCell = -2
	// Gap marks the bottom cell of a column with no data at all, so a
	// missing period never reads as an idle database (spec F5).
	Gap = -3
)

// blocks are the glyphs for a cell filled 0 to 8 eighths from the bottom.
var blocks = []rune(" ▁▂▃▄▅▆▇█")

// lineGlyph draws the horizontal line, and gapGlyph a gap's bottom cell.
const (
	lineGlyph = '─'
	gapGlyph  = '·'
)

// Series is one band of the stack: a label for the caller's legend, and
// values in time order, where NaN is a missing point (spec F5). Every
// series in a Spec shares one time axis: Values[i] is the same period in
// each, and a shorter series is missing its last points.
type Series struct {
	Label  string
	Values []float64
}

// Spec is what Plot draws.
type Spec struct {
	// Width and Height are the plot area in cells.
	Width, Height int
	// Series are stacked bottom to top: the top waits, then "other".
	Series []Series
	// Line is a horizontal threshold, such as the vCPU count; 0 is none.
	Line float64
	// Min is the lowest the scale goes, so all-zero or tiny load keeps a
	// readable axis (spec FB8); one that isn't finite or positive is none.
	Min float64
}

// Plot draws s: Height lines of Width cells, top line first, and each
// cell's owner, a series index, Empty, LineCell or Gap, for colouring.
//
// Values that aren't finite count as missing, and negative ones as zero,
// point by point; then each series is resampled to the width. A column
// where every series is missing is a gap: blank, with Gap in its bottom
// cell; one missing among others counts as nothing. The scale runs from 0
// to the largest of the tallest column, the line and Min. A cell holding more
// than one band shows the fill of all of them and belongs to the band at
// its top. The line is drawn in the row holding its level, only in cells
// nothing else holds: a band reaching that row keeps its block, so every
// load is drawn exactly and the line breaks there, and a gap keeps its
// mark. A line that isn't finite or positive is none.
func Plot(s Spec) (lines []string, owners [][]int) {
	if s.Width <= 0 || s.Height <= 0 {
		return nil, nil
	}
	cols, gaps, line, scale := prepare(s)

	grid := make([][]rune, s.Height) // grid[0] is the bottom row
	owners = make([][]int, s.Height)
	for r := range grid {
		grid[r] = make([]rune, s.Width)
		owners[r] = make([]int, s.Width)
		for x := range s.Width {
			grid[r][x], owners[r][x] = ' ', Empty
		}
	}
	for x := range s.Width {
		if gaps[x] {
			grid[0][x], owners[0][x] = gapGlyph, Gap
		}
	}
	if scale > 0 {
		perUnit := float64(s.Height*8) / scale // eighths of a cell per unit
		for x := range s.Width {
			if !gaps[x] {
				fillColumn(grid, owners, x, cols, perUnit)
			}
		}
		if line > 0 {
			drawLine(grid, owners, line, perUnit)
		}
	}

	lines = make([]string, s.Height)
	top := make([][]int, s.Height)
	for r := range s.Height {
		lines[s.Height-1-r] = string(grid[r])
		top[s.Height-1-r] = owners[r]
	}
	return lines, top
}

// present reports whether v is a value, not a missing point: NaN and the
// infinities are missing.
func present(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// clean returns values on a time axis of n points, padded at the end with
// missing points, with infinities made missing and negatives zero, so
// averaging can't mix them into real values.
func clean(values []float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		switch {
		case i >= len(values) || !present(values[i]):
			out[i] = math.NaN()
		case values[i] < 0:
			out[i] = 0
		default:
			out[i] = values[i]
		}
	}
	return out
}

// height is what a cleaned value adds to a stack: nothing if missing.
func height(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return v
}

// Scale is the value at the top of the chart Plot draws for s: the
// largest of its tallest column, once resampled to the width, the line
// and Min. A caption naming the chart's top should use it, not the raw
// points, which a narrow chart averages.
func Scale(s Spec) float64 {
	if s.Width <= 0 {
		return 0
	}
	_, _, _, scale := prepare(s)
	return scale
}

// prepare is the part of Plot that Scale shares: each series cleaned onto
// one time axis and resampled to the width, the columns that are gaps,
// the usable line, and the scale.
func prepare(s Spec) (cols [][]float64, gaps []bool, line, scale float64) {
	points := 0 // the shared time axis's length
	for _, se := range s.Series {
		points = max(points, len(se.Values))
	}
	cols = make([][]float64, len(s.Series))
	for i, se := range s.Series {
		cols[i] = Resample(clean(se.Values, points), s.Width)
	}
	totals, gaps := stack(cols, s.Width)
	line = s.Line
	if !present(line) || line < 0 {
		line = 0
	}
	scale = line
	if present(s.Min) && s.Min > 0 {
		scale = max(scale, s.Min)
	}
	for _, t := range totals {
		scale = max(scale, t)
	}
	return cols, gaps, line, scale
}

// stack returns each column's total and whether every series is missing
// there.
func stack(cols [][]float64, width int) (totals []float64, gaps []bool) {
	totals, gaps = make([]float64, width), make([]bool, width)
	for x := range width {
		gaps[x] = true
		for _, c := range cols {
			totals[x] += height(c[x])
			gaps[x] = gaps[x] && !present(c[x])
		}
	}
	return totals, gaps
}

// fillColumn draws column x's bands. Band boundaries are rounded
// cumulatively, so each band's height is as close as the glyphs allow
// without drift. x is never a gap, so there is at least one series.
func fillColumn(grid [][]rune, owners [][]int, x int, cols [][]float64, perUnit float64) {
	bounds := make([]int, len(cols)) // the top of each band, in eighths
	cum := 0.0
	for i, c := range cols {
		cum += height(c[x])
		bounds[i] = int(math.Round(cum * perUnit))
	}
	total := bounds[len(bounds)-1]
	for r := range grid {
		fill := min(8, max(0, total-8*r))
		if fill == 0 {
			break
		}
		grid[r][x] = blocks[fill]
		topEighth := 8*r + fill - 1
		for i, b := range bounds {
			if b > topEighth {
				owners[r][x] = i
				break
			}
		}
	}
}

// drawLine draws the line in the row holding its level, in the cells
// nothing else holds. The row is the one holding the line's top eighth; a
// line too small to round to an eighth sits in the bottom row, and the
// scale is at least the level, so the row is never above the top.
func drawLine(grid [][]rune, owners [][]int, level, perUnit float64) {
	r := lineRow(level, perUnit)
	for x := range grid[r] {
		if owners[r][x] == Empty {
			grid[r][x], owners[r][x] = lineGlyph, LineCell
		}
	}
}

// lineRow is the row, counted from the bottom, holding level: the row of
// the eighth that reaches it.
func lineRow(level, perUnit float64) int {
	return max(0, int(math.Round(level*perUnit))-1) / 8
}

// Row is the line, counted from the top, that Plot draws a level in on a
// chart of the given scale and height, so an axis label can sit beside
// it. A level beyond the scale is clamped to the chart.
func Row(level, scale float64, height int) int {
	if height <= 0 || !(scale > 0) {
		return 0
	}
	r := min(height-1, lineRow(level, float64(height*8)/scale))
	return height - 1 - r
}

// Resample fits values to width points: each point averages the values
// in its share of the input, ignoring missing ones (NaN or infinite), and
// is missing (NaN) only when all of them are. With fewer values than points, each value
// is stretched over several. A width of 0 or less gives no points.
func Resample(values []float64, width int) []float64 {
	out := make([]float64, max(0, width))
	for j := range out {
		lo, hi := bucket(j, len(values), width)
		sum, n := 0.0, 0
		for _, v := range values[lo:hi] {
			if present(v) {
				sum += v
				n++
			}
		}
		out[j] = math.NaN()
		if n > 0 {
			out[j] = sum / float64(n)
		}
	}
	return out
}

// Span is the range [lo, hi) of n values on a time axis that column j of
// a chart width columns wide draws: the values Resample averages into
// it. A caller reading a column, such as a cursor, uses it so what it
// reads is what Plot drew. With no values it is empty.
func Span(j, n, width int) (lo, hi int) { return bucket(j, n, width) }

// bucket is the range of n input values that output point j of width
// covers: at least one value when there are any.
func bucket(j, n, width int) (lo, hi int) {
	if n == 0 {
		return 0, 0
	}
	lo, hi = j*n/width, (j+1)*n/width
	return lo, max(hi, lo+1)
}
