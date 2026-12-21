package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/arinpro/cwdi/internal/aws"
	"github.com/arinpro/cwdi/internal/aws/awstest"
)

// sortFake has three statements whose order differs by each column; the
// second's latency is unknown, as an engine may leave it (B11).
func sortFake() *awstest.Fake {
	f := fakeDetail()
	known := func(v float64) aws.Stat { return aws.Stat{Value: v, Known: true} }
	f.TopSQLResult.Rows = []aws.SQLRow{
		{ID: "s1", Text: "SELECT a FROM alpha", Total: 3, ByWait: []float64{3, 0}, Calls: known(1), Rows: known(30), LatencyMS: known(9)},
		{ID: "s2", Text: "SELECT b FROM beta", Total: 2, ByWait: []float64{2, 0}, Calls: known(5), Rows: known(10), LatencyMS: aws.Stat{}},
		{ID: "s3", Text: "SELECT c FROM gamma", Total: 1, ByWait: []float64{1, 0}, Calls: known(3), Rows: known(20), LatencyMS: known(2)},
	}
	f.Examples["s3"] = "q1"
	return f
}

// order is the tables of the Top SQL rows as drawn, top to bottom.
func order(v string) string {
	var out []string
	for _, l := range strings.Split(plain(v), "\n") {
		for _, name := range []string{"alpha", "beta", "gamma"} {
			if strings.Contains(l, "FROM "+name) {
				out = append(out, name)
			}
		}
	}
	return strings.Join(out, " ")
}

func TestSortCyclesColumnsAndReverses(t *testing.T) {
	d := open(t, sortFake())
	d.resize(120, 40)
	steps := []struct {
		key, want, head string
	}{
		{"", "alpha beta gamma", "LOAD▼"},
		{"s", "beta gamma alpha", "CALLS/S▼"},
		{"s", "alpha gamma beta", "ROWS/S▼"},
		{"s", "alpha gamma beta", "MS/CALL▼"},
		{"S", "gamma alpha beta", "MS/CALL▲"}, // unknown stays last
		{"s", "alpha beta gamma", "LOAD▼"},    // back to load, heaviest first again
		{"S", "gamma beta alpha", "LOAD▲"},
	}
	for _, s := range steps {
		if s.key != "" {
			d.send(press(s.key))
		}
		v := d.view()
		if got := order(v); got != s.want {
			t.Errorf("after %q: order %q, want %q", s.key, got, s.want)
		}
		if h := line(plain(v), "STATEMENT"); !strings.Contains(h, s.head) {
			t.Errorf("after %q: header %q, want %s", s.key, h, s.head)
		}
	}
}

func TestSortByHiddenColumnSaysSoInTitle(t *testing.T) {
	d := open(t, sortFake())
	d.resize(80, 24)
	d.send(press("s"))
	if title := line(plain(d.view()), "Top SQL"); !strings.Contains(title, "by calls/s") {
		t.Errorf("title %q, want the hidden column it sorts by", title)
	}
	if got := order(d.view()); got != "beta gamma alpha" {
		t.Errorf("order %q at 80 columns, want sorted by calls/s", got)
	}
}

func TestDetailNumbersFollowTheSortedOrder(t *testing.T) {
	d := open(t, sortFake())
	d.send(press("s")) // by calls/s: beta, gamma, alpha
	d.send(press("down"))
	d.send(press("enter"))
	d.settleAll()
	if d.m.screen != screenSQL || d.m.detail.row.ID != "s3" {
		t.Fatalf("enter on the second row opened %q, want s3 (gamma)", d.m.detail.row.ID)
	}
	if c := line(plain(d.view()), "instances"); !strings.Contains(c, "SQL 2 of 3") {
		t.Errorf("breadcrumb %q, want SQL 2 of 3", c)
	}
	if d.m.detail.top != 3 {
		t.Errorf("detail's bar scale %v, want the heaviest load (3), whatever the sort", d.m.detail.top)
	}
}

