package main

import (
	"encoding/json"
	"net/http"
)

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CreateUser struct {
	Name string `json:"name"`
}

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", home)
	mux.HandleFunc("GET /users/{id}", getUser)
	mux.HandleFunc("POST /users", createUser)
	mux.HandleFunc("GET /files/{path...}", getFile)
	mux.HandleFunc("GET api.example.com/v1/items", hostItems)
	mux.HandleFunc("/items", items)

	api := http.NewServeMux()
	api.HandleFunc("GET /widgets", listWidgets)
	api.HandleFunc("GET /widgets/{id}", getWidget)
	mux.Handle("/api/", http.StripPrefix("/api", api))

	mux.Handle("GET /secret", authMiddleware(http.HandlerFunc(secret)))

	http.HandleFunc("GET /health", health)

	http.ListenAndServe(":8080", mux)
}

func home(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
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
	var req CreateUser
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(User{ID: "1", Name: req.Name})
}

func getFile(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("path")
	w.WriteHeader(http.StatusOK)
}

func hostItems(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func items(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.WriteHeader(http.StatusOK)
	case http.MethodPost:
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func listWidgets(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func getWidget(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	w.WriteHeader(http.StatusOK)
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(User{ID: "0", Name: "secret"})
}
