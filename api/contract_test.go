// Package api_test checks the service against its OpenAPI contract,
// openapi.yaml: the routes in the source and in the spec must match, every
// documented status must be produced by a scenario below, every scenario's
// status must be documented, and every response must validate.
//
// A new route needs its operation in openapi.yaml and a scenario here for
// each status it documents; 405 and 413 scenarios are generated.
package api_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/arinpro/cwdi/internal/apitest"
	"github.com/arinpro/cwdi/internal/app"
	"github.com/arinpro/cwdi/internal/server"
	"github.com/arinpro/cwdi/internal/telemetry"
	"github.com/arinpro/cwdi/internal/version"
)

// maxBody is small so the 413 scenarios need only a small body.
const maxBody = 16

func TestSourceRoutesMatchSpec(t *testing.T) {
	spec := loadSpec(t)
	src, err := apitest.SourceRoutes("..")
	if err != nil {
		t.Fatalf("SourceRoutes: %v", err)
	}
	ops := spec.Operations()
	documented := make([]string, 0, len(ops))
	for _, op := range ops {
		documented = append(documented, op.Route())
	}
	for _, r := range src {
		if !slices.Contains(documented, r) {
			t.Errorf("route %q is registered but not in openapi.yaml", r)
		}
	}
	for _, r := range documented {
		if !slices.Contains(src, r) {
			t.Errorf("route %q is in openapi.yaml but not registered", r)
		}
	}
}

// scenario produces one response to a documented route.
type scenario struct {
	name  string
	route string // as documented: "GET /readyz"
	do    func(t *testing.T) *http.Response
}

func TestResponsesMatchSpec(t *testing.T) {
	spec := loadSpec(t)
	env := start(t)

	scenarios := []scenario{
		{"health", "GET /healthz", env.get(env.app, http.MethodGet, "/healthz", "")},
		{"ready while serving", "GET /readyz", env.get(env.app, http.MethodGet, "/readyz", "")},
		{"not ready before serving", "GET /readyz", func(*testing.T) *http.Response { return env.notReady }},
		{"version", "GET /version", env.get(env.app, http.MethodGet, "/version", "")},
		{"metrics", "GET /metrics", env.get(env.metrics, http.MethodGet, "/metrics", "")},
	}
	// Every route answers 405 to another method, and every app route 413 to
	// an oversized declared body.
	for _, op := range spec.Operations() {
		base := env.app
		if op.Path == "/metrics" {
			base = env.metrics
		} else {
			scenarios = append(scenarios, scenario{"oversized body", op.Route(),
				env.get(base, op.Method, op.Path, strings.Repeat("x", maxBody+1))})
		}
		if m := spec.WrongMethod(op.Path); m != "" {
			scenarios = append(scenarios, scenario{"wrong method", op.Route(),
				env.get(base, m, op.Path, "")})
		}
	}

	produced := map[string][]int{}
	for _, sc := range scenarios {
		t.Run(sc.route+" "+sc.name, func(t *testing.T) {
			resp := sc.do(t)
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read body: %v", err)
			}
			produced[sc.route] = append(produced[sc.route], resp.StatusCode)
			if err := spec.Check(t.Context(), sc.route, resp, body); err != nil {
				t.Errorf("response does not match openapi.yaml:\n%v\nbody: %s", err, body)
			}
		})
	}
	for _, op := range spec.Operations() {
		for _, status := range op.Statuses {
			if !slices.Contains(produced[op.Route()], status) {
				t.Errorf("%s: documented status %d has no scenario producing it", op.Route(), status)
			}
		}
	}
}

func loadSpec(t *testing.T) *apitest.Spec {
	t.Helper()
	spec, err := apitest.Load("openapi.yaml")
	if err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	return spec
}

// env is the real handler chain (server and telemetry, as cmd/server wires
// them) serving on loopback ports.
type env struct {
	app, metrics string         // base URLs
	notReady     *http.Response // /readyz before Serve marked it ready
}

func start(t *testing.T) *env {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	logger := slog.New(slog.DiscardHandler)
	tel, err := telemetry.New(ctx, telemetry.Options{ServiceName: "contract-test", Logger: logger})
	if err != nil {
		t.Fatalf("telemetry: %v", err)
	}
	srv, mux := server.New(server.Options{
		Logger:            logger,
		Info:              version.Info{Version: "v1.2.3", Commit: "abc123", Date: "2026-01-01T00:00:00Z"},
		ReadHeaderTimeout: time.Second,
		ShutdownTimeout:   time.Second,
		MaxBodyBytes:      maxBody,
		Wrap:              tel.Middleware,
		WrapMux:           tel.RouteMiddleware,
	})
	app.Register(mux, app.Deps{Logger: logger}) // the routes cmd/server ships
	e := &env{}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	e.app, e.metrics = "http://"+ln.Addr().String(), "http://"+mln.Addr().String()

	// The not-ready scenario must run before Serve marks the server ready.
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", http.NoBody))
	e.notReady = rec.Result()

	errc := make(chan error, 2)
	go func() { errc <- srv.Serve(ctx, ln) }()
	go func() { errc <- server.ServeMetrics(ctx, mln, tel.MetricsHandler(), logger) }()
	t.Cleanup(func() {
		cancel()
		for range 2 {
			if err := <-errc; err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("server: %v", err)
			}
		}
		_ = tel.Shutdown(context.Background()) // nothing is exported in tests
	})
	waitReady(t, e.app)
	return e
}

// client has a timeout so a hung handler fails its scenario instead of
// stalling the run until go test's timeout.
var client = &http.Client{Timeout: 5 * time.Second}

func (e *env) get(base, method, path, body string) func(t *testing.T) *http.Response {
	return func(t *testing.T) *http.Response {
		t.Helper()
		var r io.Reader = http.NoBody
		if body != "" {
			r = strings.NewReader(body)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, base+path, r)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
}

func waitReady(t *testing.T, base string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/readyz", http.NoBody)
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server at %s never became ready", base)
}
