package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Crate wraps a chi mux. Names are unrelated to chi's API.
type Crate struct {
	mux *chi.Mux
}

func idle(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }

func (c *Crate) Put(path string, fn http.HandlerFunc) { c.mux.Get(path, fn) }

func main() {
	w := &Crate{mux: chi.NewRouter()}
	w.Put("/item", idle)
	root := chi.NewRouter()
	root.Mount("/one", w.mux)
	root.Mount("/two", w.mux)
	http.ListenAndServe(":8080", root)
}
