package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/arinpro/cwdi/internal/tui/sanitize"
)

func TestHighlightSQL(t *testing.T) {
	s := newStyles(newTheme(true))
	cases := []struct {
		name  string
		lines []string
		want  []string // each must appear in the output, in its style
	}{
		{"one line of every class",
			[]string{`SELECT count(*) FROM t WHERE a = 'x' AND b = 42.5 AND c = ? AND d = $1 -- note`},
			[]string{
				opening(s.kw) + "SELECT", opening(s.fn) + "count", opening(s.kw) + "FROM",
				opening(s.str) + "'x'", opening(s.num) + "42.5", opening(s.num) + "?",
				opening(s.num) + "$1", opening(s.comment) + "-- note",
			}},
		{"keywords in any case", []string{"select 1 from dual"}, []string{opening(s.kw) + "select", opening(s.kw) + "from"}},
		{"a string over two lines stays a string",
			[]string{"SELECT 'abc", "def' FROM x"},
			[]string{opening(s.str) + "'abc", opening(s.str) + "def'", opening(s.kw) + "FROM"}},
		{"a block comment over two lines stays a comment",
			[]string{"/* a", "b */ SELECT"},
			[]string{opening(s.comment) + "/* a", opening(s.comment) + "b */", opening(s.kw) + "SELECT"}},
		{"a line comment ends with its line", []string{"-- c", "SELECT"}, []string{opening(s.kw) + "SELECT"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(s.highlight(tc.lines), "\n")
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("highlight(%q) = %q, want it to contain %q", tc.lines, got, w)
				}
			}
			if plain(got) != strings.Join(tc.lines, "\n") {
				t.Errorf("highlight changed the text: %q", plain(got))
			}
		})
	}
	// Quoted identifiers and words inside strings aren't keywords.
	got := strings.Join(s.highlight([]string{`SELECT "select", 'from' FROM t1`}), "")
	for _, bad := range []string{opening(s.kw) + "select", opening(s.kw) + "from'", opening(s.num) + "1"} {
		if strings.Contains(got, bad) {
			t.Errorf("highlight = %q, want no %q", got, bad)
		}
	}
}

func FuzzHighlight(f *testing.F) {
	for _, seed := range []string{
		"SELECT count(*) FROM t WHERE a = 'x' -- c",
		"/* a\nb */ SELECT \"q\"\"q\" FROM `t` WHERE x = $12 AND y = 1.5e3",
		"'unterminated\nstill string' AND ?",
		"é 'ü' ∑(1)",
		"0ᤥ",           // a combining mark after a number: one cell
		"\u0600" + "1", // a prepended mark before one
	} {
		f.Add(seed)
	}
	s := newStyles(newTheme(true))
	f.Fuzz(func(t *testing.T, text string) {
		lines := strings.Split(text, "\n")
		for k, l := range lines {
			lines[k] = sanitize.String(l)
		}
		out := s.highlight(lines)
		if len(out) != len(lines) {
			t.Fatalf("highlight returned %d lines for %d", len(out), len(lines))
		}
		for k := range lines {
			if plain(out[k]) != lines[k] {
				t.Errorf("line %d: plain(highlight) = %q, want %q", k, plain(out[k]), lines[k])
			}
			if lipgloss.Width(out[k]) != lipgloss.Width(lines[k]) {
				t.Errorf("line %d is %d wide, want %d", k, lipgloss.Width(out[k]), lipgloss.Width(lines[k]))
			}
		}
	})
}

func TestHighlightKeepsTableNamesBeforeParensPlain(t *testing.T) {
	s := newStyles(newTheme(true))
	for _, sql := range []string{
		"INSERT INTO orders (id, n) VALUES (1, count(2))",
		"CREATE TABLE orders (id int)",
		"PREPARE orders (int) AS SELECT 1",
		"FOREIGN KEY (a) REFERENCES orders (id)",
	} {
		got := s.highlight([]string{sql})[0]
		if strings.Contains(got, s.fn.Render("orders")) {
			t.Errorf("highlight(%q) colours the table name as a function: %q", sql, got)
		}
	}
	if got := s.highlight([]string{"INSERT INTO t (a) VALUES (count(2))"})[0]; !strings.Contains(got, s.fn.Render("count")) {
		t.Errorf("a function after the table name lost its colour: %q", got)
	}
}
