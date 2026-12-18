package main

import "net/http"

func main() {
	pattern := "GET /hidden"
	http.NewServeMux().HandleFunc(pattern, nil)
}
