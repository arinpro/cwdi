package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// theme names the UI's colours by role, so a screen asks for "muted" or
// "accent" rather than a colour, and a light background can swap them
// all at once.
type theme struct {
	// text is ordinary text; muted is secondary text such as labels and
	// states; dim is what should recede, such as borders and separators.
	text, muted, dim color.Color
	// accent marks what has focus; onAccent is text on an accent fill.
	accent, onAccent color.Color
	// ok, warn, err and info colour statuses and roles.
	ok, warn, err, info color.Color
	// line is the chart's vCPU line; other is the "other" wait.
	line, other color.Color
	// waits colour the top waits in turn.
	waits []color.Color
}

// newTheme is the UI's theme: the terminal's own 16 colours.
func newTheme() theme {
	c := lipgloss.Color
	return theme{
		text: lipgloss.NoColor{}, muted: c("8"), dim: c("8"),
		accent: c("12"), onAccent: lipgloss.NoColor{},
		ok: c("2"), warn: c("3"), err: c("9"), info: c("6"),
		line: c("9"), other: c("8"),
		waits: []color.Color{c("2"), c("4"), c("3"), c("5"), c("6"), c("10"), c("12"), c("11"), c("13"), c("14")},
	}
}
