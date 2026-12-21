package main

import (
	"flag"
	"net/http"
	"path"

	"github.com/go-chi/chi/v5"
)

var routePrefix = flag.String("web.route-prefix", "/api", "")

func main() {
	r := chi.NewRouter()
	r.Get(path.Join(*routePrefix, "/users"), listUsers)
	r.Get(path.Join(*routePrefix, "/health"), health)
	r.Route(path.Join(*routePrefix, "/v1"), func(r chi.Router) {
		r.Get("/items", listItems)
	})
}

func listUsers(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
func health(w http.ResponseWriter, r *http.Request)    { w.WriteHeader(http.StatusOK) }
func listItems(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
