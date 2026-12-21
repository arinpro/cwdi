package tui

import (
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/lipgloss/v2"
)

// The styles use the terminal's 16 colours, bold and reverse only, so they
// follow the user's theme, light or dark, and NO_COLOR turns them off.
// Every cue they give has a form without colour too: the › marker beside
// the selection bar, the heavy rule of the focused panel, the status word.
var (
	accentStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	cyanStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	// selStyle is the selection bar. Reverse reads on any theme, where a
	// fixed background colour doesn't.
	selStyle = lipgloss.NewStyle().Reverse(true)
	// tableHeadStyle is a table's column headings. Not underlined:
	// lipgloss underlines cell by cell, splitting the words.
	tableHeadStyle = lipgloss.NewStyle().Bold(true)
)

// helpStyles replace the key help's own, which are fixed greys tuned for
// dark themes, with the terminal's colours: keys bold, the rest dim.
func helpStyles() help.Styles {
	key := lipgloss.NewStyle().Bold(true)
	return help.Styles{
		Ellipsis: dimStyle, ShortKey: key, ShortDesc: dimStyle, ShortSeparator: dimStyle,
		FullKey: key, FullDesc: dimStyle, FullSeparator: dimStyle,
	}
}

// statusStyle colours an instance status by what it means: available is
// well, stopped is idle, a failure or a state needing action is red, and
// anything else is in progress.
func statusStyle(status string) lipgloss.Style {
	switch status {
	case "available":
		return okStyle
	case "stopped", "stopping":
		return dimStyle
	}
	for _, bad := range []string{"fail", "incompatible", "inaccessible", "storage-full"} {
		if strings.Contains(status, bad) {
			return errStyle
		}
	}
	return warnStyle
}

// roleStyle colours an instance's role: the writer, a reader or a replica.
func roleStyle(role string) lipgloss.Style {
	switch role {
	case "Writer":
		return okStyle
	case "Reader", "Replica":
		return cyanStyle
	}
	return lipgloss.NewStyle()
}

// rule is a panel's title line, filling width: heavy and in the accent
// when the panel has focus, light and dim when it hasn't.
func rule(title string, width int, focused bool) string {
	return ruleInset(title, width, focused, 0, "")
}

// ruleInset is a rule with inset over it from column at, such as column
// labels sitting in the line over their columns. An inset that doesn't
// fit after the title is left out.
func ruleInset(title string, width int, focused bool, at int, inset string) string {
	line, style := "─", dimStyle
	if focused {
		line, style = "━", accentStyle
	}
	head := line + " " + truncate(title, max(1, width-4)) + " "
	cells := []rune(head + strings.Repeat(line, max(0, width-lipgloss.Width(head))))
	// Every cell is one rune: the lines, and titles of narrow text.
	if in := []rune(inset); len(in) > 0 && at > lipgloss.Width(head) && at+len(in) <= len(cells) {
		copy(cells[at:], in)
	}
	return style.Render(string(cells))
}
