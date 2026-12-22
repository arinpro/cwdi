package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// thumbRows are the lines of the box titled title, counted from its top
// border, whose right border is the scrollbar's thumb.
func thumbRows(t *testing.T, view, title string) []int {
	t.Helper()
	lines := strings.Split(plain(view), "\n")
	top := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "╭") && strings.Contains(l, title) {
			top = i
			break
		}
	}
	if top < 0 {
		t.Fatalf("no %q box in the view:\n%s", title, plain(view))
	}
	var rows []int
	for i := top + 1; i < len(lines) && !strings.HasPrefix(lines[i], "╰"); i++ {
		if strings.HasSuffix(lines[i], "┃") {
			rows = append(rows, i-top)
		}
	}
	return rows
}

func TestScrollbarShowsOnlyWhenRowsOverflow(t *testing.T) {
	few := open(t, manySQL(2)())
	few.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	if r := thumbRows(t, few.view(), "Top SQL"); len(r) != 0 {
		t.Errorf("top SQL with 2 statements has a thumb on rows %v, want none: they all show", r)
	}
	many := open(t, manySQL(25)())
	many.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	r := thumbRows(t, many.view(), "Top SQL")
	room := panelLines(many.view(), "Top SQL") - 3 // borders and headings
	if len(r) == 0 || len(r) >= room {
		t.Fatalf("top SQL with 25 statements, %d in view: thumb on rows %v, want a share of them", room, r)
	}
	// As long as the share in view: room of 25.
	if want := (room*room + 12) / 25; len(r) < want-1 || len(r) > want+1 {
		t.Errorf("thumb is %d rows, want about %d: %d of 25 in view", len(r), want, room)
	}
}

func TestScrollbarThumbFollowsTheScroll(t *testing.T) {
	d := open(t, manySQL(25)())
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	room := panelLines(d.view(), "Top SQL") - 3
	if r := thumbRows(t, d.view(), "Top SQL"); len(r) == 0 || r[0] != 2 {
		t.Errorf("at the top, the thumb is on rows %v, want it from the first statement's row, 2", r)
	}
	d.send(press("G"))
	r := thumbRows(t, d.view(), "Top SQL")
	if len(r) == 0 || r[len(r)-1] != room+1 || r[0] == 2 {
		t.Errorf("at the end, the thumb is on rows %v, want it ending on the last row, %d", r, room+1)
	}
}

func TestListAndDetailHaveTheScrollbar(t *testing.T) {
	insts := make([]aws.Instance, 60)
	for i := range insts {
		insts[i] = inst(fmt.Sprintf("db-%02d", i), "postgres")
	}
	l := drive(t, &awstest.Fake{Pages: [][]aws.Instance{insts}})
	l.settleAll()
	l.resize(80, 24)
	if r := thumbRows(t, l.view(), "Instances"); len(r) == 0 {
		t.Errorf("a list of 60 at 80×24 has no thumb")
	}
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: "SELECT\n" + strings.Repeat("  a,\n", 60) + "  b FROM t", Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	d.resize(120, 30)
	if r := thumbRows(t, d.view(), "SQL detail"); len(r) == 0 {
		t.Errorf("a 62-line statement in a 30-line detail has no thumb")
	}
	d.resize(120, 200)
	if r := thumbRows(t, d.view(), "SQL detail"); len(r) != 0 {
		t.Errorf("the statement fits, but the detail's thumb is on rows %v", r)
	}
}
