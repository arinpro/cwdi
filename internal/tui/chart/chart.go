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
	// Grid is an empty cell a caller drew a grid line in, at a y label.
	Grid = -4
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
// point by point; then the points are drawn as separate bars, laid out
// as Lay says, each series averaged over a bar's points. A bar where
// every series is missing is a gap: blank, with Gap in its bottom cells;
// one missing among others counts as nothing. The columns between bars
// are empty. The scale runs from 0 to the largest of the tallest bar,
// the line and Min. A cell holding more
// than one band shows the fill of all of them and belongs to the band at
// its top. The line is drawn in the row holding its level, only in cells
// nothing else holds: a band reaching that row keeps its block, so every
// load is drawn exactly and the line breaks there, and a gap keeps its
// mark; it runs across the columns between bars. A line that isn't
// finite or positive is none.
func Plot(s Spec) (lines []string, owners [][]int) {
	if s.Width <= 0 || s.Height <= 0 {
		return nil, nil
	}
	p := prepare(s)

	grid := make([][]rune, s.Height) // grid[0] is the bottom row
	owners = make([][]int, s.Height)
	for r := range grid {
		grid[r] = make([]rune, s.Width)
		owners[r] = make([]int, s.Width)
		for x := range s.Width {
			grid[r][x], owners[r][x] = ' ', Empty
		}
	}
	perUnit := 0.0
	if p.scale > 0 {
		perUnit = float64(s.Height*8) / p.scale // eighths of a cell per unit
	}
	for k := range p.layout.Count() {
		lo, hi := p.layout.Cols(k)
		for x := lo; x < hi; x++ {
			switch {
			case p.gaps[k]:
				grid[0][x], owners[0][x] = gapGlyph, Gap
			case perUnit > 0:
				fillColumn(grid, owners, x, k, p.bars, perUnit)
			}
		}
	}
	if perUnit > 0 && p.line > 0 {
		drawLine(grid, owners, p.line, perUnit)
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
// largest of its tallest bar, once points are averaged into bars, the
// line and Min. A caption naming the chart's top should use it, not the
// raw points, which a narrow chart averages.
func Scale(s Spec) float64 {
	if s.Width <= 0 {
		return 0
	}
	return prepare(s).scale
}

// Points is the length of the time axis s's series share: the longest
// series. Lay(Points(s), s.Width) is the layout Plot draws s with.
func Points(s Spec) int {
	n := 0
	for _, se := range s.Series {
		n = max(n, len(se.Values))
	}
	return n
}

// prepared is the part of Plot that Scale shares.
type prepared struct {
	layout Layout
	bars   [][]float64 // bars[i][k] is series i's value in bar k
	gaps   []bool      // gaps[k]: every series is missing in bar k
	line   float64     // the usable line; 0 is none
	scale  float64
}

// prepare cleans each series onto one time axis and averages it into
// bars, and works out the gaps, the usable line and the scale.
func prepare(s Spec) prepared {
	p := prepared{layout: Lay(Points(s), s.Width), bars: make([][]float64, len(s.Series))}
	for i, se := range s.Series {
		p.bars[i] = barValues(clean(se.Values, Points(s)), p.layout)
	}
	p.gaps = make([]bool, p.layout.Count())
	p.line = s.Line
	if !present(p.line) || p.line < 0 {
		p.line = 0
	}
	p.scale = p.line
	if present(s.Min) && s.Min > 0 {
		p.scale = max(p.scale, s.Min)
	}
	for k := range p.gaps {
		total := 0.0
		p.gaps[k] = true
		for _, b := range p.bars {
			total += height(b[k])
			p.gaps[k] = p.gaps[k] && !present(b[k])
		}
		p.scale = max(p.scale, total)
	}
	return p
}

// fillColumn draws bar k's bands in column x. Band boundaries are rounded
// cumulatively, so each band's height is as close as the glyphs allow
// without drift. x is never a gap, so there is at least one series.
func fillColumn(grid [][]rune, owners [][]int, x, k int, bars [][]float64, perUnit float64) {
	bounds := make([]int, len(bars)) // the top of each band, in eighths
	cum := 0.0
	for i, b := range bars {
		cum += height(b[k])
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
