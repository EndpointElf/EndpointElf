package main

import (
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
)

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func created(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func methodWrap(r chi.Router, method, path string, h http.HandlerFunc) {
	r.MethodFunc(method, path, h)
}

func handleWrap(r chi.Router, path string, h http.HandlerFunc) {
	r.HandleFunc(path, h)
}

func main() {
	r := chi.NewRouter()
	methodWrap(r, "POST", "/create", created)
	methodWrap(r, os.Getenv("METHOD"), "/unresolved-method", ok)
	handleWrap(r, "/any", ok)
	r.Get("/direct", ok)
}
