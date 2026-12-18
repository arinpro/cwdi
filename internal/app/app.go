// Package app holds the service's own routes. internal/server provides the
// health, readiness and version routes; everything the service is for is
// registered here.
package app

import (
	"log/slog"
	"net/http"
)

// Deps are what the routes need: add databases and clients here, built in
// cmd/server and faked in tests.
type Deps struct {
	Logger *slog.Logger
}

// Register adds the application's routes to mux, the one server.New
// returns. cmd/server and the contract test both call it, so the contract
// is checked against exactly the routes that ship. Patterns must be literal
// "METHOD /path" strings (see api/contract_test.go).
func Register(mux *http.ServeMux, d Deps) {
	_, _ = mux, d // no application routes yet
}
