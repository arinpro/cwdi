package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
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

// current returns the instance under the cursor, if any.
func (l *listState) current() (aws.Instance, bool) {
	rows := l.visible()
	if l.cursor < 0 || l.cursor >= len(rows) {
		return aws.Instance{}, false
	}
	return rows[l.cursor], true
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
		// Keep the cursor on its instance, not its index: a later page can
		// sort in above it, and Enter must open what the user picked.
		if m.account == "" {
			m.account = msg.account // the first one known stays (B17)
		}
		at, hadOne := m.list.current()
		m.list.rows = append(m.list.rows, msg.rows...)
		slices.SortStableFunc(m.list.rows, func(a, b aws.Instance) int { return cmp.Compare(a.ID, b.ID) })
		if hadOne {
			m.list.cursor = max(0, slices.IndexFunc(m.list.visible(), func(i aws.Instance) bool { return i.ID == at.ID }))
		}
		m.list.clampCursor()
		return next(msg.ch)
	case listDoneMsg:
		if msg.id != m.list.id {
			return nil
		}
		// The listing is over once its end arrives, not when its command
		// returns a moment later, so the spinner stops with it.
		m.finish(msg.id)
		m.list.loading, m.list.done = false, true
		m.accountDone = true
		m.list.skipped, m.list.err = msg.skipped, msg.err
		// One paged DescribeDBClusters per listing, only when a listed
		// instance is in a cluster (R1b B13, B14, ADR 0014).
		if slices.ContainsFunc(m.list.rows, func(i aws.Instance) bool { return i.Cluster != "" }) {
			return m.fetchRoles("")
		}
		m.cancelRoles()
	}
	return nil
}

// listKey handles a key on the list screen; ok is false for keys it
// leaves to the root model.
func (m *Model) listKey(msg tea.KeyPressMsg) (cmd tea.Cmd, ok bool) {
	l := &m.list
	switch {
	case key.Matches(msg, m.keys.Up):
		l.cursor = max(0, l.cursor-1)
	case key.Matches(msg, m.keys.Down):
		l.cursor = min(l.cursor+1, max(0, len(l.visible())-1))
	case key.Matches(msg, m.keys.Top):
		l.cursor = 0
	case key.Matches(msg, m.keys.Bottom):
		l.cursor = max(0, len(l.visible())-1)
	case key.Matches(msg, m.keys.Filter):
		l.filtering = true
	case key.Matches(msg, m.keys.Refresh):
		m.notice = "" // a fresh listing; an old --instance failure is done
		return m.startListing(), true
	case key.Matches(msg, m.keys.Open):
		if i, ok := l.current(); ok {
			return m.openView(i), true
		}
	case key.Matches(msg, m.keys.Back):
		// Esc cancels the calls in flight (AC17); with none, it clears
		// the filter.
		if !m.cancelInFlight() {
			l.filter, l.cursor = "", 0
		}
	default:
		return nil, false
	}
	return nil, true
}

// inFlight reports whether any call Esc would cancel is in flight: any
// but the roles call (see cancelInFlight).
func (m *Model) inFlight() bool {
	for id := range m.fetches {
		if id != m.roles.id {
			return true
		}
	}
	return false
}

// cancelInFlight cancels every call in flight, marking the listing
// cancelled if it was one, and reports whether there were any (AC17).
// The roles call isn't one: it runs in the background after a listing,
// so Esc keeps its other meaning, clearing the filter, and cancelling it
// would turn every member's role into an error.
func (m *Model) cancelInFlight() bool {
	cancelled := false
	for id, cancel := range m.fetches {
		if id == m.roles.id {
			continue
		}
		cancel()
		delete(m.fetches, id)
		cancelled = true
	}
	if !cancelled {
		return false
	}
	wasListing := m.list.loading
	m.cancelListing() // nothing left to cancel: it resets the listing's state
	m.list.cancelled = wasListing
	if wasListing {
		m.accountDone = true // nothing is coming: no pending account (B17)
	}
	return true
}

// oneLine is s with its control characters, newlines included, removed:
// pasted text goes into a one-line filter.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// filterKey handles a key while the filter has focus. Every printable key
// is text, q, r, ?, j and k included; only Esc, Enter and Ctrl-C keep
// their bindings (AC2).
func (m *Model) filterKey(msg tea.KeyPressMsg) tea.Cmd {
	l := &m.list
	// Esc clears and leaves the filter (AC2). Unlike on the list, it
	// doesn't cancel calls in flight, so backing out of a filter doesn't
	// lose the pages still to come; the next Esc does (AC17).
	quit, changed := typeFilter(&l.filter, &l.filtering, msg)
	if quit {
		m.cancelAll()
		return tea.Quit
	}
	if changed {
		l.cursor = 0
	}
	return nil
}

