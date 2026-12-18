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
// values in time order, where NaN is a missing point (spec F5).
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
}

// Plot draws s: Height lines of Width cells, top line first, and each
// cell's owner, a series index or Empty or LineCell, for colouring.
//
// Each series is resampled to the width first. Values that aren't finite
// count as missing, and negative ones as zero. A column where every series
// is missing is a gap: blank, with Gap in its bottom cell; one missing
// among others counts as nothing. The scale runs from 0 to the larger of
// the tallest column and the line. A cell holding more than one band shows
// the fill of all of them and belongs to the band at its top. The line is
// drawn in the row holding its level, over gaps and over bands that stop
// below it; a column whose load reaches the line hides it. A line that
// isn't finite or positive is none.
func Plot(s Spec) (lines []string, owners [][]int) {
	if s.Width <= 0 || s.Height <= 0 {
		return nil, nil
	}
	cols := make([][]float64, len(s.Series))
	for i, se := range s.Series {
		cols[i] = Resample(se.Values, s.Width)
	}
	totals, gaps := stack(cols, s.Width)
	line := s.Line
	if math.IsNaN(line) || math.IsInf(line, 0) || line < 0 {
		line = 0
	}
	scale := line
	for _, t := range totals {
		scale = max(scale, t)
	}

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
		reach := make([]int, s.Width)          // each column's top, in eighths
		for x := range s.Width {
			if !gaps[x] {
				reach[x] = fillColumn(grid, owners, x, cols, perUnit)
			}
		}
		if line > 0 {
			drawLine(grid, owners, reach, line, perUnit)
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

// height is what v adds to a stack: nothing if it's missing or negative.
func height(v float64) float64 {
	if !present(v) || v < 0 {
		return 0
	}
	return v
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

// fillColumn draws column x's bands and returns their top, in eighths of
// a cell. Band boundaries are rounded cumulatively, so each band's height
// is as close as the glyphs allow without drift. x is never a gap, so
// there is at least one series.
func fillColumn(grid [][]rune, owners [][]int, x int, cols [][]float64, perUnit float64) int {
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
	return total
}

// drawLine draws the line in the row holding its level, in every column
// whose top (reach, in eighths) is below the level. A line too small to
// round to an eighth still sits in the bottom row.
func drawLine(grid [][]rune, owners [][]int, reach []int, level, perUnit float64) {
	eighth := max(1, int(math.Round(level*perUnit)))
	r := min(len(grid)-1, (eighth-1)/8)
	for x := range grid[r] {
		if reach[x] < eighth {
			grid[r][x], owners[r][x] = lineGlyph, LineCell
		}
	}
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

// bucket is the range of n input values that output point j of width
// covers: at least one value when there are any.
func bucket(j, n, width int) (lo, hi int) {
	if n == 0 {
		return 0, 0
	}
	lo, hi = j*n/width, (j+1)*n/width
	return lo, max(hi, lo+1)
}
