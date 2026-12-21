package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()

	g := r.With()
	child := g.With()
	g.Use(auth)
	child.Get("/x", ok)
	g.Get("/g", ok)

	r.With(auth).Get("/inline", ok)

	ab := r.With(auth)
	ab.Use(late)
	ab.Get("/ab", ok)

	// Group is With()+fn. The copy snapshots the inline parent's stack;
	// later Use on that parent is not visible to the Group or to a With
	// taken before Use. With after Use does see the later middleware.
	g2 := r.With(auth)
	g2.Group(func(s chi.Router) {
		s.Get("/gg", ok)
	})
	g2.Use(late)
	g2.Get("/g2", ok)
	gc := g2.With(extra)
	gc.Get("/gc", ok)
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

func late(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Late") == "" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func extra(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Extra") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
