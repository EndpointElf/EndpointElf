package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.PathPrefix("/api").Headers("X-API-Key", "").HandlerFunc(dispatchAPI)
	r.PathPrefix("/traced").HeadersRegexp("X-Request-Id", "^[0-9a-f]+$").HandlerFunc(dispatchTraced)
	http.ListenAndServe(":8080", r)
}

func dispatchAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/denied" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/api/checked" {
		if r.Header.Get("X-API-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/api/inside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}

func dispatchTraced(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/traced/ok" {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.NotFound(w, r)
}
