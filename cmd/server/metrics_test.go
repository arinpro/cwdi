package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// logBuffer is a goroutine-safe log sink: run writes while the test reads.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitForAddr returns the "addr" of the first log line with msg.
func waitForAddr(t *testing.T, logs *logBuffer, msg string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range strings.Split(logs.String(), "\n") {
			var e struct{ Msg, Addr string }
			if json.Unmarshal([]byte(line), &e) == nil && e.Msg == msg {
				return e.Addr
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q log line within 5s:\n%s", msg, logs.String())
	return ""
}

func httpGet(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// startRun runs the service in the background and returns its logs and a
// stop function that cancels it and waits for run to return.
func startRun(t *testing.T, env map[string]string) (*logBuffer, func() error) {
	t.Helper()
	logs := &logBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- run(ctx, lookup(env), logs, nil, nil) }()
	var once sync.Once
	var err error
	stop := func() error {
		once.Do(func() {
			cancel()
			select {
			case err = <-errc:
			case <-time.After(10 * time.Second):
				t.Fatal("run did not return within 10s")
			}
		})
		return err
	}
	t.Cleanup(func() { _ = stop() })
	return logs, stop
}

func TestRunServesMetricsOnItsOwnPort(t *testing.T) {
	logs, stop := startRun(t, map[string]string{
		"APP_ADDR": "127.0.0.1:0", "APP_METRICS_ADDR": "127.0.0.1:0", "APP_SHUTDOWN_DRAIN": "0s",
	})
	app := "http://" + waitForAddr(t, logs, "server started")
	metrics := "http://" + waitForAddr(t, logs, "metrics server started")

	if code, _ := httpGet(t, app+"/healthz"); code != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", code)
	}
	code, body := httpGet(t, metrics+"/metrics")
	if code != http.StatusOK || !strings.Contains(body, `http_route="/healthz"`) {
		t.Errorf("GET /metrics on the metrics port = %d, want 200 with the /healthz request counted:\n%.2000s", code, body)
	}
	if code, _ := httpGet(t, app+"/metrics"); code != http.StatusNotFound {
		t.Errorf("GET /metrics on the app port = %d, want 404 (metrics are never public)", code)
	}

	if err := stop(); err != nil {
		t.Fatalf("run() = %v, want nil", err)
	}
	out := logs.String()
	appStop, met := strings.Index(out, `"msg":"server stopped"`), strings.Index(out, `"msg":"metrics server stopped"`)
	if appStop < 0 || met < 0 || met < appStop {
		t.Errorf("want the metrics server stopped after the app server (positions %d, %d):\n%s", appStop, met, out)
	}
}

func TestRunMetricsDisabled(t *testing.T) {
	logs, stop := startRun(t, map[string]string{
		"APP_ADDR": "127.0.0.1:0", "APP_METRICS_ADDR": "", "APP_SHUTDOWN_DRAIN": "0s",
	})
	waitForAddr(t, logs, "server started")
	if err := stop(); err != nil {
		t.Fatalf("run() = %v, want nil", err)
	}
	if strings.Contains(logs.String(), "metrics server started") {
		t.Errorf("metrics server started with APP_METRICS_ADDR empty")
	}
}

func TestRunLogsCarryTraceID(t *testing.T) {
	logs, stop := startRun(t, map[string]string{
		"APP_ADDR": "127.0.0.1:0", "APP_METRICS_ADDR": "", "APP_SHUTDOWN_DRAIN": "0s",
	})
	app := "http://" + waitForAddr(t, logs, "server started")
	req, _ := http.NewRequest(http.MethodGet, app+"/healthz", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	_ = stop()

	if !strings.Contains(logs.String(), `"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"`) {
		t.Errorf("access log has no trace_id from the incoming traceparent:\n%s", logs.String())
	}
}

// ADR 0004: a second signal exits at any point, including while the final
// span flush waits on a slow collector.
func TestSecondSignalExitsDuringSpanFlush(t *testing.T) {
	release := make(chan struct{})
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(func() { close(release); collector.Close() })
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL) // read by the OTLP exporter itself

	logs := &logBuffer{}
	sigs := make(chan os.Signal, 2)
	exited := make(chan int, 1)
	errc := make(chan error, 1)
	env := map[string]string{
		"APP_ADDR": "127.0.0.1:0", "APP_METRICS_ADDR": "", "APP_SHUTDOWN_DRAIN": "0s",
		"OTEL_EXPORTER_OTLP_ENDPOINT": collector.URL,
	}
	go func() {
		errc <- run(context.Background(), lookup(env), logs, sigs, func(code int) { exited <- code })
	}()
	app := "http://" + waitForAddr(t, logs, "server started")
	httpGet(t, app+"/healthz") // leaves a span for the final flush

	sigs <- syscall.SIGTERM
	waitForMsg(t, logs, "server stopped") // now in the span flush, which blocks
	sigs <- os.Interrupt

	select {
	case code := <-exited:
		if code != 1 {
			t.Errorf("exit code = %d, want 1", code)
		}
	case <-time.After(time.Second):
		t.Fatal("second signal during the span flush did not exit within 1s")
	}
	if err := <-errc; err != nil {
		t.Errorf("run() = %v, want nil", err)
	}
}

func waitForMsg(t *testing.T, logs *logBuffer, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), `"msg":"`+msg+`"`) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q log line within 5s:\n%s", msg, logs.String())
}

func TestRunFailsWhenMetricsPortTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = taken.Close() })

	err = run(context.Background(), lookup(map[string]string{
		"APP_ADDR": "127.0.0.1:0", "APP_METRICS_ADDR": taken.Addr().String(),
	}), io.Discard, nil, nil)
	if err == nil || !strings.Contains(err.Error(), taken.Addr().String()) {
		t.Errorf("run() = %v, want an error naming the taken metrics address", err)
	}
}
