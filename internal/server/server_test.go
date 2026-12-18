package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/version"
)

func newTestServer(t *testing.T) (*Server, *http.ServeMux, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	s, mux := New(Options{
		Logger:            slog.New(slog.NewJSONHandler(&logs, nil)),
		Info:              version.Info{Version: "v1.2.3", Commit: "abc123", Date: "2026-01-01"},
		ReadHeaderTimeout: time.Second,
		ShutdownTimeout:   2 * time.Second,
	})
	return s, mux, &logs
}

func TestEndpoints(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		ready      bool
		wantStatus int
		wantBody   string
	}{
		{"health is always ok", http.MethodGet, "/healthz", false, http.StatusOK, `{"status":"ok"}`},
		{"ready when serving", http.MethodGet, "/readyz", true, http.StatusOK, `{"status":"ready"}`},
		{"not ready before serving", http.MethodGet, "/readyz", false, http.StatusServiceUnavailable, `{"status":"not ready"}`},
		{"version reports build info", http.MethodGet, "/version", false, http.StatusOK, `{"version":"v1.2.3","commit":"abc123","date":"2026-01-01"}`},
		{"wrong method", http.MethodPost, "/healthz", false, http.StatusMethodNotAllowed, ""},
		{"unknown path", http.MethodGet, "/nope", false, http.StatusNotFound, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := newTestServer(t)
			s.ready.Store(tc.ready)
			rec := httptest.NewRecorder()

			s.http.Handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantBody != "" {
				if got := strings.TrimSpace(rec.Body.String()); got != tc.wantBody {
					t.Errorf("body = %s, want %s", got, tc.wantBody)
				}
				if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", ct)
				}
			}
		})
	}
}

func TestRequestsAreLoggedWithoutQuery(t *testing.T) {
	s, _, logs := newTestServer(t)

	s.http.Handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz?token=secret", nil))

	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("log line is not JSON: %v\n%s", err, logs)
	}
	if entry["path"] != "/healthz" || entry["status"] != float64(http.StatusOK) {
		t.Errorf("log entry = %v, want path /healthz and status 200", entry)
	}
	if strings.Contains(logs.String(), "secret") {
		t.Errorf("log leaked the query string: %s", logs)
	}
}

func TestPanicBecomes500(t *testing.T) {
	s, mux, logs := newTestServer(t)
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("kaboom") })
	rec := httptest.NewRecorder()

	s.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if !strings.Contains(logs.String(), "kaboom") {
		t.Errorf("panic was not logged: %s", logs)
	}
}

func TestServeShutsDownGracefully(t *testing.T) {
	s, mux, _ := newTestServer(t)
	release := make(chan struct{})
	started := make(chan struct{})
	mux.HandleFunc("GET /slow", func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- s.Serve(ctx, ln) }()

	// Start a request that is still in flight when shutdown begins.
	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			body <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()
	<-started

	cancel()
	waitFor(t, func() bool { return !s.ready.Load() })
	close(release)

	if got := <-body; got != "done" {
		t.Errorf("in-flight request got %q, want it to complete with %q", got, "done")
	}
	if err := <-served; err != nil {
		t.Errorf("Serve() = %v, want nil after graceful shutdown", err)
	}
}

func TestServeReturnsErrorWhenListenerFails(t *testing.T) {
	s, _, _ := newTestServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close() // Serve will fail immediately on Accept.

	if err := s.Serve(context.Background(), ln); err == nil {
		t.Fatal("Serve() = nil, want an error for a closed listener")
	}
	if s.ready.Load() {
		t.Error("server reports ready after Serve failed")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 2s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
