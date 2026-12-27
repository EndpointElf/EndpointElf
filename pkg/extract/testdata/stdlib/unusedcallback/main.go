package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /public", public)
	http.ListenAndServe(":8080", mux)
}

func public(w http.ResponseWriter, r *http.Request) {
	callback := func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := r.BasicAuth(); !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	_ = callback
	w.WriteHeader(http.StatusOK)
}
