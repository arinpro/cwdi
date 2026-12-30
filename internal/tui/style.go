package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// styles are a theme's colours as the styles the screens draw with. The
// model holds one, so a theme can change while cwdi runs. Every cue they
// give has a form without colour too: the › marker beside the selection,
// drawn only in the panel with focus, and the status word.
type styles struct {
	accent, dim, err, ok, warn, info lipgloss.Style
	// sel is the selection bar, and fill the header and key bars'. cursor
	// tints the chart's selected column, under the bars' own colours.
	sel, fill, cursor lipgloss.Style
	// pill is text on an accent fill: cwdi's badge at the header's left,
	// and a panel's title drawn as a tab, such as Top SQL's.
	pill lipgloss.Style
	// tabPill is a tab row's open tab while focus is elsewhere, grey and
	// bold, so it reads without colour (NO_COLOR); focusPill the open tab
	// of the tab row with focus, on the accent's fill. Without colour the
	// two look alike: the row's › says which has focus (R3 spec T29).
	tabPill, focusPill lipgloss.Style
	// edge is a panel's border, and edgeOn the border of the panel with
	// focus.
	edge, edgeOn lipgloss.Style
	// thumb is a scrollbar's thumb, in the text's colour on the border.
	thumb lipgloss.Style
	// head is a table's column headings. Not underlined: lipgloss
	// underlines cell by cell, splitting the words.
	head lipgloss.Style
	// other is the "other" wait, line the chart's vCPU line, and waits
	// the colours the top waits take in turn.
	other, line lipgloss.Style
	waits       []lipgloss.Style
	// kw, fn, str, num and comment are SQL's token classes.
	kw, fn, str, num, comment lipgloss.Style
}

