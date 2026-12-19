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
	r.Handle("/secret", authMiddleware(http.HandlerFunc(secret)))
	r.Handle("/plain", http.HandlerFunc(plain))
	r.Handle("/struct", &structHandler{})
	r.Handle("/value", valueHandler{})
	r.Handle("/nested", logging(authMiddleware(http.HandlerFunc(secret))))
	r.HandleFunc("/fn", http.HandlerFunc(plain))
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

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func secret(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(Secret{OK: true})
}

func plain(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type structHandler struct{}

func (h *structHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

type valueHandler struct{}

func (h valueHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusAccepted)
}
