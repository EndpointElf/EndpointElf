package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/chi/initcache/sub"
	"github.com/go-chi/chi/v5"
)

func main() {
	root := chi.NewRouter()
	root.Mount("/api", sub.H)
	http.ListenAndServe(":8080", root)
}
