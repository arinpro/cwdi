package tui

import (
	"regexp"
	"slices"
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

func TestBoxDrawsTitleAndFillsWidth(t *testing.T) {
	for _, w := range []int{80, 120} {
		body := []string{"short", strings.Repeat("x", 200)}
		on, off := ts.box(w, 0, "Database load", "local", body, true), ts.box(w, 0, "Database load", "local", body, false)
		if len(on) != 4 {
			t.Fatalf("at %d: %d lines, want the 2 borders and 2 body lines", w, len(on))
		}
		for _, l := range append(slices.Clone(on), off...) {
			if lipgloss.Width(l) != w {
				t.Errorf("at %d: line %q is %d wide", w, plain(l), lipgloss.Width(l))
			}
		}
		top := plain(on[0])
		if !strings.HasPrefix(top, "╭─ Database load ─") || !strings.HasSuffix(top, "─ local ─╮") {
			t.Errorf("top border %q, want the title left and the right text right", top)
		}
		if p := plain(on[1]); !strings.HasPrefix(p, "│ short ") || !strings.HasSuffix(p, " │") {
			t.Errorf("body line %q, want it inside the border with a cell of padding", p)
		}
		if p := plain(on[2]); !strings.HasSuffix(p, "… │") {
			t.Errorf("long body line %q, want it cut with …", p)
		}
		if p := plain(on[3]); p != "╰"+strings.Repeat("─", w-2)+"╯" {
			t.Errorf("bottom border %q", p)
		}
		if !strings.HasPrefix(on[0], opening(ts.edgeOn)) || !strings.HasPrefix(off[0], opening(ts.edge)) || opening(ts.edgeOn) == opening(ts.edge) {
			t.Errorf("borders %q and %q, want the accent when focused and dim when not", on[0], off[0])
		}
	}
	if got := ts.box(80, 6, "t", "", []string{"a"}, false); len(got) != 6 {
		t.Errorf("box of height 6 has %d lines", len(got))
	}
	if got := ts.box(80, 3, "t", "", []string{"a", "b", "c"}, false); len(got) != 3 || !strings.Contains(plain(got[1]), "a") {
		t.Errorf("box of height 3 with 3 body lines = %q, want the first line kept", got)
	}
	long := plain(ts.box(30, 0, strings.Repeat("t", 40), "right", nil, false)[0])
	if lipgloss.Width(long) != 30 || !strings.Contains(long, "…") {
		t.Errorf("long title %q (%d wide), want it cut to fit 30", long, lipgloss.Width(long))
	}
}
