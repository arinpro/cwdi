package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/timerange"
)

// The picker's tabs (R1b B4).
const (
	tabRelative = iota
	tabAbsolute
)

// grid is the console's relative windows, a unit to a row.
var grid = func() [][]time.Duration {
	day := 24 * time.Hour
	return [][]time.Duration{
		{5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, 45 * time.Minute},
		{time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 8 * time.Hour, 12 * time.Hour},
		{day, 2 * day, 3 * day, 4 * day, 5 * day, 6 * day},
		{7 * day, 14 * day, 21 * day, 28 * day},
	}
}()

// The absolute fields, in the order ↑ and ↓ move through them, with what
// each takes: its form, and the one separator it may contain.
var fieldForms = [4]struct {
	name, layout, hint string
	sep                rune
}{
	{"start date", "2006/01/02", "YYYY/MM/DD", '/'},
	{"start time", "15:04:05", "hh:mm:ss", ':'},
	{"end date", "2006/01/02", "YYYY/MM/DD", '/'},
	{"end time", "15:04:05", "hh:mm:ss", ':'},
}

// pickerState is the custom range picker while it's open (B4). Every key
// goes to it, and none acts on the view behind, which keeps refreshing
// (FB9).
type pickerState struct {
	tab int
	// row and col are the grid cell under the cursor, unless custom: the
	// custom row below the grid has it.
	row, col int
	custom   bool
	// typed is the window typed on the custom row; typing from the grid
	// moves there. fresh marks the window shown when the picker opened:
	// typing replaces it, ⌫ edits it.
	typed string
	fresh bool
	// fields are the absolute range's inputs, and field the focused one.
	fields [4]string
	field  int
	// err is why Enter wouldn't apply what's entered now, or "".
	err string
}

// openPicker opens the picker on the range shown, in the zone shown (B9):
// a relative window on its grid cell, or typed when the grid hasn't it, so
// Enter keeps it; a fixed range on its fields. The other tab starts from
// the same instants.
func (m *Model) openPicker() {
	p := &pickerState{}
	loc := m.location()
	from, to := m.rng.From, m.rng.To
	if m.rng.IsFixed() {
		p.tab = tabAbsolute
	} else {
		// Off the grid: on the custom row, with ↑ going to its last row.
		p.typed, p.custom, p.fresh, p.row = m.rng.Name(), true, true, len(grid)-1
		for r, row := range grid {
			for c, d := range row {
				if d == m.rng.Span {
					p.row, p.col, p.typed, p.custom, p.fresh = r, c, "", false, false
				}
			}
		}
		now := m.cfg.Now()
		from, to = m.view.loadBounds.Start, m.view.loadBounds.End
		if to.IsZero() { // no load yet: the bounds the view would fetch
			from, to = now.Add(-m.rng.Span), now
			if b, err := timerange.Resolve(m.rng, now, m.retention()); err == nil {
				from, to = b.Start, b.End // inside the retention and 600 days
			}
		}
		// A window reaching the retention limit starts at it, which moves
		// on with the clock: a minute inside it, in whole seconds, leaves
		// time to apply what's filled in (FB6).
		limit := timerange.Earliest(timerange.Fixed(from, to), now, m.retention()).Add(time.Minute)
		if from.Before(limit) {
			from = limit.Truncate(time.Second).Add(time.Second)
		}
		from = latestOf(from, to.Add(-timerange.MaxLength)) // a window the view refuses is longer still
	}
	from, to = from.In(loc), to.In(loc)
	p.fields = [4]string{from.Format("2006/01/02"), from.Format("15:04:05"), to.Format("2006/01/02"), to.Format("15:04:05")}
	m.view.picker = p
	m.check()
}

// closePicker closes the picker; nothing is fetched or cancelled.
func (m *Model) closePicker() {
	m.view.picker = nil
}

// check validates what's entered, so the picker says what's wrong as it's
// typed (B4, FB6, FB7). An empty custom row isn't wrong until Enter.
func (m *Model) check() {
	p := m.view.picker
	p.err = ""
	if _, err := pickerRange(*p, m.location(), m.cfg.Now(), m.retention()); err != nil && !errors.Is(err, errNothingTyped) {
		p.err = err.Error()
	}
}

// errNothingTyped is Enter on the custom row before a window is typed:
// the grid's cell isn't selected, so it isn't applied.
var errNothingTyped = errors.New("type a window, such as 90m")

