package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Use(auth)

	// Raw ServeMux: chi Mount leaves URL.Path unchanged, so the child
	// pattern must be the public path. "GET /std" would not be reachable.
	m := http.NewServeMux()
	m.HandleFunc("GET /stdmount/std", ok)
	m.HandleFunc("GET /std", ok) // unreachable through this mount
	r.Mount("/stdmount", m)

	r.Route("/api", func(r chi.Router) {
		inner := http.NewServeMux()
		inner.HandleFunc("GET /api/std/inner", ok)
		r.Mount("/std", inner)
	})

	stripped := http.NewServeMux()
	stripped.HandleFunc("GET /ok", ok)
	r.Mount("/strip", http.StripPrefix("/strip", stripped))

	r.Mount("/helper", http.StripPrefix("/helper", stdHandler()))
	h := stdHandler()
	r.Mount("/ident", http.StripPrefix("/ident", h))
}

func stdHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /ready", ok)
	return m
}

func auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
