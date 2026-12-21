package tui

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/timerange"
	"github.com/arinpro/cwdi/internal/tui/clipboard"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

// Messages the SQL detail shows; tests and the spec quote them.
const (
	processingText  = "still loading in Performance Insights; press r"
	noExampleText   = "no statement of this digest in this window"
	unavailableText = "Performance Insights has no text for this statement"
	nothingToCopy   = "nothing to copy yet"
	copiedText      = "copied"
	osc52Text       = "sent to terminal (OSC 52)"
	truncatedFormat = "[truncated by Performance Insights at %d bytes]"
	// tabWidth is how many spaces a tab in a statement is drawn as.
	tabWidth = 4
)

// exampleKey names a digest's example: its heaviest statement differs
// from one window to another.
type exampleKey struct {
	digest     string
	start, end int64 // the rows' window, in Unix nanoseconds
}

// detailState is the SQL detail: one top-SQL row, the statement that
// stands for it and that statement's text (AC12, AC13).
type detailState struct {
	row   aws.SQLRow
	key   exampleKey
	query aws.ExampleQuery
	// rng is the range the rows came from.
	rng timerange.Range
	// sqlID is the example's db.sql id, "" until known; noExample says
	// the window had none.
	sqlID     string
	noExample bool
	// text is the latest answer; have says it's AVAILABLE or partial, so
	// it's shown, kept and copied. A PROCESSING answer is none of those.
	text aws.SQLText
	have bool
	err  error
	// id is the call in flight, copyID the copy; noFetch when none.
	id, copyID int
	// lines is the text sanitised and wrapped to width, so a frame draws
	// only the lines in view, however long the statement (F11).
	lines []string
	width int
	// scroll is the first line shown, and room how many the last frame
	// had space for, which the scroll keys page by.
	scroll, room int
	// notice says what the last copy did.
	notice string
}

// Results of the detail's calls, delivered inside fetchDoneMsg.
type (
	exampleResult struct {
		sqlID string
		err   error
	}
	textResult struct {
		text aws.SQLText
		err  error
	}
	// copyResult carries the text y was pressed on, so OSC 52 sends
	// that and nothing the detail holds later.
	copyResult struct {
		res  clipboard.Result
		text string
	}
)

// openDetail shows row's statement: from memory when this session has it,
// otherwise with at most an ExampleSQL and a SQLText call (AC9, AC12).
func (m *Model) openDetail(row aws.SQLRow) tea.Cmd {
	top := m.view.sql.data
	m.detail = detailState{
		row: row, id: noFetch, copyID: noFetch, rng: m.rng,
		key: exampleKey{digest: row.ID, start: top.Start.UnixNano(), end: top.End.UnixNano()},
		query: aws.ExampleQuery{
			ResourceID: m.view.inst.ResourceID, TokenizedID: row.ID,
			Start: top.Start, End: top.End, Period: timerange.Period(m.rng.Length()),
		},
	}
	m.setScreen(screenSQL)
	return m.loadDetail()
}

// loadDetail fetches what the detail lacks: the example, then its text.
// What memory holds costs no call, so r with the text shown does nothing;
// after a failure, PROCESSING or no example, it asks again.
func (m *Model) loadDetail() tea.Cmd {
	defer m.syncKeys() // r is offered only while text is missing
	d := &m.detail
	m.finish(d.id)
	d.id, d.err, d.noExample = noFetch, nil, false
	if d.sqlID == "" {
		d.sqlID = m.examples[d.key]
	}
	insights := m.cfg.Insights
	var cmd tea.Cmd
	switch {
	case d.sqlID == "":
		q, err := m.exampleQuery()
		if err != nil {
			d.err = err
			return nil
		}
		d.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
			id, err := insights.ExampleSQL(ctx, q)
			return exampleResult{sqlID: id, err: err}
		})
	case m.has(d.sqlID):
		d.show(m.texts[d.sqlID], m.inner())
	default:
		q := aws.SQLTextQuery{ResourceID: d.query.ResourceID, SQLID: d.sqlID}
		d.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
			t, err := insights.SQLText(ctx, q)
			return textResult{text: t, err: err}
		})
	}
	return cmd
}

