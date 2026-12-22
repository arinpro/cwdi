package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/aws"
)

func TestDetailShowsLoadByWait(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	v := d.view()
	// s1: 3 AAS, 2 on CPU and 1 on IO:DataFileRead; the heaviest row, so
	// its bar is full, as in Top SQL.
	l := line(plain(v), "load ")
	for _, want := range []string{strings.Repeat("█", barWidth), "■ CPU 67%", "■ IO:DataFileRead 33%"} {
		if !strings.Contains(l, want) {
			t.Errorf("load row %q lacks %q", l, want)
		}
	}
	// The swatches have the waits' colours in the view.
	colours := d.m.st.waitColours(&d.m.view)
	if raw := rawLine(v, "load "); !strings.Contains(raw, colours["CPU"].Render("■")+" CPU") {
		t.Errorf("load row %q, want CPU's swatch in CPU's colour", raw)
	}
	if !strings.Contains(l, "3.00 AAS") {
		t.Errorf("load row %q lacks the statement's load, 3.00 AAS", l)
	}
	if b := line(plain(v), "SQL detail"); !strings.Contains(b, "1 of 2") || strings.Contains(b, "AAS") {
		t.Errorf("border %q, want only its place, 1 of 2: the load is on the load row", b)
	}
}

func TestDetailLabelsItsRows(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	p := plain(d.view())
	for _, want := range []string{"digest", "load ", "rates", "── statement with values"} {
		if !strings.Contains(p, want) {
			t.Errorf("detail lacks %q:\n%s", want, p)
		}
	}
}

func TestDetailHighlightsTheStatement(t *testing.T) {
	f := fakeDetail()
	long := "SELECT '" + strings.Repeat("x", 120) + "' FROM orders"
	q := f.SQLTexts["q1"]
	q.Text = long
	f.SQLTexts["q1"] = q
	d := openDetail(t, f, func(*Config) {})
	d.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := d.view()
	st := d.m.st
	if !strings.Contains(rawLine(v, "digest"), st.kw.Render("SELECT")) {
		t.Errorf("digest %q, want SELECT highlighted", rawLine(v, "digest"))
	}
	// The string wraps over the box's width: its second piece is still a
	// string, and FROM after it a keyword.
	if !hasPieceStartingWith(v, opening(st.str)+"xxxx") {
		t.Errorf("wrapped string lost its colour:\n%q", v)
	}
	if !strings.Contains(v, st.kw.Render("FROM")) {
		t.Errorf("FROM after the wrapped string isn't a keyword:\n%q", v)
	}
}

// hasPieceStartingWith reports whether a line of v, inside the box's side
// border and padding, starts with prefix.
func hasPieceStartingWith(v, prefix string) bool {
	for l := range strings.SplitSeq(v, "\n") {
		if _, after, ok := strings.Cut(l, "│"); ok && strings.HasPrefix(strings.TrimLeft(stripLeadingSGR(after), " "), prefix) {
			return true
		}
	}
	return false
}

// stripLeadingSGR drops the border's colour reset after │.
func stripLeadingSGR(s string) string { return strings.TrimPrefix(s, "\x1b[m") }

