package tui

import (
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// truncate shortens s to at most w cells, ending it with … when it cuts.
// With w <= 0 (no size known yet) it returns s.
func truncate(s string, w int) string {
	switch {
	case w <= 0 || lipgloss.Width(s) <= w:
		return s
	case w == 1:
		return "…"
	}
	return lipgloss.NewStyle().MaxWidth(w-1).Render(s) + "…"
}

// truncateMiddle shortens s to at most w cells by replacing its middle with
// …, keeping both ends: identifiers often differ only at the end
// (…-instance-1, …-instance-2), so cutting there would make rows look alike.
func truncateMiddle(s string, w int) string {
	if w < 3 || lipgloss.Width(s) <= w {
		return truncate(s, w)
	}
	end := w / 2
	return lipgloss.NewStyle().MaxWidth(w-1-end).Render(s) + "…" + tail(s, end)
}

// tail returns the end of s that fits in w cells. It cuts whole grapheme
// clusters, as lipgloss measures them: counting rune by rune would take an
// emoji and its variation selector (☺️, 2 cells) for 1 cell.
func tail(s string, w int) string {
	cut := max(0, lipgloss.Width(s)-w)
	t := ansi.TruncateLeft(s, cut, "")
	if lipgloss.Width(t) > w {
		// TruncateLeft keeps a 2-cell grapheme the cut lands inside; one
		// cell more drops it.
		t = ansi.TruncateLeft(s, cut+1, "")
	}
	return t
}
