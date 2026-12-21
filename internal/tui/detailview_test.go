package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	if !strings.Contains(v, "3.00 AAS · 1 of 2") {
		t.Errorf("detail lacks its load and place in the border:\n%s", plain(v))
	}
}

func TestDetailLabelsItsRows(t *testing.T) {
	d := openDetail(t, fakeDetail(), func(*Config) {})
	p := plain(d.view())
	for _, want := range []string{"digest", "load ", "rates", "example · heaviest in the window, literals included"} {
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
