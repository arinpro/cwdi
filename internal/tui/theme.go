package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// theme names the UI's colours by role, so a screen asks for "muted" or
// "accent" rather than a colour, and a light background can swap them
// all at once.
type theme struct {
	// text is ordinary text on the theme's fills (the bars and the
	// selection); elsewhere text keeps the terminal's own colour. muted is
	// secondary text such as labels and states; dim is what should
	// recede, such as borders and separators.
	text, muted, dim color.Color
	// accent marks what has focus; onAccent is text on an accent fill.
	accent, onAccent color.Color
	// surface fills the header and key bars; selection the selected row;
	// cursor the chart's selected column, a step brighter than selection
	// so a single column still shows.
	surface, selection, cursor color.Color
	// ok, warn, err and info colour statuses and roles.
	ok, warn, err, info color.Color
	// line is the chart's vCPU line; other is the "other" wait.
	line, other color.Color
	// waits colour the top waits in turn.
	waits []color.Color
	// kw, fn, str and num colour SQL's keywords, function names, strings,
	// and numbers and placeholders.
	kw, fn, str, num color.Color
}

// newTheme is the theme for a dark background, or a light one. Colours
// are full 24-bit: Bubble Tea's renderer lowers them to what the terminal
// shows, 256 or 16 colours, and NO_COLOR drops them. Text off the fills
// keeps the terminal's own colour, so it reads even if the background
// guess is wrong; text on them has the theme's, which goes with the fill.
func newTheme(dark bool) theme {
	c := lipgloss.Color
	if dark {
		return theme{
			// muted's channels share one step of xterm's colour cube (115–154),
			// so 16-colour terminals get it grey, not blue, on any machine.
			text: c("#d5dae1"), muted: c("#8d939a"), dim: c("#4c5561"),
			accent: c("#79aef8"), onAccent: c("#0d1117"),
			surface: c("#171c24"), selection: c("#1d2a3f"), cursor: c("#2a3a55"),
			ok: c("#5fc27e"), warn: c("#d9a53f"), err: c("#f2777a"), info: c("#6fc3df"),
			line: c("#f2777a"), other: c("#7b8591"),
			kw: c("#c39af5"), fn: c("#79aef8"), str: c("#8fc98f"), num: c("#e0a96b"),
			waits: []color.Color{
				c("#5b9cf6"), c("#b28cf1"), c("#e0b44c"), c("#5fc27e"), c("#ef8354"),
				c("#6fc3df"), c("#e86fa8"), c("#a3c76b"), c("#c9a26b"), c("#8fa8ff"),
			},
		}
	}
	return theme{
		text: c("#1f2328"), muted: c("#59636e"), dim: c("#a3abb5"),
		accent: c("#2563d4"), onAccent: c("#ffffff"),
		surface: c("#eef1f5"), selection: c("#dce7fb"), cursor: c("#c3d5f7"),
		ok: c("#1a7f37"), warn: c("#9a6700"), err: c("#cf222e"), info: c("#0b6e99"),
		line: c("#cf222e"), other: c("#8c959f"),
		kw: c("#8250df"), fn: c("#0550ae"), str: c("#116329"), num: c("#953800"),
		waits: []color.Color{
			c("#2f6fde"), c("#8a63d2"), c("#bf8700"), c("#2da44e"), c("#d4622b"),
			c("#0b6e99"), c("#bf3989"), c("#5a8a1f"), c("#8a6a2f"), c("#4a5fd0"),
		},
	}
}
