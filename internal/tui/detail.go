package tui

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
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
	copyFailed      = "copy failed"
	copiedText      = "copied the SQL to the clipboard"
	osc52Text       = "sent the SQL to the terminal's clipboard (OSC 52)"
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
	row aws.Row
	// waits name row's BySlice, palette the order waits take colours in,
	// and k of n the row's place, all as the view had them when the
	// detail opened: its colours match Top SQL's, and a refresh landing
	// later doesn't move them.
	waits   []string
	palette []string
	// chart is the digest's load chart, over the instance chart's range
	// and by its slice, or nil for a digest with no ID (D9, amended).
	// A statement's detail draws its digest's, as the console scopes a
	// statement to its db.sql_tokenized. It's the detail's alone: the
	// instance's chart is never touched, so esc has nothing to put back.
	chart *chartState
	// digest is the row chart is scoped to: row itself, or the digest a
	// statement was expanded from.
	digest aws.Row
	// slice is what waits are: only a wait's name shortens to its event.
	slice aws.Group
	k, n  int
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
	// notice is why the last copy failed: too long for the key bar, so
	// the detail keeps it until the next copy.
	notice string
	// lines is the text sanitised and wrapped to width, so a frame draws
	// only the lines in view, however long the statement (F11). Each
	// piece is painted as it's drawn, so a theme change shows at once.
	lines []sqlPiece
	width int
	// scroll is the first line shown, and room how many the last frame
	// had space for, which the scroll keys page by.
	scroll, room int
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
// A digest with an ID gets its own load chart too (D9, amended).
func (m *Model) openDetail(row aws.Row) tea.Cmd {
	m.newDetail(row)
	m.setScreen(screenSQL)
	return tea.Batch(m.loadDetail(), m.startDetailChart(row))
}

// startDetailChart gives the detail digest's load chart, and asks for
// it: none for a digest with no ID, as AWS refuses an empty filter
// (aws.ErrInvalidScope).
func (m *Model) startDetailChart(digest aws.Row) tea.Cmd {
	if digest.ID == "" {
		return nil
	}
	prior := labelsOf(&m.view)
	m.detail.digest = digest
	m.detail.chart = &chartState{load: panel[aws.Load]{id: noFetch}, slice: m.view.slice, prior: &prior}
	return m.fetchDetailChart()
}

// detailChartResult is the digest's chart's answer, over bounds.
type detailChartResult struct {
	load   aws.Load
	bounds timerange.Bounds
	err    error
}

// fetchDetailChart asks for the digest's load, split by the instance's
// slice over the range its chart last answered for (the range asked,
// before a first answer), so the two charts line up. The vCPU line is
// the instance's: no question of its own (D4).
func (m *Model) fetchDetailChart() tea.Cmd {
	defer m.syncKeys()
	v, c := &m.view, m.detail.chart
	b := v.loadBounds
	if b.Start.IsZero() {
		b = v.asked
	}
	scope := &scoped{tab: aws.GroupSQL, row: m.detail.digest}
	q := aws.LoadQuery{ResourceID: v.inst.ResourceID, Start: b.Start, End: b.End, Period: b.Period, Slice: wire(c.slice), Scope: scope.query(),
		RetainedFrom: m.cfg.Now().Add(-m.retention())}
	insights := m.cfg.Insights
	var cmd tea.Cmd
	c.load.id, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		l, err := insights.Load(ctx, q)
		return detailChartResult{load: l, bounds: b, err: err}
	})
	return cmd
}

// detailChartFailed says the digest's chart failed and isn't asked
// again yet: r asks.
func (m *Model) detailChartFailed() bool {
	c := m.detail.chart
	return c != nil && c.load.err != nil && c.load.id == noFetch
}

// detailColours are the digest's chart's colours: the detail's LOAD
// bar's order, so a wait has one colour on screen, then any wait the
// instance's rows didn't name.
func (m *Model) detailColours() map[string]lipgloss.Style {
	order := slices.Clone(m.detail.palette)
	for _, l := range labelsFor(m.detail.chart, aws.Top{}, nil).order {
		if !slices.Contains(order, l) {
			order = append(order, l)
		}
	}
	return m.st.coloursFor(order)
}

