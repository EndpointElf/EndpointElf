package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type Widget struct {
	Name string `json:"name"`
}

type Route struct {
	Method  string
	Path    string
	Handler http.HandlerFunc
}

func get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Widget{})
}

func nocontent(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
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

func routes() []Route {
	return []Route{
		{Method: http.MethodGet, Path: "/widgets", Handler: get},
		{Method: http.MethodPost, Path: "/gadgets", Handler: nocontent},
	}
}

func main() {
	r := chi.NewRouter()
	r.Route("/api", func(r chi.Router) {
		r.Use(auth)
		for _, rt := range routes() {
			r.Method(rt.Method, rt.Path, rt.Handler)
		}
	})
	http.ListenAndServe(":8080", r)
}
