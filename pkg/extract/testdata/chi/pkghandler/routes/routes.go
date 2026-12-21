package routes

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

var Handler = makeHandler()

var Mux = makeMux()

func makeHandler() http.Handler {
	r := chi.NewRouter()
	r.Get("/ok", ok)
	return r
}

func makeMux() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /ready", ok)
	return m
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