// pickerKey handles a key while the picker is open. Only its own keys and
// Ctrl-C act: q, ?, r, t, T and z type or do nothing (B4, B9).
func (m *Model) pickerKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.view.picker
	switch k := msg.String(); k {
	case "ctrl+c":
		m.cancelAll()
		return tea.Quit
	case "esc":
		m.closePicker() // the view's fetch goes on (B4)
		return nil
	case "tab":
		p.tab = 1 - p.tab
	case "enter":
		r, err := pickerRange(*p, m.location(), m.cfg.Now(), m.retention())
		if err != nil {
			p.err = err.Error() // nothing is fetched (FB6, FB7)
			return nil
		}
		m.closePicker()
		return m.applyRange(r)
	case "backspace":
		if p.tab == tabRelative {
			p.typed, p.fresh = dropLast(p.typed), false
		} else {
			p.fields[p.field] = dropLast(p.fields[p.field])
		}
	default:
		if p.tab == tabRelative {
			p.relativeKey(k, msg.Text)
		} else {
			p.absoluteKey(k, msg.Text)
		}
	}
	m.check()
	return nil
}

// relativeKey moves the grid cursor, ↓ from its last row to the custom
// row and ↑ back, or types a window there: digits, then a unit. Typing
// from the grid moves to the custom row; going back clears what's typed.
func (p *pickerState) relativeKey(k, text string) {
	if p.custom {
		switch k {
		case "up":
			p.custom, p.typed, p.fresh = false, "", false
		case "down", "left", "right":
		default:
			p.typeKey(text)
		}
		return
	}
	switch k {
	case "up":
		p.row = max(0, p.row-1)
	case "down":
		if p.row == len(grid)-1 {
			p.custom = true
		}
		p.row = min(len(grid)-1, p.row+1)
	case "left":
		p.col = max(0, p.col-1)
	case "right":
		p.col++
	default:
		p.typeKey(text)
	}
	p.col = min(p.col, len(grid[p.row])-1) // rows differ in length
}

// typeKey types text into the custom row, selecting it, if it's a digit
// or a unit and the window has room.
func (p *pickerState) typeKey(text string) {
	if len(text) != 1 || !strings.ContainsAny(text, "0123456789mhdw") {
		return
	}
	if p.fresh {
		p.typed, p.fresh = "", false
	}
	if len(p.typed) < len("9999m") {
		p.typed += text
		p.custom = true
	}
}

// absoluteKey moves between the fields, or types into the focused one
// what its form takes.
func (p *pickerState) absoluteKey(k, text string) {
	switch k {
	case "up", "left":
		p.field = (p.field + len(p.fields) - 1) % len(p.fields)
		return
	case "down", "right":
		p.field = (p.field + 1) % len(p.fields)
		return
	}
	f := fieldForms[p.field]
	if len(text) != 1 || len(p.fields[p.field]) >= len(f.layout) {
		return
	}
	if c := rune(text[0]); (c >= '0' && c <= '9') || c == f.sep {
		p.fields[p.field] += text
	}
}

func latestOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func dropLast(s string) string {
	if s == "" {
		return s
	}
	return s[:len(s)-1] // every character a field takes is ASCII
}

// pickerRange is the range p would apply, read in loc, or why it can't:
// the grid cell or the typed window, which must fit in the retention; or
// the absolute fields, each in its form, a local time that exists, ending
// after it starts and not in the future, and starting inside the
// retention (B4, FB6, FB7).
func pickerRange(p pickerState, loc *time.Location, now time.Time, retention time.Duration) (timerange.Range, error) {
	refused := &timerange.BeforeRetentionError{Days: int(retention / (24 * time.Hour))}
	if p.tab == tabRelative {
		span := grid[p.row][p.col]
		if p.custom {
			if p.typed == "" {
				return timerange.Range{}, errNothingTyped
			}
			var err error
			if span, err = timerange.ParseWindow(p.typed); err != nil {
				return timerange.Range{}, err
			}
		}
		if span > retention {
			return timerange.Range{}, refused
		}
		return timerange.Relative(span), nil
	}
	for i, f := range fieldForms {
		if _, err := time.Parse(f.layout, p.fields[i]); err != nil {
			return timerange.Range{}, fmt.Errorf("the %s must be %s", f.name, f.hint)
		}
	}
	from, err := timerange.ParseTime(p.fields[0]+" "+p.fields[1], loc)
	if err != nil {
		return timerange.Range{}, fmt.Errorf("start: %w", err)
	}
	to, err := timerange.ParseTime(p.fields[2]+" "+p.fields[3], loc)
	if err != nil {
		return timerange.Range{}, fmt.Errorf("end: %w", err)
	}
	r := timerange.Fixed(from, to)
	switch {
	case !to.After(from):
		return timerange.Range{}, errors.New("the range must end after it starts")
	case to.After(now):
		return timerange.Range{}, errors.New("the range ends in the future")
	case from.Before(timerange.Earliest(r, now, retention)):
		return timerange.Range{}, refused
	}
	// Anything else the view would refuse, such as over 600 days (FB10).
	if _, err := timerange.Resolve(r, now, retention); err != nil {
		return timerange.Range{}, err
	}
	return r, nil
}

