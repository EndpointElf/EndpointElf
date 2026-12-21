package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func main() {
	m := http.NewServeMux()
	m.HandleFunc("GET /ok", ok)

	r := chi.NewRouter()
	r.Use(auth)
	r.Mount("/api", http.StripPrefix("/api", m))

	go http.ListenAndServe(":8080", m)
	http.ListenAndServe(":8081", r)

	lit := http.NewServeMux()
	lit.HandleFunc("GET /lit", ok)
	_ = &http.Server{Addr: ":8082", Handler: lit}

	asg := http.NewServeMux()
	asg.HandleFunc("GET /assign", ok)
	srv := &http.Server{Addr: ":8083"}
	srv.Handler = asg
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

func ok(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}
