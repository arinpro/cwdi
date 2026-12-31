package tui

import (
	"fmt"
	"slices"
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
	if r := thumbRows(t, few.view(), tabPanelTitle); len(r) != 0 {
		t.Errorf("top SQL with 2 statements has a thumb on rows %v, want none: they all show", r)
	}
	many := open(t, manySQL(25)())
	many.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	r := thumbRows(t, many.view(), tabPanelTitle)
	room := panelLines(many.view(), tabPanelTitle) - 4 // borders, the first line and headings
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
	room := panelLines(d.view(), tabPanelTitle) - 4
	// The first statement's row is 3: under the panel's first line
	// (R2 D3) and the headings.
	if r := thumbRows(t, d.view(), tabPanelTitle); len(r) == 0 || r[0] != 3 {
		t.Errorf("at the top, the thumb is on rows %v, want it from the first statement's row, 3", r)
	}
	d.send(press("G"))
	r := thumbRows(t, d.view(), tabPanelTitle)
	if len(r) == 0 || r[len(r)-1] != room+2 || r[0] == 3 {
		t.Errorf("at the end, the thumb is on rows %v, want it ending on the last row, %d", r, room+2)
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

func TestScrollbarPlacesTheThumb(t *testing.T) {
	for _, tc := range []struct {
		room, first, total int
		want               []int // the rows the thumb covers
	}{
		{4, 0, 4, nil},                  // all in view: no thumb
		{4, 0, 8, []int{0, 1}},          // half in view, at the top
		{4, 4, 8, []int{2, 3}},          // at the end
		{3, 1, 5, []int{0, 1}},          // not yet at the end: not at the bottom
		{3, 2, 5, []int{1, 2}},          // the last row shows: at the bottom
		{2, 10, 100, []int{0}},          // a short thumb, at least a row
		{2, 98, 100, []int{1}},          // and at the bottom only at the end
		{10, 0, 100, []int{0}},          // at the top only at the start
		{10, 1, 100, []int{1}},          // scrolled a row: off the top
		{10, 89, 100, []int{8}},         // a row from the end: off the bottom
		{10, 90, 100, []int{9}},         // at the end
		{7, 1, 9, []int{1, 2, 3, 4, 5}}, // a row from either end: off both
	} {
		box := make([]string, tc.room+2)
		for i := range box {
			box[i] = "│x│"
		}
		var got []int
		for k, l := range ts.scrollbar(box, 0, tc.room, tc.first, tc.total)[1 : tc.room+1] {
			if strings.HasSuffix(plain(l), "┃") {
				got = append(got, k)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("scrollbar(room %d, first %d, total %d) thumb on %v, want %v", tc.room, tc.first, tc.total, got, tc.want)
		}
	}
}

func TestListAndDetailThumbsFollowTheirScroll(t *testing.T) {
	insts := make([]aws.Instance, 60)
	for i := range insts {
		insts[i] = inst(fmt.Sprintf("db-%02d", i), "postgres")
	}
	l := drive(t, &awstest.Fake{Pages: [][]aws.Instance{insts}})
	l.settleAll()
	l.resize(80, 24)
	first := listRow(t, l.view(), "db-00")
	if r := thumbRows(t, l.view(), "Instances"); len(r) == 0 || r[0] != first {
		t.Errorf("list at the top: thumb on %v, want it from the first row, %d", r, first)
	}
	l.send(press("G"))
	last := listRow(t, l.view(), "db-59")
	if r := thumbRows(t, l.view(), "Instances"); len(r) == 0 || r[len(r)-1] != last {
		t.Errorf("list at the end: thumb on %v, want it ending on the last row, %d", r, last)
	}

	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: longText(200), Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	start := boxRow(t, d.view(), "SQL detail", "line_1") // the statement's first line, under the chart
	if r := thumbRows(t, d.view(), "SQL detail"); len(r) == 0 || r[0] != start {
		t.Errorf("detail at the top: thumb on %v, want it from the statement's first line, %d", r, start)
	}
	d.send(press("G"))
	end := boxRow(t, d.view(), "SQL detail", "line_200")
	if r := thumbRows(t, d.view(), "SQL detail"); len(r) == 0 || r[len(r)-1] != end {
		t.Errorf("detail at the end: thumb on %v, want it ending on the last line, %d", r, end)
	}
}

// listRow is the line of the first box in v, counted from its top
// border, that ends with text s (inside the border).
func listRow(t *testing.T, v, s string) int {
	t.Helper()
	return boxRow(t, v, "", s)
}

// boxRow is listRow in the first box whose top border holds title.
func boxRow(t *testing.T, v, title, s string) int {
	t.Helper()
	top := -1
	for i, l := range strings.Split(plain(v), "\n") {
		if top < 0 && strings.HasPrefix(l, "╭") && strings.Contains(l, title) {
			top = i
		}
		if top < 0 {
			continue
		}
		// The row ends with s, or has it between spaces.
		if inside := strings.TrimRight(unframe(l), " "); strings.HasSuffix(inside, s) || strings.Contains(l, " "+s+" ") {
			return i - top
		}
	}
	t.Fatalf("no line with %q in the view:\n%s", s, plain(v))
	return 0
}
