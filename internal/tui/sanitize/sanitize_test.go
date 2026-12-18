package sanitize

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestStringEscapesControlAndInvalidBytes(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{"plain text is unchanged", "prod-db-1", "prod-db-1"},
		{"non-ASCII text is unchanged", "données-ü-数据", "données-ü-数据"},
		{"CSI colour sequence", "a\x1b[31mred", `a\x1b[31mred`},
		{"OSC 52 clipboard write", "\x1b]52;c;ZXZpbA==\x07", `\x1b]52;c;ZXZpbA==\x07`},
		{"bell", "ding\a", `ding\x07`},
		{"newline and tab", "a\nb\tc", `a\x0ab\x09c`},
		{"carriage return", "line\roverwrite", `line\x0doverwrite`},
		{"NUL", "a\x00b", `a\x00b`},
		{"DEL", "a\x7fb", `a\x7fb`},
		{"C1 CSI as a code point", "a\u009b31mb", `a\u009b31mb`},
		{"C1 NEL", "a\u0085b", `a\u0085b`},
		{"invalid UTF-8 byte", "a\xffb", `a\xffb`},
		{"truncated UTF-8 sequence", "a\xe2\x82", `a\xe2\x82`},
		{"a literal backslash is escaped, so it can't pass for an escape", `a\x1b`, `a\\x1b`},
		{"bidi override", "prod\u202etset-db", `prod\u202etset-db`},
		{"bidi isolate", "a\u2066b\u2069", `a\u2066b\u2069`},
		{"zero-width space", "a\u200bb", `a\u200bb`},
		{"byte order mark", "\ufeffdb", `\ufeffdb`},
		{"format character beyond U+FFFF", "a\U000e0001b", `a\U000e0001b`},
		{"line separator", "prod\u2028db", `prod\u2028db`},
		{"paragraph separator", "prod\u2029db", `prod\u2029db`},
		{"Hangul filler drawn as blank", "prod\u3164db", `prod\u3164db`},
		{"halfwidth Hangul filler", "a\uffa0b", `a\uffa0b`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := String(tc.in); got != tc.want {
				t.Errorf("String(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// FuzzString checks that nothing String returns can drive a terminal or
// reorder text: no C0 or C1 control, no DEL, no format character, and
// only valid UTF-8 (spec AC23).
func FuzzString(f *testing.F) {
	for _, s := range []string{"", "db-1", "\x1b[2J", "\x1b]52;c;eA==\x07", "\u009b", "\xff\xfe", "a\x00\x7f"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := String(s)
		if !utf8.ValidString(got) {
			t.Fatalf("String(%q) = %q, not valid UTF-8", s, got)
		}
		for _, r := range got {
			// Checked from Unicode's categories, not isFormat, so the
			// property doesn't test the code against itself.
			if isControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
				t.Fatalf("String(%q) = %q, contains control or format character %U", s, got, r)
			}
		}
	})
}

// BenchmarkStringHostile1MB measures the worst case spec F11 allows: a
// megabyte of SQL text that is all control and invalid bytes.
func BenchmarkStringHostile1MB(b *testing.B) {
	in := strings.Repeat("\x1b[2J\xff\u009b", 1<<20/8)
	b.ReportAllocs()
	b.SetBytes(int64(len(in)))
	for b.Loop() {
		String(in)
	}
}
