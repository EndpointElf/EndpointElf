package main

import (
	"encoding/json"
	"net/http"

	"github.com/julienschmidt/httprouter"
)

type Item struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateItem struct {
	Name string `json:"name"`
}

func main() {
	r := httprouter.New()
	r.GET("/health", health)
	r.GET("/items/:id", getItem)
	r.POST("/items", createItem)
	r.PUT("/items/:id", replaceItem)
	r.PATCH("/items/:id", patchItem)
	r.DELETE("/items/:id", deleteItem)
	r.GET("/files/*filepath", getFile)
	r.ServeFiles("/static/*filepath", http.Dir("."))
}

func health(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	w.WriteHeader(http.StatusOK)
}

func getItem(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	id := ps.ByName("id")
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

func createItem(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
	var req CreateItem
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(Item{ID: "1", Name: req.Name})
}

func replaceItem(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusNoContent)
}

func patchItem(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusNoContent)
}

func deleteItem(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("id")
	w.WriteHeader(http.StatusNoContent)
}

func getFile(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {
	_ = ps.ByName("filepath")
	w.WriteHeader(http.StatusOK)
}
