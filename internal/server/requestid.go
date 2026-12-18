package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
)

// requestIDHeader carries the request ID in both directions.
const requestIDHeader = "X-Request-ID"

// maxRequestIDLen bounds accepted incoming IDs, so a client can't bloat every
// log line it causes.
const maxRequestIDLen = 128

type requestIDKey struct{}

// RequestID returns the ID of the request ctx belongs to, or "" outside a
// request.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// requestID makes sure every request has an ID: a valid incoming X-Request-ID
// is kept (so callers can correlate across services), anything else is
// replaced by newID(). The ID goes on the response and into the context.
func requestID(newID func() string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if !validRequestID(id) {
			// Never echo or log the rejected value: it may be crafted to
			// inject fake log lines.
			id = newID()
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

// validRequestID accepts 1–128 visible ASCII characters (0x21–0x7E): no
// spaces, control characters or non-ASCII bytes.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for i := range len(id) {
		if id[i] < 0x21 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

// newRequestID returns 128 random bits, hex-encoded.
func newRequestID() string {
	var b [16]byte
	// crypto/rand.Read never returns an error on supported platforms
	// (Go 1.24+ panics instead), so the result needs no check.
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// LogHandler wraps h so every record logged with a request's context
// (InfoContext, ErrorContext, LogAttrs with ctx) carries that request's ID
// as a top-level "request_id", even under WithGroup. Build the service
// logger with it so application logs, not only the access log, can be
// correlated. Each extra function adds more top-level attributes from the
// context, such as trace and span IDs.
func LogHandler(h slog.Handler, extra ...func(context.Context) []slog.Attr) slog.Handler {
	return requestIDHandler{base: h, current: h, extra: extra}
}

// requestIDHandler adds context attributes to records. Before any group is
// open it can simply append them. Once a group is open, an appended
// attribute would land inside the group, so it replays the With* calls on
// a base handler that already carries them at the top level.
type requestIDHandler struct {
	base    slog.Handler                      // handler before the first WithGroup
	ops     []func(slog.Handler) slog.Handler // With* calls since then, in order
	current slog.Handler                      // base with ops applied
	extra   []func(context.Context) []slog.Attr
}

func (h requestIDHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.current.Enabled(ctx, l)
}

func (h requestIDHandler) contextAttrs(ctx context.Context) []slog.Attr {
	var attrs []slog.Attr
	if id := RequestID(ctx); id != "" {
		attrs = append(attrs, slog.String("request_id", id))
	}
	for _, f := range h.extra {
		attrs = append(attrs, f(ctx)...)
	}
	return attrs
}

func (h requestIDHandler) Handle(ctx context.Context, r slog.Record) error {
	attrs := h.contextAttrs(ctx)
	switch {
	case len(attrs) == 0:
		return h.current.Handle(ctx, r)
	case len(h.ops) == 0:
		r.AddAttrs(attrs...)
		return h.current.Handle(ctx, r)
	default:
		hh := h.base.WithAttrs(attrs)
		for _, op := range h.ops {
			hh = op(hh)
		}
		return hh.Handle(ctx, r)
	}
}

func (h requestIDHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(h.ops) == 0 {
		next := h.current.WithAttrs(attrs)
		return requestIDHandler{base: next, current: next, extra: h.extra}
	}
	return h.with(func(hh slog.Handler) slog.Handler { return hh.WithAttrs(attrs) })
}

func (h requestIDHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return h.with(func(hh slog.Handler) slog.Handler { return hh.WithGroup(name) })
}

func (h requestIDHandler) with(op func(slog.Handler) slog.Handler) requestIDHandler {
	return requestIDHandler{
		base:    h.base,
		ops:     append(h.ops[:len(h.ops):len(h.ops)], op),
		current: op(h.current),
		extra:   h.extra,
	}
}
