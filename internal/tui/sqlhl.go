package tui

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/tui/sanitize"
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
	// int32 halves a token's size: a 5 MB statement has a million.
	// Statements are far under 2 GB (AWS caps them in kilobytes to
	// megabytes).
	start, end int32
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
type sqlLexer struct {
	state lexState
	// named says the last word was one that a name follows (INTO, TABLE
	// …): the next word is a table or such, not a function, even
	// before "(".
	named bool
}

// scan returns line's coloured tokens, in order. A token covers whole
// grapheme clusters: a colour code inside one, between a digit and its
// combining mark say, would split one cell into two.
func (lx *sqlLexer) scan(line string) []sqlToken {
	if len(line) > math.MaxInt32 {
		return nil // past int32 offsets; AWS's statements are far smaller
	}
	var toks []sqlToken
	edge := clusterEdges(line)
	add := func(start, end int, c sqlClass) {
		if c == sqlPlain {
			return
		}
		if edge != nil {
			for !edge[start] {
				start--
			}
			for !edge[end] {
				end++
			}
		}
		if n := len(toks); n > 0 {
			start = max(start, int(toks[n-1].end)) // widened, the last may reach here
		}
		if end <= start {
			return
		}
		if n := len(toks); n > 0 && toks[n-1].class == c && int(toks[n-1].end) == start {
			toks[n-1].end = offset(end)
			return
		}
		toks = append(toks, sqlToken{offset(start), offset(end), c})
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
		case c == '"': // a quoted identifier: plain, whatever it holds
			i++
			lx.state = inIdent
		case c == '`': // MySQL's quoted identifier, on one line
			if j := strings.IndexByte(line[i+1:], '`'); j >= 0 {
				i += 1 + j + 1
			} else {
				i = len(line)
			}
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
			c := wordClass(line, i, j)
			if lx.named && c == sqlFunction {
				c = sqlPlain
			}
			lx.named = c == sqlKeyword && nameKeywords[strings.ToUpper(line[i:j])]
			add(i, j, c)
			i = j
		default:
			i++
		}
	}
	return toks
}

// offset is i as a token's offset. Offsets are never negative, and scan
// refuses lines past MaxInt32, so the clamp never bites.
func offset(i int) int32 {
	return int32(min(max(i, 0), math.MaxInt32))
}

