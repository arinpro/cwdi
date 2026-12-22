package chart

import (
	"math"
	"testing"
)

func TestLayoutHasOneBarPerPointWhenTheyFit(t *testing.T) {
	l := Lay(5, 12)
	if l.Count() != 5 {
		t.Fatalf("Lay(5, 12).Count() = %d, want a bar per point", l.Count())
	}
	for k := range 5 {
		if lo, hi := l.Points(k); lo != k || hi != k+1 {
			t.Errorf("bar %d averages points [%d, %d), want [%d, %d)", k, lo, hi, k, k+1)
		}
	}
}

func TestLayoutGroupsPointsWhenTheyDontFit(t *testing.T) {
	// 40 points can't each have a bar and a gap in 8 columns: they're
	// averaged in equal groups, each a bar.
	l := Lay(40, 8)
	if l.Count() >= 8 || l.Count() < 2 {
		t.Fatalf("Lay(40, 8).Count() = %d, want fewer bars than half the columns, at least 2", l.Count())
	}
	lo0, hi0 := l.Points(0)
	for k := 1; k < l.Count()-1; k++ {
		if lo, hi := l.Points(k); hi-lo != hi0-lo0 {
			t.Errorf("bar %d averages %d points, bar 0 %d: groups must be equal", k, hi-lo, hi0-lo0)
		}
	}
}

// Every layout keeps a blank column between bars, stays inside the
// width, puts every point in exactly one bar in order, and starts each
// bar at its first point's column on the axis.
func checkLayout(t *testing.T, n, width int) {
	t.Helper()
	l := Lay(n, width)
	if n <= 0 || width <= 0 {
		if l.Count() != 0 {
			t.Fatalf("Lay(%d, %d).Count() = %d, want 0", n, width, l.Count())
		}
		return
	}
	next, prevHi := 0, -1
	for k := range l.Count() {
		plo, phi := l.Points(k)
		if plo != next || phi <= plo || phi > n {
			t.Fatalf("Lay(%d, %d) bar %d averages [%d, %d), want to start at %d and be non-empty", n, width, k, plo, phi, next)
		}
		next = phi
		clo, chi := l.Cols(k)
		if clo < 0 || chi > width || chi <= clo {
			t.Fatalf("Lay(%d, %d) bar %d at columns [%d, %d), want inside [0, %d)", n, width, k, clo, chi, width)
		}
		if k > 0 && clo <= prevHi {
			t.Fatalf("Lay(%d, %d) bar %d starts at %d, touching bar %d ending at %d: no gap", n, width, k, clo, k-1, prevHi)
		}
		prevHi = chi
		if chi-clo > maxBarWidth {
			t.Fatalf("Lay(%d, %d) bar %d is %d columns, want at most %d", n, width, k, chi-clo, maxBarWidth)
		}
		// Each point owns width/n columns of the axis: point p starts at
		// column p·width/n, as Col says, and so does its bar.
		if want := plo * width / n; clo != want || l.Col(plo) != want {
			t.Fatalf("Lay(%d, %d) bar %d starts at column %d, Col(%d) = %d; its first point's column is %d", n, width, k, clo, plo, l.Col(plo), want)
		}
	}
	if next != n {
		t.Fatalf("Lay(%d, %d) bars cover points [0, %d), want [0, %d)", n, width, next, n)
	}
}

func TestLayoutKeepsGapsCoversEveryPointAndLinesUpWithTheAxis(t *testing.T) {
	for n := 0; n <= 70; n++ {
		for width := 0; width <= 90; width++ {
			checkLayout(t, n, width)
		}
	}
	for _, c := range [][2]int{{180, 150}, {60, 150}, {600, 150}, {720, 72}, {3600, 200}} {
		checkLayout(t, c[0], c[1])
	}
}

func FuzzLayout(f *testing.F) {
	f.Add(uint16(180), uint16(150))
	f.Add(uint16(1), uint16(1))
	f.Fuzz(func(t *testing.T, n, width uint16) {
		checkLayout(t, int(n%4000), int(width%500))
	})
}