// exampleQuery is the detail's ExampleSQL query as of now. The rows' start
// may have aged past retention while the view stayed open, and keeps
// ageing between retries, so it's checked at each call: a relative
// window's start moves up to the limit, as a refresh would move it; a
// fixed range is never clamped, so it's refused with B6's message and no
// call (R1b B7).
func (m *Model) exampleQuery() (aws.ExampleQuery, error) {
	d := &m.detail
	q := d.query
	now, retention := m.cfg.Now(), m.retention()
	if d.rng.IsFixed() {
		_, err := timerange.Resolve(d.rng, now, retention)
		return q, err
	}
	if earliest := timerange.Earliest(d.rng, now, retention); q.Start.Before(earliest) {
		q.Start = earliest
	}
	return q, nil
}

func (m *Model) has(sqlID string) bool {
	_, ok := m.texts[sqlID]
	return ok
}

// detailResult takes the result of the detail's call id; one since
// cancelled or replaced is dropped.
func (m *Model) detailResult(id int, result tea.Msg) tea.Cmd {
	d := &m.detail
	switch r := result.(type) {
	case exampleResult:
		if id != d.id {
			return nil
		}
		d.id = noFetch
		switch {
		case r.err != nil:
			d.err = r.err
		case r.sqlID == "":
			d.noExample = true
		default:
			m.examples[d.key] = r.sqlID
			d.sqlID = r.sqlID
			return m.loadDetail()
		}
	case textResult:
		if id != d.id {
			return nil
		}
		d.id = noFetch
		if r.err != nil {
			d.err = r.err
			return nil
		}
		d.text = r.text
		if keep(r.text) {
			m.texts[d.sqlID] = r.text
			d.show(r.text, m.inner())
			m.syncKeys()
		}
	case copyResult:
		if id != d.copyID {
			return nil // left with Esc: the copy is abandoned
		}
		d.copyID = noFetch
		switch r.res.Outcome {
		case clipboard.Copied:
			d.notice = copiedText
		case clipboard.OSC52:
			d.notice = osc52Text
			// Through Bubble Tea's own output, so the request can't
			// interleave with a frame (ADR 0011).
			return tea.SetClipboard(r.text)
		case clipboard.Refused:
			d.notice = r.res.Reason
		}
	}
	return nil
}

// keep reports whether t is text to show and keep: only AVAILABLE and
// AVAILABLE_PARTIAL_DATA are (AC12).
func keep(t aws.SQLText) bool {
	return t.Status == "AVAILABLE" || t.Status == "AVAILABLE_PARTIAL_DATA"
}

// show makes t the detail's text, wrapped to width.
func (d *detailState) show(t aws.SQLText, width int) {
	d.text, d.have = t, true
	d.width = -1 // wrap even at the width of the last statement shown
	d.wrap(width)
}

// wrap breaks the text into lines of width cells, once per width: a
// frame then costs the lines in view, not the statement's size (F11).
// Each of the statement's own lines is sanitised alone, so its line
// breaks stay breaks while every other control is shown escaped.
func (d *detailState) wrap(width int) {
	if !d.have || width == d.width {
		return
	}
	d.width = width
	w := width
	if w <= 0 {
		w = minWidth // before the first size message
	}
	d.lines = d.lines[:0]
	for _, l := range strings.Split(d.text.Text, "\n") {
		l = strings.ReplaceAll(strings.TrimSuffix(l, "\r"), "\t", strings.Repeat(" ", tabWidth))
		d.lines = append(d.lines, strings.Split(ansi.Wrap(sanitize.String(l), w, ""), "\n")...)
	}
}

