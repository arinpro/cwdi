package tui

import (
	"strings"
	"testing"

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
