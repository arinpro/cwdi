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
	reverse := opening(ts.sel)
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
	if l := rawLine(d.view(), "db-1"); !strings.Contains(l, opening(ts.ok)+"available") {
		t.Errorf("row %q, want available in green", l)
	}
	if l := rawLine(d.view(), "IDENTIFIER"); !strings.Contains(l, opening(ts.head)+"IDENTIFIER") {
		t.Errorf("headings %q, want bold", l)
	}
	off := inst("db-3", "postgres")
	off.PIEnabled = false
	d = drive(t, &awstest.Fake{Pages: [][]aws.Instance{{inst("db-1", "postgres"), off}}})
	d.settleAll()
	if l := rawLine(d.view(), "db-3"); !strings.Contains(l, ts.dim.Render("PI off")) {
		t.Errorf("row %q, want PI off dim", l)
	}
}

func TestTabMovesTheAccentBorder(t *testing.T) {
	d := open(t, hourFake())
	sql, load := rawLine(d.view(), "Top SQL"), rawLine(d.view(), "Database load")
	if !strings.HasPrefix(sql, opening(ts.edgeOn)) || !strings.HasPrefix(load, opening(ts.edge)) {
		t.Fatalf("with top SQL focused: borders %q and %q", sql, load)
	}
	d.send(press("tab"))
	sql, load = rawLine(d.view(), "Top SQL"), rawLine(d.view(), "Database load")
	if !strings.HasPrefix(sql, opening(ts.edge)) || !strings.HasPrefix(load, opening(ts.edgeOn)) {
		t.Errorf("after Tab: borders %q and %q, want the accent on the chart", sql, load)
	}
}

func TestSQLRowBarOnlyWithFocus(t *testing.T) {
	d := open(t, hourFake())
	sel := opening(ts.sel)
	l := rawLine(d.view(), "SELECT * FROM orders")
	if !strings.Contains(l, sel) || !strings.Contains(plain(l), "›") {
		t.Errorf("focused cursor row %q, want › and the bar", l)
	}
	if lipgloss.Width(l) != d.m.width {
		t.Errorf("cursor row is %d wide, want the full %d", lipgloss.Width(l), d.m.width)
	}
	// The selection runs behind the wait bar too: it's opened again
	// after the bar's colours, and the row ends inside it.
	if _, after, _ := strings.Cut(l, sel); !strings.Contains(after, "█") || strings.Count(l, sel) < 3 {
		t.Errorf("cursor row %q, want the selection behind the wait bar", l)
	}
	if l := rawLine(d.view(), "UPDATE stock"); strings.Contains(l, sel) {
		t.Errorf("another row %q has the bar", l)
	}
	d.send(press("tab"))
	if l := rawLine(d.view(), "SELECT * FROM orders"); strings.Contains(l, sel) {
		t.Errorf("unfocused cursor row %q still has the bar", l)
	}
}

func TestStatsHeadersWhenWide(t *testing.T) {
	d := open(t, hourFake())
	d.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	h := rawLine(d.view(), "STATEMENT")
	if p := plain(h); !strings.Contains(p, "CALLS/S") || !strings.Contains(p, "MS/CALL") || lipgloss.Width(h) != 120 {
		t.Errorf("headings %q (%d wide), want the stats headings at 120 columns", p, lipgloss.Width(h))
	}
	if !strings.Contains(h, opening(ts.head)) {
		t.Errorf("headings %q, want them bold", h)
	}
}

func TestHeaderBarRightAlignsTheRange(t *testing.T) {
	d := drive(t, twoInstances())
	d.settleAll()
	h := strings.Split(d.view(), "\n")[0]
	if p := plain(h); !strings.HasPrefix(p, " cwdi ") || !strings.HasSuffix(strings.TrimRight(p, " "), "last 1h") || lipgloss.Width(h) != d.m.width {
		t.Errorf("header %q (%d wide), want the badge left and the range at the right edge of %d", p, lipgloss.Width(h), d.m.width)
	}
	if !strings.HasPrefix(h, opening(ts.pill)) {
		t.Errorf("header %q doesn't start with the badge", h)
	}
}