func FuzzBarValues(f *testing.F) {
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
		l := Lay(len(in), int(w))
		got := barValues(in, l)
		if len(got) != l.Count() {
			t.Fatalf("len(barValues) = %d, want %d bars", len(got), l.Count())
		}
		for k, v := range got {
			lo, hi := l.Points(k)
			allMissing := true
			for _, x := range in[lo:hi] {
				allMissing = allMissing && math.IsNaN(x)
			}
			if math.IsNaN(v) != allMissing {
				t.Fatalf("bar %d = %v, but its points %v all missing is %v", k, v, in[lo:hi], allMissing)
			}
		}
	})
}

func TestLayoutNearestPicksTheBarUnderOrBesideAColumn(t *testing.T) {
	l := Lay(5, 12)
	for k := range l.Count() {
		lo, hi := l.Cols(k)
		for x := lo; x < hi; x++ {
			if got := l.Nearest(x); got != k {
				t.Errorf("Nearest(%d) = %d, want bar %d, which covers it", x, got, k)
			}
		}
	}
	// A column in the gap between two bars picks the nearer.
	_, hi0 := l.Cols(0)
	lo1, _ := l.Cols(1)
	if got := l.Nearest(hi0); got != 0 && hi0-1 < lo1-hi0 {
		t.Errorf("Nearest(%d) = %d, want bar 0, the nearer", hi0, got)
	}
	if got := l.Nearest(lo1 - 1); got != 1 && lo1-(lo1-1) < (lo1-1)-(hi0-1) {
		t.Errorf("Nearest(%d) = %d, want bar 1, the nearer", lo1-1, got)
	}
	if got := l.Nearest(-5); got != 0 {
		t.Errorf("Nearest(-5) = %d, want the first bar", got)
	}
	if got := l.Nearest(99); got != l.Count()-1 {
		t.Errorf("Nearest(99) = %d, want the last bar", got)
	}
}

func TestLayoutBarOfAPoint(t *testing.T) {
	l := Lay(40, 8)
	for p := range 40 {
		k := l.BarOf(p)
		if lo, hi := l.Points(k); p < lo || p >= hi {
			t.Errorf("BarOf(%d) = %d, which averages [%d, %d)", p, k, lo, hi)
		}
	}
	if l.BarOf(-1) != 0 || l.BarOf(99) != l.Count()-1 {
		t.Errorf("BarOf out of range = %d, %d; want the first and last bars", l.BarOf(-1), l.BarOf(99))
	}
}

func TestBarValues(t *testing.T) {
	for _, tc := range []struct {
		name  string
		in    []float64
		width int
		want  []float64
	}{
		{"one bar per point when they fit", []float64{1, 2, 3}, 6, []float64{1, 2, 3}},
		{"averages each group", []float64{1, 3, 5, 7}, 4, []float64{2, 6}},
		{"ignores missing points in a group", []float64{nan, 4, 2, 2}, 4, []float64{4, 2}},
		{"keeps an all-missing group missing", []float64{nan, nan, 2, 2}, 4, []float64{nan, 2}},
		{"no width is nothing", []float64{1}, 0, []float64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := barValues(tc.in, Lay(len(tc.in), tc.width))
			if !sameValues(got, tc.want) {
				t.Errorf("barValues(%v, width %d) = %v, want %v", tc.in, tc.width, got, tc.want)
			}
		})
	}
}

func TestPlotDrawsOneBarPerPointWithGaps(t *testing.T) {
	golden(t, "bars", Spec{Width: 12, Height: 2, Series: []Series{
		{Label: "CPU", Values: []float64{1, 2, 0.5, 2, 1.5}},
		{Label: "IO", Values: []float64{0.5, 0, 1, 0, 0.25}},
	}})
}

func TestVCPULineCrossesTheGaps(t *testing.T) {
	golden(t, "bars-line", Spec{Width: 12, Height: 2, Line: 1, Series: []Series{
		{Label: "CPU", Values: []float64{0.25, 2, nan, 0.5, 0.25}},
	}})
}

// A few points across a wide chart draw thin bars, not wide blocks.
func TestLayoutCapsBarWidth(t *testing.T) {
	l := Lay(4, 120)
	if lo, hi := l.Cols(0); hi-lo != 3 {
		t.Errorf("Lay(4, 120) bar 0 is %d columns, want 3: the cap", hi-lo)
	}
}
