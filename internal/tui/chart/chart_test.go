package chart

import (
	"flag"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files from the current output")

// nan is a missing point (spec F5).
var nan = math.NaN()

func TestResample(t *testing.T) {
	for _, tc := range []struct {
		name  string
		in    []float64
		width int
		want  []float64
	}{
		{"averages buckets", []float64{1, 3, 5, 7}, 2, []float64{2, 6}},
		{"same width is a copy", []float64{1, 2, 3}, 3, []float64{1, 2, 3}},
		{"stretches when narrower than the width", []float64{1, 2}, 4, []float64{1, 1, 2, 2}},
		{"ignores missing points in a bucket", []float64{nan, 4, 2, 2}, 2, []float64{4, 2}},
		{"keeps an all-missing bucket missing", []float64{nan, nan, 2, 2}, 2, []float64{nan, 2}},
		{"no values is all missing", nil, 3, []float64{nan, nan, nan}},
		{"no width is nothing", []float64{1}, 0, []float64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Resample(tc.in, tc.width)
			if !sameValues(got, tc.want) {
				t.Errorf("Resample(%v, %d) = %v, want %v", tc.in, tc.width, got, tc.want)
			}
		})
	}
}

func sameValues(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.IsNaN(a[i]) != math.IsNaN(b[i]) || (!math.IsNaN(a[i]) && a[i] != b[i]) {
			return false
		}
	}
	return true
}

func FuzzResample(f *testing.F) {
	f.Add([]byte{1, 2, 3, 255, 4}, uint8(3))
	f.Add([]byte{}, uint8(7))
	f.Fuzz(func(t *testing.T, raw []byte, w uint8) {
		// 255 stands for a missing point, so the fuzzer can place gaps.
		in := make([]float64, len(raw))
		for i, b := range raw {
			in[i] = float64(b)
			if b == 255 {
				in[i] = nan
			}
		}
		width := int(w)
		got := Resample(in, width)
		if len(got) != width {
			t.Fatalf("len(Resample(_, %d)) = %d", width, len(got))
		}
		for j, v := range got {
			lo, hi := bucket(j, len(in), width)
			allMissing := true
			for _, x := range in[lo:hi] {
				allMissing = allMissing && math.IsNaN(x)
			}
			if math.IsNaN(v) != allMissing {
				t.Fatalf("Resample()[%d] = %v, but its bucket %v all missing is %v", j, v, in[lo:hi], allMissing)
			}
		}
	})
}

// golden compares a plot with testdata/<name>.golden: its lines, then a
// line of dashes, then each cell's owner (. empty, - the line, g a gap,
// 0-9 a series), so both the shape and the colouring are pinned cell by
// cell.
func golden(t *testing.T, name string, s Spec) {
	t.Helper()
	lines, owners := Plot(s)
	if len(lines) != s.Height || len(owners) != s.Height {
		t.Fatalf("Plot() gave %d lines and %d owner rows, want %d", len(lines), len(owners), s.Height)
	}
	var b strings.Builder
	for _, l := range lines {
		if n := len([]rune(l)); n != s.Width {
			t.Errorf("line %q is %d cells, want %d", l, n, s.Width)
		}
		b.WriteString("|" + l + "|\n")
	}
	b.WriteString(strings.Repeat("-", s.Width+2) + "\n")
	for _, row := range owners {
		b.WriteString("|")
		for _, o := range row {
			switch o {
			case Empty:
				b.WriteString(".")
			case LineCell:
				b.WriteString("-")
			case Gap:
				b.WriteString("g")
			default:
				b.WriteString(string("0123456789abcdef"[o]))
			}
		}
		b.WriteString("|\n")
	}
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got := b.String(); got != string(want) {
		t.Errorf("Plot() for %s =\n%s\nwant\n%s", name, got, want)
	}
}

func TestPlotOneSeries(t *testing.T) {
	golden(t, "one-series", Spec{Width: 9, Height: 2, Series: []Series{
		{Label: "CPU", Values: []float64{0, 1, 2, 3, 4, 5, 6, 7, 8}},
	}})
}

func TestPlotStacksSeriesBottomToTop(t *testing.T) {
	golden(t, "stacked", Spec{Width: 4, Height: 3, Series: []Series{
		{Label: "CPU", Values: []float64{1, 1, 2, 3}},
		{Label: "IO", Values: []float64{1, 2, 1, 0}},
		{Label: "other", Values: []float64{1, 0, 3, 0}},
	}})
}

func TestPlotCellBelongsToTheBandAtItsTop(t *testing.T) {
	// A full cell where IO is one eighth thick on top of CPU: the colour
	// is IO's, however thin, as it's the band the eye reads at the top.
	golden(t, "thin-top", Spec{Width: 2, Height: 1, Series: []Series{
		{Label: "CPU", Values: []float64{7, 1}},
		{Label: "IO", Values: []float64{1, 7}},
	}})
}