// detailChartShare is the percentage of the body a digest's chart takes
// when the detail has room.
const detailChartShare = 40

// detailChartLines is how many of the body's lines the digest's chart
// takes: its share, but never more than leaves the detail its borders,
// its head and three lines for the statement and any notes under it
// (D9, amended). At 80×24, cwdi's smallest, the head is at most 8 lines
// (four waits, folded at maxDetailWaits), which leaves the chart 7: its
// borders, a plot of two rows, the tick line, the times and the legend.
func (m *Model) detailChartLines(body int) int {
	need := 2 + len(m.detailHead(m.inner())) + 1 + 3 // borders, head, divider, text
	return min(body*detailChartShare/100, body-need)
}

// newDetail sets the detail up for row, a digest, starting no call.
func (m *Model) newDetail(row aws.Row) {
	top := m.view.top.data
	m.detail = detailState{
		row: row, id: noFetch, copyID: noFetch, rng: m.rng,
		waits: m.partitions(), palette: labelsOf(&m.view).order, slice: m.view.slice, k: m.digestNumber(), n: len(m.rows()),
		key: exampleKey{digest: row.ID, start: top.Start.UnixNano(), end: top.End.UnixNano()},
		query: aws.ExampleQuery{
			ResourceID: m.view.inst.ResourceID, TokenizedID: row.ID,
			Start: top.Start, End: top.End, Period: timerange.Period(m.rng.Length()),
		},
	}
}

