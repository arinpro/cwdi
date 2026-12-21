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
