package server

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// runningServer starts Serve on a loopback listener with opts and returns its
// base URL, the function that begins shutdown, and Serve's result.
func runningServer(t *testing.T, opts Options) (s *Server, base string, stop context.CancelFunc, served <-chan error) {
	t.Helper()
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))
	}
	if opts.ShutdownTimeout == 0 {
		opts.ShutdownTimeout = 2 * time.Second
	}
	s, _ = New(opts)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)     // Serve's result, for the test to read
	finished := make(chan struct{}) // closed when Serve returns, for cleanup
	go func() {
		defer close(finished)
		done <- s.Serve(ctx, ln)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(10 * time.Second):
			t.Error("Serve did not return within 10s of cancel")
		}
	})
	waitFor(t, s.ready.Load)
	return s, "http://" + ln.Addr().String(), cancel, done
}

// freshGet makes a request on a new connection, as a client that has just
// been routed to this instance would.
func freshGet(t *testing.T, url string) *http.Response {
	t.Helper()
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := c.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestDrainKeepsServingAfterCancel(t *testing.T) {
	s, base, stop, served := runningServer(t, Options{ShutdownDrain: time.Second})

	stop()
	waitFor(t, func() bool { return !s.ready.Load() })

	if got := freshGet(t, base+"/readyz").StatusCode; got != http.StatusServiceUnavailable {
		t.Errorf("/readyz during drain = %d, want 503", got)
	}
	if got := freshGet(t, base+"/healthz").StatusCode; got != http.StatusOK {
		t.Errorf("new request during drain = %d, want 200", got)
	}
	select {
	case err := <-served:
		t.Fatalf("Serve returned during the drain: %v", err)
	default:
	}

	select {
	case err := <-served:
		if err != nil {
			t.Errorf("Serve() = %v, want nil after drain and shutdown", err)
		}
	case <-time.After(3 * time.Second): // drain (1s) plus margin
		t.Fatal("Serve did not return within 3s of cancel")
	}
}

func TestDrainDisablesKeepAlives(t *testing.T) {
	s, base, stop, _ := runningServer(t, Options{ShutdownDrain: time.Second})

	stop()
	waitFor(t, func() bool { return !s.ready.Load() })

	if resp := freshGet(t, base+"/healthz"); !resp.Close {
		t.Error("response during drain lacks Connection: close; clients would keep using this instance")
	}
}

func TestZeroDrainShutsDownImmediately(t *testing.T) {
	_, base, stop, served := runningServer(t, Options{ShutdownDrain: 0})

	stop()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve() = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Serve did not return within 1s with no drain")
	}

	c := &http.Client{Timeout: time.Second}
	if resp, err := c.Get(base + "/healthz"); err == nil {
		resp.Body.Close()
		t.Error("server still served a request after shutdown")
	}
}
