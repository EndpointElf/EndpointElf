package main

import (
	"net/http"

	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/chi/wrapchain/board"
	"github.com/EndpointElf/EndpointElf/pkg/extract/testdata/chi/wrapchain/catalog"
)

func ready(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func blob(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func registerStatus(b *board.Board) {
	b.Get("/status", ready)
}

// Ledger has Get/Group/Mount names but does not wrap a chi router.
type Ledger struct{}

func (l *Ledger) Get(name string, items ...any) {}

func (l *Ledger) Methods(method, name string, items ...any) {}

func (l *Ledger) Group(name string, fn func()) { fn() }

func (l *Ledger) Mount(name string, sub *Ledger) {}

func main() {
	root := board.New()
	var mid []any
	root.Get("/ready", append(mid, ready)...)
	root.Methods("GET, HEAD", "/blob", blob)
	registerStatus(root)
	root.Group("/v1", func() {
		root.Get("/ping", ready)
	})

	leaf := board.New()
	leaf.Get("/ok", ready)
	root.Mount("/leaf", leaf)

	root.Group("/g", func() {
		root.Mount("/catalog", catalog.Routes())
	})

	var led Ledger
	led.Get("/not-a-route", ready)
	led.Group("/nope", func() {
		led.Methods("POST", "/also-nope", ready)
	})
	other := &Ledger{}
	led.Mount("/skip", other)

	http.ListenAndServe(":8080", root)
}
