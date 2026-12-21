package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.PathPrefix("/api/{tenant}").HandlerFunc(dispatchTenant)
	r.PathPrefix("/ok/{tenant}/").HandlerFunc(dispatchTenantSlash)
	joined := r.PathPrefix("/join").Subrouter()
	joined.PathPrefix("/{tenant}").HandlerFunc(dispatchJoined)
	http.ListenAndServe(":8080", r)
}

func dispatchTenant(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/outside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/api/acme/" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == "/api/acme/ping" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}

func dispatchTenantSlash(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/outside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/ok/acme/inside" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}

func dispatchJoined(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/outside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/join/acme/ping" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}
