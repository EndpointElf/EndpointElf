package main

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

type Secret struct {
	OK bool `json:"ok"`
}

func main() {
	r := mux.NewRouter()
	r.Use(logging)
	r.Use(auth)
	r.HandleFunc("/secret", secret).Methods("GET")
	r.HandleFunc("/open", open).Methods("GET")

	admin := r.PathPrefix("/admin").Subrouter()
	admin.Use(adminOnly)
	admin.HandleFunc("/users", adminUsers).Methods("GET")

	dup := r.PathPrefix("/dup").Subrouter()
	dup.Use(auth)
	dup.HandleFunc("/again", secret).Methods("GET")
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Admin") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Secret{OK: true})
}

func open(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func adminUsers(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
