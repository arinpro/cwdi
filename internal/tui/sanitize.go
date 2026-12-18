package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// clean makes a string from AWS safe to draw (spec AC23, F11). Database
// users control instance names, SQL text and more, so any of them could
// carry escape sequences that move the cursor, retitle the window or write
// the clipboard (OSC 52). clean shows every C0 and C1 control, DEL and
// invalid UTF-8 byte as visible escaped text (\x1b, \u009b, \xff) and
// leaves everything else as it is. It is the only sanitiser: every AWS
// string goes through it before it reaches a style.
func clean(s string) string {
	if !needsCleaning(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case r < 0x80 && isControl(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case isControl(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[:size])
		}
		s = s[size:]
	}
	return b.String()
}

// needsCleaning reports whether s holds anything clean would change, so
// the common case allocates nothing.
func needsCleaning(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if isControl(r) {
			return true
		}
	}
	return false
}

// isControl reports whether r is a C0 control, DEL or a C1 control: the
// code points a terminal may act on rather than draw.
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}
