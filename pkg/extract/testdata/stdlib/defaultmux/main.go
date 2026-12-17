package main

import (
	"net/http"
)

func main() {
	http.HandleFunc("GET /health", health)
	http.HandleFunc("/ready", ready)
	http.ListenAndServe(":8080", nil)
}

func health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func ready(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Probe") == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