// pickerKeys are the picker's hints for the key bar: its arrows move in
// the grid or between the fields, and Tab names the tab it goes to.
// On the custom row they offer typing, or deleting once something's
// typed, and ↑ back to the grid.
func (m *Model) pickerKeys() string {
	p := m.view.picker
	hint := func(k, desc string) key.Binding { return key.NewBinding(key.WithHelp(k, desc)) }
	keys := make([]key.Binding, 0, 5)
	other := "absolute"
	switch {
	case p.tab == tabAbsolute:
		keys, other = append(keys, hint("←↑↓→", "field")), "relative"
	case p.custom && p.typed == "":
		keys = append(keys, hint("0-9 m h d w", "type"), hint("↑", "grid"))
	case p.custom:
		keys = append(keys, hint("⌫", "delete"), hint("↑", "grid"))
	default:
		keys = append(keys, hint("←↑↓→", "move"))
	}
	return m.keyItems(append(keys, hint("enter", "apply"), hint("tab", other), hint("esc", "cancel")), false)
}

// spellWindow is a typed window in words, 90m as 90 minutes; it's only
// called on one ParseWindow accepted, digits then a unit.
func spellWindow(typed string) string {
	n, unit := typed[:len(typed)-1], map[byte]string{'m': "minute", 'h': "hour", 'd': "day", 'w': "week"}[typed[len(typed)-1]]
	if n != "1" {
		unit += "s"
	}
	return n + " " + unit
}

// gridRows name the picker's rows of relative windows.
var gridRows = [...]string{"minutes", "hours", "days", "weeks"}

// renderPicker draws the picker's box in n lines at most, where top SQL
// was.
func (m *Model) renderPicker(n int) []string {
	p := m.view.picker
	// The brackets mark the tab shown, so it shows without colour too.
	tabs := m.st.accent.Render("[Relative]") + "  " + m.st.dim.Render(" Absolute ")
	if p.tab == tabAbsolute {
		tabs = m.st.dim.Render(" Relative ") + "  " + m.st.accent.Render("[Absolute]")
	}
	title := lipgloss.NewStyle().Bold(true).Render("Time range")
	right := m.st.dim.Render(m.zoneName())
	out := []string{tabs}
	if p.tab == tabRelative {
		for r, row := range grid {
			var b strings.Builder
			b.WriteString(m.st.dim.Render(fmt.Sprintf("%-9s", gridRows[r])))
			for c, d := range row {
				cell := fmt.Sprintf(" %4s ", timerange.Relative(d).Name())
				if r == p.row && c == p.col && !p.custom {
					cell = m.st.accent.Render(fmt.Sprintf("[%4s]", timerange.Relative(d).Name()))
				}
				b.WriteString(cell)
			}
			out = append(out, b.String())
		}
		// Bracketed with the caret, as a grid cell, only while selected.
		typed := m.st.dim.Render(" e.g. 90m, 36h, 2w")
		if p.custom {
			typed = p.typed + "▏"
			if p.typed == "" {
				typed += m.st.dim.Render("e.g. 90m, 36h, 2w")
			}
			typed = m.st.accent.Render("[") + typed + m.st.accent.Render("]")
		}
		// Under it, why Enter won't apply it, or what it will apply.
		under := m.st.dim.Render("1–9999 followed by m, h, d or w")
		switch {
		case p.err != "":
			under = m.st.err.Render(p.err)
		case p.custom && p.typed != "":
			under = spellWindow(p.typed) + m.st.dim.Render(" · enter applies it")
		}
		out = append(out, m.st.dim.Render(fmt.Sprintf("%-9s", "custom"))+" "+typed, strings.Repeat(" ", 10)+under)
	} else {
		field := func(i int) string {
			if i == p.field {
				return m.st.accent.Render(p.fields[i] + "▏")
			}
			return p.fields[i] + " "
		}
		out = append(out,
			fmt.Sprintf("start  %-11s %s", field(0), field(1)),
			fmt.Sprintf("end    %-11s %s", field(2), field(3)),
			m.st.dim.Render("YYYY/MM/DD hh:mm:ss"))
	}
	if p.err != "" && p.tab == tabAbsolute {
		out = append(out, m.st.err.Render(p.err))
	}
	box := m.st.box(m.width, 0, title, right, out, true)
	if len(box) > n {
		box = m.st.box(m.width, max(2, n), title, right, out, true)
	}
	return box
}
