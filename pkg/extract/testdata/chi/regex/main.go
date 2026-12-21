package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func setup(r chi.Router) {
	r.Get("/users/{id:[0-9]+}", getUser)
	r.Get("/codes/{id:[0-9]{2}}", getCode)
	r.Get("/posts/{slug:[a-z0-9-]+}", getPost)
	r.Get("/files/*", getFile)
	r.Get("/fromctx/{name}", fromCtx)
}

func getUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	_ = id
	w.WriteHeader(http.StatusOK)
}

func getCode(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "id")
	w.WriteHeader(http.StatusOK)
}

func getPost(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "slug")
	w.WriteHeader(http.StatusOK)
}

func getFile(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "*")
	w.WriteHeader(http.StatusOK)
}

func fromCtx(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParamFromCtx(r.Context(), "name")
	w.WriteHeader(http.StatusOK)
}