func TestInstanceHeaderColoursRoleAndStatus(t *testing.T) {
	d := open(t, clusterFake(member("db-w", "c1")))
	d.settleAll()
	h := rawLine(d.view(), "db-w ·")
	if !strings.Contains(h, ts.accent.Render("db-w")) {
		t.Errorf("header %q, want the identifier in the accent", h)
	}
	if !strings.Contains(h, ts.ok.Render("Writer")) || !strings.Contains(h, ts.ok.Render("available")) {
		t.Errorf("header %q, want Writer and available in green", h)
	}
}

func TestCuesSurviveWithoutColour(t *testing.T) {
	d := open(t, hourFake())
	v := plain(d.view())
	for _, want := range []string{"╭─  Top SQL  ─", "╭─ Database load", "› ", "available"} {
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

func TestWideGapGivesWayBeforeAnyColumnIsCut(t *testing.T) {
	aurora := inst("aur1-w", "aurora-postgresql")
	aurora.Class, aurora.Cluster = "db.t4g.medium", "aur1"
	off := inst("stopped1", "postgres")
	off.Status, off.PIEnabled = "stopped", false
	d := drive(t, &awstest.Fake{Pages: [][]aws.Instance{{aurora, inst("pi7", "postgres"), off}}})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	d.settleAll()
	v := plain(d.view())
	if strings.Contains(v, "…") || !strings.Contains(v, "CLUSTER") || strings.Count(v, "available") != 2 {
		t.Errorf("at 80 columns a column was cut that fits with single gaps:\n%s", v)
	}
	d.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	if !strings.Contains(plain(line(d.view(), "IDENTIFIER")), "IDENTIFIER  ENGINE") {
		t.Errorf("at 120 columns the gap isn't 2:\n%s", d.view())
	}
}

func TestFooterUsesTheThemesColours(t *testing.T) {
	d := open(t, hourFake())
	for _, v := range []string{d.view(), func() string { d.send(press("?")); return d.view() }()} {
		foot := rawLine(v, "quit")
		if !strings.Contains(foot, opening(ts.dim)+"quit") {
			t.Errorf("key bar %q, want its actions in the theme's muted colour", foot)
		}
	}
}

func TestListStatesAreDim(t *testing.T) {
	tests := []struct {
		name, text string
		fake       *awstest.Fake
		cancel     bool
	}{
		{"loading", "loading instances…", &awstest.Fake{Block: make(chan struct{})}, false},
		{"cancelled", "listing cancelled", &awstest.Fake{Block: make(chan struct{})}, true},
		{"empty", "no RDS/Aurora instances", &awstest.Fake{}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.fake.Block != nil {
				defer close(tc.fake.Block)
			}
			d := drive(t, tc.fake)
			if tc.cancel {
				d.send(press("esc"))
			}
			if tc.fake.Block == nil {
				d.settleAll()
			}
			if l := rawLine(d.view(), tc.text); !strings.Contains(l, opening(ts.dim)+tc.text) {
				t.Errorf("%s line %q, want it dim", tc.name, l)
			}
		})
	}
}

func TestPickerAndDetailAreBoxed(t *testing.T) {
	d := open(t, hourFake())
	d.send(press("c"))
	if l := rawLine(d.view(), "custom range"); !strings.HasPrefix(plain(l), "╭─ custom range") || !strings.HasPrefix(l, opening(ts.edgeOn)) {
		t.Errorf("picker title %q, want a box with the accent", l)
	}
	d.send(press("esc"))
	d.send(press("enter"))
	d.settleAll()
	if l := rawLine(d.view(), "SQL detail"); !strings.HasPrefix(plain(l), "╭─ SQL detail") || !strings.HasPrefix(l, opening(ts.edgeOn)) {
		t.Errorf("detail title %q, want a box with the accent", l)
	}
}