// typeFilter applies a key to a filter being typed: Esc clears and
// leaves it, Enter keeps it, Backspace drops a character and any key with
// text types it, q and ? included. It reports Ctrl-C, which the caller
// quits on, and whether the filter or its input changed.
func typeFilter(text *string, typing *bool, msg tea.KeyPressMsg) (quit, changed bool) {
	switch msg.String() {
	case "ctrl+c":
		return true, false
	case "esc":
		*text, *typing = "", false
	case "enter":
		*typing = false
	case "backspace":
		if _, size := utf8.DecodeLastRuneInString(*text); size > 0 {
			*text = (*text)[:len(*text)-size]
		}
	default:
		if msg.Text == "" {
			return false, false // a key with no text, such as an arrow
		}
		*text += msg.Text
	}
	return false, true
}

// The list's columns, by index into columns and an instance's cells.
const (
	colID = iota
	colEngine
	colClass
	colStatus
	colPI
	colMode
	colCluster
	colCount
)

var columns = []string{
	colID: "IDENTIFIER", colEngine: "ENGINE", colClass: "CLASS", colStatus: "STATUS",
	colPI: "PI", colMode: "MODE", colCluster: "CLUSTER",
}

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

// renderList draws the list screen's box in the given number of lines.
func (m *Model) renderList(lines int) string {
	title := lipgloss.NewStyle().Bold(true).Render("Instances") + m.st.dim.Render(" · "+sanitize.String(m.cfg.Region))
	// The borders take 2 of the lines.
	box := m.st.frame(m.width, max(0, lines), title, "", strings.Split(m.listBody(lines-2), "\n"), true, 0)
	if l := &m.list; len(l.rows) > 0 {
		// The table's rows, under its headings, as table windows them:
		// all but the headings and the status line, and the cause's line
		// after an error.
		room := max(1, lines-2-2)
		if l.err != nil {
			room = max(1, lines-2-3)
		}
		box = m.st.scrollbar(box, 1, room, max(0, l.cursor-room+1), len(l.visible()))
	}
	return strings.Join(box, "\n")
}

// listBody is what the list's box holds in lines lines: the table, or
// why there's no table, and the status line on the last line. Lines
// other than the table's are indented to its text, past the marker
// column.
func (m *Model) listBody(lines int) string {
	w := m.listWidth() - len(indent)
	l := &m.list
	var b strings.Builder
	rows := l.visible()
	switch {
	case len(l.rows) == 0 && l.err != nil:
		// All but the status line may hold the cause.
		fmt.Fprintf(&b, "%s%s\n%s\n", indent, m.st.err.Render(retryHint), m.listErrorCause(max(1, lines-2)))
	case len(l.rows) == 0 && l.loading:
		b.WriteString(indent + m.st.dim.Render("loading instances…") + "\n")
	case len(l.rows) == 0 && l.cancelled:
		b.WriteString(indent + m.st.dim.Render("listing cancelled · press r to reload") + "\n")
	case len(l.rows) == 0 && l.done:
		line := fmt.Sprintf("no RDS/Aurora instances in %s (profile %s)", sanitize.String(m.cfg.Region), sanitize.String(m.profileName())) // F8
		b.WriteString(indent + m.st.dim.Render(truncate(line, w)) + "\n")
	case len(l.rows) > 0 && l.err != nil:
		// The status line says it failed; the cause takes one line below.
		b.WriteString(m.table(rows, lines-3))
		return atBottom(b.String(), m.listStatus(len(rows))+"\n"+m.listErrorCause(1), lines)
	case len(l.rows) > 0:
		// The rest after the column headings and the status line.
		b.WriteString(m.table(rows, lines-2))
	}
	return atBottom(b.String(), m.listStatus(len(rows)), lines)
}

// atBottom is head, then blank lines, then tail, in lines lines: tail
// sits at the bottom. head ends with a newline or is empty. When the two
// don't fit, nothing is added.
func atBottom(head, tail string, lines int) string {
	gap := lines - strings.Count(head, "\n") - strings.Count(tail, "\n") - 1
	return head + strings.Repeat("\n", max(0, gap)) + tail
}

// indent puts the list's lines other than the table's under its text,
// past the cursor's marker column.
const indent = "  "

// retryHint is what a failed listing says first, so that however long its
// cause, the way out stays on screen.
const retryHint = "listing failed · press r to retry"

// listErrorCause is the failed listing's error, sanitised and wrapped to the
// terminal's width in at most n lines, the last cut short with … if need be.
func (m *Model) listErrorCause(n int) string {
	w := m.listWidth() - len(indent)
	cause := sanitize.String(m.list.err.Error())
	if w <= 1 {
		return cause
	}
	lines := strings.Split(lipgloss.NewStyle().Width(w).Render(cause), "\n")
	if len(lines) > n {
		lines = lines[:n]
		last := strings.TrimRight(lines[n-1], " ")
		lines[n-1] = truncate(last+" …", w) // marks the cut even when last fits
	}
	return indent + strings.Join(lines, "\n"+indent)
}

