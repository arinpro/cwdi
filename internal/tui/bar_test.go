package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

// Top SQL's bars are half a line high (▄, ▖ for half a cell), so the bars
// of neighbouring rows don't touch and merge into one shape; their ends
// round to the nearest half cell, a load too small for one to half.
func TestBarHalves(t *testing.T) {
	s := newStyles(newTheme(true))
	waits := []string{"CPU", "IO"}
	colours := map[string]lipgloss.Style{"CPU": s.waits[0], "IO": s.waits[1]}
	cases := []struct {
		name string
		row  aws.Row
		want string
	}{
		{"no load is a dot", aws.Row{Total: 0}, "·" + strings.Repeat(" ", 15)},
		{"a tiny load still shows", aws.Row{Total: 0.001, BySlice: []float64{0.001, 0}}, "▖" + strings.Repeat(" ", 15)},
		{"a full load fills the bar", aws.Row{Total: 3, BySlice: []float64{3, 0}}, strings.Repeat("▄", 16)},
		{"a cell and a half", aws.Row{Total: 0.28125, BySlice: []float64{0.28125, 0}}, "▄▖" + strings.Repeat(" ", 14)},
		{"three eighths: half a cell", aws.Row{Total: 0.0703125, BySlice: []float64{0, 0.0703125}}, "▖" + strings.Repeat(" ", 15)},
		{"five eighths: half a cell", aws.Row{Total: 0.1171875, BySlice: []float64{0.1171875, 0}}, "▖" + strings.Repeat(" ", 15)},
		{"six eighths: a whole cell", aws.Row{Total: 0.140625, BySlice: []float64{0.140625, 0}}, "▄" + strings.Repeat(" ", 15)},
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
	if got := s.bar(aws.Row{Total: 0}, waits, 3, colours); !strings.HasPrefix(got, opening(s.dim)) {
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
	got := s.bar(aws.Row{Total: 3, BySlice: []float64{1.40625, 1.59375}}, []string{"CPU", "IO"}, 3, colours)
	if want := "CCCCCCCIIIIIIIII"; got != want {
		t.Errorf("bar() = %q, want %q", got, want)
	}
	// A partial last cell takes the wait at the middle of its filled part.
	// Three eighths: CPU has the first, IO the next two; the filled part's
	// middle (1) is in IO, where the cell's own middle (4) is past both.
	got = s.bar(aws.Row{Total: 0.0703125, BySlice: []float64{0.0234375, 0.046875}}, []string{"CPU", "IO"}, 3, colours)
	if want := "I" + strings.Repeat(" ", 15); got != want {
		t.Errorf("bar() = %q, want %q", got, want)
	}
}

func TestLegendShortensBeforeDropping(t *testing.T) {
	s := newStyles(newTheme(true))
	waits := []string{"Timeout:PgSleep", "CPU", "IO:WalSync", "LWLock:BufferMapping", "other"}
	legend := func(labels []string, width int) string {
		t.Helper()
		line, _ := s.legend(labels, map[string]lipgloss.Style{}, width, "", true, false) // waits
		got := plain(line)
		if lipgloss.Width(got) > width {
			t.Errorf("legend %q is %d wide, want at most %d", got, lipgloss.Width(got), width)
		}
		return got
	}
	// Full names take 71 cells.
	if got := legend(waits, 80); got != "■ Timeout:PgSleep  ■ CPU  ■ IO:WalSync  ■ LWLock:BufferMapping  ■ other" {
		t.Errorf("legend at 80 = %q, want every full name", got)
	}
	// Event names alone take 53.
	if got := legend(waits, 60); got != "■ PgSleep  ■ CPU  ■ WalSync  ■ BufferMapping  ■ other" {
		t.Errorf("legend at 60 = %q, want every entry by its event name", got)
	}
	// Then the lightest waits go, other stays, and a count says how many.
	if got := legend(waits, 30); got != "■ PgSleep  ■ CPU  ■ other  +2" {
		t.Errorf("legend at 30 = %q, want the heaviest two, other and +2", got)
	}
	// Two waits with one event name keep their full names.
	clash := []string{"IO:Foo", "Lock:Foo", "CPU", "Timeout:PgSleep", "other"}
	if got := legend(clash, 50); got != "■ IO:Foo  ■ Lock:Foo  ■ CPU  ■ PgSleep  ■ other" {
		t.Errorf("legend at 50 = %q, want clashing names kept in full", got)
	}
}

func TestTinyBarTakesItsHeaviestWaitsColour(t *testing.T) {
	s := newStyles(newTheme(true))
	colours := map[string]lipgloss.Style{"CPU": s.waits[0], "IO": s.waits[1]}
	// Far under an eighth of the heaviest row: every span rounds to none,
	// but the one eighth drawn is IO's, not other's grey.
	got := s.bar(aws.Row{Total: 0.001, BySlice: []float64{0.0002, 0.0008}}, []string{"CPU", "IO"}, 3, colours)
	if !strings.HasPrefix(got, s.waits[1].Render("▖")) {
		t.Errorf("tiny bar %q, want ▖ in IO's colour", got)
	}
}
