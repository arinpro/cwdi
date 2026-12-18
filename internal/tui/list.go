package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// noListing is the listing id when none is in flight or expected.
const noListing = -1

// listState is the instance list screen.
type listState struct {
	// id is the listing whose messages are accepted; noListing when none.
	id        int
	loading   bool
	done      bool
	cancelled bool
	err       error
	rows      []aws.Instance // sorted by identifier
	skipped   int            // instances of unsupported engines (AC3)

	cursor    int // index into visible()
	filter    string
	filtering bool // the filter input has focus (AC2)
}

// visible returns the rows matching the filter: a case-insensitive
// substring of the identifier, matched locally with no calls (F9).
func (l *listState) visible() []aws.Instance {
	if l.filter == "" {
		return l.rows
	}
	f := strings.ToLower(l.filter)
	var out []aws.Instance
	for _, r := range l.rows {
		if strings.Contains(strings.ToLower(r.ID), f) {
			out = append(out, r)
		}
	}
	return out
}

// clampCursor keeps the cursor on a visible row.
func (l *listState) clampCursor() {
	l.cursor = max(0, min(l.cursor, len(l.visible())-1))
}

// updateList handles a listing's messages.
func (m *Model) updateList(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case pageMsg:
		if msg.id != m.list.id {
			return nil // from a listing since cancelled or replaced
		}
		m.list.rows = append(m.list.rows, msg.rows...)
		slices.SortStableFunc(m.list.rows, func(a, b aws.Instance) int { return cmp.Compare(a.ID, b.ID) })
		m.list.clampCursor()
		return next(msg.ch)
	case listDoneMsg:
		if msg.id != m.list.id {
			return nil
		}
		// The listing is over once its end arrives, not when its command
		// returns a moment later, so the spinner stops with it.
		if cancel, ok := m.fetches[msg.id]; ok {
			cancel()
			delete(m.fetches, msg.id)
		}
		m.list.loading, m.list.done = false, true
		m.list.skipped, m.list.err = msg.skipped, msg.err
	}
	return nil
}

// listKey handles a key on the list screen; ok is false for keys it
// leaves to the root model.
func (m *Model) listKey(msg tea.KeyPressMsg) (cmd tea.Cmd, ok bool) {
	l := &m.list
	if l.filtering {
		return m.filterKey(msg), true
	}
	switch {
	case key.Matches(msg, m.keys.Up):
		l.cursor = max(0, l.cursor-1)
	case key.Matches(msg, m.keys.Down):
		l.cursor = min(l.cursor+1, max(0, len(l.visible())-1))
	case key.Matches(msg, m.keys.Filter):
		l.filtering = true
	case key.Matches(msg, m.keys.Refresh):
		return m.startListing(), true
	case key.Matches(msg, m.keys.Open):
		if rows := l.visible(); len(rows) > 0 {
			m.selected, m.screen = rows[l.cursor], screenInstance
		}
	case key.Matches(msg, m.keys.Back):
		// Esc cancels the calls in flight (AC17); with none, it clears
		// the filter.
		switch {
		case len(m.fetches) > 0:
			wasListing := l.loading
			m.cancelListing()
			m.cancelAll()
			l.cancelled = wasListing
		case l.filter != "":
			l.filter, l.cursor = "", 0
		}
	default:
		return nil, false
	}
	return nil, true
}

// filterKey handles a key while the filter has focus. Every printable key
// is text, q, r, ?, j and k included; only Esc, Enter and Ctrl-C keep
// their bindings (AC2).
func (m *Model) filterKey(msg tea.KeyPressMsg) tea.Cmd {
	l := &m.list
	switch msg.String() {
	case "ctrl+c":
		m.cancelAll()
		return tea.Quit
	case "esc":
		l.filter, l.filtering = "", false
	case "enter":
		l.filtering = false
	case "backspace":
		if _, size := utf8.DecodeLastRuneInString(l.filter); size > 0 {
			l.filter = l.filter[:len(l.filter)-size]
		}
	default:
		if msg.Text == "" {
			return nil // a key with no text, such as an arrow
		}
		l.filter += msg.Text
	}
	l.cursor = 0
	return nil
}

var columns = []string{"IDENTIFIER", "ENGINE", "CLASS", "STATUS", "PI", "MODE", "CLUSTER"}

