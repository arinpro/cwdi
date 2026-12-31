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

// lineOf is the screen row whose text contains s, or -1.
func lineOf(v, s string) int {
	for i, l := range strings.Split(plain(v), "\n") {
		if strings.Contains(l, s) {
			return i
		}
	}
	return -1
}

func click(y int) tea.MouseClickMsg { return tea.MouseClickMsg{X: 10, Y: y, Button: tea.MouseLeft} }

func wheel(b tea.MouseButton) tea.MouseWheelMsg { return tea.MouseWheelMsg{X: 10, Y: 5, Button: b} }

func TestViewTurnsOnMouseReporting(t *testing.T) {
	d := open(t, hourFake())
	if mode := d.m.View().MouseMode; mode != tea.MouseModeCellMotion {
		t.Errorf("MouseMode = %v, want cell motion: clicks and the wheel", mode)
	}
}

func TestMouseWheelMovesTheSelection(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: longText(200), Status: "AVAILABLE"}
	d := open(t, f)
	d.send(wheel(tea.MouseWheelDown))
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") {
		t.Errorf("after the wheel down: cursor %q, want the next statement", l)
	}
	d.send(wheel(tea.MouseWheelUp))
	if l := line(d.view(), "›"); !strings.Contains(l, "orders") {
		t.Errorf("after the wheel up: cursor %q, want the first statement", l)
	}
	d.send(press("enter"))
	d.settleAll()
	d.send(wheel(tea.MouseWheelDown))
	if d.m.detail.scroll != 3 {
		t.Errorf("the wheel in the detail scrolled to %d, want 3 lines", d.m.detail.scroll)
	}
}

func TestClickSelectsThenOpensARow(t *testing.T) {
	d := open(t, fakeDetail())
	y := lineOf(d.view(), "UPDATE stock")
	d.send(click(y))
	if l := line(d.view(), "›"); !strings.Contains(l, "stock") || d.m.screen != screenInstance {
		t.Fatalf("a click on a row: cursor %q, screen %v, want it selected and nothing opened", l, d.m.screen)
	}
	d.send(click(y))
	d.settleAll()
	if d.m.screen != screenSQL || d.m.detail.row.ID != "s2" {
		t.Errorf("a click on the selected row: screen %v, row %q, want its detail", d.m.screen, d.m.detail.row.ID)
	}

	l := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("alpha", "mysql"), inst("beta", "mysql")}}})
	l.settleAll()
	l.send(click(lineOf(l.view(), "beta")))
	if c := line(l.view(), "›"); !strings.Contains(c, "beta") {
		t.Errorf("a click on the list: cursor %q, want beta", c)
	}
}

func TestClickOutsideTheRowsDoesNothing(t *testing.T) {
	d := open(t, fakeDetail())
	v := d.view()
	// The tab rows past their tabs: on a tab a click opens it (T30).
	for _, s := range []string{"STATEMENT", "Database load", "cwdi", "q quit", tabPanelTitle, "Load analysis"} {
		d.send(clickAt(70, lineOf(v, s)))
		if l := line(d.view(), "›"); !strings.Contains(l, "orders") || d.m.screen != screenInstance {
			t.Errorf("a click on %q moved the cursor to %q or left the view (%v)", s, l, d.m.screen)
		}
	}
}

func TestClickBelowTheVisibleRowsDoesNothing(t *testing.T) {
	f := fakeDetail()
	f.TopResult.Rows = nil
	for i := range 30 {
		f.TopResult.Rows = append(f.TopResult.Rows, aws.Row{
			ID: fmt.Sprintf("r%02d", i), Text: fmt.Sprintf("UPDATE t%02d SET x = ?", i), Total: float64(30 - i), BySlice: []float64{float64(30 - i), 0},
		})
	}
	d := open(t, f)
	lines := strings.Split(plain(d.view()), "\n")
	last := -1
	for i, l := range lines {
		if strings.Contains(l, "UPDATE t") {
			last = i
		}
	}
	if last < 0 || strings.Contains(plain(d.view()), "UPDATE t29") {
		t.Fatalf("want more statements than fit at 80×24:\n%s", plain(d.view()))
	}
	// The border under the last row maps to a statement that exists but
	// isn't drawn there.
	d.send(click(last + 1))
	if d.m.view.cursor != 0 || d.m.screen != screenInstance {
		t.Errorf("a click under the rows moved the cursor to %d or left the view (%v)", d.m.view.cursor, d.m.screen)
	}
}

