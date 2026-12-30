package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Use(loadRepo)
	r.Get("/badges/{owner}", badge)
	r.Get("/badges/{owner}/{repo_name}", badge)
	r.Post("/badges/{owner}/stars", star)
	r.Get("/files/*", shared)
	r.Get("/users/{id}", shared)
}

func loadRepo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = chi.URLParam(r, "owner")
		_ = chi.URLParam(r, "repo_name")
		next.ServeHTTP(w, r)
	})
}

func badge(w http.ResponseWriter, r *http.Request) {
	_ = r.URL.Query().Get("format")
	if r.Header.Get("X-Request-Id") == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if chi.URLParam(r, "repo_name") != "" {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(chi.URLParam(r, "owner") + "/" + chi.URLParam(r, "repo_name")))
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(chi.URLParam(r, "owner")))
}

func star(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "owner")
	_ = chi.URLParam(r, "repo_name")
	w.WriteHeader(http.StatusNoContent)
}

func shared(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "id")
	_ = chi.URLParam(r, "*")
	w.WriteHeader(http.StatusOK)
}
