package chart

import "math"

// Layout is how Plot lays n points out as separate bars across a chart
// width columns wide. Each point owns width/n columns of the time axis.
// When they fit, every point is a bar; when they don't, points are
// averaged in equal groups of consecutive points, the last group perhaps
// shorter, so every bar keeps a blank column after it. A bar starts at
// its first point's column, so it lines up with the time axis, and is 1
// to 3 columns wide. A caller mapping a time or a column to a bar, such
// as a cursor, uses the same Layout Plot drew with.
type Layout struct {
	n, width int
	group    int // points per bar
	bars     int
	barWidth int
}

// maxBarWidth keeps a sparse chart's bars from turning into blocks.
const maxBarWidth = 3

// Lay lays n points out across width columns. With no points or no
// width there are no bars.
func Lay(n, width int) Layout {
	if n <= 0 || width <= 0 {
		return Layout{}
	}
	// A bar and its gap take at least 2 columns, so at most width/2 bars.
	// Equal groups of g points put bar starts g·width/n ≥ 2 columns apart.
	g := (n + max(1, width/2) - 1) / max(1, width/2)
	return Layout{
		n: n, width: width, group: g,
		bars:     (n + g - 1) / g,
		barWidth: max(1, min(maxBarWidth, g*width/n-1)),
	}
}

// Count is the number of bars.
func (l Layout) Count() int { return l.bars }

// Points is the range [lo, hi) of points bar k averages.
func (l Layout) Points(k int) (lo, hi int) {
	return k * l.group, min(l.n, (k+1)*l.group)
}

// Col is the column point p's period starts at on the time axis.
func (l Layout) Col(p int) int {
	if l.n == 0 {
		return 0
	}
	return p * l.width / l.n
}

// Cols is the range [lo, hi) of columns bar k is drawn in. The last bar
// may be cut short by the chart's edge, never to nothing.
func (l Layout) Cols(k int) (lo, hi int) {
	lo = l.Col(k * l.group)
	return lo, min(l.width, lo+l.barWidth)
}

// BarOf is the bar averaging point p; a point outside the axis gives
// the nearer end bar.
func (l Layout) BarOf(p int) int {
	if l.bars == 0 {
		return 0
	}
	return min(l.bars-1, max(0, p/l.group))
}

// Nearest is the bar drawn in column x, or, for a column between bars
// or outside them, the nearest one; the earlier on a tie.
func (l Layout) Nearest(x int) int {
	best, bestDist := 0, math.MaxInt
	for k := range l.bars {
		lo, hi := l.Cols(k)
		d := 0
		switch {
		case x < lo:
			d = lo - x
		case x >= hi:
			d = x - hi + 1
		}
		if d < bestDist {
			best, bestDist = k, d
		}
	}
	return best
}

// barValues averages values into l's bars, ignoring missing ones (NaN or
// infinite); a bar is missing (NaN) only when all its points are.
func barValues(values []float64, l Layout) []float64 {
	out := make([]float64, l.Count())
	for k := range out {
		lo, hi := l.Points(k)
		sum, n := 0.0, 0
		for _, v := range values[lo:min(hi, len(values))] {
			if present(v) {
				sum += v
				n++
			}
		}
		out[k] = math.NaN()
		if n > 0 {
			out[k] = sum / float64(n)
		}
	}
	return out
}
