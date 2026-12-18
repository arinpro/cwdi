package main

import "net/http"

func main() { http.NewServeMux().HandleFunc("GET example.com/x", nil) }
