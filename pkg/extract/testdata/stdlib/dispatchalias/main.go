package main

import (
	"net/http"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", dispatch)
	http.ListenAndServe(":8080", mux)
}

func dispatch(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	method := r.Method
	if method == http.MethodGet && path == "/v1/health" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if method == http.MethodPost && path == "/v1/users" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
