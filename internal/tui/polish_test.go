package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// rawLine is the first line of v whose plain text contains s, with its
// colours.
func rawLine(v, s string) string {
	for l := range strings.SplitSeq(v, "\n") {
		if strings.Contains(plain(l), s) {
			return l
		}
	}
	return ""
}

func twoInstances() *awstest.Fake {
	stopped := inst("db-2", "mysql")
	stopped.Status = "stopped"
	return &awstest.Fake{Pages: [][]aws.Instance{{inst("db-1", "postgres"), stopped}}}
}

func TestListSelectedRowIsABar(t *testing.T) {
	d := drive(t, twoInstances())
	d.settleAll()
	reverse := opening(selStyle)
	sel, other := rawLine(d.view(), "db-1"), rawLine(d.view(), "db-2")
	if !strings.Contains(sel, reverse) || !strings.Contains(plain(sel), "› db-1") {
		t.Errorf("selected row %q, want › and the reverse bar", sel)
	}
	if lipgloss.Width(sel) != d.m.width {
		t.Errorf("selected bar is %d wide, want the full %d", lipgloss.Width(sel), d.m.width)
	}
	if strings.Contains(other, reverse) || strings.Contains(plain(other), "›") {
		t.Errorf("unselected row %q has the bar or the marker", other)
	}
}

func TestListColoursStatusAndHeadings(t *testing.T) {
	d := drive(t, twoInstances())
	d.settleAll()
	d.send(press("down")) // db-2 selected: db-1's cells keep their colours
	if l := rawLine(d.view(), "db-1"); !strings.Contains(l, okStyle.Render("available")) {
		t.Errorf("row %q, want available in green", l)
	}
	if l := rawLine(d.view(), "IDENTIFIER"); !strings.Contains(l, opening(tableHeadStyle)+"IDENTIFIER") {
		t.Errorf("headings %q, want bold", l)
	}
	off := inst("db-3", "postgres")
	off.PIEnabled = false
	d = drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("db-1", "postgres"), off}}})
	d.settleAll()
	if l := rawLine(d.view(), "db-3"); !strings.Contains(l, dimStyle.Render("PI off")) {
		t.Errorf("row %q, want PI off dim", l)
	}
}

func TestTabMovesTheHeavyRule(t *testing.T) {
	d := open(t, hourFake())
	sql, load := rawLine(d.view(), "top SQL"), rawLine(d.view(), "load (AAS)")
	if !strings.HasPrefix(plain(sql), "━") || !strings.HasPrefix(plain(load), "─") {
		t.Fatalf("with top SQL focused: rules %q and %q", plain(sql), plain(load))
	}
	d.send(press("tab"))
	sql, load = rawLine(d.view(), "top SQL"), rawLine(d.view(), "load (AAS)")
	if !strings.HasPrefix(plain(sql), "─") || !strings.HasPrefix(plain(load), "━") {
		t.Errorf("after Tab: rules %q and %q, want the heavy one on the chart", plain(sql), plain(load))
	}
}

func TestSQLRowBarOnlyWithFocus(t *testing.T) {
	d := open(t, hourFake())
	reverse := opening(selStyle)
	if l := rawLine(d.view(), "SELECT * FROM orders"); !strings.Contains(l, reverse) || !strings.Contains(plain(l), "›") {
		t.Errorf("focused cursor row %q, want › and the bar", l)
	}
	if l := rawLine(d.view(), "UPDATE stock"); strings.Contains(l, reverse) {
		t.Errorf("another row %q has the bar", l)
	}
	d.send(press("tab"))
	if l := rawLine(d.view(), "SELECT * FROM orders"); strings.Contains(l, reverse) {
		t.Errorf("unfocused cursor row %q still has the bar", l)
	}
}

func TestStatsLabelsSitInTheRuleWhenWide(t *testing.T) {
	d := open(t, hourFake())
	d.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	r := plain(rawLine(d.view(), "top SQL"))
	if !strings.Contains(r, "calls/s") || !strings.Contains(r, "ms/call") || lipgloss.Width(r) != 120 {
		t.Errorf("rule %q (%d wide), want the stats labels in it at 120 columns", r, lipgloss.Width(r))
	}
}

func TestHeaderBarRightAlignsTheRange(t *testing.T) {
	d := drive(t, twoInstances())
	d.settleAll()
	h := strings.Split(d.view(), "\n")[0]
	if p := plain(h); !strings.HasPrefix(p, " cwdi ") || !strings.HasSuffix(p, "window 1h") || lipgloss.Width(h) != d.m.width {
		t.Errorf("header %q (%d wide), want the badge left and the range at the right edge of %d", p, lipgloss.Width(h), d.m.width)
	}
	if !strings.HasPrefix(h, opening(selStyle)) {
		t.Errorf("header %q doesn't start with the reverse badge", h)
	}
}

func TestInstanceHeaderColoursRoleAndStatus(t *testing.T) {
	d := open(t, clusterFake(member("db-w", "c1")))
	d.settleAll()
	h := rawLine(d.view(), "db-w ·")
	if !strings.Contains(h, okStyle.Render("Writer")) || !strings.Contains(h, okStyle.Render("available")) {
		t.Errorf("header %q, want Writer and available in green", h)
	}
}

func TestCuesSurviveWithoutColour(t *testing.T) {
	d := open(t, hourFake())
	v := plain(d.view())
	for _, want := range []string{"━ top SQL", "─ load (AAS)", "› ", "available"} {
		if !strings.Contains(v, want) {
			t.Errorf("without colour the view lacks %q:\n%s", want, v)
		}
	}
}

func TestListFitsAt80x24(t *testing.T) {
	d := drive(t, twoInstances())
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	d.settleAll()
	v := d.view()
	if n := strings.Count(v, "\n") + 1; n > 24 {
		t.Errorf("list is %d lines, over 24", n)
	}
	for _, l := range strings.Split(v, "\n") {
		if w := lipgloss.Width(l); w > 80 {
			t.Errorf("line %d wide: %q", w, plain(l))
		}
	}
}
