package tui

import (
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
)

// sqlClass is what a stretch of SQL is, for its colour.
type sqlClass uint8

const (
	sqlPlain sqlClass = iota
	sqlKeyword
	sqlFunction
	sqlString
	sqlNumber // numbers and placeholders (?, $1)
	sqlComment
)

// sqlToken is a stretch of a line, [start, end) in bytes, of one class.
// Plain stretches have none: they're what lies between tokens.
type sqlToken struct {
	start, end int
	class      sqlClass
}

// lexState is what a line starts inside: code, or a string, quoted
// identifier or block comment carried over from the line before.
type lexState uint8

const (
	inCode lexState = iota
	inString
	inIdent
	inComment
)

// sqlLexer splits SQL into tokens a line at a time, carrying strings and
// block comments over line breaks. It's a highlighter, not a parser:
// anything it doesn't know is plain, and it never changes the text.
type sqlLexer struct{ state lexState }

// scan returns line's coloured tokens, in order.
func (lx *sqlLexer) scan(line string) []sqlToken {
	var toks []sqlToken
	add := func(start, end int, c sqlClass) {
		if end <= start || c == sqlPlain {
			return
		}
		if n := len(toks); n > 0 && toks[n-1].class == c && toks[n-1].end == start {
			toks[n-1].end = end
			return
		}
		toks = append(toks, sqlToken{start, end, c})
	}
	i := 0
	// closeAt ends a carried-over string, identifier or comment: the
	// stretch up to and including its closer, or the rest of the line.
	closeAt := func(closer string, c sqlClass) {
		j := strings.Index(line[i:], closer)
		if j < 0 {
			add(i, len(line), c)
			i = len(line)
			return
		}
		add(i, i+j+len(closer), c)
		i += j + len(closer)
		lx.state = inCode
	}
	for i < len(line) {
		switch lx.state {
		case inString:
			closeAt("'", sqlString)
			continue
		case inIdent:
			closeAt(`"`, sqlPlain)
			continue
		case inComment:
			closeAt("*/", sqlComment)
			continue
		case inCode: // read on below
		}
		c := line[i]
		switch {
		case strings.HasPrefix(line[i:], "--"):
			add(i, len(line), sqlComment)
			i = len(line)
		case strings.HasPrefix(line[i:], "/*"):
			add(i, i+2, sqlComment)
			i += 2
			lx.state = inComment
		case c == '\'':
			add(i, i+1, sqlString)
			i++
			lx.state = inString
		case c == '"':
			add(i, i+1, sqlPlain)
			i++
			lx.state = inIdent
		case c == '`':
			j := strings.IndexByte(line[i+1:], '`')
			end := len(line)
			if j >= 0 {
				end = i + 1 + j + 1
			}
			add(i, end, sqlPlain)
			i = end
		case c == '?':
			add(i, i+1, sqlNumber)
			i++
		case c == '$' && i+1 < len(line) && isDigit(line[i+1]):
			j := i + 1
			for j < len(line) && isDigit(line[j]) {
				j++
			}
			add(i, j, sqlNumber)
			i = j
		case isDigit(c):
			j := i
			for j < len(line) && (isDigit(line[j]) || line[j] == '.') {
				j++
			}
			add(i, j, sqlNumber)
			i = j
		case isWordStart(c):
			j := i
			for j < len(line) && isWord(line[j]) {
				j++
			}
			add(i, j, wordClass(line, i, j))
			i = j
		default:
			add(i, i+1, sqlPlain)
			i++
		}
	}
	return toks
}

// wordClass is a word's class: a keyword, a function name when "(" comes
// next, or plain.
func wordClass(line string, start, end int) sqlClass {
	if sqlKeywords[strings.ToUpper(line[start:end])] {
		return sqlKeyword
	}
	if strings.HasPrefix(strings.TrimLeft(line[end:], " "), "(") {
		return sqlFunction
	}
	return sqlPlain
}

func isDigit(c byte) bool     { return c >= '0' && c <= '9' }
func isWordStart(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isWord(c byte) bool      { return isWordStart(c) || isDigit(c) || c == '$' }

// sqlKeywords are the words highlighted as keywords, in upper case: the
// common ones across PostgreSQL and MySQL, not every reserved word.
var sqlKeywords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		SELECT FROM WHERE AND OR NOT IN IS NULL AS ON JOIN LEFT RIGHT INNER
		OUTER FULL CROSS USING GROUP BY ORDER HAVING LIMIT OFFSET UNION ALL
		DISTINCT INSERT INTO VALUES UPDATE SET DELETE RETURNING WITH CASE
		WHEN THEN ELSE END EXISTS BETWEEN LIKE ILIKE ASC DESC CREATE ALTER
		DROP TABLE INDEX VIEW BEGIN COMMIT ROLLBACK FOR LOCK SHARE NOWAIT
		SKIP LOCKED TRUE FALSE INTERVAL CAST DEFAULT CONFLICT DO NOTHING
		EXPLAIN ANALYZE VACUUM SHOW REPLACE DUPLICATE KEY PRIMARY FOREIGN
		REFERENCES CALL`) {
		m[w] = true
	}
	return m
}()

// paint draws line[from:to] with the colours of toks, line's tokens. It
// starts at the first token reaching past from, so a piece of a long
// line costs its own tokens, not the line's.
func (s styles) paint(line string, toks []sqlToken, from, to int) string {
	var b strings.Builder
	at := from
	for _, t := range toks[sort.Search(len(toks), func(i int) bool { return toks[i].end > from }):] {
		if t.start >= to {
			break
		}
		start, end := max(t.start, from), min(t.end, to)
		b.WriteString(line[at:start])
		st, _ := s.sqlStyle(t.class)
		b.WriteString(st.Render(line[start:end]))
		at = end
	}
	b.WriteString(line[at:to])
	return b.String()
}

// sqlStyle is class's style; plain text has none.
func (s styles) sqlStyle(c sqlClass) (lipgloss.Style, bool) {
	switch c {
	case sqlKeyword:
		return s.kw, true
	case sqlFunction:
		return s.fn, true
	case sqlString:
		return s.str, true
	case sqlNumber:
		return s.num, true
	case sqlComment:
		return s.comment, true
	case sqlPlain:
	}
	return lipgloss.Style{}, false
}

// highlight colours SQL's lines, a string or block comment carried over
// from one line to the next. The text and its widths don't change.
func (s styles) highlight(lines []string) []string {
	var lx sqlLexer
	out := make([]string, len(lines))
	for k, l := range lines {
		out[k] = s.paint(l, lx.scan(l), 0, len(l))
	}
	return out
}
