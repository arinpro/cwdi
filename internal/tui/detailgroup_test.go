package tui

import (
	"math"
	"strings"
	"testing"

	"github.com/arinpro/cwdi/internal/aws"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// detailTop is the SQL detail's lines from the digest to the divider, as
// text inside the box.
func detailTop(t *testing.T, v string) []string {
	t.Helper()
	var out []string
	in := false
	for l := range strings.SplitSeq(plain(v), "\n") {
		switch {
		case strings.HasPrefix(l, "╭") && strings.Contains(l, "SQL detail"):
			in = true
		case in && strings.Contains(l, "── statement with values"):
			return out
		case in:
			out = append(out, strings.TrimRight(unframe(l), " "))
		}
	}
	t.Fatalf("no SQL detail with a divider in the view:\n%s", plain(v))
	return nil
}

// cellUnder is the value right-aligned under heading head: the line
// below it, ending where head ends.
func cellUnder(t *testing.T, v, head string) string {
	t.Helper()
	top := detailTop(t, v)
	for i, l := range top {
		r := []rune(l)
		if k := strings.Index(l, head); k >= 0 && i+1 < len(top) {
			end := len([]rune(l[:k])) + len([]rune(head))
			below := []rune(top[i+1] + strings.Repeat(" ", max(0, end-len(r))))
			return strings.TrimSpace(string(below[max(0, end-9):min(end, len(below))]))
		}
	}
	t.Fatalf("no heading %q in the detail:\n%s", head, strings.Join(top, "\n"))
	return ""
}

// waitLines are the detail's lines that name a wait, in order.
func waitLines(t *testing.T, v string) []string {
	t.Helper()
	var out []string
	for _, l := range detailTop(t, v) {
		if _, after, ok := strings.Cut(l, "■ "); ok {
			out = append(out, "■ "+after)
		}
	}
	return out
}

func TestDetailGroupsLoadWaitsAndRates(t *testing.T) {
	d := openDetail(t, withStats(), func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	v := d.view()
	top := detailTop(t, v)
	// The digest alone, then a blank line, the headings, the load and the
	// bar under LOAD, each wait on its own line, and a blank line.
	if len(top) != 6 {
		t.Fatalf("detail's top block is %d lines, want 6:\n%s", len(top), strings.Join(top, "\n"))
	}
	if !strings.HasPrefix(top[0], "SELECT * FROM orders") || strings.Contains(top[0], "digest") {
		t.Errorf("first line %q, want the digest alone", top[0])
	}
	if top[1] != "" || top[5] != "" {
		t.Errorf("want blank lines around the groups:\n%s", strings.Join(top, "\n"))
	}
	for _, h := range []string{"LOAD", "WAITS", "CALLS/S", "ROWS/S", "MS/CALL"} {
		if !strings.Contains(top[2], h) {
			t.Errorf("headings %q lack %s", top[2], h)
		}
	}
	if raw := rawLine(v, "MS/CALL"); !strings.Contains(raw, opening(d.m.st.head)) {
		t.Errorf("headings %q aren't in the headings' style, as Top SQL's", raw)
	}
	if !strings.HasPrefix(top[3], "3.00 AAS") {
		t.Errorf("line under LOAD %q, want 3.00 AAS", top[3])
	}
	if !strings.HasPrefix(top[4], "█") {
		t.Errorf("line under the load %q, want its bar", top[4])
	}
	for head, want := range map[string]string{"CALLS/S": "12.50", "ROWS/S": "40.00", "MS/CALL": "0.75"} {
		if got := cellUnder(t, v, head); got != want {
			t.Errorf("under %s: %q, want %q", head, got, want)
		}
	}
	w := waitLines(t, v)
	if len(w) != 2 || !strings.Contains(w[0], "CPU") || !strings.HasSuffix(w[0][:strings.Index(w[0], "%")+1], "67%") ||
		!strings.Contains(w[1], "IO:DataFileRead") || !strings.HasSuffix(w[1], "33%") {
		t.Errorf("waits %q, want ■ CPU 67%% then ■ IO:DataFileRead 33%%, one a line", w)
	}
	// The percentages line up.
	if len(w) == 2 && strings.Index(w[0], "%") != strings.Index(w[1], "%") {
		t.Errorf("waits %q, want their percentages aligned", w)
	}
}

func TestSplitBarFillsItsWidth(t *testing.T) {
	cpu, io := ts.waits[0], ts.waits[1]
	colours := map[string]lipgloss.Style{"CPU": cpu, "IO": io, "other": ts.other}
	// 2 of 3 is 106.7 of 160 eighths: 13 cells of CPU, then 3 eighths of
	// CPU on IO, then 6 cells of IO.
	got := ts.splitBar([]share{{"CPU", 2}, {"IO", 1}}, colours, 20)
	if p := plain(got); p != strings.Repeat("█", 13)+"▍"+strings.Repeat("█", 6) {
		t.Errorf("split bar %q, want 13 █, ▍, 6 █", p)
	}
	split := lipgloss.NewStyle().Foreground(cpu.GetForeground()).Background(io.GetForeground()).Render("▍")
	if !strings.Contains(got, split) {
		t.Errorf("split bar %q, want the boundary cell in CPU's colour on IO's", got)
	}
	for _, tc := range []struct {
		name   string
		shares []share
		width  int
	}{
		{"one wait", []share{{"CPU", 0.004}}, 14},
		{"three uneven waits", []share{{"CPU", 5}, {"IO", 3}, {"other", 0.01}}, 20},
		{"a tiny load", []share{{"CPU", 0.001}, {"IO", 0.003}}, 20},
	} {
		if w := lipgloss.Width(ts.splitBar(tc.shares, colours, tc.width)); w != tc.width {
			t.Errorf("%s: split bar is %d cells, want %d: it always fills its width", tc.name, w, tc.width)
		}
	}
}

func TestDetailBarIsWideOrNarrowWithTheScreen(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	for _, tc := range []struct{ width, height, cells int }{{120, 40, 20}, {80, 24, 14}} {
		d.send(tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		bar := detailTop(t, d.view())[4]
		bar, _, _ = strings.Cut(bar, " ")
		if n := len([]rune(bar)); n != tc.cells {
			t.Errorf("at %d columns the bar %q is %d cells, want %d", tc.width, bar, n, tc.cells)
		}
	}
}

func TestDetailAt80UsesShortWaitNames(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	w := waitLines(t, d.view())
	if len(w) != 2 || !strings.HasPrefix(w[1], "■ DataFileRead ") {
		t.Errorf("waits at 80 columns %q, want ■ DataFileRead, without its class", w)
	}
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	if w := waitLines(t, d.view()); len(w) != 2 || !strings.HasPrefix(w[1], "■ IO:DataFileRead ") {
		t.Errorf("waits at 120 columns %q, want the full name ■ IO:DataFileRead", w)
	}
}

func TestDetailFoldsWaitsPastThreeIntoOther(t *testing.T) {
	f := fakeDetail()
	f.TopSQLResult.Waits = []string{"CPU", "IO:DataFileRead", "Lock:tuple", "LWLock:WALWrite", "IO:WalSync"}
	f.TopSQLResult.Rows[0].Total = 10
	f.TopSQLResult.Rows[0].ByWait = []float64{1, 4, 2, 2, 1}
	d := openDetail(t, f, func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	w := waitLines(t, d.view())
	want := []string{"IO:DataFileRead", "Lock:tuple", "LWLock:WALWrite", "other"}
	if len(w) != len(want) {
		t.Fatalf("waits %q, want the 3 heaviest and other", w)
	}
	for k, name := range want {
		if !strings.HasPrefix(w[k], "■ "+name+" ") {
			t.Errorf("wait %d is %q, want %s", k, w[k], name)
		}
	}
	if !strings.HasSuffix(w[3], "20%") {
		t.Errorf("other %q, want 20%%: CPU and IO:WalSync folded in", w[3])
	}
}

// Loads are AWS's numbers: a share that isn't finite mustn't crash the
// detail or bend its bar.
func TestSplitBarSurvivesValuesThatArentFinite(t *testing.T) {
	colours := map[string]lipgloss.Style{"CPU": ts.waits[0], "IO": ts.waits[1], "other": ts.other}
	cpu, io := ts.waits[0].Render("█"), ts.waits[1].Render("█")
	for _, tc := range []struct {
		shares []share
		want   string
	}{
		{[]share{{"CPU", 1.7e308}, {"IO", 1.7e308}}, strings.Repeat(cpu, 10) + strings.Repeat(io, 10)}, // half each, though they sum past float64
		{[]share{{"CPU", math.Inf(1)}, {"IO", 1}}, strings.Repeat(io, 20)},                             // the finite share alone
		{[]share{{"CPU", math.NaN()}, {"IO", 1}}, strings.Repeat(io, 20)},
		{[]share{{"CPU", math.NaN()}}, ts.dim.Render("·")}, // nothing finite: no load
	} {
		if got := ts.splitBar(tc.shares, colours, 20); got != tc.want {
			t.Errorf("split bar of %v is %q, want %q", tc.shares, plain(got), plain(tc.want))
		}
	}
}

// A MySQL wait name has no class to drop; a long one is cut so the
// rates still show at 80 columns (B12).
func TestDetailKeepsTheRatesWithLongWaitNames(t *testing.T) {
	f := withStats()
	f.TopSQLResult.Waits = []string{"synch/sxlock/innodb/hash_table_locks", "AWaitNameWithNoClassToDropThatRunsOnAndOnPastWhereTheRatesBegin"}
	d := openDetail(t, f, func(*Config) {})
	for _, size := range [][2]int{{80, 24}, {110, 30}, {130, 40}, {160, 45}} {
		d.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		v := d.view()
		for head, want := range map[string]string{"CALLS/S": "12.50", "ROWS/S": "40.00", "MS/CALL": "0.75"} {
			if got := cellUnder(t, v, head); got != want {
				t.Errorf("at %d columns, under %s: %q, want %q:\n%s", size[0], head, got, want, strings.Join(detailTop(t, v), "\n"))
			}
		}
	}
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	if w := waitLines(t, d.view()); len(w) != 2 || !strings.HasPrefix(w[0], "■ hash_table_locks ") || !strings.Contains(w[1], "…") {
		t.Errorf("waits at 80 columns %q, want the name's last part, hash_table_locks, and the long name cut", w)
	}
	d.send(tea.WindowSizeMsg{Width: 110, Height: 30})
	if w := waitLines(t, d.view()); len(w) != 2 || !strings.Contains(w[1], "…") {
		t.Errorf("waits at 110 columns %q, want the long name cut so the rates fit", w)
	}
}

func TestWaitName(t *testing.T) {
	for _, tc := range []struct {
		wait   string
		narrow bool
		want   string
	}{
		{"IO:WalSync", false, "IO:WalSync"},
		{"IO:WalSync", true, "WalSync"},
		{"synch/sxlock/innodb/hash_table_locks", true, "hash_table_locks"},
		{"CPU", true, "CPU"},
		{"IO:", true, "IO:"}, // nothing after the class: the whole name
	} {
		if got := waitName(tc.wait, tc.narrow); got != tc.want {
			t.Errorf("waitName(%q, %v) = %q, want %q", tc.wait, tc.narrow, got, tc.want)
		}
	}
}

// A load AWS reports as infinite shows no NaN or Inf in the detail.
func TestDetailShowsNoNaNForALoadThatIsntFinite(t *testing.T) {
	for _, row := range []aws.SQLRow{
		{ID: "s1", Text: "SELECT 1", Total: math.Inf(1), ByWait: []float64{1, 1}},
		{ID: "s1", Text: "SELECT 1", Total: 3, ByWait: []float64{math.Inf(1), 1}},
		{ID: "s1", Text: "SELECT 1", Total: math.NaN(), ByWait: []float64{1, 1}},
	} {
		f := fakeDetail()
		f.TopSQLResult.Rows[0] = row
		d := openDetail(t, f, func(*Config) {})
		top := strings.Join(detailTop(t, d.view()), "\n")
		if strings.Contains(top, "NaN") || strings.Contains(top, "Inf") {
			t.Errorf("detail of a load of %v by %v shows NaN or Inf:\n%s", row.Total, row.ByWait, top)
		}
	}
}
