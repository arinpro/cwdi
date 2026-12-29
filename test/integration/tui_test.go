//go:build integration

package integration

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"

	"github.com/arinpro/cwdi/test/integration/emulator"
)

// screen collects what the binary draws, without its escape sequences.
type screen struct {
	mu  sync.Mutex
	raw strings.Builder
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.raw.Write(p)
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ansi.Strip(s.raw.String())
}

// waitForText waits until the screen has drawn one of wants.
func waitForText(t *testing.T, s *screen, wants ...string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		text := s.text()
		for _, w := range wants {
			if strings.Contains(text, w) {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the screen never showed any of %q; it showed:\n%s", wants, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestBinaryOpensAnInstanceAgainstTheEmulator runs the race-built binary
// in a terminal against the emulator (AC1 end to end): it starts with
// the SDK default chain, lists the instance, opens its view on Enter,
// opens Telemetry from the top tab row and exits 0 on q.
func TestBinaryOpensAnInstanceAgainstTheEmulator(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	e := emulator.Start(t)
	e.UseFor(t, e.Endpoint, "")
	r := rds.NewFromConfig(e.SetupConfig(t))
	createInstance(t, ctx, r, "cwdi-e2e")
	waitAvailable(t, ctx, r, "cwdi-e2e")

	cmd := exec.Command(binary) // the environment UseFor set: no flags at all
	term, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 110})
	if err != nil {
		t.Fatalf("start cwdi in a terminal: %v", err)
	}
	defer term.Close()
	s := &screen{}
	go func() { _, _ = io.Copy(s, term) }() // ends when the terminal closes
	// Wait's error is read only after exited closes, so the cleanup can
	// tell a running cwdi from one that's done without taking the result.
	exited := make(chan struct{})
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		select {
		case <-exited:
		default: // a failed check left cwdi running
			_ = cmd.Process.Kill() // fails only if it has just exited
			<-exited
		}
	})

	waitForText(t, s, "cwdi-e2e")
	if _, err := term.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	waitForText(t, s, "Top SQL · Top waits") // the tab bar, the panel's title since R2
	// The load panel answers with a chart, or with the emulator's 501 for
	// grouped metrics, shown like any AWS error (F14, ADR 0012).
	waitForText(t, s, "vCPU", "pi:GetResourceMetrics")
	waitForText(t, s, "no SQL load in this window", "load in AAS ·") // top SQL answered: no load, or rows counted on its first line
	// The view opens with focus on the Top SQL tab: ↑ reaches the top
	// tab row, and → there opens Telemetry: its Metrics box, titled with
	// the widget count, once CloudWatch and the counters are asked for
	// (R3 spec T1, T13, T29).
	for _, k := range []string{"\x1b[A", "\x1b[C"} {
		if _, err := term.Write([]byte(k)); err != nil {
			t.Fatal(err)
		}
	}
	waitForText(t, s, "Metrics (")
	if _, err := term.Write([]byte("q")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) {
			t.Fatalf("cwdi exited %d, want 0; it showed:\n%s", exit.ExitCode(), s.text())
		} else if waitErr != nil {
			t.Fatal(waitErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("cwdi didn't exit on q; it showed:\n%s", s.text())
	}
}
