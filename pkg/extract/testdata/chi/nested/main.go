package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()

	r.Route("/api", func(r chi.Router) {
		r.Get("/users", listUsers)
		r.Get("/users/{id}", getUser)
		r.Route("/v2", func(r chi.Router) {
			r.Get("/items", listItems)
		})
	})

	r.Group(func(r chi.Router) {
		r.Get("/grouped", grouped)
	})

	r.Mount("/admin", adminRouter())
	r.Mount("/svc", svcHandler())

	register(r)
	registerMux(r)

	registerAt(r.Route("/v1", func(_ chi.Router) {}))
	registerAt(r.Route("/legacy", func(_ chi.Router) {}))

	api := newAPI(r)
	api.Get("/status", status)

	outer(r.Route("/hv1", func(_ chi.Router) {}))
}

func adminRouter() chi.Router {
	r := chi.NewRouter()
	r.Get("/stats", stats)
	return r
}

func svcHandler() http.Handler {
	r := chi.NewRouter()
	r.Get("/ready", ready)
	return r
}

func register(r chi.Router) {
	r.Get("/registered", registered)
}

func registerMux(r *chi.Mux) {
	r.Get("/muxed", muxed)
}

func registerAt(r chi.Router) {
	r.Get("/users", listUsers)
	r.Get("/users/{id}", getUser)
}

func newAPI(r chi.Router) chi.Router {
	return r.Route("/svcwrap", func(_ chi.Router) {})
}

func outer(r chi.Router) {
	alias := r
	inner(alias)
}

func inner(r chi.Router) {
	r.Get("/users", listUsers)
}

func listUsers(http.ResponseWriter, *http.Request)  {}
func getUser(http.ResponseWriter, *http.Request)    {}
func listItems(http.ResponseWriter, *http.Request)  {}
func grouped(http.ResponseWriter, *http.Request)    {}
func stats(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusOK) }
func ready(w http.ResponseWriter, r *http.Request)  { w.WriteHeader(http.StatusNoContent) }
func registered(http.ResponseWriter, *http.Request) {}
func muxed(http.ResponseWriter, *http.Request)      {}
func status(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
