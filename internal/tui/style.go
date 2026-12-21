package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/lipgloss/v2"
)

// styles are a theme's colours as the styles the screens draw with. The
// model holds one, so a theme can change while cwdi runs. Every cue they
// give has a form without colour too: the › marker beside the selection,
// the heavy rule of the focused panel, the status word.
type styles struct {
	accent, dim, err, ok, warn, info lipgloss.Style
	// sel is the selection bar, and bar the header and key bars' fill.
	sel, fill lipgloss.Style
	// head is a table's column headings. Not underlined: lipgloss
	// underlines cell by cell, splitting the words.
	head lipgloss.Style
	// other is the "other" wait, line the chart's vCPU line, and waits
	// the colours the top waits take in turn.
	other, line lipgloss.Style
	waits       []lipgloss.Style
}

func newStyles(t theme) styles {
	s := styles{
		accent: lipgloss.NewStyle().Bold(true).Foreground(t.accent),
		dim:    lipgloss.NewStyle().Foreground(t.muted),
		err:    lipgloss.NewStyle().Foreground(t.err),
		ok:     lipgloss.NewStyle().Foreground(t.ok),
		warn:   lipgloss.NewStyle().Foreground(t.warn),
		info:   lipgloss.NewStyle().Foreground(t.info),
		sel:    lipgloss.NewStyle().Background(t.selection),
		fill:   lipgloss.NewStyle().Background(t.surface),
		head:   lipgloss.NewStyle().Bold(true),
		other:  lipgloss.NewStyle().Foreground(t.other),
		line:   lipgloss.NewStyle().Foreground(t.line),
	}
	for _, c := range t.waits {
		s.waits = append(s.waits, lipgloss.NewStyle().Foreground(c))
	}
	return s
}

// help replaces the key help's own styles, which are fixed greys tuned
// for dark themes: keys bold, the rest dim.
func (s styles) help() help.Styles {
	key := lipgloss.NewStyle().Bold(true)
	return help.Styles{
		Ellipsis: s.dim, ShortKey: key, ShortDesc: s.dim, ShortSeparator: s.dim,
		FullKey: key, FullDesc: s.dim, FullSeparator: s.dim,
	}
}

// status colours an instance status by what it means: available is
// well, stopped is idle, a failure or a state needing action is red, and
// anything else is in progress.
func (s styles) status(status string) lipgloss.Style {
	switch status {
	case "available":
		return s.ok
	case "stopped", "stopping":
		return s.dim
	}
	for _, bad := range []string{"fail", "incompatible", "inaccessible", "storage-full"} {
		if strings.Contains(status, bad) {
			return s.err
		}
	}
	return s.warn
}

// role colours an instance's role: the writer, a reader or a replica.
func (s styles) role(role string) lipgloss.Style {
	switch role {
	case "Writer":
		return s.ok
	case "Reader", "Replica":
		return s.info
	}
	return lipgloss.NewStyle()
}

// rule is a panel's title line, filling width: heavy and in the accent
// when the panel has focus, light and dim when it hasn't.
func (s styles) rule(title string, width int, focused bool) string {
	return s.ruleInset(title, width, focused, 0, "")
}

// ruleInset is a rule with inset over it from column at, such as column
// labels sitting in the line over their columns. An inset that doesn't
// fit after the title is left out.
func (s styles) ruleInset(title string, width int, focused bool, at int, inset string) string {
	line, style := "─", s.dim
	if focused {
		line, style = "━", s.accent
	}
	head := line + " " + truncate(title, max(1, width-4)) + " "
	cells := []rune(head + strings.Repeat(line, max(0, width-lipgloss.Width(head))))
	// Every cell is one rune: the lines, and titles of narrow text.
	if in := []rune(inset); len(in) > 0 && at > lipgloss.Width(head) && at+len(in) <= len(cells) {
		copy(cells[at:], in)
	}
	return style.Render(string(cells))
}

// panelStatus is a panel's status line: the failure, and, when older data
// is still shown, that it's stale and since when (F1, F2). "" if fine.
func (s styles) panelStatus(err error, have bool, fetched, text string) string {
	if err == nil {
		return ""
	}
	out := s.err.Render(text)
	if have {
		out += s.dim.Render(" · " + fmt.Sprintf(staleFormat, fetched))
	}
	return out
}
