package tui

import "charm.land/lipgloss/v2"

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

// tail returns the end of s, as many whole runes as fit in w cells. s is
// sanitised text, so it holds no escape sequences to split.
func tail(s string, w int) string {
	rs := []rune(s)
	i, n := len(rs), 0
	for i > 0 {
		cw := lipgloss.Width(string(rs[i-1]))
		if n+cw > w {
			break
		}
		n += cw
		i--
	}
	return string(rs[i:])
}
