package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.PathPrefix("/api/{tenant:[a-z]+}").HandlerFunc(dispatch)
	http.ListenAndServe(":8080", r)
}

func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/123/ping" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/api/acme/ping" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	http.NotFound(w, r)
}
