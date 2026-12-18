package server

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServerAppliesTimeoutsAndHeaderLimit(t *testing.T) {
	s, _ := New(Options{
		Logger:            slog.New(slog.NewJSONHandler(io.Discard, nil)),
		ReadHeaderTimeout: 1 * time.Second,
		ReadTimeout:       2 * time.Second,
		WriteTimeout:      3 * time.Second,
		IdleTimeout:       4 * time.Second,
		MaxHeaderBytes:    5000,
	})

	got := []any{s.http.ReadHeaderTimeout, s.http.ReadTimeout, s.http.WriteTimeout, s.http.IdleTimeout, s.http.MaxHeaderBytes}
	want := []any{1 * time.Second, 2 * time.Second, 3 * time.Second, 4 * time.Second, 5000}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("http.Server limits = %v, want %v", got, want)
			break
		}
	}
}

// bodyServer returns a server whose POST /echo route reads the whole body and
// reports how the read went.
func bodyServer(t *testing.T, limit int64) (s *Server, readErr *error) {
	t.Helper()
	s, mux := New(Options{
		Logger:       slog.New(slog.NewJSONHandler(io.Discard, nil)),
		MaxBodyBytes: limit,
	})
	readErr = new(error)
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		*readErr = err
		if err != nil {
			return
		}
		_, _ = w.Write(b)
	})
	return s, readErr
}

func TestBodyUnderLimitIsServed(t *testing.T) {
	s, readErr := bodyServer(t, 10)
	rec := httptest.NewRecorder()

	s.http.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("0123456789")))

	if rec.Code != http.StatusOK || rec.Body.String() != "0123456789" || *readErr != nil {
		t.Errorf("got %d %q (read error %v), want 200 echoing the 10-byte body", rec.Code, rec.Body, *readErr)
	}
}

func TestDeclaredOversizedBodyGets413(t *testing.T) {
	s, _ := bodyServer(t, 10)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("01234567890")) // 11 bytes, declared

	s.http.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", rec.Code)
	}
	if got := rec.Header().Get("Connection"); got != "close" {
		t.Errorf("Connection = %q, want close so the unread body isn't left on the connection", got)
	}
}

func TestChunkedOversizedBodyFailsRead(t *testing.T) {
	s, readErr := bodyServer(t, 10)
	req := httptest.NewRequest(http.MethodPost, "/echo", io.MultiReader(bytes.NewReader(make([]byte, 11))))
	req.ContentLength = -1 // unknown length, as with chunked encoding

	s.http.Handler.ServeHTTP(httptest.NewRecorder(), req)

	var tooLarge *http.MaxBytesError
	if !errors.As(*readErr, &tooLarge) {
		t.Errorf("handler read error = %v, want *http.MaxBytesError", *readErr)
	}
}