// openStatement shows an expanded digest's statement (spec D15): its own
// text, with at most a SQLText call, as its db.sql id needs no example,
// under its digest's chart (D9, amended 2027-01-01). Its bar is its own
// split; it counts among the digest's statements.
func (m *Model) openStatement(row aws.Row) tea.Cmd {
	v := &m.view
	// Under w the line shows the followed series' part; the detail
	// shows the whole statement, as a digest's does (m.whole).
	for _, w := range v.open.stmts.data.Rows {
		if w.ID == row.ID {
			row = w
			break
		}
	}
	m.newDetail(row)
	children := v.open.stmts.data.Rows
	d := &m.detail
	d.sqlID = row.ID
	d.waits = labelsOf(v).stmts
	d.k = slices.IndexFunc(sortedRows(v.open.stmts.data), func(r aws.Row) bool { return r.ID == row.ID }) + 1
	d.n = len(children)
	m.setScreen(screenSQL)
	return tea.Batch(m.loadDetail(), m.startDetailChart(v.open.digest))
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
	case detailChartResult:
		c := d.chart
		if c == nil || id != c.load.id {
			return nil // left with esc, or another detail's
		}
		c.load.settle(r.load, r.err, m.cfg.Now())
		c.loadBounds = r.bounds // a failed chart draws no axis
		m.syncKeys()
	case copyResult:
		if id != d.copyID {
			return nil // left with Esc: the copy is abandoned
		}
		d.copyID = noFetch
		switch r.res.Outcome {
		case clipboard.Copied:
			m.setFlash(copiedText, true)
		case clipboard.OSC52:
			m.setFlash(osc52Text, true)
			// Through Bubble Tea's own output, so the request can't
			// interleave with a frame (ADR 0011).
			return tea.SetClipboard(r.text)
		case clipboard.Refused:
			d.notice = r.res.Reason
			m.setFlash(copyFailed, false)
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
	var lx sqlLexer // carries strings and comments from line to line
	for _, l := range strings.Split(d.text.Text, "\n") {
		l = sanitize.String(strings.ReplaceAll(strings.TrimSuffix(l, "\r"), "\t", strings.Repeat(" ", tabWidth)))
		toks := lx.scan(l)
		// Each wrapped piece is usually a stretch of l, found near where
		// the last one ended: wrapping may drop the space it breaks at.
		// It may also drop a combining mark, and then the piece isn't
		// one: the rest of the line is drawn plain. The search looks a
		// little past the piece's length only, so a long line costs its
		// length, not its square.
		at := 0
		for _, p := range strings.Split(ansi.Wrap(l, w, ""), "\n") {
			// Wrapping drops the whole run of spaces it breaks at, which
			// may be wider than the window searched.
			for at < len(l) && l[at] == ' ' && !strings.HasPrefix(p, " ") {
				at++
			}
			start := at
			if k := strings.Index(l[at:min(len(l), at+len(p)+w)], p); toks != nil && k >= 0 {
				start = at + k
			} else {
				toks = nil
			}
			d.lines = append(d.lines, sqlPiece{text: p, line: l, toks: toks, start: start})
			at = min(len(l), start+len(p))
		}
	}
}

// sqlPiece is a wrapped line of the statement: text, at start in its
// whole line, whose tokens colour it. painted keeps it drawn once
// painted is set: lipgloss allocates for every token it styles, and a
// frame should cost what changed (F11).
type sqlPiece struct {
	text, line string
	toks       []sqlToken
	start      int
	painted    string
	done       bool
}

// draw is p in s's colours, painted on first use.
func (s styles) draw(p *sqlPiece) string {
	if !p.done {
		p.painted, p.done = p.text, true
		if p.toks != nil {
			p.painted = s.paint(p.line, p.toks, p.start, p.start+len(p.text))
		}
	}
	return p.painted
}

// repaint forgets how the pieces were painted, for a new theme.
func (d *detailState) repaint() {
	for k := range d.lines {
		d.lines[k].done = false
	}
}

// detailKey handles a key in the SQL detail.
func (m *Model) detailKey(msg tea.KeyPressMsg) tea.Cmd {
	d := &m.detail
	page := max(1, d.room)
	switch {
	case key.Matches(msg, m.keys.Return) && d.chart != nil && d.chart.cursorOn:
		// The chart's cursor goes first, as everywhere (B18).
		d.chart.cursorOn = false
		m.syncKeys()
	case key.Matches(msg, m.keys.Return):
		// Back to the view, cancelling the detail's calls and any copy
		// (AC17); the view, never touched here, is as it was left.
		m.finish(d.id)
		m.finish(d.copyID)
		d.id, d.copyID = noFetch, noFetch
		if d.chart != nil {
			m.finish(d.chart.load.id)
			d.chart = nil
		}
		m.setScreen(screenInstance)
	case key.Matches(msg, m.keys.Refresh):
		// What's missing: the text, and the chart after a failure.
		cmd := m.loadDetail()
		if m.detailChartFailed() {
			cmd = tea.Batch(cmd, m.fetchDetailChart())
		}
		return cmd
	case key.Matches(msg, m.keys.Cursor):
		// Offered over a drawn chart alone, as the keys below.
		if d.chart.cursorOn {
			d.chart.cursorOn = false
			m.syncKeys()
			break
		}
		m.moveCursor(d.chart, 0)
	case key.Matches(msg, m.keys.Left):
		m.moveCursor(d.chart, -1)
	case key.Matches(msg, m.keys.Right):
		m.moveCursor(d.chart, 1)
	case key.Matches(msg, m.keys.Wait):
		m.stepWait(d.chart, 1)
	case key.Matches(msg, m.keys.WaitBack):
		m.stepWait(d.chart, -1)
	case key.Matches(msg, m.keys.Up):
		d.scrollBy(-1)
	case key.Matches(msg, m.keys.Down):
		d.scrollBy(1)
	case key.Matches(msg, m.keys.PageUp):
		d.scrollBy(-page)
	case key.Matches(msg, m.keys.PageDown):
		d.scrollBy(page)
	case key.Matches(msg, m.keys.Top):
		d.scroll = 0
	case key.Matches(msg, m.keys.Bottom):
		d.scrollBy(len(d.lines)) // scrollBy stops at the last page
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
		m.setFlash(copyFailed, false)
		return nil
	}
	if d.copyID != noFetch {
		return nil
	}
	copier, text := m.cfg.Copier, d.text.Text
	m.flash, d.notice = flash{}, ""
	var cmd tea.Cmd
	d.copyID, cmd = m.fetch(func(ctx context.Context) tea.Msg {
		return copyResult{res: copier.Copy(ctx, text), text: text}
	})
	return cmd
}

// renderDetail draws the SQL detail's box in lines lines: the digest,
// its load, waits and rates, a status, the text in view, its truncation
// mark and the copy notice.
func (m *Model) renderDetail(lines int) string {
	d := &m.detail
	w := m.inner()
	title := lipgloss.NewStyle().Bold(true).Render("SQL detail")
	right := fmt.Sprintf("%d of %d", d.k, d.n) // its load is under LOAD
	out := m.detailHead(w)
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
		tail = append(tail, m.st.err.Render(truncate(sanitize.String(d.notice), w)))
	}
	inside := lines - 2 // the box's borders
	from := -1          // the statement's first line, once it has one
	if d.have {
		// The run with the most load in the range, with its literal values.
		divider := "── statement with values "
		out = append(out, m.st.dim.Render(divider+strings.Repeat("─", max(0, w-lipgloss.Width(divider)))))
		room := inside - len(out) - len(tail)
		if lines <= 0 {
			room = len(d.lines) // no size yet: nothing to fit
		}
		d.room = max(1, room)
		d.scroll = max(0, min(d.scroll, len(d.lines)-d.room))
		from = len(out)
		for k := d.scroll; k < min(len(d.lines), d.scroll+d.room); k++ {
			out = append(out, m.st.draw(&d.lines[k]))
		}
	}
	out = append(out, tail...)
	box := m.st.box(m.width, max(0, lines), title, right, out, true)
	if from >= 0 {
		box = m.st.scrollbar(box, from, d.room, d.scroll, len(d.lines))
	}
	return strings.Join(box, "\n")
}

