package main

import "net/http"

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /rebind", captureRebind)
	http.ListenAndServe(":8080", mux)
}

func captureRebind(w http.ResponseWriter, r *http.Request) {
	rr := r
	f := func() {
		if rr.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}
	rr = &http.Request{Header: make(http.Header)}
	f()
}
