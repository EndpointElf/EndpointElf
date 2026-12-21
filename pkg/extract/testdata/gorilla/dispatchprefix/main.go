package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func main() {
	r := mux.NewRouter()
	r.PathPrefix("/api").HandlerFunc(dispatch)
	http.ListenAndServe(":8080", r)
}

func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/outside" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if r.URL.Path == "/apix" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if r.URL.Path == "/api/inside" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	http.NotFound(w, r)
}
