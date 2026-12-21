package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

const (
	apiHealthPath  = "/v1/health"
	apiAccountPath = "/v1/account"
)

type Health struct {
	OK bool `json:"ok"`
}

type Account struct {
	Name string `json:"name"`
}

type Server struct{}

func main() {
	s := &Server{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	http.ListenAndServe(":8080", mux)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == apiHealthPath {
		s.handleHealth(w, r)
	} else if r.Method == http.MethodGet && r.URL.Path == "/" {
		s.handleHome(w, r)
	} else if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.URL.Path == "/v1/ready" {
		w.WriteHeader(http.StatusNoContent)
	} else if r.Method == http.MethodPost && r.URL.Path == apiAccountPath {
		s.handleAccount(w, r)
	} else if strings.HasPrefix(r.URL.Path, "/v1/files/") {
		s.handleFile(w, r)
	} else {
		http.NotFound(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Health{OK: true})
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	var acc Account
	if err := json.NewDecoder(r.Body).Decode(&acc); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
