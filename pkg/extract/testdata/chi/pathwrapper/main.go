package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

type srv struct{}

func (s *srv) Get(r chi.Router, path string, h http.HandlerFunc) {
	r.Get(path, h)
}

func (s *srv) Post(r chi.Router, path string, h http.HandlerFunc) {
	r.Post(path, h)
}

func register(r chi.Router, path string, h http.HandlerFunc) {
	r.Get(path, h)
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func main() {
	r := chi.NewRouter()
	s := &srv{}
	s.Get(r, "/wrapped", ok)
	s.Post(r, "/create", created)
	register(r, "/pkg", ok)
	r.Get("/direct", ok)
}