// The detail's groups: the load and its bar, the waits and the rates,
// each column as wide as the mock agreed, narrower below statsWidth.
const (
	maxDetailWaits = 4 // lines; past it the lightest waits fold into other
	rateWidth      = 9 // a rate's column, as Top SQL's
)

// detailHead is the detail's top: the digest alone, a blank line, then
// headings as Top SQL's over the load, its bar under it, one wait a line
// and the rates on the first, and a blank line.
func (m *Model) detailHead(w int) []string {
	d := &m.detail
	narrow := m.width < statsWidth
	barW, loadW, waitW := 20, 24, 30
	if narrow {
		barW, loadW, waitW = 14, 18, 25
	}
	rates := 3 * rateWidth
	shares := d.shares()
	nameW := 0
	for _, sh := range shares {
		nameW = max(nameW, lipgloss.Width(waitName(sh.name, narrow && d.slice == aws.GroupWaits)))
	}
	// The column fits the longest name, but the rates stay on screen
	// (B12): past that, names are cut.
	const around = 2 + 2 + 4 + 2 // "■ ", a gap, "100%", a gap
	waitW = max(waitW, min(around+nameW, w-loadW-rates))
	nameW = max(1, min(nameW, waitW-around))
	name := func(wait string) string { return truncate(waitName(wait, narrow && d.slice == aws.GroupWaits), nameW) }
	colours := m.st.coloursFor(d.palette) // in the theme now in use
	waits := make([]string, len(shares))
	for k, sh := range shares {
		waits[k] = m.st.styleFor(colours, sh.name).Render("■") + " " + pad(name(sh.name), nameW+2) +
			fmt.Sprintf("%4s", fmt.Sprintf("%.0f%%", 100*sh.v/d.row.Total))
	}
	out := []string{
		m.st.sqlRow(d.row.Text, w),
		"",
		truncate(m.st.head.Render(pad(sortHeads[sortLoad], loadW)+pad(sliceInfos[d.slice].head, waitW)+
			fmt.Sprintf("%*s%*s%*s", rateWidth, sortHeads[sortCalls], rateWidth, sortHeads[sortRows], rateWidth, sortHeads[sortLatency])), w),
	}
	for k := range max(2, len(waits)) {
		var left, wait string
		switch k {
		case 0:
			left = loadText(d.row.Total) + " AAS"
		case 1:
			left = m.st.splitBar(shares, colours, barW)
		}
		if k < len(waits) {
			wait = waits[k]
		}
		l := pad(left, loadW) + pad(wait, waitW)
		if k == 0 {
			// At any width (R1b B12): the panel hides these below 110 columns.
			l += fmt.Sprintf("%*s%*s%*s", rateWidth, statText(d.row.Calls), rateWidth, statText(d.row.Rows), rateWidth, statText(d.row.LatencyMS))
		}
		out = append(out, truncate(strings.TrimRight(l, " "), w))
	}
	return append(out, "")
}

