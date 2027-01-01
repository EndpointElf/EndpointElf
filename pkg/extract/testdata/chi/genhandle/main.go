package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

func handle[T any](w http.ResponseWriter, r *http.Request) {
	var v T
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func main() {
	r := chi.NewRouter()
	r.Get("/label", handle[string])
	r.Get("/count", handle[int])
	http.ListenAndServe(":8080", r)
}
