package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/chi/mwleak/mw"
	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	mw.Install(r)
	r.Get("/ok", h)
}

func h(http.ResponseWriter, *http.Request) {}