// clusterEdges marks the byte offsets of line where a grapheme cluster
// starts, and its end, as lipgloss measures them. An ASCII line, the usual
// case, needs none: every byte is a cluster.
func clusterEdges(line string) []bool {
	ascii := true
	for i := range len(line) {
		if line[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return nil
	}
	edge := make([]bool, len(line)+1)
	for at, rest := 0, line; rest != ""; {
		edge[at] = true
		cluster, _ := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		at += len(cluster)
		rest = rest[len(cluster):]
	}
	edge[len(line)] = true
	return edge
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
		REFERENCES CALL PREPARE`) {
		m[w] = true
	}
	return m
}()

// nameKeywords are the keywords a name follows, which "(" may come
// after without making it a function: INSERT INTO t (a, b).
var nameKeywords = map[string]bool{"INTO": true, "TABLE": true, "PREPARE": true, "INDEX": true, "VIEW": true, "REFERENCES": true}

// paint draws line[from:to] with the colours of toks, line's tokens. It
// starts at the first token reaching past from, so a piece of a long
// line costs its own tokens, not the line's.
func (s styles) paint(line string, toks []sqlToken, from, to int) string {
	var b strings.Builder
	at := from
	for _, t := range toks[sort.Search(len(toks), func(i int) bool { return int(toks[i].end) > from }):] {
		if int(t.start) >= to {
			break
		}
		start, end := max(int(t.start), from), min(int(t.end), to)
		b.WriteString(line[at:start])
		b.WriteString(s.sqlStyle(t.class).Render(line[start:end]))
		at = end
	}
	b.WriteString(line[at:to])
	return b.String()
}

// sqlStyle is class's style; plain text has an empty one.
func (s styles) sqlStyle(c sqlClass) lipgloss.Style {
	switch c {
	case sqlKeyword:
		return s.kw
	case sqlFunction:
		return s.fn
	case sqlString:
		return s.str
	case sqlNumber:
		return s.num
	case sqlComment:
		return s.comment
	case sqlPlain:
	}
	return lipgloss.Style{}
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

// sqlRow is SQL text from AWS on one row, cut to w cells as truncate
// cuts it, and coloured as SQL. As the console shows a statement, each
// run of whitespace, line breaks and tabs included, is one space. Each
// line is sanitised and lexed on its own, with one lexer, as the SQL
// detail does, so a line comment ends at its line and a block comment
// carries on to the next. It builds, lexes and paints only about what
// the row shows: a long statement's row costs what the column holds, not
// the statement's length, on every redraw.
func (s styles) sqlRow(text string, w int) string {
	limit := math.MaxInt
	if w > 0 {
		limit = rowBytesPerCell * w
	}
	line, toks, used := rowText(text, limit)
	if used < len(text) && lipgloss.Width(line) <= w {
		// Text denser than the budget (zero-width marks, long emoji
		// sequences) filled it and the row still fits: build it whole.
		line, toks, _ = rowText(text, math.MaxInt)
	}
	if edge := clusterEdges(line); edge != nil {
		// A line's first character can join the space before it, as a
		// combining mark does: keep colour codes out of such a character.
		toks = widen(toks, edge)
	}
	to, more := len(line), ""
	if w > 0 && lipgloss.Width(line) > w {
		if w == 1 {
			return "…"
		}
		to, more = len(ansi.Truncate(line, w-1, "")), "…"
	}
	return s.paint(line, toks, 0, to) + more
}

// rowBytesPerCell is how many bytes of a statement a row builds for each
// cell of its column: a character takes at most 4 bytes a cell, but for
// denser text, which sqlRow builds whole.
const rowBytesPerCell = 4

// rowText is text's lines joined by one space, each collapsed, sanitised
// and lexed, stopping before the row reaches limit bytes; used is how
// many bytes of text it read, less than len(text) when it left text out.
func rowText(text string, limit int) (line string, toks []sqlToken, used int) {
	var (
		lx sqlLexer
		b  strings.Builder
	)
	for rest := text; ; {
		l, after, found := strings.Cut(rest, "\n")
		seg, n := collapse(l, limit-b.Len())
		if seg != "" {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			seg = sanitize.String(seg)
			off := b.Len()
			if off <= math.MaxInt32-len(seg) { // past int32 offsets, the rest is plain
				for _, t := range lx.scan(seg) {
					t.start, t.end = t.start+offset(off), t.end+offset(off)
					toks = append(toks, t)
				}
			}
			b.WriteString(seg)
		}
		if n < len(l) || !found {
			return b.String(), toks, len(text) - len(rest) + n
		}
		rest = after
	}
}

// oneSpace is text with each run of ASCII whitespace, line breaks
// included, as one space and none at either end, as a SQL row shows it.
func oneSpace(text string) string {
	out, _ := collapse(text, math.MaxInt)
	return out
}

// asciiSpace is the whitespace a SQL row shows as one space, as a
// browser does.
const asciiSpace = " \t\n\v\f\r"

// asciiSpaceToSpace maps ASCII whitespace to a space, for strings.Map.
func asciiSpaceToSpace(r rune) rune {
	if strings.ContainsRune(asciiSpace, r) {
		return ' '
	}
	return r
}

// collapse is l with each run of ASCII whitespace as one space and none
// at either end, as a browser shows text, stopping before limit bytes; n
// is how many bytes of l it read. Other spaces and line separators, and
// bytes that aren't UTF-8, pass through for sanitize.String to show.
func collapse(l string, limit int) (out string, n int) {
	var b strings.Builder
	space := false
	for n < len(l) {
		r, size := utf8.DecodeRuneInString(l[n:])
		switch {
		case strings.ContainsRune(asciiSpace, r):
			space = b.Len() > 0
		case b.Len()+size > limit:
			return b.String(), n
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteString(l[n : n+size])
		}
		n += size
	}
	return b.String(), n
}

// widen moves each token's ends out to the nearest grapheme cluster
// edges, as scan does within a line, dropping what the token before it
// now covers.
func widen(toks []sqlToken, edge []bool) []sqlToken {
	out := toks[:0]
	for _, t := range toks {
		start, end := int(t.start), int(t.end)
		for !edge[start] {
			start--
		}
		for !edge[end] {
			end++
		}
		if n := len(out); n > 0 {
			start = max(start, int(out[n-1].end))
		}
		if end > start {
			out = append(out, sqlToken{offset(start), offset(end), t.class})
		}
	}
	return out
}
