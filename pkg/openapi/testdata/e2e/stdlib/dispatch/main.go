package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

const (
	apiHealthPath = "/v1/health"
	apiUsersPath  = "/v1/users"
)

type Health struct {
	Status string `json:"status"`
}

type User struct {
	Name string `json:"name"`
}

type Server struct{}

func main() {
	s := &Server{}
	mux := http.NewServeMux()
	mux.Handle("/health", handle(healthHandler))
	mux.HandleFunc("/", s.handle)
	http.ListenAndServe(":8080", mux)
}

func handle(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
	})
}

func healthHandler(w http.ResponseWriter, req *http.Request) {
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

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == apiHealthPath {
		s.handleHealth(w, r)
	} else if r.Method == http.MethodPost && r.URL.Path == apiUsersPath {
		s.handleUsers(w, r)
	} else if strings.HasPrefix(r.URL.Path, "/v1/files/") {
		s.handleFile(w, r)
	} else {
		http.NotFound(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Health{Status: "ok"})
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	var u User
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
