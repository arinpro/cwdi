package main

import "net/http"

func main() { http.NewServeMux().HandleFunc("/any-method", nil) }
