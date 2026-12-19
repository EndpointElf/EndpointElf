package main

import (
	"encoding/json"
	"net/http"
	"time"
)

type Secret struct {
	OK bool `json:"ok"`
}

func main() {
	mux := http.NewServeMux()
	mux.Handle("GET /secret", authMiddleware(http.HandlerFunc(secret)))
	mux.HandleFunc("GET /logged", withLog(logged))
	mux.Handle("GET /timeout", http.TimeoutHandler(http.HandlerFunc(slow), time.Second, "timeout"))
	mux.Handle("GET /nested", logging(authMiddleware(http.HandlerFunc(secret))))
	http.ListenAndServe(":8080", mux)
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

func withLog(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
	}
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

func logged(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func slow(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
