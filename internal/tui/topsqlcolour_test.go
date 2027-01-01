package tui

import (
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

func TestTopSQLRowsHighlightTheStatement(t *testing.T) {
	// As the SQL detail colours its statement, so do Top SQL's rows, the
	// row under the cursor and the others alike.
	d := open(t, fakeWith(viewInst()))
	v := d.view()
	st := d.m.st
	for _, text := range []string{"SELECT * FROM orders", "UPDATE stock"} {
		kw := strings.Fields(text)[0]
		if row := rawLine(v, text); !strings.Contains(row, st.kw.Render(kw)) {
			t.Errorf("row %q, want %s highlighted as a keyword", row, kw)
		}
	}
}

func TestTopSQLHighlightKeepsTheRowsWidth(t *testing.T) {
	// The colours add no cells: a long statement is still cut to the
	// panel at cwdi's narrowest, 80 columns.
	f := fakeWith(viewInst())
	f.TopResult.Rows = append(f.TopResult.Rows, aws.Row{Text: strings.Repeat("SELECT very_long_column_name FROM t, ", 10), Total: 0.5})
	d := open(t, f)
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := d.view()
	row := rawLine(v, "SELECT very_long_column_name")
	if row == "" || !strings.Contains(plain(row), "…") {
		t.Fatalf("long row %q, want it cut with …", plain(row))
	}
	if w := lipgloss.Width(row); w != 80 {
		t.Errorf("long row is %d cells, want 80:\n%s", w, plain(v))
	}
}

func TestSelectedRowKeepsItsShadeOverTheHighlight(t *testing.T) {
	// Each colour's reset would end the selection's shade mid-row; the
	// shade opens again after every one, up to the row's end.
	d := open(t, fakeWith(viewInst()))
	row := rawLine(d.view(), "SELECT * FROM orders")
	open, _, _ := strings.Cut(d.m.st.sel.Render("x"), "x")
	_, inside, _ := strings.Cut(row, open)
	// The selection ends with a reset before the panel's side border.
	inside, _, _ = strings.Cut(inside, "│")
	inside = inside[:max(0, strings.LastIndex(inside, ansi.ResetStyle))]
	if n := strings.Count(inside, ansi.ResetStyle); n == 0 || n != strings.Count(inside, ansi.ResetStyle+open) {
		t.Errorf("selected row %q: %d resets, not each followed by the selection's shade", row, n)
	}
}

func TestOtherTabsDontHighlightNames(t *testing.T) {
	// A user or host is a name, not SQL: a user called select is plain.
	f := tabsFake(aws.GroupUsers)
	top := f.TopByTab[aws.GroupUsers]
	top.Rows[0].Text = "select"
	f.TopByTab[aws.GroupUsers] = top
	d := open(t, f)
	d.resize(140, 40)
	d.send(press("4")) // users: keys number the console's tabs
	d.settleAll()
	v := d.view()
	if row := rawLine(v, "select"); row == "" || strings.Contains(row, d.m.st.kw.Render("select")) {
		t.Errorf("users row %q, want the name plain:\n%s", row, plain(v))
	}
}

func TestOpenDigestAndItsStatementsAreHighlighted(t *testing.T) {
	// The open digest's ▾ row and each ↳ statement under it are SQL too.
	d, _ := openDigests(t)
	d.key("+")
	v := d.view()
	kw := d.m.st.kw.Render("SELECT")
	for _, text := range []string{"▾ SELECT * FROM orders WHERE id = ?", "↳ SELECT * FROM orders WHERE id = 7"} {
		if row := rawLine(v, text); row == "" || !strings.Contains(row, kw) {
			t.Errorf("row %q, want SELECT highlighted", row)
		}
	}
}

func TestRowCutMatchesTheRowsPlainText(t *testing.T) {
	// As on the console, a row shows each run of whitespace, line breaks
	// and tabs included, as one space; colouring changes no other text:
	// the row is sanitised and cut where the plain text would be.
	s := newStyles(newTheme(true))
	texts := []string{
		"SELECT * FROM orders WHERE id = ?",
		strings.Repeat("SELECT very_long_column_name FROM t, ", 20),
		"-- app=checkout\nSELECT * FROM orders",
		"SELECT '終わり' FROM 表 WHERE x = 'ok ☺️'",
		"SELECT 'unclosed FROM t",
		"SELECT\ta,\r\n\tb FROM t",
		"/* block\ncomment */ SELECT 1",
		"SELECT '\x1b]52;c;aGk=\x07' \\ FROM t\u202e",
	}
	for _, text := range texts {
		for _, w := range []int{0, 1, 2, 5, 17, 40, 80, 500} {
			want := truncate(sanitize.String(strings.Join(asciiFields(text), " ")), w)
			if got := plain(s.sqlRow(text, w)); got != want {
				t.Errorf("sqlRow(%q, %d) reads %q, want %q", text, w, got, want)
			}
		}
	}
}

func TestRowWithALineCommentStillHighlightsItsSQL(t *testing.T) {
	// A comment line ends at its line break: the row joins the lines, and
	// the SQL after the comment is still SQL, as in the SQL detail.
	f := fakeWith(viewInst())
	f.TopResult.Rows[0].Text = "-- app=checkout\nSELECT * FROM orders WHERE id = ?"
	d := open(t, f)
	row := rawLine(d.view(), "app=checkout")
	if !strings.Contains(row, d.m.st.kw.Render("SELECT")) {
		t.Errorf("row %q, want SELECT highlighted after the comment's line", row)
	}
	if !strings.Contains(row, d.m.st.comment.Render("-- app=checkout")) {
		t.Errorf("row %q, want the comment in its own style, up to its line's end", row)
	}
}

func TestDetailSummaryWithALineCommentStillHighlightsItsSQL(t *testing.T) {
	f := fakeDetail()
	f.TopResult.Rows[0].Text = "-- app=checkout\nSELECT * FROM orders WHERE id = ?"
	d := openDetail(t, f, func(*Config) {})
	v := d.view()
	_, v, _ = strings.Cut(v, "SQL detail") // the detail's box, under its chart
	if row := rawLine(v, "app=checkout"); !strings.Contains(row, d.m.st.kw.Render("SELECT")) {
		t.Errorf("detail summary %q, want SELECT highlighted after the comment's line", row)
	}
}

func TestLongStatementRowColoursOnlyWhatShows(t *testing.T) {
	// A row paints only the cells it shows, so a long statement costs
	// what the column holds, not its whole length, on every redraw.
	s := newStyles(newTheme(true))
	long := strings.Repeat("SELECT a FROM t WHERE b = 'x' AND c = 42 ", 100) // 4 KB
	if n := strings.Count(s.sqlRow(long, 60), "\x1b["); n > 60 {
		t.Errorf("a 60-cell row of a 4 KB statement has %d escape sequences, want at most 60: colours for the cells cut off", n)
	}
}

func TestRowCarriesABlockCommentOverItsLineBreak(t *testing.T) {
	// As in the SQL detail, a block comment opened on one line is still
	// a comment on the next, up to its end.
	s := newStyles(newTheme(true))
	row := s.sqlRow("/* owner:\nbilling */ SELECT 1", 80)
	if !strings.Contains(row, s.comment.Render("billing */")) || !strings.Contains(row, s.kw.Render("SELECT")) {
		t.Errorf("row %q, want billing */ in the comment's style and SELECT a keyword", row)
	}
}

func TestRowShowsLineBreaksAndTabsAsOneSpace(t *testing.T) {
	// As on the console: a multi-line statement reads as one line of SQL,
	// every keyword coloured, a tab's keyword too.
	s := newStyles(newTheme(true))
	row := s.sqlRow("SELECT a\nFROM t\n\tWHERE b = ?\r\n\tAND c = ?", 80)
	if got := plain(row); got != "SELECT a FROM t WHERE b = ? AND c = ?" {
		t.Errorf("row reads %q, want the statement on one line", got)
	}
	for _, kw := range []string{"SELECT", "FROM", "WHERE", "AND"} {
		if !strings.Contains(row, s.kw.Render(kw)) {
			t.Errorf("row %q, want %s highlighted", row, kw)
		}
	}
}

func TestRowBuildsOnlyWhatTheColumnShows(t *testing.T) {
	// A row costs what its column holds, not the statement's length: a
	// 1 MB statement, on one line or many, builds about a row's worth.
	s := newStyles(newTheme(true))
	for name, long := range map[string]string{
		"one line":   strings.Repeat("SELECT a FROM t WHERE b = 'x' ", 35000),
		"many lines": strings.Repeat("SELECT a\n\tFROM t WHERE b = 'x'\n", 35000),
	} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		row := s.sqlRow(long, 80)
		runtime.ReadMemStats(&after)
		if n := after.TotalAlloc - before.TotalAlloc; n > 64<<10 {
			t.Errorf("%s: a row of a %d KB statement allocated %d KB, want under 64 KB", name, len(long)>>10, n>>10)
		}
		if !strings.HasSuffix(plain(row), "…") {
			t.Errorf("%s: row %q, want it cut with …", name, plain(row))
		}
	}
}