func TestDetailRepaintsForANewTheme(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	_ = d.view() // painted in the dark theme first
	d.send(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	light := newStyles(newTheme(false))
	if !hasPieceStartingWith(d.view(), light.kw.Render("SELECT")) {
		t.Errorf("after a light background, the statement isn't in the light theme's colours:\n%q", d.view())
	}
}

func TestDetailSharesHeaviestFirst(t *testing.T) {
	f := fakeDetail()
	f.TopSQLResult.Rows[0].ByWait = []float64{1, 2} // IO outweighs CPU
	d := openDetail(t, f, func(*Config) {})
	l := line(plain(d.view()), "load ")
	io, cpu := strings.Index(l, "IO:DataFileRead 67%"), strings.Index(l, "CPU 33%")
	if io < 0 || cpu < 0 || io > cpu {
		t.Errorf("load row %q, want IO:DataFileRead 67%% before CPU 33%%", l)
	}
}

func TestDetailBarMatchesTopSQLWhenRowsArriveUnsorted(t *testing.T) {
	f := fakeDetail()
	slices.Reverse(f.TopSQLResult.Rows) // lightest first, as PI may answer
	d := openConfig(t, f, func(*Config) {})
	d.send(press("down")) // s2, 1 AAS of the heaviest 3
	d.send(press("enter"))
	d.settleAll()
	s2 := f.TopSQLResult.Rows[0]
	want := plain(d.m.st.bar(s2, f.TopSQLResult.Waits, 3, d.m.st.waitColours(&d.m.view)))
	if l := line(plain(d.view()), "load "); !strings.Contains(l, want) {
		t.Errorf("load row %q, want Top SQL's bar %q, scaled to the heaviest row", l, want)
	}
}

func TestDetailColoursAWaitWithABackslash(t *testing.T) {
	f := fakeDetail()
	f.TopSQLResult.Waits[0] = `Lock:a\b`
	f.LoadResult.ByWait[0].Wait = `Lock:a\b`
	d := openDetail(t, f, func(*Config) {})
	colours := d.m.st.waitColours(&d.m.view)
	want := d.m.st.styleFor(colours, `Lock:a\b`).Render("■")
	if raw := rawLine(d.view(), "load "); !strings.Contains(raw, want+` Lock:a\\b`) {
		t.Errorf("load row %q, want the wait's own colour, %q", raw, want)
	}
}

func TestDetailSharesShowOtherLast(t *testing.T) {
	for name, tc := range map[string]struct {
		byWait    []float64
		wantOther bool
	}{
		"load outside the listed waits":    {[]float64{2, 0.5}, true},
		"under half a percent is rounding": {[]float64{2, 0.999}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := fakeDetail()
			f.TopSQLResult.Rows[0].ByWait = tc.byWait // of a Total of 3
			d := openDetail(t, f, func(*Config) {})
			l := line(plain(d.view()), "load ")
			other := strings.Index(l, "■ other 17%")
			if tc.wantOther && (other < 0 || other < strings.Index(l, "IO:DataFileRead")) {
				t.Errorf("load row %q, want ■ other 17%% last", l)
			}
			if !tc.wantOther && strings.Contains(l, "other") {
				t.Errorf("load row %q, want no other for a rounding rest", l)
			}
		})
	}
}

func TestDetailKeepsItsPlaceAndColoursWhenTopSQLChanges(t *testing.T) {
	f := fakeDetail()
	d := open(t, f)
	// A refresh is in flight when Enter opens s1; its answer, landing
	// after, has new rows in a new order and no longer names CPU.
	refreshed := someSQL()
	refreshed.Start, refreshed.End = sqlStart, sqlEnd
	refreshed.Waits = []string{"Lock:tuple", "IO:DataFileRead"}
	refreshed.Rows = []aws.SQLRow{
		{ID: "s3", Text: "DELETE FROM t", Total: 9, ByWait: []float64{9, 0}},
		{ID: "s2", Text: "UPDATE stock SET n = n - ?", Total: 1, ByWait: []float64{0, 1}},
		{ID: "s1", Text: "SELECT * FROM orders WHERE id = ?", Total: 3, ByWait: []float64{0, 3}},
	}
	f.TopSQLResult = refreshed
	f.LoadResult.ByWait[0].Wait = "Lock:tuple" // the chart stops naming CPU too
	d.send(press("r"))
	d.send(press("enter"))
	d.settleAll()
	if d.m.screen != screenSQL {
		t.Fatalf("screen = %v, want the SQL detail", d.m.screen)
	}
	v := d.view()
	if crumb := line(plain(v), "instances /"); !strings.Contains(crumb, "SQL 1 of 2") || !strings.Contains(line(plain(v), "SQL detail"), "1 of 2") {
		t.Errorf("breadcrumb %q and the border disagree, or moved with the new rows; want SQL 1 of 2 in both", crumb)
	}
	if raw := rawLine(v, "load "); strings.Contains(raw, d.m.st.other.Render("■")+" CPU") {
		t.Errorf("load row %q: CPU lost its colour when the new rows stopped naming it", raw)
	}
}

