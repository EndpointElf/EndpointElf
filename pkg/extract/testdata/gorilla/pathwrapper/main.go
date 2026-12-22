package main

import (
	"net/http"

	"github.com/gorilla/mux"
)

type srv struct{}

func (s *srv) HandleFunc(r *mux.Router, path string, h http.HandlerFunc, methods ...string) {
	r.HandleFunc(path, h).Methods(methods...)
}

func (s *srv) Get(r *mux.Router, path string, h http.HandlerFunc) {
	r.HandleFunc(path, h).Methods("GET")
}

func register(r *mux.Router, path string, h http.HandlerFunc) {
	r.HandleFunc(path, h)
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func main() {
	r := mux.NewRouter()
	s := &srv{}
	s.HandleFunc(r, "/wrapped", created, "POST")
	s.Get(r, "/fixed-method", ok)
	register(r, "/pkg", ok)
	v1 := r.PathPrefix("/v1").Subrouter()
	s.HandleFunc(v1, "/users", ok, "GET")
	r.HandleFunc("/direct", ok).Methods("GET")
}
