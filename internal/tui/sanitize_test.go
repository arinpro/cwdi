package tui

import (
	"testing"
	"unicode/utf8"
)

func TestCleanEscapesControlAndInvalidBytes(t *testing.T) {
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
		{"backslash stays as is", `a\x1b`, `a\x1b`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := clean(tc.in); got != tc.want {
				t.Errorf("clean(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// FuzzClean checks that nothing clean returns can drive a terminal: no C0
// or C1 control, no DEL, and only valid UTF-8 (spec AC23).
func FuzzClean(f *testing.F) {
	for _, s := range []string{"", "db-1", "\x1b[2J", "\x1b]52;c;eA==\x07", "\u009b", "\xff\xfe", "a\x00\x7f"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := clean(s)
		if !utf8.ValidString(got) {
			t.Fatalf("clean(%q) = %q, not valid UTF-8", s, got)
		}
		for _, r := range got {
			if isControl(r) {
				t.Fatalf("clean(%q) = %q, contains control %U", s, got, r)
			}
		}
	})
}
