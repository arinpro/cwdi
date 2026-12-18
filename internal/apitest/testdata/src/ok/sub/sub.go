package sub

import "net/http"

// Register adds a route from another package.
func Register(mux *http.ServeMux) {
	mux.HandleFunc(`POST /items`, func(http.ResponseWriter, *http.Request) {})
}
