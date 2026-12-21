package tui

import (
	"bytes"
	"context"
	"image/color"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/arinpro/cwdi/internal/aws/awstest"
)

func TestThemeFollowsTheBackground(t *testing.T) {
	m := sized(t, testConfig(hourFake()))
	dark, light := newStyles(newTheme(true)), newStyles(newTheme(false))
	if dark.accent.GetForeground() == light.accent.GetForeground() ||
		dark.sel.GetBackground() == light.sel.GetBackground() ||
		dark.fill.GetBackground() == light.fill.GetBackground() {
		t.Fatal("the light theme's accent, selection and fill colours are the dark one's")
	}
	if m.st.accent.GetForeground() != dark.accent.GetForeground() {
		t.Errorf("before the terminal answers, the accent is %v, want the dark theme's", m.st.accent.GetForeground())
	}
	m.Update(tea.BackgroundColorMsg{Color: color.White})
	if m.st.accent.GetForeground() != light.accent.GetForeground() || m.st.sel.GetBackground() != light.sel.GetBackground() {
		t.Errorf("on a white background the accent is %v, want the light theme's", m.st.accent.GetForeground())
	}
	m.Update(tea.BackgroundColorMsg{Color: color.Black})
	if m.st.accent.GetForeground() != dark.accent.GetForeground() {
		t.Errorf("on a black background the accent is %v, want the dark theme's", m.st.accent.GetForeground())
	}
}

// lockedBuffer is a bytes.Buffer safe to read while a program writes it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestStartAsksTheTerminalForItsBackground(t *testing.T) {
	const query = "\x1b]11;?" // OSC 11 with "?" asks for the background colour
	var out lockedBuffer
	in, typed := io.Pipe()
	go func() {
		// Quit once the query is out, or after 5s so a failure ends.
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !strings.Contains(out.String(), query); {
			time.Sleep(10 * time.Millisecond)
		}
		_, _ = typed.Write([]byte("q")) // the program may have ended already
	}()
	err := runProgram(context.Background(), New(testConfig(&awstest.Fake{})),
		tea.WithInput(in), tea.WithOutput(&out), tea.WithWindowSize(100, 30))
	if err != nil {
		t.Fatalf("runProgram() error = %v", err)
	}
	if !strings.Contains(out.String(), query) {
		t.Errorf("output doesn't ask for the background colour:\n%q", out.String())
	}
}

func TestMutedTextStaysGreyIn16Colours(t *testing.T) {
	// Labels and the key bar's actions sit on a dark bar; a terminal with
	// 16 colours must not get them as dark blue (ANSI 4), which barely
	// shows on black.
	for name, dark := range map[string]bool{"dark": true, "light": false} {
		got := colorprofile.ANSI.Convert(newTheme(dark).muted)
		if got != ansi.White && got != ansi.BrightBlack {
			t.Errorf("%s theme's muted colour is %v in 16 colours, want white or bright black", name, got)
		}
	}
}

func TestFillsCarryTheirOwnTextColour(t *testing.T) {
	// The bars and the selection have the theme's fill; plain text on them
	// must have the theme's colour too, not the terminal's, which may be
	// dark on a light terminal that never says so.
	for name, dark := range map[string]bool{"dark": true, "light": false} {
		s := newStyles(newTheme(dark))
		for fill, bg := range map[string]lipgloss.Style{"sel": s.sel, "fill": s.fill} {
			got := s.on(bg, "plain "+s.dim.Render("label")+" text", 30)
			for _, word := range []string{"plain", " text"} {
				before, _, _ := strings.Cut(got, word)
				last := before[strings.LastIndex(before, "\x1b["):]
				if !strings.Contains(last, "38;") {
					t.Errorf("%s theme, %s: %q starts after %q, want a foreground set", name, fill, word, last)
				}
			}
		}
	}
}
