// Package sanitize makes strings from AWS safe to draw in a terminal
// (spec AC23, F11). It has no dependencies beyond the standard library, so
// it can be fuzzed quickly and used by any part of the UI.
package sanitize

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// String makes a string from AWS safe to draw (spec AC23, F11). Database
// users control instance names, SQL text and more, so any of them could
// carry escape sequences that move the cursor, retitle the window or write
// the clipboard (OSC 52), or reorder and hide text (bidi overrides,
// zero-width characters, line separators, blank-drawing fillers). String shows every C0 and C1 control, DEL,
// format character and invalid UTF-8 byte as visible escaped text (\x1b,
// \u202e, \xff), and a backslash as \\ so literal text can't pass for an
// escape. Everything else is left as it is. It is the only sanitiser: every AWS
// string goes through it before it reaches a style.
func String(s string) string {
	if !needsCleaning(s) {
		return s
	}
	// Escapes are written by hand, not with fmt: SQL text can be
	// megabytes (F11), and fmt per byte was 3 times slower
	// (BenchmarkStringHostile1MB).
	var b strings.Builder
	b.Grow(len(s) + 8)
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && size == 1:
			writeEscape(&b, `\x`, rune(s[0]), 2)
		case r == '\\':
			b.WriteString(`\\`)
		case r < 0x80 && isControl(r):
			writeEscape(&b, `\x`, r, 2)
		case (isControl(r) || isFormat(r)) && r <= 0xffff:
			writeEscape(&b, `\u`, r, 4)
		case isFormat(r):
			writeEscape(&b, `\U`, r, 8)
		default:
			b.WriteString(s[:size])
		}
		s = s[size:]
	}
	return b.String()
}

// writeEscape writes prefix, then v as that many lowercase hex digits;
// v is a byte or a control code point, so it is never negative.
func writeEscape(b *strings.Builder, prefix string, v rune, digits int) {
	const hex = "0123456789abcdef"
	b.WriteString(prefix)
	for shift := 4 * (digits - 1); shift >= 0; shift -= 4 {
		b.WriteByte(hex[v>>shift&0xf])
	}
}

// needsCleaning reports whether s holds anything String would change, so
// the common case allocates nothing.
func needsCleaning(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r == '\\' || isControl(r) || isFormat(r) {
			return true
		}
	}
	return false
}

// isFormat reports whether r draws nothing yet can reorder, hide or break
// text, so a name could be shown as something it isn't:
//   - Unicode format characters (category Cf): bidi overrides and
//     isolates, zero-width characters, the byte order mark;
//   - the line and paragraph separators U+2028 and U+2029, which some
//     terminals break lines at;
//   - the Hangul fillers, letters that render as blank space.
//
// A few format characters, such as the language tags from U+E0001, lie
// beyond U+FFFF and are written \U with eight digits.
func isFormat(r rune) bool {
	switch r {
	case 0x115f, 0x1160, 0x3164, 0xffa0: // Hangul fillers
		return true
	}
	return r > 0x7f && unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}

// isControl reports whether r is a C0 control, DEL or a C1 control: the
// code points a terminal may act on rather than draw.
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}
