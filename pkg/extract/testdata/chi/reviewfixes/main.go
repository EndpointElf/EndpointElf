package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Use(auth)
	r.Use(late)
	r.Get("/early", ok)

	sub := chi.NewRouter()
	sub.Get("/stats", ok)
	r.Mount("/admin", sub)

	r.Mount("/svc", svcHandler())
	r.Mount("/fromrouter", adminRouter())

	h := svcHandler()
	r.Mount("/ident", h)

	shared := chi.NewRouter()
	shared.Get("/ping", ok)
	r.Mount("/a", shared)
	r.Mount("/b", shared)

	other := chi.NewRouter()
	other.Use(otherMW)
	other.Mount("/c", shared)

	r.Route("/rt", func(r chi.Router) {
		r.Get("/in", ok)
	})
}

func svcHandler() http.Handler {
	r := chi.NewRouter()
	r.Get("/ready", ok)
	return r
}

func adminRouter() chi.Router {
	r := chi.NewRouter()
	r.Get("/stats", ok)
	return r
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

func otherMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Other") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
