package main

import (
	"net/http"

	"github.com/go-chi/chi"
)

func main() {
	r := chi.NewRouter()
	r.Get("/users/{id:[0-9]+}", getUser)
	r.Route("/api", func(r chi.Router) {
		r.Get("/items", items)
	})
}

func getUser(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "id")
	w.WriteHeader(http.StatusOK)
}

func items(http.ResponseWriter, *http.Request) {}
