package main

import (
	"os/exec"
	"strings"
	"testing"
)

// TestBinaryLinksNoClipboardWidgets checks the whole dependency graph,
// which depguard can't: Bubbles' textinput, textarea and list read the
// system clipboard by running pbpaste or xclip, and clipboard access
// belongs only in internal/tui/clipboard (ADR 0011). The depguard rule
// clipboard-confined in .golangci.yml denies the same packages by name;
// keep the two lists in step.
func TestBinaryLinksNoClipboardWidgets(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go isn't on PATH, so the dependency graph can't be listed")
	}
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	for pkg := range strings.FieldsSeq(string(out)) {
		switch pkg {
		case "charm.land/bubbles/v2/textinput", "charm.land/bubbles/v2/textarea", "charm.land/bubbles/v2/list",
			"github.com/atotto/clipboard":
			t.Errorf("cwdi links %s, which reads the clipboard outside internal/tui/clipboard", pkg)
		}
	}
}
