package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", nil)
	mux.HandleFunc("GET /files/{path...}", nil)
	mux.HandleFunc("GET /static/", nil)
}
