package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

func setup(r *mux.Router) {
	r.Methods("POST").Path("/items").HandlerFunc(createItem)

	r.Path("/items/{id}").Queries("format", "{format}").Headers("X-API-Key", "").Methods("GET").Handler(http.HandlerFunc(getItem))

	r.Path("/search").Queries("q", "{q:[a-z]+}").Name("search").Schemes("https").Host("api.example.com").Methods("GET").HandlerFunc(search)

	r.HeadersRegexp("X-Request-Id", "^[0-9a-f]+$").Path("/traced").Methods("GET").HandlerFunc(traced)

	r.PathPrefix("/files").Handler(http.HandlerFunc(files))
	r.PathPrefix("/hooks").HandlerFunc(hooks)

	r.Name("health").Path("/healthz").Methods("GET").HandlerFunc(health)
}

func createItem(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) }
func getItem(w http.ResponseWriter, r *http.Request)    { w.WriteHeader(http.StatusOK) }
func search(w http.ResponseWriter, r *http.Request)     { w.WriteHeader(http.StatusOK) }
func traced(w http.ResponseWriter, r *http.Request)     { w.WriteHeader(http.StatusOK) }
func files(w http.ResponseWriter, r *http.Request)      { w.WriteHeader(http.StatusOK) }
func hooks(w http.ResponseWriter, r *http.Request)      { w.WriteHeader(http.StatusAccepted) }
func health(w http.ResponseWriter, r *http.Request)     { w.WriteHeader(http.StatusNoContent) }