// detailKey handles a key in the SQL detail.
func (m *Model) detailKey(msg tea.KeyPressMsg) tea.Cmd {
	d := &m.detail
	page := max(1, d.room)
	switch {
	case key.Matches(msg, m.keys.Return):
		// Back to the view, cancelling the detail's call and any copy
		// (AC17); the view kept its data and cursor.
		m.finish(d.id)
		m.finish(d.copyID)
		d.id, d.copyID = noFetch, noFetch
		m.setScreen(screenInstance)
	case key.Matches(msg, m.keys.Refresh):
		return m.loadDetail()
	case key.Matches(msg, m.keys.Up):
		d.scrollBy(-1)
	case key.Matches(msg, m.keys.Down):
		d.scrollBy(1)
	case key.Matches(msg, m.keys.PageUp):
		d.scrollBy(-page)
	case key.Matches(msg, m.keys.PageDown):
		d.scrollBy(page)
	case key.Matches(msg, m.keys.Copy):
		return m.copyText()
	}
	return nil
}

// scrollBy moves the text by n lines, keeping the last line in view.
func (d *detailState) scrollBy(n int) {
	d.scroll = max(0, min(d.scroll+n, len(d.lines)-max(1, d.room)))
}

// copyText copies the statement as Performance Insights stored it: the
// clipboard isn't the terminal, so it gets the text unsanitised (AC14).
// It runs as a call, since a tool may take up to its timeout, and Esc
// abandons it.
func (m *Model) copyText() tea.Cmd {
	d := &m.detail
	if !d.have {
		d.notice = nothingToCopy
		return nil
	}
	if d.copyID != noFetch {
		return nil
	}
	copier, text := m.cfg.Copier, d.text.Text
	d.notice = ""
	var cmd tea.Cmd
	d.copyID, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		return copyResult{res: copier.Copy(ctx, text), text: text}
	})
	return cmd
}

// renderDetail draws the SQL detail's box in lines lines: the digest,
// its statistics, a status, the text in view, its truncation mark and
// the copy notice.
func (m *Model) renderDetail(lines int) string {
	d := &m.detail
	w := m.inner()
	title := lipgloss.NewStyle().Bold(true).Render(fmt.Sprintf("SQL · %.2f AAS", d.row.Total)) +
		m.st.dim.Render(" · heaviest example in the window, literals included")
	right := ""
	out := []string{
		m.st.dim.Render(truncate("digest: "+oneLine(sanitize.String(d.row.Text)), w)),
		// At any width (R1b B12): the panel hides these below 110 columns.
		m.st.dim.Render(truncate(fmt.Sprintf("calls/s %s · rows/s %s · ms/call %s",
			statText(d.row.Calls), statText(d.row.Rows), statText(d.row.LatencyMS)), w)),
	}
	switch {
	case d.err != nil:
		out = append(out, m.st.err.Render(truncate(errorText(d.err), w)))
	case d.noExample:
		out = append(out, noExampleText)
	case d.id != noFetch && !d.have:
		out = append(out, m.st.dim.Render("fetching the statement …"))
	case !d.have && d.text.Status == "PROCESSING":
		out = append(out, processingText)
	case !d.have && d.text.Status != "":
		out = append(out, unavailableText)
	}
	var tail []string
	if d.have && d.text.Truncated {
		tail = append(tail, m.st.dim.Render(fmt.Sprintf(truncatedFormat, len(d.text.Text))))
	}
	if d.notice != "" {
		tail = append(tail, truncate(sanitize.String(d.notice), w))
	}
	inside := lines - 2 // the box's borders
	if d.have {
		out = append(out, "")
		room := inside - len(out) - len(tail)
		if lines <= 0 {
			room = len(d.lines) // no size yet: nothing to fit
		}
		d.room = max(1, room)
		d.scroll = max(0, min(d.scroll, len(d.lines)-d.room))
		out = append(out, d.lines[d.scroll:min(len(d.lines), d.scroll+d.room)]...)
	}
	out = append(out, tail...)
	return strings.Join(m.st.box(m.width, max(0, lines), title, right, out, true), "\n")
}
