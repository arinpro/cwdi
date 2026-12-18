package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestCutsFitWideGraphemes(t *testing.T) {
	for _, s := range []string{
		strings.Repeat("☺️", 8), // a character and the emoji variation selector: 2 cells
		strings.Repeat("数据", 8),
		strings.Repeat("ab", 20),
	} {
		for w := 3; w <= 9; w++ {
			if got := lipgloss.Width(tail(s, w)); got > w {
				t.Errorf("tail(%q, %d) is %d cells", s, w, got)
			}
			if got := lipgloss.Width(truncateMiddle(s, w)); got > w {
				t.Errorf("truncateMiddle(%q, %d) is %d cells", s, w, got)
			}
			if got := lipgloss.Width(truncate(s, w)); got > w {
				t.Errorf("truncate(%q, %d) is %d cells", s, w, got)
			}
		}
	}
}
