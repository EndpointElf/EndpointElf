package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/chi/pkghandler/routes"
	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Mount("/svc", routes.Handler)
	r.Mount("/mux", http.StripPrefix("/mux", routes.Mux))
	http.ListenAndServe(":8080", r)
}