func TestPlotDrawsMissingPointsAsGaps(t *testing.T) {
	// F5: a column where every series is missing is a gap, marked as one,
	// unlike the zero load in the last column; one missing series among
	// others counts as nothing in that column.
	golden(t, "gaps", Spec{Width: 6, Height: 2, Series: []Series{
		{Label: "CPU", Values: []float64{2, nan, 2, nan, 2, 0}},
		{Label: "IO", Values: []float64{2, nan, nan, 1, 2, 0}},
	}})
}

func TestPlotLineAboveTheStack(t *testing.T) {
	golden(t, "line-above", Spec{Width: 6, Height: 4, Line: 4, Series: []Series{
		{Label: "CPU", Values: []float64{1, 1, 2, 2, 1, 1}},
	}})
}

func TestPlotLineThroughTheStack(t *testing.T) {
	// The line shows only in cells nothing else holds: a load reaching
	// its row (1.5 in the second column) keeps its block there, so every
	// load is drawn exactly, and the line breaks in that column.
	golden(t, "line-through", Spec{Width: 6, Height: 4, Line: 2, Series: []Series{
		{Label: "CPU", Values: []float64{1, 1.5, 4, 4, 2, 1}},
	}})
}

func TestPlotGapKeepsItsMarkUnderABottomRowLine(t *testing.T) {
	// A small vCPU count next to a spike puts the line in the bottom row;
	// the gap must still read as a gap, not as the idle column beside it.
	golden(t, "gap-under-line", Spec{Width: 4, Height: 3, Line: 1, Series: []Series{
		{Label: "CPU", Values: []float64{12, nan, 0, 0.5}},
	}})
}

func TestPlotAlignsSeriesOnOneTimeAxis(t *testing.T) {
	// Values[i] is the same period in every series: a shorter series is
	// missing its last points, not stretched over the whole window.
	golden(t, "uneven", Spec{Width: 4, Height: 2, Series: []Series{
		{Label: "CPU", Values: []float64{1, 1, 1, 1}},
		{Label: "IO", Values: []float64{1, 1}},
	}})
}

func TestPlotZeroesNegativesBeforeAveraging(t *testing.T) {
	// -1 and 5 in one column average to 2.5, not 2: each negative point
	// counts as zero before the points are averaged.
	golden(t, "negatives", Spec{Width: 2, Height: 2, Series: []Series{
		{Label: "CPU", Values: []float64{-1, 5, 5, 5}},
	}})
}

