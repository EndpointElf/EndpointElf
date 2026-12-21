package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	r := chi.NewRouter()
	r.Handle("POST\t/items", http.HandlerFunc(ok))
	r.HandleFunc("GET\t/tabbed", ok)
}

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
