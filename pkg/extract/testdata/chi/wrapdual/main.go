package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Shelf wraps a chi mux. Names are unrelated to chi's API.
type Shelf struct {
	mux    *chi.Mux
	prefix string
}

func NewShelf() *Shelf { return &Shelf{mux: chi.NewRouter()} }

func idle(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }

func (s *Shelf) Put(path string, fn http.HandlerFunc) { s.mux.Get(path, fn) }

func (s *Shelf) Nest(pattern string, sub *Shelf) { s.mux.Mount(pattern, sub.mux) }

func (s *Shelf) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func mark(s *Shelf, path string, fn http.HandlerFunc) { s.Put(path, fn) }

func main() {
	trunk := NewShelf()
	open := NewShelf()
	locked := NewShelf()
	mark(open, "/item", idle)
	mark(locked, "/item", idle)
	trunk.Nest("/", open)
	trunk.Nest("/staff", locked)
	http.ListenAndServe(":8080", trunk)
}
