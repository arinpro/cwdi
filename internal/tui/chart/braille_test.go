package chart

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lineGolden compares a line chart with testdata/<name>.golden in
// golden's format: its lines, a line of dashes, then each cell's owner.
func lineGolden(t *testing.T, name string, s LineSpec) {
	t.Helper()
	lines, owners, _, _ := Lines(s)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("|" + l + "|\n")
	}
	b.WriteString(strings.Repeat("-", s.Width+2) + "\n")
	for _, row := range owners {
		b.WriteString("|")
		for _, o := range row {
			if o == Empty {
				b.WriteString(".")
				continue
			}
			b.WriteString(string("0123456789abcdef"[o]))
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
		t.Errorf("Lines() for %s =\n%s\nwant\n%s", name, got, want)
	}
}

func one(values ...float64) []Series { return []Series{{Label: "a", Values: values}} }

func TestLinesOneSeries(t *testing.T) {
	// A rise from 0 to 8 and back, joined dot by dot.
	lineGolden(t, "lines-one-series", LineSpec{Width: 8, Height: 2, Series: one(0, 2, 4, 6, 8, 6, 4, 2, 0)})
}

func TestLinesOverlapOwnedByLaterSeries(t *testing.T) {
	// Two series cross; where they share a cell, the second owns it (T4).
	lineGolden(t, "lines-overlap", LineSpec{Width: 6, Height: 2, Series: []Series{
		{Label: "up", Values: []float64{0, 1, 2, 3, 4, 5}},
		{Label: "down", Values: []float64{5, 4, 3, 2, 1, 0}},
	}})
}

func TestLinesBreakAtMissing(t *testing.T) {
	// A missing point, and an infinity, leave the line broken there.
	lineGolden(t, "lines-gap", LineSpec{Width: 8, Height: 2, Series: one(1, 2, nan, nan, 3, math.Inf(1), 2, 1)})
}

func TestLinesSinglePoint(t *testing.T) {
	lineGolden(t, "lines-single-point", LineSpec{Width: 4, Height: 1, Series: one(3)})
}

func TestLinesFlat(t *testing.T) {
	lineGolden(t, "lines-flat", LineSpec{Width: 4, Height: 1, Series: one(0, 0, 0, 0)})
}

func TestLinesNegative(t *testing.T) {
	// The scale reaches below zero to the lowest value.
	lineGolden(t, "lines-negative", LineSpec{Width: 6, Height: 2, Series: one(-4, -2, 0, 2, 4, 2)})
}

func TestLinesScale(t *testing.T) {
	for _, tc := range []struct {
		name   string
		s      LineSpec
		lo, hi float64
	}{
		{"zero to the highest", LineSpec{Width: 4, Height: 1, Series: one(1, 3, 2)}, 0, 3},
		{"down to a negative", LineSpec{Width: 4, Height: 1, Series: one(-2, 3)}, -2, 3},
		{"missing points ignored", LineSpec{Width: 4, Height: 1, Series: one(nan, 5, math.Inf(-1))}, 0, 5},
		{"flat zero gets a range", LineSpec{Width: 4, Height: 1, Series: one(0, 0)}, 0, 1},
		{"no series", LineSpec{Width: 4, Height: 1}, 0, 1},
		{"flat far below zero", LineSpec{Width: 4, Height: 1, Series: one(-1e17, -1e17)}, -1e17, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, lo, hi := Lines(tc.s)
			if lo != tc.lo || hi != tc.hi {
				t.Errorf("scale = %v to %v, want %v to %v", lo, hi, tc.lo, tc.hi)
			}
		})
	}
}

func TestLineLayoutCol(t *testing.T) {
	for _, tc := range []struct {
		name          string
		points, width int
		p, want       int
	}{
		{"first point at the left", 10, 5, 0, 0},
		{"last point at the right", 10, 5, 9, 4},
		{"more points than dots", 100, 5, 50, 2},
		{"fewer points than dots", 3, 10, 1, 5},
		{"one point at the left", 1, 10, 0, 0},
		{"a point past the axis", 10, 5, 10, -1},
		{"a negative point", 10, 5, -1, -1},
		{"no width", 10, 0, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := LayLine(tc.points, tc.width).Col(tc.p); got != tc.want {
				t.Errorf("LayLine(%d, %d).Col(%d) = %d, want %d", tc.points, tc.width, tc.p, got, tc.want)
			}
		})
	}
}

// FuzzLines checks T25: whatever the values and size, Lines returns
// exactly Height lines of Width cells, owners the same shape and each a
// series or Empty, without panicking.
func FuzzLines(f *testing.F) {
	f.Add([]byte{1, 2, 3, 250, 4, 251, 252, 253}, uint8(2), uint8(8), uint8(2))
	f.Add([]byte{}, uint8(1), uint8(0), uint8(0))
	f.Fuzz(func(t *testing.T, raw []byte, nSeries, w, h uint8) {
		// 250 to 253 stand for NaN, +Inf, -Inf and a huge value, and a
		// byte over 127 is negative, so the fuzzer can reach each.
		k := int(nSeries%4) + 1
		series := make([]Series, k)
		for i, b := range raw {
			var v float64
			switch b {
			case 250:
				v = math.NaN()
			case 251:
				v = math.Inf(1)
			case 252:
				v = math.Inf(-1)
			case 253:
				v = math.MaxFloat64
			default:
				v = float64(int8(b))
			}
			series[i%k].Values = append(series[i%k].Values, v)
		}
		s := LineSpec{Width: int(w % 120), Height: int(h % 30), Series: series}
		lines, owners, lo, hi := Lines(s)
		if s.Width == 0 || s.Height == 0 {
			if lines != nil || owners != nil {
				t.Fatalf("Lines() with no area = %d lines, want none", len(lines))
			}
			return
		}
		if !(lo < hi) || math.IsInf(lo, 0) || math.IsInf(hi, 0) {
			t.Errorf("scale = %v to %v, want a finite range", lo, hi)
		}
		if len(lines) != s.Height || len(owners) != s.Height {
			t.Fatalf("%d lines and %d owner rows, want %d", len(lines), len(owners), s.Height)
		}
		for r, l := range lines {
			if n := len([]rune(l)); n != s.Width || len(owners[r]) != s.Width {
				t.Fatalf("row %d is %d cells with %d owners, want %d", r, n, len(owners[r]), s.Width)
			}
			for _, o := range owners[r] {
				if o < Empty || o >= k {
					t.Fatalf("owner %d, want Empty or a series below %d", o, k)
				}
			}
		}
	})
}

func TestLinesSharedCellOwnedByLaterSeries(t *testing.T) {
	// The second series repeats the first's start, so they share those
	// cells, and the second colours them (T4).
	lineGolden(t, "lines-shared", LineSpec{Width: 4, Height: 1, Series: []Series{
		{Label: "a", Values: []float64{1, 2, 3, 4}},
		{Label: "b", Values: []float64{1, 2}},
	}})
}

func TestLinesExtremeValues(t *testing.T) {
	// Their difference overflows a float; each must still land at its end.
	lines, _, _, _ := Lines(LineSpec{Width: 1, Height: 1, Series: one(-math.MaxFloat64, math.MaxFloat64)})
	c := []rune(lines[0])[0] - brailleBase
	if c&dotBits[0][3] == 0 || c&dotBits[1][0] == 0 {
		t.Errorf("cell %q, want the lowest value at the bottom left and the highest at the top right", lines[0])
	}
}
