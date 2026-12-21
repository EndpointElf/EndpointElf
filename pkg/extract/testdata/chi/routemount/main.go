package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	sub := r.Route("/v1", func(s chi.Router) {
		s.Get("/x", ok)
	})
	r.Mount("/v2", sub)

	r.Route("/api", func(r chi.Router) {
		r.Route("/v2", func(r chi.Router) {
			r.Get("/items", ok)
		})
	})

	r.Group(func(r chi.Router) {
		r.Get("/grouped", ok)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
