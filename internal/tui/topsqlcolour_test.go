package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws"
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
