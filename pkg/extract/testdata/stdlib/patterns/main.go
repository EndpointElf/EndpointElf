package main

import (
	"encoding/json"
	"net/http"
)

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", home)
	mux.HandleFunc("GET /users/{id}", getUser)
	mux.HandleFunc("POST /users", createUser)
	mux.HandleFunc("DELETE /users/{id}/{$}", deleteUser)
	mux.HandleFunc("GET /files/{path...}", getFile)
	mux.HandleFunc("GET api.example.com/v1/items", hostItems)
	mux.HandleFunc("api.example.com/v1/ping", hostPing)
	mux.Handle("PUT /users/{id}", http.HandlerFunc(replaceUser))

	http.HandleFunc("GET /health", health)
	http.Handle("GET /ready", http.HandlerFunc(ready))

	http.ListenAndServe(":8080", mux)
}

func home(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func ready(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func getUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	expand := r.URL.Query().Get("expand")
	_ = expand
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(User{ID: id, Name: "Ada"})
}

func createUser(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusCreated)
}

func replaceUser(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	w.WriteHeader(http.StatusNoContent)
}

func deleteUser(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	w.WriteHeader(http.StatusNoContent)
}

func getFile(w http.ResponseWriter, r *http.Request) {
	path := r.PathValue("path")
	_ = path
	w.WriteHeader(http.StatusOK)
}

func hostItems(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func hostPing(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