func TestRowKeepsAColourOutOfACharacterAtALineJoin(t *testing.T) {
	// A line that starts with a combining mark joins the space before it
	// into one character: a colour code between them would split it.
	s := newStyles(newTheme(true))
	row := s.sqlRow("SELECT 'x\n\u0301y' FROM t", 80)
	if strings.Contains(row, " \x1b[") && strings.Contains(row, "m\u0301") {
		t.Errorf("row %q: a colour code splits the space from its combining mark", row)
	}
	if !strings.Contains(row, s.kw.Render("FROM")) {
		t.Errorf("row %q, want FROM highlighted after the string", row)
	}
}

func TestRowOfZeroWidthMarksPastTheBudgetStillShowsWhatFits(t *testing.T) {
	// Combining marks take bytes but no cells: a row that stops building
	// at its byte budget must still show all that fits, as the plain
	// text does, and not cut it with "…".
	s := newStyles(newTheme(true))
	text := "x" + strings.Repeat("\u0301", 400) + " FROM t"
	want := truncate(sanitize.String(text), 80)
	if got := plain(s.sqlRow(text, 80)); got != want {
		t.Errorf("row reads %q, want %q", got, want)
	}
}

// asciiFields is text split on runs of ASCII whitespace, the only
// whitespace a browser collapses: other spaces and line separators stay.
func asciiFields(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\n\v\f\r", r) })
}