func TestPlotInfiniteLineIsNoLine(t *testing.T) {
	s := Spec{Width: 3, Height: 2, Series: []Series{{Label: "CPU", Values: []float64{1, 2, 3}}}}
	want, _ := Plot(s)
	for _, line := range []float64{math.Inf(1), math.Inf(-1), nan, -2} {
		s.Line = line
		if got, _ := Plot(s); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("Plot() with Line %v =\n%s\nwant it as with no line:\n%s", line, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

func TestPlotLineInOneRow(t *testing.T) {
	golden(t, "one-row-line", Spec{Width: 3, Height: 1, Line: 1, Series: []Series{
		{Label: "CPU", Values: []float64{0, 0.25, 2}},
	}})
}

func TestPlotTinyLineStaysInTheBottomRow(t *testing.T) {
	golden(t, "tiny-line", Spec{Width: 2, Height: 2, Line: 0.01, Series: []Series{
		{Label: "CPU", Values: []float64{0, 8}},
	}})
}

func TestPlotOddInputs(t *testing.T) {
	// Values that aren't finite count as missing, negatives as zero, and a
	// line that isn't finite as no line; none may blank the chart.
	golden(t, "odd-inputs", Spec{Width: 4, Height: 2, Line: nan, Series: []Series{
		{Label: "CPU", Values: []float64{-1, 2, math.Inf(1), 1}},
		{Label: "IO", Values: []float64{nan, -3, nan, 1}},
	}})
}

func TestPlotAllMissingIsGaps(t *testing.T) {
	golden(t, "all-missing", Spec{Width: 4, Height: 2, Series: []Series{
		{Label: "CPU", Values: []float64{nan, nan, nan, nan}},
	}})
}

func TestPlotResamplesToTheWidth(t *testing.T) {
	// AC7: the chart resamples to the terminal width; 40 points in 8 cells.
	values := make([]float64, 40)
	for i := range values {
		values[i] = float64(i % 10)
	}
	golden(t, "resampled", Spec{Width: 8, Height: 2, Series: []Series{{Label: "CPU", Values: values}}})
}

func TestPlotWithoutRoomIsEmpty(t *testing.T) {
	for _, s := range []Spec{{Width: 0, Height: 3}, {Width: 3, Height: 0}, {Width: -1, Height: -1}} {
		if lines, owners := Plot(s); len(lines) != 0 || len(owners) != 0 {
			t.Errorf("Plot(%dx%d) = %d lines, %d owner rows; want none", s.Width, s.Height, len(lines), len(owners))
		}
	}
}

func TestPackageUsesOnlyTheStandardLibrary(t *testing.T) {
	// ADR 0008: the chart depends only on the standard library.
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "github.com/arinpro/cwdi/internal/tui/chart" {
		t.Errorf("chart depends on non-standard packages:\n%s", got)
	}
}

func BenchmarkPlot(b *testing.B) {
	series := make([]Series, 11) // 10 waits and other (AC6)
	for i := range series {
		series[i].Values = make([]float64, 3600) // 1h at 1s
		for j := range series[i].Values {
			series[i].Values[j] = float64((i + j) % 7)
		}
	}
	s := Spec{Width: 200, Height: 20, Line: 16, Series: series}
	b.ReportAllocs()
	for b.Loop() {
		Plot(s)
	}
}

func TestScaleIsWhatPlotDrawsTo(t *testing.T) {
	spike := make([]float64, 40)
	for i := range spike {
		spike[i] = 2
	}
	spike[20] = 12
	cases := []struct {
		name string
		spec Spec
		want float64
	}{
		{"tallest stacked column", Spec{Width: 2, Height: 2, Series: []Series{
			{Values: []float64{1, 3}}, {Values: []float64{2, 2}},
		}}, 5},
		{"the line when higher", Spec{Width: 2, Height: 2, Line: 8, Series: []Series{{Values: []float64{1, 3}}}}, 8},
		{"a spike averaged away by resampling", Spec{Width: 4, Height: 2, Series: []Series{{Values: spike}}}, 3},
		{"nothing to draw", Spec{Width: 4, Height: 2}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Scale(tc.spec); got != tc.want {
				t.Errorf("Scale() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestScaleHonoursMin(t *testing.T) {
	small := []Series{{Label: "CPU", Values: []float64{0.01, 0.02}}}
	tests := []struct {
		name string
		spec Spec
		want float64
	}{
		{"below the minimum", Spec{Width: 2, Series: small, Min: 1}, 1},
		{"above the minimum", Spec{Width: 2, Series: []Series{{Values: []float64{3, 5}}}, Min: 1}, 5},
		{"the line above both", Spec{Width: 2, Series: small, Min: 1, Line: 4}, 4},
		{"a minimum that isn't finite is none", Spec{Width: 2, Series: small, Min: math.Inf(1)}, 0.02},
		{"a negative minimum is none", Spec{Width: 2, Series: small, Min: -3}, 0.02},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Scale(tc.spec); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("Scale() = %v, want %v (FB8)", got, tc.want)
			}
		})
	}
}

func TestPlotWithMinDrawsZeroLoadFlat(t *testing.T) {
	lines, _ := Plot(Spec{Width: 3, Height: 2, Min: 1, Series: []Series{{Values: []float64{0, 0, 0}}}})
	if want := []string{"   ", "   "}; !slices.Equal(lines, want) {
		t.Errorf("Plot() = %q, want %q: zero load on a minimum scale is empty, not a full chart", lines, want)
	}
	lines, _ = Plot(Spec{Width: 2, Height: 2, Min: 1, Series: []Series{{Values: []float64{0.5, 1}}}})
	if want := []string{" █", "██"}; !slices.Equal(lines, want) {
		t.Errorf("Plot() = %q, want %q: 0.5 on a 1.00 scale fills half", lines, want)
	}
}

func TestRowIsWhereTheLineIsDrawn(t *testing.T) {
	for height := 1; height <= 12; height++ {
		for _, level := range []float64{0.1, 1, 1.5, 2, 2.9, 3} {
			// A zero series, so the column is no gap and the line is drawn.
			lines, _ := Plot(Spec{Width: 1, Height: height, Line: level, Min: 3, Series: []Series{{Values: []float64{0}}}})
			drawn := slices.IndexFunc(lines, func(l string) bool { return l == "─" })
			if got := Row(level, 3, height); got != drawn {
				t.Errorf("Row(%v, 3, %d) = %d, but Plot draws the line in row %d", level, height, got, drawn)
			}
		}
	}
}

// The cursor reads a column through Span, so Span must cover exactly the
// values Resample averaged into that column, and every value must fall
// in some column.
func TestSpanMatchesResample(t *testing.T) {
	for n := 1; n <= 40; n++ {
		for width := 1; width <= 50; width++ {
			values := make([]float64, n)
			for i := range values {
				values[i] = float64(i*i%7) + 0.25
			}
			got := Resample(values, width)
			covered := make([]bool, n)
			for j := range width {
				lo, hi := Span(j, n, width)
				if lo < 0 || hi > n || lo >= hi {
					t.Fatalf("Span(%d, %d, %d) = %d, %d, want a non-empty range in [0, %d)", j, n, width, lo, hi, n)
				}
				sum := 0.0
				for i := lo; i < hi; i++ {
					sum += values[i]
					covered[i] = true
				}
				if want := sum / float64(hi-lo); math.Abs(got[j]-want) > 1e-9 {
					t.Fatalf("n=%d width=%d column %d: Resample %v, Span's average %v", n, width, j, got[j], want)
				}
			}
			for i, c := range covered {
				if !c {
					t.Fatalf("n=%d width=%d: value %d is in no column", n, width, i)
				}
			}
		}
	}
}
