package tui

import (
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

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
		{"available", okStyle},
		{"stopped", dimStyle},
		{"stopping", dimStyle},
		{"failed", errStyle},
		{"incompatible-parameters", errStyle},
		{"inaccessible-encryption-credentials", errStyle},
		{"storage-full", errStyle},
		{"modifying", warnStyle},
		{"backing-up", warnStyle},
		{"something-new", warnStyle},
	}
	for _, tc := range tests {
		if got := statusStyle(tc.status); got.GetForeground() != tc.want.GetForeground() {
			t.Errorf("statusStyle(%q) colour %v, want %v", tc.status, got.GetForeground(), tc.want.GetForeground())
		}
	}
}

func TestRoleStyle(t *testing.T) {
	for role, want := range map[string]lipgloss.Style{"Writer": okStyle, "Reader": cyanStyle, "Replica": cyanStyle} {
		if got := roleStyle(role); got.GetForeground() != want.GetForeground() {
			t.Errorf("roleStyle(%q) colour %v, want %v", role, got.GetForeground(), want.GetForeground())
		}
	}
	if got := roleStyle("Instance"); got.GetForeground() != (lipgloss.NoColor{}) {
		t.Errorf("roleStyle(Instance) colour %v, want none", got.GetForeground())
	}
}

func TestRuleFillsTheWidthAndMarksFocus(t *testing.T) {
	for _, w := range []int{80, 100} {
		on, off := rule("load (AAS)", w, true), rule("load (AAS)", w, false)
		if lipgloss.Width(on) != w || lipgloss.Width(off) != w {
			t.Errorf("at %d: widths %d and %d", w, lipgloss.Width(on), lipgloss.Width(off))
		}
		if p := plain(on); !strings.HasPrefix(p, "━ load (AAS) ━") || strings.Contains(p, "─") {
			t.Errorf("focused rule %q, want heavy", p)
		}
		if p := plain(off); !strings.HasPrefix(p, "─ load (AAS) ─") || strings.Contains(p, "━") {
			t.Errorf("unfocused rule %q, want light", p)
		}
		if !strings.HasPrefix(on, opening(accentStyle)) {
			t.Errorf("focused rule isn't in the accent: %q", on)
		}
	}
	long := rule(strings.Repeat("x", 100), 40, false)
	if lipgloss.Width(long) != 40 || !strings.Contains(plain(long), "…") {
		t.Errorf("long title rule %q (%d wide), want cut with … to 40", plain(long), lipgloss.Width(long))
	}
}