// waitName is a wait as the detail names it: below statsWidth without
// its class, the part before the last : or /, so IO:WalSync is WalSync
// and synch/sxlock/innodb/hash_table_locks is hash_table_locks.
func waitName(wait string, narrow bool) string {
	if i := strings.LastIndexAny(wait, ":/"); narrow && i >= 0 && i < len(wait)-1 {
		wait = wait[i+1:]
	}
	return wait
}

// finite reports whether v is a load to draw: a number, not ±Inf.
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// pad is s padded with spaces to n cells.
func pad(s string, n int) string { return s + strings.Repeat(" ", max(0, n-lipgloss.Width(s))) }

// share is a wait's part of a statement's load.
type share struct {
	name string // as AWS gave it: styleFor and the detail sanitise it
	v    float64
}

// shares are the row's waits by their part of its load, heaviest first,
// then what the listed waits don't cover as other. Past maxDetailWaits
// the lightest fold into other, so the statement keeps its room.
func (d *detailState) shares() []share {
	if !finite(d.row.Total) || d.row.Total <= 0 {
		return nil
	}
	var out []share
	rest := d.row.Total
	for k, v := range d.row.BySlice {
		if k < len(d.waits) && v > 0 && finite(v) {
			out = append(out, share{d.waits[k], v})
			rest -= v
		}
	}
	slices.SortStableFunc(out, func(a, b share) int { return cmp.Compare(b.v, a.v) })
	if len(out) >= maxDetailWaits {
		for _, sh := range out[maxDetailWaits-1:] {
			rest += sh.v
		}
		out = out[:maxDetailWaits-1]
	}
	if rest > d.row.Total/200 { // half a percent: rounding, not load
		out = append(out, share{"other", rest})
	}
	return out
}

// splitBar is a load split by wait across width cells, always full: each
// share is as many eighths as its part, by largest remainder so they add
// up, and a cell a boundary falls in is split, its left part in the left
// wait's colour on the right one's. Without colour the split still shows
// as the partial glyph.
func (s styles) splitBar(shares []share, colours map[string]lipgloss.Style, width int) string {
	// Only finite, positive shares, scaled so their sum is too: AWS's
	// numbers are drawn, never trusted to add up.
	shares = slices.DeleteFunc(slices.Clone(shares), func(sh share) bool { return !finite(sh.v) || sh.v <= 0 })
	most := 0.0
	for _, sh := range shares {
		most = max(most, sh.v)
	}
	var total float64
	for _, sh := range shares {
		total += sh.v / most
	}
	if len(shares) == 0 || width <= 0 {
		return s.dim.Render("·")
	}
	const eighths = 8
	units := width * eighths
	ends := make([]int, len(shares)) // where each share's eighths end
	parts := make([]float64, len(shares))
	given := 0
	for k, sh := range shares {
		parts[k] = sh.v / most / total * float64(units)
		ends[k] = int(parts[k])
		given += ends[k]
	}
	order := make([]int, len(shares))
	for k := range order {
		order[k] = k
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(parts[b]-float64(ends[b]), parts[a]-float64(ends[a]))
	})
	for _, k := range order[:min(len(order), units-given)] {
		ends[k]++
	}
	for k := 1; k < len(ends); k++ {
		ends[k] += ends[k-1]
	}
	at := func(u int) int { // the share that eighth u is in
		k, _ := slices.BinarySearch(ends, u+1)
		return min(k, len(ends)-1)
	}
	var b strings.Builder
	for c := range width {
		lo := c * eighths
		left := s.styleFor(colours, shares[at(lo)].name)
		if end := ends[at(lo)]; end < lo+eighths {
			right := s.styleFor(colours, shares[at(lo+eighths-1)].name)
			b.WriteString(left.Background(right.GetForeground()).Render(partial[end-lo]))
			continue
		}
		b.WriteString(left.Render("█"))
	}
	return b.String()
}
