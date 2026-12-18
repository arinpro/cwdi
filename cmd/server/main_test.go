package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestRunRejectsInvalidConfig(t *testing.T) {
	err := run(context.Background(), lookup(map[string]string{"APP_ADDR": "nope"}), &bytes.Buffer{}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "APP_ADDR") {
		t.Fatalf("run() = %v, want a configuration error mentioning APP_ADDR", err)
	}
}

func TestRunStartsAndStopsCleanly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var out bytes.Buffer

	err := run(ctx, lookup(map[string]string{"APP_ADDR": "127.0.0.1:0", "APP_METRICS_ADDR": "127.0.0.1:0"}), &out, nil, nil)
	if err != nil {
		t.Fatalf("run() = %v, want nil after context cancellation", err)
	}
	for _, want := range []string{"server started", "server stopped"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("logs missing %q:\n%s", want, out.String())
		}
	}
}

// signalWatch runs watchSignals in the background and records what it did.
type signalWatch struct {
	sigs      chan os.Signal
	done      chan struct{}
	returned  chan struct{}
	cancelled atomic.Bool
	exitCode  atomic.Int32 // -1 until exit is called
	logs      bytes.Buffer
}

func startSignalWatch(t *testing.T) *signalWatch {
	t.Helper()
	w := &signalWatch{sigs: make(chan os.Signal, 2), done: make(chan struct{}), returned: make(chan struct{})}
	w.exitCode.Store(-1)
	logger := slog.New(slog.NewJSONHandler(&w.logs, nil))
	go func() {
		defer close(w.returned)
		watchSignals(w.done, w.sigs, func() { w.cancelled.Store(true) }, func(code int) { w.exitCode.Store(int32(code)) }, logger)
	}()
	return w
}

func (w *signalWatch) waitReturned(t *testing.T) {
	t.Helper()
	select {
	case <-w.returned:
	case <-time.After(2 * time.Second):
		t.Fatal("watchSignals did not return within 2s")
	}
}

func TestFirstSignalCancels(t *testing.T) {
	w := startSignalWatch(t)

	w.sigs <- syscall.SIGTERM
	deadline := time.Now().Add(2 * time.Second)
	for !w.cancelled.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(w.done) // the program finished its graceful shutdown
	w.waitReturned(t)

	if !w.cancelled.Load() {
		t.Error("first signal did not cancel the context")
	}
	if code := w.exitCode.Load(); code != -1 {
		t.Errorf("first signal called exit(%d), want no forced exit", code)
	}
}

func TestSecondSignalExitsImmediatelyWithWarning(t *testing.T) {
	w := startSignalWatch(t)

	w.sigs <- syscall.SIGTERM
	w.sigs <- os.Interrupt
	w.waitReturned(t)

	if code := w.exitCode.Load(); code != 1 {
		t.Errorf("exit code after second signal = %d, want 1", code)
	}
	if !strings.Contains(w.logs.String(), `"level":"WARN"`) || !strings.Contains(w.logs.String(), "second signal") {
		t.Errorf("no warning logged for the forced exit:\n%s", w.logs.String())
	}
}

func TestNoForcedExitAfterCleanFinish(t *testing.T) {
	w := startSignalWatch(t)

	close(w.done)
	w.waitReturned(t)

	if w.cancelled.Load() || w.exitCode.Load() != -1 {
		t.Errorf("cancelled=%v exit=%d after a clean finish with no signal, want neither", w.cancelled.Load(), w.exitCode.Load())
	}
}

// A signal racing a finished run must not turn a clean exit into exit(1).
func TestFinishedRunWinsOverPendingSignals(t *testing.T) {
	sigs := make(chan os.Signal, 2)
	done := make(chan struct{})
	sigs <- syscall.SIGTERM
	sigs <- syscall.SIGTERM
	close(done)
	var cancelled, exited atomic.Bool

	watchSignals(done, sigs, func() { cancelled.Store(true) }, func(int) { exited.Store(true) }, slog.New(slog.NewJSONHandler(io.Discard, nil)))

	if cancelled.Load() || exited.Load() {
		t.Errorf("cancelled=%v exited=%v after run had finished, want neither", cancelled.Load(), exited.Load())
	}
}
