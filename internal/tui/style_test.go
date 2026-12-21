package tui

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// ts are the styles a model starts with, for tests to compare against.
var ts = newStyles(newTheme(true))

// opening is the escape sequence style starts its text with.
func opening(style lipgloss.Style) string {
	before, _, _ := strings.Cut(style.Render("x"), "x")
	return before
}

// plain is s without its colours and attributes.
func plain(s string) string { return sgr.ReplaceAllString(s, "") }

func TestStatusStyleByState(t *testing.T) {
	tests := []struct {
		status string
		want   lipgloss.Style
	}{
		{"available", ts.ok},
		{"stopped", ts.dim},
		{"stopping", ts.dim},
		{"failed", ts.err},
		{"incompatible-parameters", ts.err},
		{"inaccessible-encryption-credentials", ts.err},
		{"storage-full", ts.err},
		{"modifying", ts.warn},
		{"backing-up", ts.warn},
		{"something-new", ts.warn},
	}
	for _, tc := range tests {
		if got := ts.status(tc.status); got.GetForeground() != tc.want.GetForeground() {
			t.Errorf("ts.status(%q) colour %v, want %v", tc.status, got.GetForeground(), tc.want.GetForeground())
		}
	}
}

func TestRoleStyle(t *testing.T) {
	for role, want := range map[string]lipgloss.Style{"Writer": ts.ok, "Reader": ts.info, "Replica": ts.info} {
		if got := ts.role(role); got.GetForeground() != want.GetForeground() {
			t.Errorf("ts.role(%q) colour %v, want %v", role, got.GetForeground(), want.GetForeground())
		}
	}
	if got := ts.role("Instance"); got.GetForeground() != (lipgloss.NoColor{}) {
		t.Errorf("ts.role(Instance) colour %v, want none", got.GetForeground())
	}
}

func TestRuleFillsTheWidthAndMarksFocus(t *testing.T) {
	for _, w := range []int{80, 100} {
		on, off := ts.rule("load (AAS)", w, true), ts.rule("load (AAS)", w, false)
		if lipgloss.Width(on) != w || lipgloss.Width(off) != w {
			t.Errorf("at %d: widths %d and %d", w, lipgloss.Width(on), lipgloss.Width(off))
		}
		if p := plain(on); !strings.HasPrefix(p, "━ load (AAS) ━") || strings.Contains(p, "─") {
			t.Errorf("focused rule %q, want heavy", p)
		}
		if p := plain(off); !strings.HasPrefix(p, "─ load (AAS) ─") || strings.Contains(p, "━") {
			t.Errorf("unfocused rule %q, want light", p)
		}
		if !strings.HasPrefix(on, opening(ts.accent)) {
			t.Errorf("focused rule isn't in the accent: %q", on)
		}
	}
	long := ts.rule(strings.Repeat("x", 100), 40, false)
	if lipgloss.Width(long) != 40 || !strings.Contains(plain(long), "…") {
		t.Errorf("long title rule %q (%d wide), want cut with … to 40", plain(long), lipgloss.Width(long))
	}
}
