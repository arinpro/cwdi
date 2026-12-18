package main

import "net/http"

func main() {
	pattern := "GET /secret"
	http.NewServeMux().Handle(pattern, http.NotFoundHandler())
}
