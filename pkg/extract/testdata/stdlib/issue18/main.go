package main

import (
	"encoding/json"
	"net/http"
)

type Health struct {
	Status string `json:"status"`
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", health)
	mux.HandleFunc("/", dispatch)
	http.ListenAndServe(":8080", mux)
}

func health(w http.ResponseWriter, req *http.Request) {
	if req.Method == http.MethodPost {
		var status int
		if err := json.NewDecoder(req.Body).Decode(&status); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}
	json.NewEncoder(w).Encode(Health{Status: "ok"})
}

func dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/health" {
		w.WriteHeader(http.StatusOK)
	} else if r.Method == http.MethodPost && r.URL.Path == "/v1/users" {
		w.WriteHeader(http.StatusCreated)
	}
}