// cells returns an instance's column values, sanitised: they all come
// from AWS (AC23).
func cells(i aws.Instance) []string {
	pi := "on"
	if !i.PIEnabled {
		pi = "PI off" // AC21
	}
	out := []string{i.ID, i.Engine, i.Class, i.Status, pi, i.InsightsMode, i.Cluster}
	for n, s := range out {
		out[n] = sanitize.String(s)
	}
	return out
}

// renderList draws the list screen in the given number of lines.
func (m *Model) renderList(lines int) string {
	l := &m.list
	var b strings.Builder
	rows := l.visible()
	switch {
	case l.err != nil:
		fmt.Fprintf(&b, "%s · press r to retry\n", errStyle.Render("listing failed: "+sanitize.String(l.err.Error())))
	case len(l.rows) == 0 && l.loading:
		b.WriteString("loading instances…\n")
	case len(l.rows) == 0 && l.cancelled:
		b.WriteString("listing cancelled · press r to reload\n")
	case len(l.rows) == 0 && l.done:
		profile := m.cfg.Profile
		if profile == "" {
			profile = "default chain"
		}
		fmt.Fprintf(&b, "no RDS/Aurora instances in %s (profile %s)\n", sanitize.String(m.cfg.Region), sanitize.String(profile)) // F8
	case len(l.rows) > 0:
		b.WriteString(m.table(rows, lines-3))
	}
	b.WriteString(m.listStatus(len(rows)))
	return b.String()
}

// table draws rows under column headings, at most height rows, keeping the
// cursor in view.
func (m *Model) table(rows []aws.Instance, height int) string {
	all := make([][]string, len(rows))
	widths := make([]int, len(columns))
	for c, h := range columns {
		widths[c] = lipgloss.Width(h)
	}
	for r, row := range rows {
		all[r] = cells(row)
		for c, s := range all[r] {
			widths[c] = max(widths[c], lipgloss.Width(s))
		}
	}
	fit(widths, m.width-2-len(widths)+1)

	var b strings.Builder
	b.WriteString(dimStyle.Render("  " + joinCells(columns, widths)))
	b.WriteString("\n")
	height = max(1, height)
	start := max(0, m.list.cursor-height+1)
	for r := start; r < len(all) && r < start+height; r++ {
		marker := "  "
		if r == m.list.cursor {
			marker = "› "
		}
		b.WriteString(marker + joinCells(all[r], widths) + "\n")
	}
	return b.String()
}

// fit shrinks the identifier and cluster columns, the open-ended ones, until
// the widths fit in total, never below the width of their heading.
func fit(widths []int, total int) {
	over := -total
	for _, w := range widths {
		over += w
	}
	for _, c := range []int{6, 0} { // cluster, then identifier
		cut := min(max(0, over), widths[c]-lipgloss.Width(columns[c]))
		widths[c] -= cut
		over -= cut
	}
}

// joinCells pads or truncates each cell to its width and joins them.
func joinCells(cells []string, widths []int) string {
	out := make([]string, len(cells))
	for c, s := range cells {
		if lipgloss.Width(s) > widths[c] {
			s = lipgloss.NewStyle().MaxWidth(widths[c]-1).Render(s) + "…"
		}
		out[c] = s + strings.Repeat(" ", max(0, widths[c]-lipgloss.Width(s)))
	}
	return strings.Join(out, " ")
}

// listStatus is the line under the list: the filter, the count, what is
// hidden, and whether the listing is still loading or was cancelled.
func (m *Model) listStatus(shown int) string {
	l := &m.list
	var parts []string
	switch {
	case l.filtering:
		parts = append(parts, "/"+sanitize.String(l.filter)+"▏")
	case l.filter != "":
		parts = append(parts, "/"+sanitize.String(l.filter))
	}
	if len(l.rows) > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d instances", shown, len(l.rows)))
	}
	if l.skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d instances of other engines hidden", l.skipped))
	}
	switch {
	case l.loading && len(l.rows) > 0:
		parts = append(parts, "loading…")
	case l.cancelled && len(l.rows) > 0:
		parts = append(parts, "listing cancelled · press r to reload")
	}
	return dimStyle.Render(strings.Join(parts, " · "))
}