func TestDetailHighlightsPastALongRunOfSpaces(t *testing.T) {
	// At 10 cells, wrapping drops the whole run of spaces it breaks at,
	// wider than the stretch searched for the next piece.
	var d detailState
	d.show(aws.SQLText{Text: "SELECT" + strings.Repeat(" ", 100) + "x FROM t"}, 10)
	drawn := make([]string, 0, len(d.lines))
	for k := range d.lines {
		drawn = append(drawn, ts.draw(&d.lines[k]))
	}
	if got := strings.Join(drawn, "\n"); !strings.Contains(got, ts.kw.Render("FROM")) {
		t.Errorf("FROM after a long run of spaces isn't a keyword: %q", got)
	}
}

func TestDetailDividerSaysStatementWithValues(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	p := plain(d.view())
	if !strings.Contains(p, "── statement with values ─") || strings.Contains(p, "example") {
		t.Errorf("detail's divider, want ── statement with values and no example:\n%s", p)
	}
}

func TestCopyKeySaysCopySQL(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "y copy SQL") {
		t.Errorf("key bar %q, want y copy SQL", bar)
	}
}

func TestDetailLoadRowShowsAAS(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	l := line(d.view(), "load ")
	// The number leads, before the bar and the waits' shares.
	if !strings.Contains(l, "load    3.00 AAS █") {
		t.Errorf("load row %q, want it to start with 3.00 AAS before the bar", l)
	}
}

func TestDetailBorderShowsOnlyThePlace(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	if b := line(plain(d.view()), "SQL detail"); !strings.Contains(b, "1 of 2") || strings.Contains(b, "AAS") {
		t.Errorf("border %q, want 1 of 2 alone", b)
	}
}

// ↑↓ scroll is offered only when there's something to scroll.
func TestScrollKeysShowOnlyWhenTheTextOverflows(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	d.resize(120, 30)
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑↓") {
		t.Errorf("key bar %q with a one-line statement, want no ↑↓: nothing scrolls", bar)
	}
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: "SELECT\n" + strings.Repeat("  a,\n", 60) + "  b FROM t", Status: "AVAILABLE"}
	d = openDetail(t, f, func(*Config) {})
	d.resize(120, 30)
	if bar := plain(lastLine(d.view())); !strings.Contains(bar, "↑↓ scroll") {
		t.Errorf("key bar %q with a 62-line statement, want ↑↓ scroll", bar)
	}
	d.resize(120, 200) // now it all fits
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "↑↓") {
		t.Errorf("key bar %q with the statement fitting, want no ↑↓", bar)
	}
}

func TestPageKeysAreInHelpNotTheBar(t *testing.T) {
	f := fakeDetail()
	f.SQLTexts["q1"] = aws.SQLText{Text: "SELECT\n" + strings.Repeat("  a,\n", 60) + "  b FROM t", Status: "AVAILABLE"}
	d := openDetail(t, f, func(*Config) {})
	d.resize(160, 40)
	if bar := plain(lastLine(d.view())); strings.Contains(bar, "pgup") || strings.Contains(bar, "g/G") {
		t.Errorf("key bar %q, want pgup/pgdn and g/G in ? only", bar)
	}
	d.send(press("?"))
	if v := plain(d.view()); !strings.Contains(v, "pgup/pgdn") || !strings.Contains(v, "g/G") {
		t.Errorf("? help lacks pgup/pgdn or g/G:\n%s", v)
	}
}
