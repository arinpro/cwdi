package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// idServer returns a server whose GET /work route logs one line of its own
// and records the request ID it saw. IDs are generated as "generated-id".
func idServer(t *testing.T) (s *Server, logs *bytes.Buffer, seen *string) {
	t.Helper()
	logs = &bytes.Buffer{}
	logger := slog.New(LogHandler(slog.NewJSONHandler(logs, nil)))
	s, mux := New(Options{
		Logger:       logger,
		NewRequestID: func() string { return "generated-id" },
	})
	seen = new(string)
	mux.HandleFunc("GET /work", func(w http.ResponseWriter, r *http.Request) {
		*seen = RequestID(r.Context())
		logger.InfoContext(r.Context(), "doing work")
	})
	return s, logs, seen
}

func serveWithID(s *Server, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/work", nil)
	if id != "" {
		req.Header.Set("X-Request-ID", id)
	}
	rec := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(rec, req)
	return rec
}

func TestRequestID(t *testing.T) {
	tests := []struct {
		name     string
		incoming string
		want     string
	}{
		{"kept when valid", "abc-123_XYZ.9", "abc-123_XYZ.9"},
		{"kept at 128 characters", strings.Repeat("a", 128), strings.Repeat("a", 128)},
		{"generated when missing", "", "generated-id"},
		{"replaced when too long", strings.Repeat("a", 129), "generated-id"},
		{"replaced when it contains a space", "two words", "generated-id"},
		{"replaced when it contains a control character", "bad\x01id", "generated-id"},
		{"replaced when it is not ASCII", "idé", "generated-id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _, seen := idServer(t)

			rec := serveWithID(s, tc.incoming)

			if got := rec.Header().Get("X-Request-ID"); got != tc.want {
				t.Errorf("response X-Request-ID = %q, want %q", got, tc.want)
			}
			if *seen != tc.want {
				t.Errorf("RequestID(ctx) in handler = %q, want %q", *seen, tc.want)
			}
		})
	}
}

func TestInvalidRequestIDIsNeverLogged(t *testing.T) {
	s, logs, _ := idServer(t)

	serveWithID(s, "evil\x01injected")

	if strings.Contains(logs.String(), "evil") {
		t.Errorf("invalid incoming ID reached the logs:\n%s", logs)
	}
}

func TestRequestIDInEveryLogLine(t *testing.T) {
	s, logs, _ := idServer(t)

	serveWithID(s, "trace-me")

	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want 2 (handler and access log):\n%s", len(lines), logs)
	}
	for _, line := range lines {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		if entry["request_id"] != "trace-me" {
			t.Errorf("log line %q has request_id %v, want trace-me", entry["msg"], entry["request_id"])
		}
	}
}

func TestLogHandlerLeavesRecordsWithoutIDAlone(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(LogHandler(slog.NewJSONHandler(&logs, nil))).With("component", "test")

	logger.InfoContext(context.Background(), "no request here")

	if strings.Contains(logs.String(), "request_id") {
		t.Errorf("log without a request carries request_id: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"component":"test"`) {
		t.Errorf("With attributes were lost: %s", logs.String())
	}
}

func TestDefaultRequestIDsAreRandomHex(t *testing.T) {
	a, b := newRequestID(), newRequestID()
	if len(a) != 32 || strings.Trim(a, "0123456789abcdef") != "" {
		t.Errorf("newRequestID() = %q, want 32 lowercase hex characters", a)
	}
	if a == b {
		t.Errorf("two generated IDs are both %q, want distinct values", a)
	}
}

func TestPanicLogCarriesRequestID(t *testing.T) {
	var logs bytes.Buffer
	s, mux := New(Options{
		Logger:       slog.New(LogHandler(slog.NewJSONHandler(&logs, nil))),
		NewRequestID: func() string { return "generated-id" },
	})
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("kaboom") })
	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	req.Header.Set("X-Request-ID", "panic-trace")

	s.http.Handler.ServeHTTP(httptest.NewRecorder(), req)

	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if strings.Contains(line, "handler panic") && !strings.Contains(line, `"request_id":"panic-trace"`) {
			t.Errorf("panic log lacks the request ID: %s", line)
		}
	}
	if !strings.Contains(logs.String(), "handler panic") {
		t.Fatalf("no panic log line:\n%s", logs.String())
	}
}

func TestRequestIDStaysTopLevelInGroups(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(LogHandler(slog.NewJSONHandler(&logs, nil))).
		With("svc", "x").WithGroup("db").With("table", "items")
	ctx := context.WithValue(context.Background(), requestIDKey{}, "grouped-id")

	logger.InfoContext(ctx, "query", "rows", 3)

	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("log line is not JSON: %v\n%s", err, logs.String())
	}
	if entry["request_id"] != "grouped-id" {
		t.Errorf("top-level request_id = %v, want grouped-id\n%s", entry["request_id"], logs.String())
	}
	db, _ := entry["db"].(map[string]any)
	if db["table"] != "items" || db["rows"] != float64(3) || entry["svc"] != "x" {
		t.Errorf("group or attributes lost: %s", logs.String())
	}
}

func TestRejectedAndPanickingRequestsAreAccessLogged(t *testing.T) {
	var logs bytes.Buffer
	s, mux := New(Options{
		Logger:       slog.New(LogHandler(slog.NewJSONHandler(&logs, nil))),
		MaxBodyBytes: 4,
	})
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("kaboom") })

	big := httptest.NewRequest(http.MethodPost, "/healthz", strings.NewReader("12345"))
	big.Header.Set("X-Request-ID", "too-big")
	s.http.Handler.ServeHTTP(httptest.NewRecorder(), big)
	boom := httptest.NewRequest(http.MethodGet, "/boom", nil)
	boom.Header.Set("X-Request-ID", "panicked")
	s.http.Handler.ServeHTTP(httptest.NewRecorder(), boom)

	for _, want := range []string{
		`"msg":"request".*"status":413.*"request_id":"too-big"`,
		`"msg":"request".*"status":500.*"request_id":"panicked"`,
	} {
		if !regexp.MustCompile(want).MatchString(logs.String()) {
			t.Errorf("no access log line matching %s:\n%s", want, logs.String())
		}
	}
}