func TestFilterNarrowsTopSQL(t *testing.T) {
	d := open(t, sortFake())
	d.send(press("G")) // the cursor on gamma, which the filter drops
	d.send(press("/"))
	d.typeText("ETA") // case doesn't matter: beta
	v := plain(d.view())
	if got := order(v); got != "beta" {
		t.Errorf("filtered order %q, want beta only", got)
	}
	if title := line(v, "Top SQL"); !strings.Contains(title, "/ ETA") || !strings.Contains(title, "1 of 3") {
		t.Errorf("title %q, want the filter and 1 of 3", title)
	}
	if l := line(v, "›"); !strings.Contains(l, "beta") {
		t.Errorf("cursor %q, want it on the one row left", l)
	}
	d.send(press("enter")) // keeps the filter; the next Enter opens the row
	d.send(press("enter"))
	d.settleAll()
	if d.m.screen != screenSQL || d.m.detail.row.ID != "s2" || d.m.detail.n != 1 {
		t.Errorf("Enter opened %q (%d of %d), want s2, 1 of 1", d.m.detail.row.ID, d.m.detail.k, d.m.detail.n)
	}
}

func TestEscClearsTheFilterBeforeLeaving(t *testing.T) {
	d := open(t, sortFake())
	d.resize(120, 40)
	d.send(press("/"))
	d.typeText("alpha")
	d.send(press("enter"))
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc clear filter") {
		t.Errorf("key bar %q, want esc clear filter while one is kept", bar)
	}
	d.send(press("esc"))
	if d.m.screen != screenInstance || order(d.view()) != "alpha beta gamma" {
		t.Fatalf("first Esc: screen %v, order %q, want the view with every row", d.m.screen, order(d.view()))
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "esc back") {
		t.Errorf("key bar %q, want esc back again", bar)
	}
	d.send(press("esc"))
	if d.m.screen != screenList {
		t.Errorf("second Esc: screen %v, want the list", d.m.screen)
	}
	d.send(press("enter"))
	d.settleAll()
	if d.m.view.filter != "" {
		t.Errorf("a new view kept the filter %q", d.m.view.filter)
	}
}

func TestViewFilterTakesEveryKey(t *testing.T) {
	fk := sortFake()
	d := open(t, fk)
	loads := fk.Calls("Load")
	d.send(press("/"))
	d.typeText("qt?rsz")
	d.settleAll()
	if d.quit || d.m.showHelp || d.m.utc || d.m.view.picker != nil || fk.Calls("Load") != loads || d.m.view.sortBy != sortLoad {
		t.Errorf("a key acted through the filter: quit %v, help %v, utc %v, picker %v, loads %d→%d, sort %v",
			d.quit, d.m.showHelp, d.m.utc, d.m.view.picker != nil, loads, fk.Calls("Load"), d.m.view.sortBy)
	}
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "enter keep") || !strings.Contains(bar, "esc clear") || strings.Contains(bar, "t range") {
		t.Errorf("key bar while typing %q, want the filter's keys only", bar)
	}
	if d.m.view.filter != "qt?rsz" {
		t.Errorf("filter %q, want every key typed", d.m.view.filter)
	}
	d.send(press("ctrl+c"))
	if !d.quit {
		t.Error("Ctrl-C while filtering didn't quit")
	}
}

func TestANewViewStartsUnfilteredAndByLoad(t *testing.T) {
	d := open(t, sortFake())
	d.send(press("esc"))
	d.settleAll()
	// Left behind by a view however it was left: a new one must not keep them.
	d.m.view.filter, d.m.view.sortBy, d.m.view.sortUp = "alpha", sortCalls, true
	d.send(press("enter"))
	d.settleAll()
	if v := d.m.view; v.filter != "" || v.sortBy != sortLoad || v.sortUp {
		t.Errorf("new view: filter %q, sort %v up %v, want none, load, down", v.filter, v.sortBy, v.sortUp)
	}
}

func TestBarsKeepTheirScaleWhenSorted(t *testing.T) {
	d := open(t, sortFake())
	d.resize(120, 40)
	full := strings.Count(line(d.view(), "FROM gamma"), "█")
	d.send(press("s")) // beta, the busiest by calls, leads
	if got := strings.Count(line(d.view(), "FROM gamma"), "█"); got != full {
		t.Errorf("gamma's bar is %d cells after sorting, want %d: the heaviest load stays the scale", got, full)
	}
}

func TestPasteTypesIntoTheViewFilter(t *testing.T) {
	d := open(t, sortFake())
	d.send(press("/"))
	d.send(tea.PasteMsg{Content: "gam\nma"})
	if d.m.view.filter != "gam ma" && d.m.view.filter != "gamma" {
		t.Fatalf("filter %q after a paste, want the pasted text on one line", d.m.view.filter)
	}
	d.send(press("esc"))
	d.send(tea.PasteMsg{Content: "x"})
	if d.m.view.filter != "" {
		t.Errorf("a paste with no filter open typed %q", d.m.view.filter)
	}
}