// table draws rows under column headings, at most height rows, keeping the
// cursor in view.
func (m *Model) table(rows []aws.Instance, height int) string {
	w := m.listWidth()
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
	// Two spaces between columns read better, but give way to one before
	// any column is cut.
	sep, natural := "  ", 0
	for _, w := range widths {
		natural += w
	}
	if natural+2+len(sep)*(len(widths)-1) > w {
		sep = " "
	}
	fit(widths, w-2-len(sep)*(len(widths)-1)) // less the cursor marker and the gaps

	var b strings.Builder
	b.WriteString("  " + m.st.head.Render(joinCells(columns, widths, sep)))
	b.WriteString("\n")
	height = max(1, height)
	start := max(0, m.list.cursor-height+1)
	for r := start; r < len(all) && r < start+height; r++ {
		if r == m.list.cursor {
			// The bar spans the width; its cells take no colours of
			// their own, which would end the reverse early.
			row := "› " + joinCells(all[r], widths, sep)
			b.WriteString(m.st.on(m.st.sel, row, w) + "\n")
			continue
		}
		cells := padCells(all[r], widths)
		cells[colStatus] = m.st.status(all[r][colStatus]).Render(cells[colStatus])
		if !rows[r].PIEnabled {
			cells[colPI] = m.st.dim.Render(cells[colPI])
		}
		b.WriteString("  " + strings.Join(cells, sep) + "\n")
	}
	return b.String()
}

// fitOrder is the order fit shrinks columns in, each to its minColumn:
// the open-ended cluster first, then status (RDS has statuses such as
// inaccessible-encryption-credentials-recoverable), class, engine and mode,
// and the identifier last, as it's what the user picks a row by. PI never
// shrinks, so it has no minimum: "PI off" must stay readable (AC21).
var (
	fitOrder  = []int{colCluster, colStatus, colClass, colEngine, colMode, colID}
	minColumn = [colCount]int{colID: 10, colEngine: 6, colClass: 5, colStatus: 6, colMode: 4, colCluster: 4}
)

// fit shrinks columns, in fitOrder and never below minColumn, until the
// widths fit in total. The minimums fit in the 80 columns cwdi requires
// (F10), so at any supported size the table never wraps.
func fit(widths []int, total int) {
	over := -total
	for _, w := range widths {
		over += w
	}
	for _, c := range fitOrder {
		cut := min(max(0, over), max(0, widths[c]-minColumn[c]))
		widths[c] -= cut
		over -= cut
	}
}

// joinCells pads or truncates each cell to its width and joins them with
// sep.
func joinCells(cells []string, widths []int, sep string) string {
	return strings.Join(padCells(cells, widths), sep)
}

// padCells pads or truncates each cell to its width.
func padCells(cells []string, widths []int) []string {
	out := make([]string, len(cells))
	for c, s := range cells {
		if c == colID {
			s = truncateMiddle(s, widths[c])
		} else {
			s = truncate(s, widths[c])
		}
		out[c] = s + strings.Repeat(" ", max(0, widths[c]-lipgloss.Width(s)))
	}
	return out
}

// listStatus is the line under the list: the filter, the count, what is
// hidden, and whether the listing is still loading or was cancelled.
func (m *Model) listStatus(shown int) string {
	w := m.listWidth() - len(indent)
	l := &m.list
	var filter, count, hidden, state string
	text, caret := sanitize.String(l.filter), ""
	if l.filtering {
		caret = "▏"
	}
	if l.filtering || l.filter != "" {
		filter = "/" + text + caret
	}
	if len(l.rows) > 0 {
		count = fmt.Sprintf("%d of %s", shown, plural(len(l.rows), "instance", "instances"))
	}
	if l.skipped > 0 {
		hidden = plural(l.skipped, "instance of another engine", "instances of other engines") + " hidden"
	}
	switch {
	case l.err != nil && len(l.rows) > 0:
		// A listing that failed partway keeps the rows it loaded.
		state = m.st.err.Render(retryHint)
	case l.loading && len(l.rows) > 0:
		state = "loading…"
	case l.cancelled && len(l.rows) > 0:
		state = "listing cancelled · press r to reload"
	}
	join := func() string { return joinNonEmpty(" · ", filter, count, hidden, state) }
	// Too wide for the terminal: the hidden-engine count goes first, then
	// the filter gives way, keeping its end, where the user is typing.
	if w > 0 && lipgloss.Width(join()) > w {
		hidden = ""
	}
	if over := lipgloss.Width(join()) - w; w > 0 && over > 0 && filter != "" {
		filter = "/…" + tail(text, max(0, lipgloss.Width(text)-over-1)) + caret
	}
	// The rest fits in the 80 cells cwdi needs (F10): the count takes
	// 2d+14 cells for d-digit totals, the state at most 37, and the cut
	// filter with the separators at most 9, so it takes a count of ten
	// digits to overflow.
	return indent + m.st.dim.Render(join())
}

// joinNonEmpty joins the parts that aren't empty with sep.
func joinNonEmpty(sep string, parts ...string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

// listWidth is the width inside the list's box, which has no padding:
// its rows start with the cursor's marker column. 0 while the size is
// unknown.
func (m *Model) listWidth() int {
	if m.width <= 0 {
		return 0
	}
	return max(1, m.width-2)
}

// plural is n followed by one or many, as n requires.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
