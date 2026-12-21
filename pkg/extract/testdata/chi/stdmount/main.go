package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Use(auth)

	m := http.NewServeMux()
	m.HandleFunc("GET /std", ok)
	r.Mount("/stdmount", m)

	r.Route("/api", func(r chi.Router) {
		inner := http.NewServeMux()
		inner.HandleFunc("GET /inner", ok)
		r.Mount("/std", inner)
	})

	r.Mount("/helper", stdHandler())
	h := stdHandler()
	r.Mount("/ident", h)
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
