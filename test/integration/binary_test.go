//go:build integration

// Package integration tests the real server binary, built with the race
// detector, over HTTP and signals: the API contract, request IDs, metrics,
// trace export to an OTLP receiver, the shutdown drain (ADR 0004) and
// startup failures. Run with make test-integration.
package integration

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// binary is the server built once by TestMain.
var binary string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "integration")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binary = filepath.Join(dir, "server")
	build := exec.Command("go", "build", "-race", "-o", binary, "../../cmd/server")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build server:", err)
		return 1
	}
	return m.Run()
}

// proc is a running server binary.
type proc struct {
	cmd          *exec.Cmd
	app, metrics string // base URLs
	log          *syncBuffer
	exited       chan struct{}
	err          error // set when exited is closed
}

// start runs the binary on free loopback ports with env added to a minimal
// environment, and waits until it is ready.
func start(t *testing.T, env ...string) *proc {
	t.Helper()
	p := startNoWait(t, env...)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-p.exited:
			t.Fatalf("server exited before ready: %v\n%s", p.err, p.log)
		default:
		}
		if resp, err := get(t, p.app+"/readyz", nil); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return p
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server never became ready\n%s", p.log)
	return nil
}

func startNoWait(t *testing.T, env ...string) *proc {
	t.Helper()
	addrs := freeAddrs(t, 2)
	appAddr, metricsAddr := addrs[0], addrs[1]
	p := &proc{
		app:     "http://" + appAddr,
		metrics: "http://" + metricsAddr,
		log:     &syncBuffer{},
		exited:  make(chan struct{}),
	}
	p.cmd = exec.Command(binary)
	p.cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"APP_ADDR=" + appAddr,
		"APP_METRICS_ADDR=" + metricsAddr,
		"APP_SHUTDOWN_DRAIN=0s",
	}, env...)
	p.cmd.Stdout, p.cmd.Stderr = p.log, p.log
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	go func() { p.err = p.cmd.Wait(); close(p.exited) }()
	t.Cleanup(func() {
		select {
		case <-p.exited:
			return
		default:
		}
		_ = p.cmd.Process.Kill()
		<-p.exited
	})
	return p
}

// signal sends sig to the server.
func (p *proc) signal(t *testing.T, sig os.Signal) {
	t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatalf("signal %v: %v", sig, err)
	}
}

// wait returns the exit code, failing the test if the process doesn't exit
// within d.
func (p *proc) wait(t *testing.T, d time.Duration) int {
	t.Helper()
	select {
	case <-p.exited:
	case <-time.After(d):
		t.Fatalf("server still running after %v\n%s", d, p.log)
	}
	var exit *exec.ExitError
	if errors.As(p.err, &exit) {
		return exit.ExitCode()
	}
	if p.err != nil {
		t.Fatalf("wait: %v", p.err)
	}
	return 0
}

// freeAddr returns a loopback address that was free a moment ago. Another
// process could take it before the server binds; rare enough for tests.
// freeAddrs returns n distinct free loopback addresses. All n listeners are
// open at once, so the kernel can't hand out the same port twice.
func freeAddrs(t *testing.T, n int) []string {
	t.Helper()
	var lc net.ListenConfig
	addrs := make([]string, 0, n)
	for range n {
		ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		defer ln.Close()
		addrs = append(addrs, ln.Addr().String())
	}
	return addrs
}

// client has a timeout so a hung server fails the test instead of the run.
var client = &http.Client{Timeout: 5 * time.Second}

func get(t *testing.T, url string, header http.Header) (*http.Response, error) {
	t.Helper()
	return do(t, http.MethodGet, url, header, nil)
}

func do(t *testing.T, method, url string, header http.Header, body io.Reader) (*http.Response, error) {
	t.Helper()
	if body == nil {
		body = http.NoBody
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	return client.Do(req)
}

// mustGet returns the status, headers and body of a GET, failing on error.
func mustGet(t *testing.T, url string, header http.Header) (int, http.Header, string) {
	t.Helper()
	resp, err := get(t, url, header)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	return resp.StatusCode, resp.Header, string(b)
}

// syncBuffer is a bytes.Buffer safe for the process writer and test reader.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// eventually polls cond until it is true or d passes.
func eventually(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

func contains(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
