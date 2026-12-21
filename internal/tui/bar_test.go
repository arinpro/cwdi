package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

func TestBarEighths(t *testing.T) {
	s := newStyles(newTheme(true))
	waits := []string{"CPU", "IO"}
	colours := map[string]lipgloss.Style{"CPU": s.waits[0], "IO": s.waits[1]}
	cases := []struct {
		name string
		row  aws.SQLRow
		want string
	}{
		{"no load is a dot", aws.SQLRow{Total: 0}, "·" + strings.Repeat(" ", 15)},
		{"a tiny load still shows", aws.SQLRow{Total: 0.001, ByWait: []float64{0.001, 0}}, "▏" + strings.Repeat(" ", 15)},
		{"a full load fills the bar", aws.SQLRow{Total: 3, ByWait: []float64{3, 0}}, strings.Repeat("█", 16)},
		{"a cell and a half", aws.SQLRow{Total: 0.28125, ByWait: []float64{0.28125, 0}}, "█▌" + strings.Repeat(" ", 14)},
		{"three eighths", aws.SQLRow{Total: 0.0703125, ByWait: []float64{0, 0.0703125}}, "▍" + strings.Repeat(" ", 15)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := s.bar(tc.row, waits, 3, colours)
			if plain(got) != tc.want {
				t.Errorf("bar() = %q, want %q", plain(got), tc.want)
			}
			if w := lipgloss.Width(got); w != barWidth {
				t.Errorf("bar() is %d wide, want %d", w, barWidth)
			}
		})
	}
	if got := s.bar(aws.SQLRow{Total: 0}, waits, 3, colours); !strings.HasPrefix(got, opening(s.dim)) {
		t.Errorf("zero-load dot %q, want it dim", got)
	}
}

func TestBarCellTakesTheWaitAtItsMiddle(t *testing.T) {
	tag := func(s string) lipgloss.Style {
		return lipgloss.NewStyle().Transform(func(in string) string { return strings.Repeat(s, len([]rune(in))) })
	}
	s := newStyles(newTheme(true))
	s.other = tag("o")
	colours := map[string]lipgloss.Style{"CPU": tag("C"), "IO": tag("I")}
	// CPU ends 60 eighths in: cell 7 (eighths 56–64) has its middle, 60,
	// in IO.
	got := s.bar(aws.SQLRow{Total: 3, ByWait: []float64{1.40625, 1.59375}}, []string{"CPU", "IO"}, 3, colours)
	if want := "CCCCCCCIIIIIIIII"; got != want {
		t.Errorf("bar() = %q, want %q", got, want)
	}
	// A partial last cell takes the wait at the middle of its filled part.
	// Three eighths: CPU has the first, IO the next two; the filled part's
	// middle (1) is in IO, where the cell's own middle (4) is past both.
	got = s.bar(aws.SQLRow{Total: 0.0703125, ByWait: []float64{0.0234375, 0.046875}}, []string{"CPU", "IO"}, 3, colours)
	if want := "I" + strings.Repeat(" ", 15); got != want {
		t.Errorf("bar() = %q, want %q", got, want)
	}
}