func TestRowKeepsOtherSeparatorsEscaped(t *testing.T) {
	// Only ASCII whitespace reads as a space, as in a browser: NEL and
	// the Unicode line separators stay visible escapes, as on other tabs.
	s := newStyles(newTheme(true))
	for _, sep := range []string{"\u0085", "\u2028", "\u2029"} {
		text := "SELECT a" + sep + "FROM t"
		want := sanitize.String(text)
		if got := plain(s.sqlRow(text, 80)); got != want {
			t.Errorf("row reads %q, want %q", got, want)
		}
	}
}

func TestRowStopsReadingAtItsBudget(t *testing.T) {
	// Past the column's budget a row reads no more of the statement, one
	// line or many: its cost is the column's, not the statement's.
	text := strings.Repeat("a\n", 500000)
	if _, _, used := rowText(text, 320); used > 400 {
		t.Errorf("rowText read %d bytes of %d for a 320-byte budget", used, len(text))
	}
}

func TestRowReadsAStatementThatFitsWhole(t *testing.T) {
	// A statement within the budget is read to its end, so the row isn't
	// taken for cut and built a second time.
	for _, text := range []string{"SELECT 1", "SELECT a\n\tFROM t  \n"} {
		if _, _, used := rowText(text, 320); used != len(text) {
			t.Errorf("rowText(%q) read %d bytes of %d", text, used, len(text))
		}
	}
}

func TestFilterMatchesTheSQLRowAsItShows(t *testing.T) {
	// A row shows "SELECT a FROM t": the filter finds it by that text,
	// whatever whitespace the statement has or the filter is typed with.
	for _, typed := range []string{"a from", "a  from", "SELECT A FROM T"} {
		f := fakeWith(viewInst())
		f.TopResult = aws.Top{Rows: []aws.Row{
			{ID: "s1", Text: "SELECT a\n\t  FROM t", Total: 2},
			{ID: "s2", Text: "UPDATE u SET x = 1", Total: 1},
		}}
		d := openConfig(t, f, func(*Config) {})
		d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
		d.key("/")
		d.typeText(typed)
		d.key("enter")
		v := plain(d.view())
		if !strings.Contains(v, "SELECT a FROM t") || strings.Contains(v, "UPDATE u") {
			t.Errorf("filter %q: want only the row reading SELECT a FROM t:\n%s", typed, v)
		}
	}
}

func TestPastedStatementFindsItsSQLRow(t *testing.T) {
	// A statement copied with its line breaks and pasted into the filter
	// finds the row that shows it, as typing what the row reads does.
	f := fakeWith(viewInst())
	f.TopResult = aws.Top{Rows: []aws.Row{
		{ID: "s1", Text: "SELECT a\n\tFROM t", Total: 2},
		{ID: "s2", Text: "UPDATE u SET x = 1", Total: 1},
	}}
	d := openConfig(t, f, func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.key("/")
	d.send(tea.PasteMsg{Content: "SELECT a\n\tFROM t\n"})
	d.key("enter")
	v := plain(d.view())
	if !strings.Contains(v, "SELECT a FROM t") || strings.Contains(v, "UPDATE u") {
		t.Errorf("filter %q: want only the row reading SELECT a FROM t:\n%s", d.m.view.filter, v)
	}
}
