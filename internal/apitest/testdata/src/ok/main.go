package main

import (
	"context"
	"log/slog"
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(http.ResponseWriter, *http.Request) {})
	mux.Handle("GET /ping", http.NotFoundHandler())
	// Not a route: a slog handler's Handle takes a context first.
	ctx := context.Background()
	_ = slog.Default().Handler().Handle(ctx, slog.Record{})
}
