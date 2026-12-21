package main

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateItem struct {
	Name string `json:"name"`
}

func main() {
	r := chi.NewRouter()
	r.Get("/health", health)
	r.Get("/items/{id}", getItem)
	r.Post("/items", createItem)
	r.Put("/items/{id}", replaceItem)
	r.Patch("/items/{id}", patchItem)
	r.Delete("/items/{id}", deleteItem)
	r.Get("/files/*", getFile)
}

func health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func getItem(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	expand := r.URL.Query().Get("expand")
	_ = expand
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Item{ID: id, Name: "widget"})
}

func createItem(w http.ResponseWriter, r *http.Request) {
	var req CreateItem
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(Item{ID: "1", Name: req.Name})
}

func replaceItem(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "id")
	w.WriteHeader(http.StatusNoContent)
}

func patchItem(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "id")
	w.WriteHeader(http.StatusNoContent)
}

func deleteItem(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "id")
	w.WriteHeader(http.StatusNoContent)
}

func getFile(w http.ResponseWriter, r *http.Request) {
	_ = chi.URLParam(r, "*")
	w.WriteHeader(http.StatusOK)
}