func TestMouseDoesNothingBehindTheHelp(t *testing.T) {
	d := open(t, fakeDetail())
	y := lineOf(d.view(), "UPDATE stock")
	d.send(press("?"))
	d.send(click(y))
	d.send(click(y))
	d.send(wheel(tea.MouseWheelDown))
	if d.m.view.cursor != 0 || d.m.screen != screenInstance || !d.m.showHelp {
		t.Errorf("the mouse acted behind the help: cursor %d, screen %v, help %v", d.m.view.cursor, d.m.screen, d.m.showHelp)
	}
}

func TestClickIgnoresMarkersInStatementText(t *testing.T) {
	f := fakeDetail()
	f.TopResult.Rows = []aws.Row{
		{ID: "a", Text: "SELECT '›' FROM a", Total: 3, BySlice: []float64{3, 0}},
		{ID: "b", Text: "", Total: 2, BySlice: []float64{2, 0}},
		{ID: "c", Text: "SELECT c FROM c", Total: 1, BySlice: []float64{1, 0}},
	}
	d := open(t, f)
	d.send(press("down"))
	d.send(press("down")) // the cursor on c, under a row whose text holds ›
	d.send(click(lineOf(d.view(), "FROM a")))
	if d.m.view.cursor != 0 || d.m.screen != screenInstance {
		t.Errorf("a click on a's row: cursor %d, screen %v, want a selected", d.m.view.cursor, d.m.screen)
	}
	d.send(click(lineOf(d.view(), "STATEMENT")))
	if d.m.view.cursor != 0 {
		t.Errorf("a click on the header moved the cursor to %d", d.m.view.cursor)
	}
}

func TestClickSelectsAListRowWhoseIDIsCut(t *testing.T) {
	long := func(id string) aws.Instance {
		i := inst(id, "aurora-postgresql")
		i.Status, i.Cluster = "inaccessible-encryption-credentials-recoverable", "a-very-long-cluster-identifier-for-this-test"
		return i
	}
	l := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{
		long("prod-aurora-postgres-cluster-reporting-replica-instance-1"), long("prod-aurora-postgres-cluster-reporting-replica-instance-2"),
	}}})
	l.settleAll()
	l.resize(80, 24)
	y := lineOf(l.view(), "…")
	if strings.Contains(plain(l.view()), "prod-aurora-postgres-cluster-reporting-replica-instance-2") || y < 0 {
		t.Fatalf("want the identifiers cut at 80 columns:\n%s", plain(l.view()))
	}
	second := -1
	for i, s := range strings.Split(plain(l.view()), "\n") {
		if strings.Contains(s, "prod-auror") && !strings.Contains(s, "›") {
			second = i
		}
	}
	l.send(click(second))
	if l.m.list.cursor != 1 {
		t.Errorf("a click on the second, cut row: cursor %d, want 1", l.m.list.cursor)
	}
}

func TestClickOnTheSideBordersDoesNothing(t *testing.T) {
	d := open(t, fakeDetail())
	y := lineOf(d.view(), "UPDATE stock")
	for _, x := range []int{0, d.m.width - 1} {
		d.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		if d.m.view.cursor != 0 {
			t.Errorf("a click on the border at x=%d moved the cursor to %d", x, d.m.view.cursor)
		}
	}
}

// A row whose load shows as "<0.01" is labelled by that text, the first
// label not to start with a digit, and still takes a click.
func TestClickSelectsARowUnderAHundredth(t *testing.T) {
	f := fakeDetail()
	rows := slices.Clone(f.TopResult.Rows)
	rows[1].Total, rows[1].BySlice = 0.004, []float64{0.004, 0}
	f.TopResult.Rows = rows
	d := open(t, f)
	y := lineOf(d.view(), "UPDATE stock")
	d.send(click(y))
	if l := line(d.view(), "›"); !strings.Contains(l, "<0.01") || !strings.Contains(l, "stock") {
		t.Errorf("a click on the <0.01 row: cursor %q, want it selected", l)
	}
}
