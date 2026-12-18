package main

import "net/http"

// Test files are ignored: their routes aren't served.
func init() { http.NewServeMux().HandleFunc("GET /test-only", nil) }