func newStyles(t theme) styles {
	s := styles{
		accent:    lipgloss.NewStyle().Bold(true).Foreground(t.accent),
		dim:       lipgloss.NewStyle().Foreground(t.muted),
		err:       lipgloss.NewStyle().Foreground(t.err),
		ok:        lipgloss.NewStyle().Foreground(t.ok),
		warn:      lipgloss.NewStyle().Foreground(t.warn),
		info:      lipgloss.NewStyle().Foreground(t.info),
		sel:       lipgloss.NewStyle().Foreground(t.text).Background(t.selection),
		fill:      lipgloss.NewStyle().Foreground(t.text).Background(t.surface),
		cursor:    lipgloss.NewStyle().Background(t.cursor),
		pill:      lipgloss.NewStyle().Bold(true).Foreground(t.onAccent).Background(t.accent),
		tabPill:   lipgloss.NewStyle().Bold(true).Foreground(t.text).Background(t.selection),
		focusPill: lipgloss.NewStyle().Bold(true).Foreground(t.onAccent).Background(t.accent),
		edge:      lipgloss.NewStyle().Foreground(t.dim),
		edgeOn:    lipgloss.NewStyle().Foreground(t.accent),
		thumb:     lipgloss.NewStyle().Foreground(t.text),
		head:      lipgloss.NewStyle().Bold(true),
		other:     lipgloss.NewStyle().Foreground(t.other),
		line:      lipgloss.NewStyle().Foreground(t.line),
		kw:        lipgloss.NewStyle().Bold(true).Foreground(t.kw),
		fn:        lipgloss.NewStyle().Foreground(t.fn),
		str:       lipgloss.NewStyle().Foreground(t.str),
		num:       lipgloss.NewStyle().Foreground(t.num),
		comment:   lipgloss.NewStyle().Italic(true).Foreground(t.muted),
	}
	for _, c := range t.waits {
		s.waits = append(s.waits, lipgloss.NewStyle().Foreground(c))
	}
	return s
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

// box frames body in a rounded border width cells wide: title and right
// sit in the top border, each body line is padded or cut to the inside
// with a cell of space either side, and the border takes the accent when
// the panel has focus. With height > 0 the box is exactly that tall,
// padded with blank lines or cut; else it's as tall as body. title and
// right may carry their own styles; right is cut before title.
func (s styles) box(width, height int, title, right string, body []string, focused bool) []string {
	return s.frame(width, height, title, right, body, focused, 1)
}

// tabBox is box for a panel whose title is its tab row: marked puts the
// accent's › before the title, in the corner's dash, when that row has
// focus (R3 spec T29), so the mark costs no width.
func (s styles) tabBox(width, height int, title string, body []string, focused, marked bool) []string {
	out := s.frame(width, height, title, "", body, focused, 1)
	if marked && len(out) > 0 {
		edge := s.edge
		if focused {
			edge = s.edgeOn
		}
		corner := edge.Render("╭─ ")
		if rest, ok := strings.CutPrefix(out[0], corner); ok {
			out[0] = edge.Render("╭") + s.accent.Render("›") + " " + rest
		}
	}
	return out
}

// frame is box with pad cells of space inside each side: 1 for most
// panels, 0 for a table whose rows start with a marker column of their
// own.
func (s styles) frame(width, height int, title, right string, body []string, focused bool, pad int) []string {
	edge := s.edge
	if focused {
		edge = s.edgeOn
	}
	inner := max(1, width-2-2*pad)
	// The top: "╭─ title ─…─ right ─╮", or "╭─ title ─…─╮" without right.
	const frame = 6           // the cells of "╭─ " and " ─╮"
	room := width - frame - 1 // at least one ─ between the parts
	if right != "" {
		right = truncate(right, max(0, room-lipgloss.Width(title)-2))
		if lipgloss.Width(right) <= 1 {
			right = ""
		}
	}
	extra := 0
	if right != "" {
		extra = lipgloss.Width(right) + 2
	}
	title = truncate(title, max(1, room-extra))
	fill := max(1, width-frame-lipgloss.Width(title)-extra)
	top := edge.Render("╭─ ") + title + edge.Render(" "+strings.Repeat("─", fill))
	if right != "" {
		top += " " + right + " "
	}
	top += edge.Render("─╮")

	if height > 0 {
		body = body[:min(len(body), max(0, height-2))]
	}
	out := make([]string, 0, len(body)+2)
	out = append(out, top)
	side := edge.Render("│")
	space := strings.Repeat(" ", pad)
	line := func(l string) string {
		l = truncate(l, inner)
		return side + space + l + strings.Repeat(" ", max(0, inner-lipgloss.Width(l))) + space + side
	}
	for _, l := range body {
		out = append(out, line(l))
	}
	for height > 0 && len(out) < height-1 {
		out = append(out, line(""))
	}
	return append(out, edge.Render("╰"+strings.Repeat("─", max(0, width-2))+"╯"))
}

// scrollbar marks a box's right border beside the rows it scrolls,
// when they don't all show: box is a frame's lines, the rows are body
// lines [from, from+room), and row first of total is the first shown.
// The thumb is as long as the share in view, at least a line, and
// reaches the bottom exactly when the last row shows.
func (s styles) scrollbar(box []string, from, room, first, total int) []string {
	if room <= 0 || total <= room {
		return box
	}
	size := max(1, (room*room+total/2)/total)
	// At the top only at the start and at the bottom only at the end, so
	// the thumb leaves an edge as soon as there's more past it; the scroll
	// in between is spread over the rows in between.
	pos := 0
	switch free, last := room-size, total-room; {
	case first >= last:
		pos = free
	case first > 0 && free >= 2:
		pos = 1 + (free-2)*(first-1)/max(1, last-2)
	} // with one free row, it stays at the top: the bottom means the end
	thumb := s.thumb.Render("┃")
	for k := pos; k < pos+size; k++ {
		i := 1 + from + k // under the top border
		if i <= 0 || i >= len(box)-1 {
			continue
		}
		if j := strings.LastIndex(box[i], "│"); j >= 0 {
			box[i] = box[i][:j] + thumb + box[i][j+len("│"):]
		}
	}
	return box
}

// onFill puts line on the bar fill, padded to width: the header and key
// bars. Styles inside line end with a reset, which would end the fill
// too, so the fill is opened again after each.
func (s styles) onFill(line string, width int) string {
	return s.on(s.fill, line, width)
}

// on puts line on bg's background, padded to width, keeping the colours
// of what's inside it: bg is opened again after each reset in line.
func (s styles) on(bg lipgloss.Style, line string, width int) string {
	// lipgloss always writes the colour; the renderer drops it later for
	// NO_COLOR or lowers it for the terminal.
	open, _, _ := strings.Cut(bg.Render("x"), "x")
	line += strings.Repeat(" ", max(0, width-lipgloss.Width(line)))
	return open + strings.ReplaceAll(line, ansi.ResetStyle, ansi.ResetStyle+open) + ansi.ResetStyle
}
