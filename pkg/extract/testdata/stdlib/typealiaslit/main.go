package main

import "net/http"

type Server = http.Server

func main() {
	_ = &Server{Addr: ":8080", Handler: http.HandlerFunc(root)}
}

func root(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}
