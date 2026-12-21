package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type Secret struct {
	OK bool `json:"ok"`
}

func main() {
	r := chi.NewRouter()
	r.Use(logging)
	r.Use(auth)
	r.Get("/secret", secret)
	r.Get("/open", open)
	r.With(auth).Get("/inline", secret)

	r.Route("/admin", func(r chi.Router) {
		r.Use(adminOnly)
		r.Get("/users", adminUsers)
	})

	r.Group(func(r chi.Router) {
		r.Use(auth)
		r.Get("/dup/again", secret)
	})

	g := r.Group(func(r chi.Router) {
		r.Use(auth)
	})
	g.Get("/gate/ping", open)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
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

func adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Admin") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Secret{OK: true})
}

func open(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func adminUsers(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
