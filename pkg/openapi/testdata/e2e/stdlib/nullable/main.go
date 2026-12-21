package main

import (
	"encoding/json"
	"net/http"
)

type Profile struct {
	Bio string `json:"bio"`
}

type User struct {
	Name    *string  `json:"name,omitempty"`
	Profile *Profile `json:"profile,omitempty"`
	Labels  []string `json:"labels,omitempty"`
}

type CreateUser struct {
	Name *string `json:"name,omitempty"`
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", getUser)
	mux.HandleFunc("POST /users", createUser)
}

func getUser(w http.ResponseWriter, r *http.Request) {
	_ = r.PathValue("id")
	_ = r.URL.Query().Get("include")
	_ = r.Header.Get("X-Trace")
	if r.URL.Query().Get("fail") != "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "bad request"})
		return
	}
	w.Header().Set("X-Request-Id", "abc")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(User{})
}

func createUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUser
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(User{})
}
