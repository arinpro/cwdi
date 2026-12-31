//go:build integration

package integration

import (
	"context"
	"io"
	"os/exec"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/rds"
	"github.com/creack/pty"

	"github.com/arinpro/cwdi/test/integration/emulator"
)

// inTerminal starts the binary with args in a 110×30 terminal and returns
// what it draws; the binary is killed when the test ends.
func inTerminal(t *testing.T, args ...string) *screen {
	t.Helper()
	cmd := exec.Command(binary, args...)
	term, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 110})
	if err != nil {
		t.Fatalf("start cwdi in a terminal: %v", err)
	}
	s := &screen{}
	go func() { _, _ = io.Copy(s, term) }() // ends when the terminal closes
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }() // its result isn't this test's concern
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // fails only if it has already exited
		<-exited
		_ = term.Close()
	})
	return s
}

// TestBinaryOpensRelativeAndFixedRangesAgainstTheEmulator runs the
// race-built binary with R1b's range flags (B2, B3, B7): a custom window
// and a fixed range each open the view, name the range in the header and
// get answers to both panels. A new instance may have no SQL load yet, so
// it checks the calls were answered, not what they held; the bounds
// themselves are checked against a fake in internal/tui.
func TestBinaryOpensRelativeAndFixedRangesAgainstTheEmulator(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	e := emulator.Start(t)
	e.UseFor(t, e.Endpoint, "")
	r := rds.NewFromConfig(e.SetupConfig(t))
	createInstance(t, ctx, r, "cwdi-range")
	waitAvailable(t, ctx, r, "cwdi-range")

	answered := func(s *screen) {
		t.Helper()
		waitForText(t, s, "Top SQL · Top waits") // the tab bar, the panel's title since R2
		waitForText(t, s, "vCPU", "pi:GetResourceMetrics")
		waitForText(t, s, "no SQL load in this window", "load in AAS ·")
	}

	t.Run("custom window", func(t *testing.T) {
		s := inTerminal(t, "--instance", "cwdi-range", "--window", "30m")
		waitForText(t, s, "last 30m")
		answered(s)
	})
	t.Run("fixed range", func(t *testing.T) {
		const layout = "2006/01/02 15:04:05"
		to := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
		from := to.Add(-20 * time.Minute)
		s := inTerminal(t, "--instance", "cwdi-range", "--utc", "--from", from.Format(layout), "--to", to.Format(layout))
		waitForText(t, s, "fixed range")
		waitForText(t, s, "range "+from.Format(layout)+" – "+to.Format(layout)+" UTC")
		answered(s)
	})
}
